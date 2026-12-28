package study

import (
	"bytes"

	"github.com/WillBeebe/memoria/cogito/books"
)

type Extended struct {
	NoCue     int    `json:"unavailable_100_word_cues"`
	Seed      uint64 `json:"seed"`
	Base      Counts `json:"original_36"`
	Long      Counts `json:"plain_100"`
	Sparse    Counts `json:"selective_100"`
	Extra     int    `json:"selection_index_steps"`
	Recovered int    `json:"previous_abstentions_recovered"`
	Lost      int    `json:"previous_successes_lost"`
}

func (r *Extended) Evaluate(l *books.Library, id int, text []byte) error {
	panel, key, err := probe(id, text, r.Seed)
	if err != nil {
		return err
	}
	start := key.Goals[1].Offset
	stop := start
	space := func(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }
	for range 100 {
		for stop < len(text) && space(text[stop]) {
			stop++
		}
		for stop < len(text) && !space(text[stop]) {
			stop++
		}
	}
	m, err := l.Find(panel.Cues[1])
	if err != nil {
		return err
	}
	if stop+books.Continuation > len(text) || stop-start > books.MaxCue {
		r.NoCue++
		before := r.Base.Correct
		r.Base.Add(m, key.Goals[1])
		if before != r.Base.Correct {
			r.Lost++
		}
		r.Long.Abstain++
		r.Sparse.Abstain++
		return nil
	}
	raw := text[start:stop:stop]
	goal := Goal{id, start, bytes.Clone(text[stop : stop+books.Continuation])}
	a, err := l.Find(raw)
	if err != nil {
		return err
	}
	b, err := l.Locate(raw)
	if err != nil {
		return err
	}
	before, after := r.Base.Correct, r.Sparse.Correct
	r.Base.Add(m, key.Goals[1])
	r.Long.Add(a, goal)
	r.Sparse.Add(b, goal)
	r.Extra += b.IndexSteps
	if m.Book == 0 && r.Sparse.Correct > after {
		r.Recovered++
	}
	if r.Base.Correct > before && r.Sparse.Correct == after {
		r.Lost++
	}
	return nil
}
