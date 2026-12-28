// Package study opens the private keys only after plans and searches are fixed.
package study

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask/planner"
	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

type target struct {
	id, panel, question, operation string
	sources                        []ask.Source
	want                           ask.Decision
	clues                          []string
}

func targets() ([]target, error) {
	old, err := referee.FollowCases()
	if err != nil {
		return nil, err
	}
	var fresh, validation []referee.Case
	var authors []referee.Bridge
	var saved, extra, last []referee.Evidence
	for file, ptr := range map[string]any{"ask/validation.json": &validation, "ask/validation-support.json": &last, "ask/holdout.json": &fresh, "cases/bridges.json": &authors, "follow-support.json": &saved, "ask/support.json": &extra} {
		if err := trial.Load(file, ptr); err != nil {
			return nil, err
		}
	}
	if len(validation) != 12 || len(last) != 28 || len(old) != 36 || len(fresh) != 12 || len(authors) != 8 || len(saved) != 80 || len(extra) != 28 {
		return nil, errors.New("unexpected panel size")
	}
	var all []target
	books := map[int]bool{}
	for _, c := range authors {
		if err := c.Check(nil); err != nil {
			return nil, err
		}
		for _, p := range append([]referee.Passage{c.Source}, c.Options...) {
			books[p.Book] = true
		}
		a := c.Options[c.Correct[0]-'A']
		op := "birthplace"
		if strings.Contains(strings.ToLower(c.Source.Quote), "was born") {
			op = "title"
		}
		name := shelf.Surname(c.Link)
		all = append(all, target{id: c.ID, panel: "authors", question: c.Ask, operation: op,
			sources: []ask.Source{{Book: c.Source.Book, Word: -1, Value: name}, {Book: a.Book, Word: -1, Value: a.Answer}},
			want:    ask.Decision{Slot: 1, Surname: name, Field: a.Answer}})
	}
	ev := append(append(saved, extra...), last...)
	for i, c := range append(append(old, fresh...), validation...) {
		t := target{id: c.ID, question: c.Ask, operation: c.Rule, panel: "previous"}
		if i >= len(old) {
			t.panel = "new"
		}
		if i >= len(old)+len(fresh) {
			t.panel = "validation"
		}
		owners := map[int]bool{}
		if len(c.Parts) < 2 || len(c.Parts) > 3 || len(ev) < len(c.Parts) || c.Rule != "min" && c.Rule != "max" {
			return nil, errors.New("invalid case")
		}
		for _, p := range c.Parts {
			h := ev[0].Oracle
			ev = ev[1:]
			value, ok := shelf.Integer(h.Window(1))
			if p.Book != h.Book || !ok || value != p.Value || p.Value <= 0 || slices.Contains(t.want.Values, p.Value) || owners[p.Book%shelf.Writers] || books[p.Book] {
				return nil, fmt.Errorf("bad reference for %s, book %d", c.ID, p.Book)
			}
			owners[p.Book%shelf.Writers], books[p.Book] = true, true
			t.sources = append(t.sources, ask.Source{Book: p.Book, Word: h.Word, Value: fmt.Sprint(p.Value)})
			t.want.Values = append(t.want.Values, p.Value)
			t.clues = append(t.clues, p.Clue)
		}
		t.want.Slot = referee.Winner(t.want.Values, c.Rule)
		all = append(all, t)
	}
	if len(ev) != 0 {
		return nil, errors.New("extra evidence")
	}
	return all, nil
}

func read(file string) (ask.Receipts, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ask.Read(f)
}

// The earlier assisted run used separate hand-written clues. Reconstruct it
// only for comparison, using the saved operation and the saved typed hits.
func assisted(ts []target) ([]Row, error) {
	var hits []shelf.Result
	if err := trial.Load("follow-routes.json", &hits); err != nil {
		return nil, err
	}
	receipts, err := read("controls.jsonl")
	if err != nil {
		return nil, err
	}
	requests, err := referee.ControlRequests()
	if err != nil {
		return nil, err
	}
	var ops []trial.Input
	for _, r := range requests {
		if r.N == trial.Operation {
			ops = append(ops, r)
		}
	}
	var rows []Row
	for _, t := range ts {
		if t.panel != "previous" {
			continue
		}
		if len(ops) == 0 || !strings.HasSuffix(ops[0].Prompt, t.question) {
			return nil, errors.New("incorrect reference prompt")
		}
		prompt := ops[0].Prompt
		ops = ops[1:]
		r := receipts[trial.Hash(prompt)]
		var p planner.Plan
		if json.Unmarshal([]byte(r.Reply), &p) != nil {
			return nil, errors.New("invalid reference operation")
		}
		p.Queries = t.clues
		m := ask.Routes{}
		for _, q := range t.clues {
			if len(hits) == 0 {
				return nil, errors.New("missing clue")
			}
			if hits[0].Typed != nil {
				m[q] = *hits[0].Typed
			}
			hits = hits[1:]
		}
		raw, _ := json.Marshal(p)
		j := grade(t, p, true, ask.Execute(string(raw), m, nil))
		j.Prompt, j.Reply, j.Budget = prompt, r.Reply, "reference"
		j.Tokens, j.Generated = r.Tokens, r.Generated
		rows = append(rows, j)
	}
	if len(hits) != 0 || len(ops) != 0 {
		return nil, errors.New("extra reference inputs")
	}
	return rows, nil
}
