// Package recall ranks an explicit subset of notes in a pinned Memoria catalog.
// Word frequencies are fixed for the entire authorized scope at open time.
package recall

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
)

var ErrQuery = errors.New("recall: invalid question, ID selection or limit")

// Reader is immutable and supports concurrent reads.
type Reader struct {
	version  uint64
	groups   []catalog.Group
	notes    map[string]catalog.Note
	postings map[string][]string
}

// tokens counts any number of occurrences in one document as a single match.
func tokens(s string) map[string]struct{} {
	words := make(map[string]struct{})
	for word := range strings.FieldsFuncSeq(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if utf8.RuneCountInString(word) >= 2 {
			words[word] = struct{}{}
		}
	}
	return words
}

// Open builds an inverted index from exactly one granted scope.
func Open(v engine.View, scope string) (*Reader, error) {
	rooms, version, err := catalog.Open(v, scope)
	if err != nil {
		return nil, err
	}
	r := &Reader{
		version:  version,
		notes:    make(map[string]catalog.Note),
		postings: make(map[string][]string),
	}
	for _, room := range rooms {
		g := catalog.Group{Name: room.Name, IDs: make([]string, 0, len(room.Notes))}
		for _, note := range room.Notes {
			g.IDs = append(g.IDs, note.ID)
			r.notes[note.ID] = note
			for token := range tokens(note.Text) {
				r.postings[token] = append(r.postings[token], note.ID)
			}
		}
		r.groups = append(r.groups, g)
	}
	return r, nil
}

// Inventory returns a private copy of room names and IDs, plus the pinned
// version. No note text is included.
func (r *Reader) Inventory() ([]catalog.Group, uint64) {
	groups := slices.Clone(r.groups)
	for i := range groups {
		groups[i].IDs = slices.Clone(groups[i].IDs)
	}
	return groups, r.version
}

// Search requires a nonempty list of distinct authorized IDs and a limit of
// 1–16 hits. Only positive scores are returned. Ties favor smaller lexical IDs.
func (r *Reader) Search(question string, ids []string, limit int) ([]catalog.Note, error) {
	if limit < 1 || limit > 16 {
		return nil, ErrQuery
	}
	ranked, err := r.Rank(question, ids)
	if err != nil {
		return nil, err
	}
	hits := make([]catalog.Note, min(limit, len(ranked)))
	for i := range hits {
		hits[i] = r.notes[ranked[i].ID]
	}
	return hits, nil
}

// Match describes a positive lexical match, with the original integer score.
type Match struct {
	ID    string
	Score int
}

// Rank scores only authorized IDs and returns no text. Graph readers can
// reuse this exact ordering before filling the same limited evidence slots.
func (r *Reader) Rank(question string, ids []string) ([]Match, error) {
	if r == nil || len(question) > 16<<10 || !utf8.ValidString(question) ||
		strings.TrimSpace(question) == "" ||
		len(ids) == 0 || len(ids) > len(r.notes) {
		return nil, ErrQuery
	}
	scores := make(map[string]int, len(ids))
	for _, id := range ids {
		if len(id) > 128 {
			return nil, ErrQuery
		}
		if _, ok := r.notes[id]; !ok {
			return nil, ErrQuery
		}
		if _, duplicate := scores[id]; duplicate {
			return nil, ErrQuery
		}
		scores[id] = 0
	}
	for word := range tokens(question) {
		posting := r.postings[word]
		weight := 10000 / (1 + len(posting))
		for _, id := range posting {
			if _, allowed := scores[id]; allowed {
				scores[id] += weight
			}
		}
	}
	var ranked []string
	for id, score := range scores {
		if score > 0 {
			ranked = append(ranked, id)
		}
	}
	slices.SortFunc(ranked, func(a, b string) int {
		if order := cmp.Compare(scores[b], scores[a]); order != 0 {
			return order
		}
		return cmp.Compare(a, b)
	})
	out := make([]Match, len(ranked))
	for i, id := range ranked {
		out[i] = Match{id, scores[id]}
	}
	return out, nil
}
