// Package learn adapts Memoria's scoped coordination, vocabulary and trust
// policy to numeric book lookups. It has no dependency on the answer key.
package learn

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/WillBeebe/memoria/cogito/association"
	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask/planner"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
	"github.com/WillBeebe/memoria/cogito/reliability"
	"github.com/WillBeebe/memoria/engine"
)

const (
	Vocabulary = "books/vocabulary"
	Trust      = "books/trust"
	Counts     = "books/controls/counts"
	Single     = "books/controls/single"
)

type Reader struct {
	Terms association.Vocabulary
	Model reliability.Model
}

func Open(v engine.View) (Reader, error) {
	var r Reader
	for name, target := range map[string]any{Vocabulary: &r.Terms, Trust: &r.Model} {
		raw, _, err := v.Read(name)
		if err != nil {
			return Reader{}, err
		}
		if err := json.Unmarshal(raw, target); err != nil {
			return Reader{}, err
		}
	}
	if r.Terms == nil {
		return Reader{}, errors.New("missing vocabulary")
	}
	return r, r.Model.Validate()
}

type Fields struct {
	Entities         []string
	Property, Select string
}
type Lookup struct {
	Property string
	Match    association.Match
	Reply    string
	Plan     planner.Plan
	Valid    bool
}

func Compile(reply string, v association.Vocabulary) Lookup {
	var f Fields
	if json.Unmarshal([]byte(reply), &f) != nil {
		return Lookup{}
	}
	l := Lookup{Property: f.Property, Reply: reply}
	if m, ok := v.Lookup(f.Property); ok {
		l.Match = m
		f.Property = m.Term
		compiled, _ := json.Marshal(f)
		l.Reply = string(compiled)
	}
	l.Plan, l.Valid = planner.Decode(l.Reply)
	l.Valid = l.Valid && len(l.Plan.Queries) > 1
	return l
}

type Routes map[string]shelf.Pair
type Batch map[string]bool

func (b Batch) Add(l Lookup) {
	if l.Valid {
		for _, q := range l.Plan.Queries {
			if shelf.Searchable(q) {
				b[q] = true
			}
		}
	}
}

func (b Batch) Search(l *books.Library, index shelf.Index) (Routes, error) {
	queries := make([]shelf.Query, 0, len(b))
	for q := range b {
		queries = append(queries, shelf.Query{Clue: q})
	}
	slices.SortFunc(queries, func(a, b shelf.Query) int { return strings.Compare(a.Clue, b.Clue) })
	out := Routes{}
	if len(queries) == 0 {
		return out, nil
	}
	pairs, err := shelf.Alternatives(l, index, queries)
	if err != nil {
		return nil, err
	}
	for i, q := range queries {
		out[q.Clue] = pairs[i]
	}
	return out, nil
}

func ReadRoutes(r io.Reader, batch Batch) (Routes, error) {
	var routes Routes
	if err := json.NewDecoder(r).Decode(&routes); err != nil {
		return nil, err
	}
	if len(batch) != len(routes) {
		return nil, errors.New("wrong search count")
	}
	for q := range batch {
		if _, ok := routes[q]; !ok {
			return nil, errors.New("missing search")
		}
	}
	return routes, nil
}

func tokens(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
}

// Summarize the lexical coverage of a lookup in its local passage and
// how close its matched words are to the selected observation.
func evidence(q string, h shelf.Hit) (int, int) {
	if h.Book == 0 {
		return 0, 0
	}
	terms := map[string]int{}
	for _, w := range tokens(q) {
		if len(w) >= 3 && shelf.Searchable(w) {
			terms[w] = 16
		}
	}
	if len(terms) == 0 {
		return 0, 0
	}
	for i, w := range strings.Fields(h.Text) {
		dist := max(i-h.Center, h.Center-i)
		for _, t := range tokens(w) {
			if old, ok := terms[t]; ok && dist < old {
				terms[t] = dist
			}
		}
	}
	hits, near := 0, 0
	for _, n := range terms {
		if n < 16 {
			hits++
			near += 16 - n
		}
	}
	return 100 * hits / len(terms), 100 * near / (16 * len(terms))
}

func integer(h shelf.Hit) int { n, _ := shelf.Integer(h.Window(1)); return n }

type Proposal struct {
	Decision ask.Decision
	Signals  reliability.Signals
}

func Propose(l, raw Lookup, routes Routes) Proposal {
	if !l.Valid {
		return Proposal{Decision: ask.Decision{Slot: -1}}
	}
	hits := ask.Routes{}
	s := reliability.Signals{Coverage: 100, Proximity: 100, Margin: 100}
	if l.Match.Total > 0 {
		s.Support = 100 * l.Match.Sources / l.Match.Total
	}
	agree := 0
	for i, q := range l.Plan.Queries {
		pair := routes[q]
		h := pair.First
		hits[q] = h
		c, p := evidence(q, h)
		s.Coverage, s.Proximity = min(s.Coverage, c), min(s.Proximity, p)
		if h.Score <= 0 {
			s.Margin = 0
		} else {
			s.Margin = min(s.Margin, 100*(h.Score-pair.Rival.Score)/h.Score)
		}
		if raw.Valid && i < len(raw.Plan.Queries) && integer(h) > 0 && integer(h) == integer(routes[raw.Plan.Queries[i]].First) {
			agree++
		}
	}
	s.Agreement = 100 * agree / len(l.Plan.Queries)
	d := ask.Execute(l.Reply, hits, nil)
	if d.Slot < 0 {
		s.Coverage = 0
	}
	return Proposal{d, s}
}

type Outcome struct {
	Mode     string   `json:"mode"`
	Hash     string   `json:"hash"`
	Lookup   Lookup   `json:"lookup"`
	Proposal Proposal `json:"proposal"`
	Withheld bool     `json:"withheld"`
}

func (r Reader) Decide(plan trial.Receipt, routes Routes) (Outcome, error) {
	l := Compile(plan.Reply, r.Terms)
	p := Propose(l, Compile(plan.Reply, nil), routes)
	pass, err := r.Model.Trust(p.Signals)
	return Outcome{"trusted", plan.Hash, l, p, !pass || p.Decision.Slot < 0}, err
}

// Answer is the host-facing result. Withheld answers omit the proposed
// values, selected subject and source passages, even when a candidate exists.
type Answer struct {
	Text     string              `json:"answer,omitempty"`
	Evidence []ask.Source        `json:"evidence,omitempty"`
	Queries  []string            `json:"queries"`
	Subject  string              `json:"selected_subject,omitempty"`
	Signals  reliability.Signals `json:"signals"`
	Withheld bool                `json:"withheld"`
}

// Ask accepts one planner reply. The host supplies a search function for
// the authorized library. It receives just the requested search strings.
func (r Reader) Ask(reply string, search func(Batch) (Routes, error)) (Answer, error) {
	a := Answer{Withheld: true}
	if err := r.Model.Validate(); err != nil {
		return a, err
	}
	if r.Terms == nil || search == nil {
		return a, errors.New("missing vocabulary or search function")
	}
	lookup := Compile(reply, r.Terms)
	if !lookup.Valid {
		return a, nil
	}
	batch := Batch{}
	batch.Add(Compile(reply, nil))
	batch.Add(lookup)
	routes, err := search(batch)
	if err != nil {
		return a, err
	}
	o, err := r.Decide(trial.Receipt{Reply: reply}, routes)
	if err != nil {
		return a, err
	}
	a.Queries, a.Signals = lookup.Plan.Queries, o.Proposal.Signals
	if !o.Withheld {
		d := o.Proposal.Decision
		a.Text, a.Subject, a.Evidence = d.String(), d.Subject, d.Sources
		a.Withheld = false
	}
	return a, nil
}
