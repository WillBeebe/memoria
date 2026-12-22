// Command report turns the graded replay on stdin into a self-contained page.
// The command has no access to the model, coordinator or live memory.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"reflect"
	"slices"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/adapt/internal/grade"
)

//go:embed report.html
var page []byte

var modes = []string{"flat", "fixed", "step1", "step2", "step3", "step4"}

type summary = grade.Summary

type outcome struct {
	Hits     []catalog.Note `json:"hits"`
	Answer   string         `json:"answer"`
	CitedIDs []string       `json:"cited_ids"`
	Correct  bool           `json:"correct"`
	Grounded bool           `json:"grounded"`
	Recalled bool           `json:"recalled"`
}

type reference struct {
	Panel    int      `json:"panel"`
	Question string   `json:"question"`
	Expected string   `json:"expected"`
	Sources  []string `json:"sources"`
}

type row struct {
	Mode string `json:"mode"`
	reference
	outcome
}

type details struct {
	Snapshots     []snapshot     `json:"snapshots"`
	Summaries     []summary      `json:"summaries"`
	Paired        []grade.Pair   `json:"paired"`
	Chronological summary        `json:"chronological"`
	Rows          []row          `json:"rows"`
	Notes         []catalog.Note `json:"notes"`
}

type question struct {
	reference
	Runs map[string]outcome `json:"runs"`
}

type matched struct {
	Items   int                `json:"items"`
	Singles int                `json:"singles"`
	Scores  map[string]summary `json:"scores"`
}

type totals struct {
	Joins         int `json:"joins"`
	Flat          int `json:"flat"`
	Fixed         int `json:"fixed"`
	Chronological int `json:"chronological"`
	Found         int `json:"found"`
	Exact         int `json:"exact"`
}

type report struct {
	Challenge []grade.Comparison `json:"challenge,omitempty"`
	Reworded  *report            `json:"reworded,omitempty"`
	Headline  totals             `json:"headline"`
	Paired    []grade.Pair       `json:"paired"`
	Modes     []string           `json:"modes"`
	Panels    [6]matched         `json:"panels"`
	Graphs    map[string]*graph  `json:"graphs"`
	Questions []*question        `json:"questions"`
	Notes     map[string]string  `json:"notes"`
}

func prepare(d details) (*report, error) {
	r := &report{Modes: modes, Notes: map[string]string{}, Paired: d.Paired}
	for _, n := range d.Notes {
		if n.ID == "" || n.Text == "" || r.Notes[n.ID] != "" {
			return nil, errors.New("invalid or duplicate note")
		}
		r.Notes[n.ID] = n.Text
	}
	if len(r.Notes) == 0 {
		return nil, errors.New("missing notes")
	}
	var err error
	r.Graphs, err = graphs(d.Snapshots, r.Notes)
	if err != nil {
		return nil, err
	}
	for i := range r.Panels {
		r.Panels[i].Scores = map[string]summary{}
	}
	for _, s := range d.Summaries {
		if !slices.Contains(modes, s.Mode) || s.Panel < 0 || s.Panel >= len(r.Panels) {
			return nil, errors.New("unknown condition or panel")
		}
		scores := r.Panels[s.Panel].Scores
		if _, exists := scores[s.Mode]; exists {
			return nil, errors.New("repeated summary")
		}
		scores[s.Mode] = s
	}
	type key struct {
		panel int
		text  string
	}
	pairs := map[key]*question{}
	for _, v := range d.Rows {
		if !slices.Contains(modes, v.Mode) || v.Panel < 1 || v.Panel >= len(r.Panels) || v.Question == "" {
			return nil, errors.New("unrecognized trial")
		}
		k := key{v.Panel, v.Question}
		q := pairs[k]
		if q == nil {
			q = &question{reference: v.reference, Runs: map[string]outcome{}}
			pairs[k] = q
			r.Questions = append(r.Questions, q)
			for _, id := range q.Sources {
				if r.Notes[id] == "" {
					return nil, fmt.Errorf("unknown reference %q", id)
				}
			}
			if q.Expected != "" {
				r.Panels[v.Panel].Items++
				if len(q.Sources) == 1 {
					r.Panels[v.Panel].Singles++
				}
			}
		}
		if _, exists := q.Runs[v.Mode]; exists || q.Expected != v.Expected || !slices.Equal(q.Sources, v.Sources) {
			return nil, errors.New("duplicate trial or mismatched reference")
		}
		q.Runs[v.Mode] = v.outcome
	}
	for _, q := range r.Questions {
		if len(q.Runs) != len(modes) {
			return nil, fmt.Errorf("incomplete comparison on panel %d", q.Panel)
		}
	}
	for i, p := range r.Panels {
		if len(p.Scores) != len(modes) {
			return nil, fmt.Errorf("missing summary for panel %d", i)
		}
		// Pair each feedback wave ONLY with the following check on its own
		// panel. The held-out transfer panel and the pooled replay stay out.
		if i >= 1 && i <= 4 {
			r.Panels[0].Items += p.Items
			r.Panels[0].Singles += p.Singles
			after := p.Scores[fmt.Sprintf("step%d", i)]
			r.Headline.Joins += after.Joins
			r.Headline.Chronological += after.JoinCited
			r.Headline.Found += after.JoinRecalled
			r.Headline.Exact += after.JoinExact
			r.Headline.Flat += p.Scores["flat"].JoinCited
			r.Headline.Fixed += p.Scores["fixed"].JoinCited
		}
	}
	if x := d.Chronological; x.Joins > 0 && (x.Joins != r.Headline.Joins || x.JoinCited != r.Headline.Chronological) {
		return nil, errors.New("chronological summary disagrees with panel scores")
	}
	for i, p := range r.Panels {
		for _, s := range p.Scores {
			if p.Items == 0 || p.Items-p.Singles != s.Joins {
				return nil, fmt.Errorf("inconsistent row count for panel %d", i)
			}
		}
	}
	return r, nil
}

func decode(in io.Reader) (*report, error) {
	var d details
	dec := json.NewDecoder(in)
	if err := dec.Decode(&d); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("expected one details object")
	}
	return prepare(d)
}

// A wording change can alter which teaching queries miss. Only the initial
// graphs and target facts must match. Keep every later snapshot separate.
func compare(r, other *report) error {
	if !maps.Equal(r.Notes, other.Notes) || len(r.Questions) != len(other.Questions) {
		return errors.New("mismatched notes or panels")
	}
	for _, mode := range []string{"flat", "fixed"} {
		if !reflect.DeepEqual(r.Graphs[mode], other.Graphs[mode]) {
			return fmt.Errorf("different %s starting graphs", mode)
		}
	}
	for i, q := range r.Questions {
		p := other.Questions[i]
		if q.Panel != p.Panel || q.Expected != p.Expected || !slices.Equal(q.Sources, p.Sources) {
			return fmt.Errorf("different target on question %d", i+1)
		}
	}
	return nil
}

func render(out io.Writer, in io.Reader, paraphrase, challenge io.Reader) error {
	r, err := decode(in)
	if err != nil {
		return err
	}
	if paraphrase != nil {
		r.Reworded, err = decode(paraphrase)
		if err != nil {
			return err
		}
		if err = compare(r, r.Reworded); err != nil {
			return err
		}
	}
	if challenge != nil {
		if err = json.NewDecoder(challenge).Decode(&r.Challenge); err != nil {
			return err
		}
		if len(r.Challenge) != 2 {
			return errors.New("expected two readers")
		}
		for i, c := range r.Challenge {
			if c.Reader != []string{"original", "bridge"}[i] || len(c.Summaries) != 3 || len(c.Rows) != 96 {
				return errors.New("expected challenge scores with details")
			}
			for j, item := range c.Rows {
				if item.Mode != []string{"flat", "fixed", "step4"}[j%3] || item.Question != r.Challenge[0].Rows[j-j%3].Question {
					return errors.New("unpaired challenge rows")
				}
			}
		}
	}
	// encoding/json escapes HTML delimiters, even inside user-supplied notes.
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	before, after, found := bytes.Cut(page, []byte("__REPLAY__"))
	if !found {
		return errors.New("missing report slot")
	}
	_, err = io.Copy(out, io.MultiReader(bytes.NewReader(before), bytes.NewReader(raw), bytes.NewReader(after)))
	return err
}

func main() {
	file := flag.String("paraphrase", "", "second score -details file with matched reworded questions")
	extra := flag.String("challenge", "", "score -challenge -details file with newly enrolled notes")
	flag.Parse()
	var other io.Reader
	if *file != "" {
		f, err := os.Open(*file)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		other = f
	}
	var challenge io.Reader
	if *extra != "" {
		f, err := os.Open(*extra)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		challenge = f
	}
	if err := render(os.Stdout, os.Stdin, other, challenge); err != nil {
		log.Fatal(err)
	}
}
