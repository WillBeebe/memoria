package shelf

import (
	"errors"

	"github.com/WillBeebe/memoria/cogito/books"
)

// Pair holds the best typed passage and the highest-ranked passage with a
// different integer. A missing first or rival is represented by a zero Hit.
type Pair struct {
	First Hit `json:"first"`
	Rival Hit `json:"rival"`
}

type ranking struct {
	Pair
	firstValue, rivalValue int
}

// offer returns the retained slot so the scanner need only materialize the
// text of contenders that improve the ranking. When the leading integer
// changes, the former leader outranks every other possible rival.
func (r *ranking) offer(h Hit, value int) *Hit {
	if h.Score <= 0 {
		return nil
	}
	if better(h, r.First) {
		if value != r.firstValue {
			r.Rival, r.rivalValue = r.First, r.firstValue
		}
		r.First, r.firstValue = h, value
		return &r.First
	}
	if value != r.firstValue && better(h, r.Rival) {
		r.Rival, r.rivalValue = h, value
		return &r.Rival
	}
	return nil
}

// Alternatives searches the unrestricted index once per batch. Book hints
// are rejected. Removing a book's index entries excludes it from both slots.
func Alternatives(l *books.Library, index Index, q []Query) ([]Pair, error) {
	for _, query := range q {
		if query.Book != 0 {
			return nil, errors.New("alternatives require unrestricted queries")
		}
	}
	parts := make([][]ranking, Writers)
	if err := scanWriters(l, index, q, true, nil, parts); err != nil {
		return nil, err
	}
	// Each writer need only retain two distinct values. At most one of
	// them can equal the global winner, so no lower local rank is needed.
	out := make([]Pair, len(q))
	for i := range q {
		var best ranking
		for _, part := range parts {
			r := &part[i]
			best.offer(r.First, r.firstValue)
			best.offer(r.Rival, r.rivalValue)
		}
		out[i] = best.Pair
	}
	return out, nil
}
