// Package ask executes question-generated searches against the shared library.
// No evaluator, answer keys or oracle book numbers are used by this package.
package ask

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask/exact"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask/planner"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

type Receipts map[string]trial.Receipt
type Routes map[string]shelf.Hit

func Read(r io.Reader) (Receipts, error) {
	d := json.NewDecoder(r)
	out := Receipts{}
	for {
		var v trial.Receipt
		err := d.Decode(&v)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(v.Hash) != 64 || v.Tokens < 1 || v.Generated < 1 || out[v.Hash].Tokens != 0 {
			return nil, errors.New("invalid or duplicate plan receipt")
		}
		out[v.Hash] = v
	}
	if len(out) == 0 {
		return nil, errors.New("missing receipts")
	}
	return out, nil
}

// NumericQueries drops the prompt hashes, question order and any unusable plans.
// All book IDs are zero. Search terms come only from the compiled plan.
func NumericQueries(rs Receipts) []shelf.Query {
	var keys []string
	seen := map[string]bool{}
	for _, r := range rs {
		p, ok := planner.Decode(r.Reply)
		if !ok || len(p.Queries) == 1 {
			continue
		}
		for _, q := range p.Queries {
			if !seen[q] && shelf.Searchable(q) {
				keys = append(keys, q)
				seen[q] = true
			}
		}
	}
	slices.Sort(keys)
	out := make([]shelf.Query, len(keys))
	for i, k := range keys {
		out[i].Clue = k
	}
	return out
}

func Search(l *books.Library, idx shelf.Index, rs Receipts) (Routes, error) {
	queries := NumericQueries(rs)
	out := Routes{}
	if len(queries) == 0 {
		return out, nil
	}
	results, err := shelf.Route(l, idx, queries, true)
	if err != nil {
		return nil, err
	}
	for i, q := range queries {
		var h shelf.Hit
		if results[i].Typed != nil {
			h = *results[i].Typed
		}
		out[q.Clue] = h
	}
	return out, nil
}

type Source struct {
	Book  int    `json:"book"`
	Word  int    `json:"word"`
	Text  string `json:"text"`
	Value string `json:"value"`
}

// Decision contains the exact values and provenance. Slot -1 withholds the result.
type Decision struct {
	Slot    int
	Subject string
	Sources []Source
	Values  []int
	Surname string
	Field   string
}

func (d Decision) String() string {
	if d.Slot < 0 {
		return "Withheld"
	}
	if d.Surname != "" {
		return d.Surname + " · " + d.Field
	}
	values := make([]string, len(d.Values))
	for i, n := range d.Values {
		values[i] = fmt.Sprintf("%c %d", 'A'+i, n)
	}
	return fmt.Sprintf("%c · %d (%s)", 'A'+d.Slot, d.Values[d.Slot], strings.Join(values, ", "))
}

// Execute resolves a single sealed plan. No model sees any returned text.
// Missing candidates and ties do not trigger another search.
func Execute(reply string, routes Routes, room []shelf.Card) Decision {
	d := Decision{Slot: -1}
	p, ok := planner.Decode(reply)
	if !ok {
		return d
	}
	if len(p.Queries) == 1 {
		found := shelf.Lookup(p.Queries[0], room, false, -1)
		if len(found) < 2 {
			return d
		}
		root := found[0]
		if (p.Operation == "title" && root.Kind != "birth") || (p.Operation == "birthplace" && root.Kind != "work") {
			return d
		}
		name := shelf.Surname(root.Person)
		d.Sources = []Source{{root.Book, -1, root.Text, name}}
		matches := make([]bool, len(found)-1)
		for i, v := range found[1:] {
			matches[i] = shelf.Surname(v.Person) == name
		}
		pos := exact.Select(matches)
		if pos < 0 {
			return d
		}
		target := found[pos+1]
		d.Sources = append(d.Sources, Source{target.Book, -1, target.Text, target.Value})
		d.Slot, d.Surname, d.Field = 1, name, target.Value
		return d
	}
	for _, q := range p.Queries {
		h := routes[q]
		raw := h.Window(1)
		v, ok := shelf.Integer(raw)
		if !ok || h.Book < 1 {
			v = 0
		}
		d.Sources = append(d.Sources, Source{h.Book, h.Word, h.Text, raw})
		d.Values = append(d.Values, v)
	}
	d.Slot = exact.Choose(p.Operation, d.Values)
	// This is a label from the plan, separate from the values retrieved.
	var fields struct{ Entities []string }
	if d.Slot >= 0 && json.Unmarshal([]byte(reply), &fields) == nil && len(fields.Entities) == len(d.Values) {
		d.Subject = fields.Entities[d.Slot]
	}
	return d
}

// WithAliases preserves the original receipts and compiles alternate lookup strings.
func (rs Receipts) WithAliases() Receipts {
	out := Receipts{}
	for k, r := range rs {
		r.Reply = planner.Aliases(r.Reply)
		out[k] = r
	}
	return out
}
