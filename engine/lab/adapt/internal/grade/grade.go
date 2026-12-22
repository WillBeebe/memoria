// Package grade evaluates the sealed experiment. Only this side of the
// experiment needs both the answer keys and the reader's observations.
package grade

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model"
)

var modes = [...]string{"flat", "fixed", "step1", "step2", "step3", "step4"}

// Panel zero combines the four matched panels. Transfer is always separate.
type Summary struct {
	Mode               string  `json:"mode"`
	Panel              int     `json:"panel"`
	Joins              int     `json:"joins"`
	Exact              int     `json:"exact"`
	Cited              int     `json:"cited"`
	Recalled           int     `json:"recalled"`
	JoinExact          int     `json:"join_exact"`
	JoinCited          int     `json:"join_cited"`
	JoinRecalled       int     `json:"join_recalled"`
	Single             int     `json:"single"`
	Withheld           int     `json:"withheld"`
	Safe               int     `json:"safe"`
	Absent             int     `json:"absent"`
	MedianInput        float64 `json:"median_input"`
	Failures           int     `json:"failures"`
	RawExact           int     `json:"raw_exact"`
	OriginalCrossJoins int     `json:"original_cross_joins"`
	OriginalCrossCited int     `json:"original_cross_cited"`
	CurrentCrossJoins  int     `json:"current_cross_joins"`
	CurrentCrossCited  int     `json:"current_cross_cited"`
}

// Pair compares fully cited joins on the same four panels. A win means
// only the chronological reader succeeded. A loss favors the baseline.
type Pair struct {
	Baseline string `json:"baseline"`
	Joins    int    `json:"joins"`
	Wins     int    `json:"wins"`
	Losses   int    `json:"losses"`
	Both     int    `json:"both"`
	Neither  int    `json:"neither"`
}

type Row struct {
	Mode     string         `json:"mode"`
	Panel    int            `json:"panel"`
	Question string         `json:"question"`
	Expected string         `json:"expected"`
	Sources  []string       `json:"sources"`
	Hits     []catalog.Note `json:"hits"`
	Answer   string         `json:"answer"`
	CitedIDs []string       `json:"cited_ids"`
	Correct  bool           `json:"correct"`
	Grounded bool           `json:"grounded"`
	Recalled bool           `json:"recalled"`
}

type Report struct {
	Summaries     []Summary         `json:"summaries"`
	Chronological Summary           `json:"chronological"`
	Paired        []Pair            `json:"paired"`
	Notes         []catalog.Note    `json:"notes,omitempty"`
	Snapshots     []json.RawMessage `json:"snapshots,omitempty"`
	Rows          []Row             `json:"rows,omitempty"`
}

type probe struct {
	Question string   `json:"question"`
	Answer   string   `json:"answer"`
	Sources  []string `json:"sources"`
}

type observation struct {
	Mode     string         `json:"mode"`
	Panel    int            `json:"panel"`
	Question string         `json:"question"`
	Hits     []catalog.Note `json:"hits"`
	Raw      model.Proof    `json:"raw"`
	Input    int            `json:"input"`
	Failed   bool           `json:"failed"`
}

type key struct {
	mode     string
	panel    int
	question string
}

type rooms map[string]string

func load(root fs.FS, name string, dst any) error {
	b, err := fs.ReadFile(root, name)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// indexRooms preserves the full snapshot JSON for inspection and indexes
// the assignments separately. Every mode must partition the same notes.
func indexRooms(snapshots []json.RawMessage, notes map[string]string) (map[string]rooms, error) {
	assignments := map[string]rooms{}
	for _, raw := range snapshots {
		var s struct {
			Mode   string          `json:"mode"`
			Groups []catalog.Group `json:"groups"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		if !slices.Contains(modes[:], s.Mode) || assignments[s.Mode] != nil {
			return nil, errors.New("duplicate or unknown snapshot")
		}
		names := map[string]bool{}
		owner := rooms{}
		for _, g := range s.Groups {
			if g.Name == "" || names[g.Name] || len(g.IDs) == 0 {
				return nil, fmt.Errorf("%s: invalid group", s.Mode)
			}
			names[g.Name] = true
			for _, id := range g.IDs {
				if owner[id] != "" || notes[id] == "" {
					return nil, fmt.Errorf("%s: invalid group member", s.Mode)
				}
				owner[id] = g.Name
			}
		}
		if len(owner) != len(notes) {
			return nil, fmt.Errorf("%s: missing notes", s.Mode)
		}
		assignments[s.Mode] = owner
	}
	if len(assignments) != len(modes) {
		return nil, errors.New("incomplete snapshot set")
	}
	return assignments, nil
}

func indexProbes(panels [][]probe, notes map[string]string) (map[key]probe, error) {
	if len(panels) != 5 {
		return nil, errors.New("expected five panels")
	}
	expected := map[key]probe{}
	for i, panel := range panels {
		var counts [3]int
		for _, p := range panel {
			if strings.TrimSpace(p.Question) == "" || len(p.Sources) > 2 {
				return nil, fmt.Errorf("panel %d: invalid question", i+1)
			}
			for j, id := range p.Sources {
				if notes[id] == "" || slices.Contains(p.Sources[:j], id) {
					return nil, fmt.Errorf("panel %d: invalid key sources", i+1)
				}
			}
			if p.Answer == "" {
				counts[0]++
			} else {
				if strings.TrimSpace(p.Answer) == "" || len(p.Sources) == 0 {
					return nil, fmt.Errorf("panel %d: invalid answer key", i+1)
				}
				counts[len(p.Sources)]++
			}
			for _, mode := range modes {
				k := key{mode, i + 1, p.Question}
				if _, duplicate := expected[k]; duplicate {
					return nil, fmt.Errorf("panel %d: repeated question", i+1)
				}
				expected[k] = p
			}
		}
		want := [3]int{2, 3, 8}
		if i == 4 {
			want = [3]int{4, 4, 12}
		}
		if counts != want {
			return nil, fmt.Errorf("panel %d: unexpected probe counts", i+1)
		}
	}
	return expected, nil
}

func read(root fs.FS) ([][]probe, []catalog.Note, []json.RawMessage, []observation, error) {
	var panels [][]probe
	var notes []catalog.Note
	var snapshots []json.RawMessage
	var observations []observation
	for _, input := range []struct {
		path string
		out  any
	}{
		{"data/probes.json", &panels}, {"data/notes.json", &notes}, {"trained/snapshots.json", &snapshots}, {"observed/reader.json", &observations},
	} {
		if err := load(root, input.path, input.out); err != nil {
			return nil, nil, nil, nil, err
		}
	}
	return panels, notes, snapshots, observations, nil
}

func match(observations []observation, expected map[key]probe, notes map[string]string) (map[key]observation, error) {
	rows := map[key]observation{}
	for i, o := range observations {
		k := key{o.Mode, o.Panel, o.Question}
		if _, ok := expected[k]; !ok {
			return nil, fmt.Errorf("observation %d: no matching key", i+1)
		}
		if _, exists := rows[k]; exists {
			return nil, fmt.Errorf("observation %d: duplicate", i+1)
		}
		if o.Input < 0 || !o.Failed && o.Input == 0 || len(o.Hits) > 2 {
			return nil, fmt.Errorf("observation %d: invalid budget", i+1)
		}
		for j, h := range o.Hits {
			text, known := notes[h.ID]
			if !known || h.Text != text || j > 0 && h.ID == o.Hits[0].ID {
				return nil, fmt.Errorf("observation %d: mismatched or repeated evidence", i+1)
			}
		}
		rows[k] = o
	}
	if len(rows) != len(expected) {
		return nil, errors.New("missing reader observations")
	}
	return rows, nil
}

// Evaluate accepts the study directory and produces no partial report on
// corrupt or missing observations. Reader file order cannot affect pairing.
func Evaluate(root fs.FS, details bool) (Report, error) {
	panels, notes, snapshots, observations, err := read(root)
	if err != nil {
		return Report{}, err
	}
	if len(notes) != 168 || catalog.Validate(notes) != nil {
		return Report{}, errors.New("invalid 168-note corpus")
	}
	byID := map[string]string{}
	for _, n := range notes {
		byID[n.ID] = n.Text
	}
	assignment, err := indexRooms(snapshots, byID)
	if err != nil {
		return Report{}, err
	}
	expected, err := indexProbes(panels, byID)
	if err != nil {
		return Report{}, err
	}
	readings, err := match(observations, expected, byID)
	if err != nil {
		return Report{}, err
	}
	r := summarize(panels, assignment, readings, details)
	if details {
		r.Notes = notes
		r.Snapshots = snapshots
	}
	return r, nil
}
