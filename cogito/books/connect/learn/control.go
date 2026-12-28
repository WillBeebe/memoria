package learn

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/WillBeebe/memoria/cogito/association"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask/planner"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
	"github.com/WillBeebe/memoria/engine"
)

// Comparison keeps the two diagnostic vocabularies separate from the
// reader's view. The default reader has no grant for either control.
type Comparison struct {
	Reader      Reader
	one, counts association.Vocabulary
}

func Compare(c *engine.Coordinator) (Comparison, error) {
	view, err := c.View(Vocabulary, Trust)
	if err != nil {
		return Comparison{}, err
	}
	r, err := Open(view)
	if err != nil {
		return Comparison{}, err
	}
	x := Comparison{Reader: r}
	controls, err := c.View(Single, Counts)
	if err != nil {
		return x, err
	}
	for k, target := range map[string]*association.Vocabulary{Single: &x.one, Counts: &x.counts} {
		data, _, err := controls.Read(k)
		if err != nil {
			return x, err
		}
		if err := json.Unmarshal(data, target); err != nil {
			return x, err
		}
	}
	return x, nil
}

var Modes = []string{"raw", "manual", "single", "counts", "learned", "trusted"}

// ChangedMappings counts keys for which adding writer advice changes the
// selected word, including decisions to supply or drop a word.
func (x Comparison) ChangedMappings() int {
	n := 0
	for k, m := range x.Reader.Terms {
		if x.counts[k].Term != m.Term {
			n++
		}
	}
	for k := range x.counts {
		if _, ok := x.Reader.Terms[k]; !ok {
			n++
		}
	}
	return n
}

func (x Comparison) lookups(r trial.Receipt) []Lookup {
	raw := Compile(r.Reply, nil)
	manual := Compile(planner.Aliases(r.Reply), nil)
	manual.Property = raw.Property
	return []Lookup{raw, manual, Compile(r.Reply, x.one), Compile(r.Reply, x.counts), Compile(r.Reply, x.Reader.Terms)}
}

func (x Comparison) Queries(rs ask.Receipts) Batch {
	b := Batch{}
	for _, r := range rs {
		for _, l := range x.lookups(r) {
			b.Add(l)
		}
	}
	return b
}

// Run has no interface to test cases, source clues or the evaluator.
func (x Comparison) Run(rs ask.Receipts, routes Routes) ([]Outcome, error) {
	var hashes []string
	for k := range rs {
		hashes = append(hashes, k)
	}
	slices.Sort(hashes)
	var out []Outcome
	for _, k := range hashes {
		r := rs[k]
		if k != r.Hash {
			return nil, errors.New("misrouted plan")
		}
		plans := x.lookups(r)
		for i, l := range plans {
			p := Propose(l, plans[0], routes)
			out = append(out, Outcome{Modes[i], k, l, p, p.Decision.Slot < 0})
		}
		decision, err := x.Reader.Decide(r, routes)
		if err != nil {
			return nil, err
		}
		out = append(out, decision)
	}
	return out, nil
}
