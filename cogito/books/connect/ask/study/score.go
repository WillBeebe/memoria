package study

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask/exact"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask/planner"
	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

type Evidence struct {
	ask.Source
	ExpectedBook  int    `json:"expected_book"`
	ExpectedValue string `json:"expected_value"`
}
type Row struct {
	Subject   string     `json:"subject,omitempty"`
	Model     string     `json:"model"`
	ID        string     `json:"id"`
	Panel     string     `json:"panel"`
	Budget    string     `json:"budget"`
	Question  string     `json:"question"`
	Prompt    string     `json:"prompt"`
	Tokens    int        `json:"tokens"`
	Generated int        `json:"generated"`
	Reply     string     `json:"reply"`
	Operation string     `json:"operation"`
	Queries   []string   `json:"queries"`
	Expected  string     `json:"expected"`
	Answer    string     `json:"answer"`
	Correct   bool       `json:"correct"`
	Grounded  bool       `json:"grounded"`
	Abstained bool       `json:"abstained"`
	PlanOK    bool       `json:"plan_ok"`
	Evidence  []Evidence `json:"evidence"`
}

func normalized(a string) string {
	return strings.ToLower(strings.Trim(strings.Join(strings.Fields(a), " "), " .!\""))
}

func grade(t target, p planner.Plan, valid bool, d ask.Decision) Row {
	arity := len(t.want.Values)
	if t.panel == "authors" {
		arity = 1
	}
	j := Row{Subject: d.Subject, ID: t.id, Panel: t.panel, Question: t.question, Operation: p.Operation, Queries: slices.Clone(p.Queries),
		Expected: t.want.String(), Answer: d.String(), Abstained: d.Slot < 0,
		PlanOK: valid && p.Operation == t.operation && len(p.Queries) == arity}
	if j.Queries == nil {
		j.Queries = []string{}
	}
	j.Correct = j.PlanOK && !j.Abstained && d.Slot == t.want.Slot && slices.Equal(d.Values, t.want.Values) &&
		normalized(d.Field) == normalized(t.want.Field) && normalized(d.Surname) == normalized(t.want.Surname)
	j.Grounded = j.Correct && len(d.Sources) == len(t.sources)
	for i := range max(len(t.sources), len(d.Sources)) {
		e := Evidence{Source: ask.Source{Word: -1}}
		if i < len(d.Sources) {
			e.Source = d.Sources[i]
		}
		if i < len(t.sources) {
			want := t.sources[i]
			e.ExpectedBook, e.ExpectedValue = want.Book, want.Value
			if e.Book != want.Book || e.Word != want.Word {
				j.Grounded = false
			}
		}
		j.Evidence = append(j.Evidence, e)
	}
	return j
}

type Summary struct {
	Panel          string  `json:"panel"`
	Budget         string  `json:"budget"`
	N              int     `json:"questions"`
	Plan           int     `json:"operation_and_count"`
	Correct        int     `json:"all_values_and_winner"`
	Grounded       int     `json:"also_all_locations"`
	Abstained      int     `json:"abstentions"`
	Input          float64 `json:"median_prompt_tokens"`
	Output         float64 `json:"median_plan_tokens"`
	Total          float64 `json:"median_total_tokens"`
	Max            int     `json:"max_total_tokens"`
	Crossed        int     `json:"crossed_plans"`
	CrossedCorrect int     `json:"crossed_correct"`
	Removed        int     `json:"removed_operands"`
	Blocked        int     `json:"removed_abstentions"`
}

type Report struct {
	Model     string    `json:"model"`
	Digest    string    `json:"weights_sha256"`
	Queries   int       `json:"unique_numeric_queries"`
	Reference *Summary  `json:"earlier_4b_hand_clues,omitempty"`
	Panels    []Summary `json:"panels"`
}

func median(data []int) float64 {
	slices.Sort(data)
	return float64(data[(len(data)-1)/2]+data[len(data)/2]) / 2
}

func summarize(rows []Row) Summary {
	s := Summary{Panel: rows[0].Panel, Budget: rows[0].Budget, N: len(rows)}
	var inputs, outputs, totals []int
	for _, r := range rows {
		if r.PlanOK {
			s.Plan++
		}
		if r.Correct {
			s.Correct++
		}
		if r.Grounded {
			s.Grounded++
		}
		if r.Abstained {
			s.Abstained++
		}
		inputs = append(inputs, r.Tokens)
		outputs = append(outputs, r.Generated)
		totals = append(totals, r.Tokens+r.Generated)
	}
	s.Input, s.Output, s.Total, s.Max = median(inputs), median(outputs), median(totals), slices.Max(totals)
	return s
}

func controls(s *Summary, rows []Row, ts []target, m ask.Routes, room []shelf.Card) {
	// Keep the operation but substitute the next structurally usable set of
	// terms of equal arity in this panel. Never choose a donor by grade.
	for i, r := range rows {
		p, ok := planner.Decode(r.Reply)
		if !ok {
			continue
		}
		for k := 1; k < len(rows); k++ {
			donor, valid := planner.Decode(rows[(i+k)%len(rows)].Reply)
			if !valid || len(donor.Queries) != len(p.Queries) {
				continue
			}
			donor.Operation = p.Operation
			crossed, _ := json.Marshal(donor)
			result := ask.Execute(string(crossed), m, room)
			s.Crossed++
			if grade(ts[i], donor, true, result).Correct {
				s.CrossedCorrect++
			}
			break
		}
		d := ask.Execute(r.Reply, m, room)
		if d.Slot < 0 {
			continue
		}
		for k := range d.Values {
			missing := slices.Clone(d.Values)
			missing[k] = 0
			s.Removed++
			if exact.Choose(p.Operation, missing) < 0 {
				s.Blocked++
			}
		}
	}
}

// Run selects a sealed batch. Aliases reuse the exact model responses.
type Run struct {
	Large, Fields, Aliases, Validation bool
}

var Runs = []Run{
	{}, {Fields: true}, {Fields: true, Aliases: true}, {Validation: true, Fields: true}, {Validation: true, Fields: true, Aliases: true},
	{Large: true}, {Large: true, Fields: true},
}

func (run Run) Prefix() string {
	name := "ask/"
	if run.Large {
		name += "large-"
	}
	if run.Aliases {
		name += "alias-"
	}
	if run.Validation {
		name += "validation-"
	} else if run.Fields {
		name += "fields-"
	}
	return name
}

func (run Run) Replay() (Report, []Row, error) {
	result := Report{Model: trial.Model, Digest: trial.Digest}
	if !slices.Contains(Runs, run) {
		return result, nil, errors.New("unknown study arm")
	}
	if run.Large {
		result.Model, result.Digest = planner.Large, planner.LargeDigest
	}
	budgets := planner.Budgets
	if run.Fields {
		budgets = planner.FieldBudgets
	}
	panels := []string{"previous", "new", "authors"}
	if run.Validation {
		panels = []string{"validation"}
	}
	prefix := run.Prefix()
	plans := run
	plans.Aliases = false
	ts, err := targets()
	if err != nil {
		return result, nil, err
	}
	rs, err := read(plans.Prefix() + "plans.jsonl")
	if err != nil {
		return result, nil, err
	}
	var m ask.Routes
	if err := trial.Load(prefix+"routes.json", &m); err != nil {
		return result, nil, err
	}
	compiled := rs
	if run.Aliases {
		compiled = rs.WithAliases()
	}
	queries := ask.NumericQueries(compiled)
	if len(queries) != len(m) {
		return result, nil, errors.New("unpaired numeric routes")
	}
	for _, q := range queries {
		if _, ok := m[q.Clue]; !ok {
			return result, nil, errors.New("missing numeric route")
		}
	}
	result.Queries = len(m)
	room, err := referee.Publish(true)
	if err != nil {
		return result, nil, err
	}
	var all []Row
	for _, panel := range panels {
		for _, b := range budgets {
			var rows []Row
			var selected []target
			for _, t := range ts {
				if t.panel != panel {
					continue
				}
				prompt := b.Prefix + t.question
				hash := trial.Hash(prompt)
				r, ok := rs[hash]
				if !ok {
					return result, nil, fmt.Errorf("missing plan %s %s", b.Name, t.id)
				}
				raw := r.Reply
				r = compiled[hash]
				delete(rs, hash)
				p, valid := planner.Decode(r.Reply)
				j := grade(t, p, valid, ask.Execute(r.Reply, m, room))
				j.Model, j.Budget, j.Prompt, j.Tokens, j.Generated, j.Reply = result.Model, b.Name, prompt, r.Tokens, r.Generated, raw
				if run.Aliases {
					j.Budget = "alias_" + b.Name
				}
				rows = append(rows, j)
				selected = append(selected, t)
			}
			s := summarize(rows)
			controlRows := slices.Clone(rows)
			if run.Aliases {
				for i := range controlRows {
					controlRows[i].Reply = planner.Aliases(controlRows[i].Reply)
				}
			}
			controls(&s, controlRows, selected, m, room)
			result.Panels = append(result.Panels, s)
			all = append(all, rows...)
		}
	}
	if len(rs) > 0 {
		return result, nil, errors.New("unexpected prompts")
	}
	if run.Validation || run.Fields {
		return result, all, nil
	}
	baseline, err := assisted(ts)
	if err != nil {
		return result, nil, err
	}
	for i := range baseline {
		baseline[i].Model = result.Model
	}
	reference := summarize(baseline)
	result.Reference = &reference
	return result, append(all, baseline...), nil
}
