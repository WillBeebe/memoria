package grade

import (
	"errors"
	"io/fs"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model"
)

type challengeRow struct {
	Reader   string         `json:"reader"`
	Mode     string         `json:"mode"`
	Question string         `json:"question"`
	Hits     []catalog.Note `json:"hits"`
	Raw      *model.Proof   `json:"raw"`
	Proposal *model.Bridge  `json:"proposal"`
	Input    int            `json:"input"`
	Failed   bool           `json:"failed"`
}

type Comparison struct {
	Reader    string    `json:"reader"`
	Summaries []Summary `json:"summaries"`
	Paired    []Pair    `json:"paired"`
	Rows      []Row     `json:"rows,omitempty"`
}

// Challenge uses the same release and scoring criteria on newly enrolled
// notes. Both readers must have exactly the same evidence in each cell.
func Challenge(root fs.FS, details bool) ([]Comparison, error) {
	var old, added []catalog.Note
	var questions []probe
	var graph map[string][]catalog.Group
	var calls []challengeRow
	for _, file := range []struct {
		path string
		dst  any
	}{
		{"data/notes.json", &old}, {"challenge/data/notes.json", &added}, {"challenge/data/probes.json", &questions},
		{"challenge/extended/rooms.json", &graph}, {"challenge/observed/reader.json", &calls},
	} {
		if err := load(root, file.path, file.dst); err != nil {
			return nil, err
		}
	}
	notes := append(old, added...)
	if len(old) != 168 || len(added) != 48 || catalog.Validate(notes) != nil || len(questions) != 32 || len(calls) != 192 || len(graph) != 3 {
		return nil, errors.New("invalid challenge dimensions")
	}
	text := map[string]string{}
	for _, n := range notes {
		text[n.ID] = n.Text
	}
	baselines := []string{"flat", "fixed", "step4"}
	location := map[string]rooms{}
	for _, m := range baselines {
		r := rooms{}
		for _, g := range graph[m] {
			for _, id := range g.IDs {
				if r[id] != "" || text[id] == "" || !catalog.ValidName(g.Name) {
					return nil, errors.New("invalid room membership")
				}
				r[id] = g.Name
			}
		}
		if len(r) != len(notes) {
			return nil, errors.New("missing room membership")
		}
		location[m] = r
	}
	index := map[[3]string]challengeRow{}
	for _, c := range calls {
		k := [3]string{c.Reader, c.Mode, c.Question}
		if _, dup := index[k]; dup || len(c.Hits) > 2 || len(c.Hits) > 0 && catalog.Validate(c.Hits) != nil || c.Input < 0 || !c.Failed && c.Input == 0 {
			return nil, errors.New("invalid or duplicate reader observation")
		}
		for _, h := range c.Hits {
			if text[h.ID] != h.Text {
				return nil, errors.New("altered evidence")
			}
		}
		index[k] = c
	}
	seen := map[string]bool{}
	counts := [3]int{}
	for _, p := range questions {
		if p.Question == "" || seen[p.Question] || len(p.Sources) > 2 || (p.Answer == "") != (len(p.Sources) == 0) {
			return nil, errors.New("invalid question")
		}
		seen[p.Question] = true
		counts[len(p.Sources)]++
		for j, id := range p.Sources {
			if !slices.ContainsFunc(added, func(n catalog.Note) bool { return n.ID == id }) || slices.Contains(p.Sources[:j], id) || j == len(p.Sources)-1 && !strings.Contains(text[id], p.Answer) {
				return nil, errors.New("invalid challenge sources")
			}
		}
	}
	if counts != [3]int{6, 6, 20} {
		return nil, errors.New("incorrect challenge mix")
	}
	var result []Comparison
	for _, reader := range []string{"original", "bridge"} {
		comp := Comparison{Reader: reader, Paired: []Pair{{Baseline: "flat"}, {Baseline: "fixed"}}}
		var totals [3]bucket
		for _, p := range questions {
			var success [3]bool
			for i, m := range baselines {
				c, ok := index[[3]string{reader, m, p.Question}]
				if !ok || !slices.Equal(c.Hits, index[[3]string{"original", m, p.Question}].Hits) || (c.Raw != nil) != (reader == "original") || (c.Proposal != nil) != (reader == "bridge") {
					return nil, errors.New("missing or mismatched reader evidence")
				}
				o := observation{Mode: m, Panel: 1, Question: p.Question, Hits: c.Hits, Input: c.Input, Failed: c.Failed}
				var a model.Answer
				if c.Raw != nil {
					o.Raw = *c.Raw
					a = c.Raw.Supported(c.Hits)
				} else {
					o.Raw.Text = c.Proposal.Text
					a = c.Proposal.Supported(c.Hits)
				}
				row := released(p, o, a)
				totals[i].add(row, o, location["flat"], location[m])
				success[i] = row.Grounded
				if details {
					comp.Rows = append(comp.Rows, row)
				}
			}
			if len(p.Sources) == 2 {
				for i := range comp.Paired {
					comp.Paired[i].add(success[2], success[i])
				}
			}
		}
		for i, m := range baselines {
			comp.Summaries = append(comp.Summaries, totals[i].finish(m, 1))
		}
		result = append(result, comp)
	}
	return result, nil
}
