package model

import (
	"strings"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model/internal/policy"
)

// Supported checks a literal citation, not the truth of a conclusion.
// No text or citations are released on rejection.
func (a Answer) Supported(hits []catalog.Note) Answer {
	if len(hits) > 2 || strings.TrimSpace(a.Text) == "" {
		return Answer{}
	}
	byID := map[string]string{}
	for _, n := range hits {
		if n.ID == "" || n.Text == "" || byID[n.ID] != "" {
			return Answer{}
		}
		byID[n.ID] = n.Text
	}
	allowed, literal := true, false
	for _, id := range a.Sources {
		text, ok := byID[id]
		if !ok {
			allowed = false
		}
		if strings.Contains(text, a.Text) {
			literal = true
		}
		delete(byID, id)
	}
	ok, err := policy.Release(uint64(len(a.Sources)), allowed, literal)
	if err != nil || !ok {
		return Answer{}
	}
	return a
}
