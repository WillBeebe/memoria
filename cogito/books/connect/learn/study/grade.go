package study

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/learn"
	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
	"github.com/WillBeebe/memoria/cogito/reliability"
	"github.com/WillBeebe/memoria/engine"
)

type Evidence struct {
	ask.Source
	BookKey  int    `json:"expected_book"`
	ValueKey string `json:"expected_value"`
}
type Row struct {
	Mode      string              `json:"mode"`
	ID        string              `json:"id"`
	Question  string              `json:"question"`
	Property  string              `json:"property"`
	Term      string              `json:"term"`
	Support   int                 `json:"support"`
	Signals   reliability.Signals `json:"signals"`
	Queries   []string            `json:"queries"`
	Answer    string              `json:"answer"`
	Proposed  string              `json:"proposed"`
	Expected  string              `json:"expected"`
	Correct   bool                `json:"correct"`
	Grounded  bool                `json:"grounded"`
	Withheld  bool                `json:"withheld"`
	Tokens    int                 `json:"tokens"`
	Generated int                 `json:"generated"`
	Reply     string              `json:"reply"`
	Evidence  []Evidence          `json:"evidence"`
}
type Summary struct {
	Mode     string `json:"mode"`
	Total    int    `json:"total"`
	Correct  int    `json:"correct"`
	Wrong    int    `json:"wrong"`
	Withheld int    `json:"withheld"`
	Grounded int    `json:"grounded"`
}
type Mapping struct {
	Property string `json:"property"`
	Term     string `json:"term"`
	Books    int    `json:"books"`
	Writers  int    `json:"writers"`
}
type Report struct {
	Model            reliability.Model `json:"model"`
	Summaries        []Summary         `json:"summaries"`
	Input            float64           `json:"median_input_tokens"`
	Generated        float64           `json:"median_plan_tokens"`
	Total            float64           `json:"median_combined_tokens"`
	Queries          int               `json:"unique_queries"`
	Terms            int               `json:"learned_keys"`
	Mapped           int               `json:"matched_properties"`
	ChangedMappings  int               `json:"advice_changed_mappings"`
	ChangedLookups   int               `json:"advice_changed_lookups"`
	ChangedAnswers   int               `json:"advice_changed_answers"`
	Rivals           int               `json:"alternate_value_comparisons"`
	AlternateCorrect int               `json:"alternate_value_correct"`
	Mappings         []Mapping         `json:"mappings,omitempty"`
	Rows             []Row             `json:"rows,omitempty"`
}

func median(s []int) float64 { slices.Sort(s); return float64(s[len(s)/2]+s[(len(s)-1)/2]) / 2 }

func ReadTest(t Training) ([]referee.Case, map[int]shelf.Hit, error) {
	var cs []referee.Case
	var ev []referee.Evidence
	if err := trial.Load("learn/test.json", &cs); err != nil {
		return nil, nil, err
	}
	if err := trial.Load("learn/support.json", &ev); err != nil {
		return nil, nil, err
	}
	if len(cs) != 30 || len(ev) != 70 {
		return nil, nil, errors.New("incomplete test panel")
	}
	gold := map[int]shelf.Hit{}
	for _, c := range cs {
		owners := map[int]bool{}
		if len(c.Parts) < 2 || len(c.Parts) > 3 || len(ev) < len(c.Parts) || c.Rule != "min" && c.Rule != "max" {
			return nil, nil, errors.New("invalid question")
		}
		for _, part := range c.Parts {
			h := ev[0].Oracle
			ev = ev[1:]
			v, ok := shelf.Integer(h.Window(1))
			if t.Allowed(part.Book) || gold[part.Book].Book != 0 || owners[part.Book%shelf.Writers] || h.Book != part.Book || !ok || v != part.Value || part.Clue != "" {
				return nil, nil, fmt.Errorf("invalid or exposed book %d", part.Book)
			}
			owners[part.Book%shelf.Writers] = true
			gold[part.Book] = h
		}
	}
	if len(gold) != 70 {
		return nil, nil, errors.New("unexpected test source count")
	}
	return cs, gold, nil
}

func grade(c referee.Case, gold map[int]shelf.Hit, r trial.Receipt, o learn.Outcome) Row {
	l, d := o.Lookup, o.Proposal.Decision
	j := Row{Mode: o.Mode, ID: c.ID, Question: c.Ask, Property: l.Property, Term: l.Match.Term, Support: l.Match.Sources,
		Signals: o.Proposal.Signals, Queries: l.Plan.Queries, Answer: d.String(), Proposed: d.String(), Expected: Expected(c).String(),
		Withheld: o.Withheld, Tokens: r.Tokens, Generated: r.Generated, Reply: r.Reply}
	if o.Withheld {
		j.Answer = "Withheld"
	}
	j.Correct = !o.Withheld && Correct(c, l, d)
	j.Grounded = j.Correct && len(d.Sources) == len(c.Parts)
	for i := range max(len(d.Sources), len(c.Parts)) {
		e := Evidence{}
		if i < len(d.Sources) {
			e.Source = d.Sources[i]
		}
		if i < len(c.Parts) {
			p := c.Parts[i]
			e.BookKey, e.ValueKey = p.Book, fmt.Sprint(p.Value)
			if e.Book != p.Book || e.Word != gold[p.Book].Word {
				j.Grounded = false
			}
		}
		j.Evidence = append(j.Evidence, e)
	}
	return j
}

func Evaluate() (Report, error) {
	var report Report
	f, err := os.Open("learn/books.memoria")
	if err != nil {
		return report, err
	}
	state, err := engine.Load(f)
	f.Close()
	if err != nil {
		return report, err
	}
	x, err := learn.Compare(state)
	if err != nil {
		return report, err
	}
	report.Model = x.Reader.Model
	report.ChangedMappings = x.ChangedMappings()
	for _, k := range slices.Sorted(maps.Keys(x.Reader.Terms)) {
		v := x.Reader.Terms[k]
		report.Mappings = append(report.Mappings, Mapping{k, v.Term, v.Sources, v.Writers})
	}
	report.Terms = len(report.Mappings)
	f, err = os.Open("learn/plans.jsonl")
	if err != nil {
		return report, err
	}
	rs, err := ask.Read(f)
	f.Close()
	if err != nil {
		return report, err
	}
	f, err = os.Open("learn/routes.json")
	if err != nil {
		return report, err
	}
	routes, err := learn.ReadRoutes(f, x.Queries(rs))
	f.Close()
	if err != nil {
		return report, err
	}
	report.Queries = len(routes)
	out, err := x.Run(rs, routes)
	if err != nil {
		return report, err
	}
	// No answer keys were needed to produce the decisions above.
	t, err := Prepare()
	if err != nil {
		return report, err
	}
	cs, gold, err := ReadTest(t)
	if err != nil {
		return report, err
	}
	if len(rs) != len(cs) {
		return report, errors.New("unexpected response count")
	}
	lookup := map[[2]string]learn.Outcome{}
	for _, o := range out {
		lookup[[2]string{o.Mode, o.Hash}] = o
	}
	alternate := learn.Routes{}
	for k, pair := range routes {
		alternate[k] = shelf.Pair{First: pair.Rival}
	}
	var inputs, plans, totals []int
	for _, mode := range learn.Modes {
		s := Summary{Mode: mode, Total: len(cs)}
		for _, c := range cs {
			k := trial.Hash(c.Ask)
			o, ok := lookup[[2]string{mode, k}]
			if !ok {
				return report, fmt.Errorf("missing decision %s/%s", mode, c.ID)
			}
			j := grade(c, gold, rs[k], o)
			switch {
			case j.Withheld:
				s.Withheld++
			case j.Correct:
				s.Correct++
			default:
				s.Wrong++
			}
			if j.Grounded {
				s.Grounded++
			}
			report.Rows = append(report.Rows, j)
			if mode == "learned" {
				counts := lookup[[2]string{"counts", k}]
				if !slices.Equal(counts.Lookup.Plan.Queries, j.Queries) {
					report.ChangedLookups++
				}
				if counts.Withheld != j.Withheld || counts.Proposal.Decision.String() != j.Proposed {
					report.ChangedAnswers++
				}
				if j.Term != "" {
					report.Mapped++
				}
				inputs = append(inputs, j.Tokens)
				plans = append(plans, j.Generated)
				totals = append(totals, j.Tokens+j.Generated)
				alt := learn.Propose(o.Lookup, o.Lookup, alternate)
				report.Rivals++
				if Correct(c, o.Lookup, alt.Decision) {
					report.AlternateCorrect++
				}
			}
		}
		report.Summaries = append(report.Summaries, s)
	}
	report.Input, report.Generated, report.Total = median(inputs), median(plans), median(totals)
	return report, nil
}
