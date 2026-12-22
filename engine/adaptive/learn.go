package adaptive

import (
	"context"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
)

// Review comes from a trusted resolver, never directly from a reader.
// Required holds one direct source or an ordered anchor and target.
// Returned is the actual ordered list of IDs from a two-slot lookup.
type Review struct {
	Question string   `json:"question"`
	Returned []string `json:"returned"`
	Required []string `json:"required"`
}
type Revision struct {
	Version uint64 `json:"version"`
	Misses  int    `json:"misses"`
	Added   int    `json:"added"`
}

// Learn checks a complete wave against the pinned pre-feedback reader.
// Neither a partial grade nor a reader-created answer publishes a change.
// The durable record contains only distinct verified missed pairs.
func Learn(ctx context.Context, c *engine.Coordinator, scope string, expected uint64, wave []Review) (Revision, error) {
	var zero Revision
	if c == nil || len(wave) == 0 || len(wave) > catalog.MaxNotes {
		return zero, ErrFeedback
	}
	v, err := c.View(scope)
	if err != nil {
		return zero, err
	}
	r, err := Open(v, scope)
	if err != nil {
		return zero, err
	}
	if r.version != expected {
		return zero, engine.ErrStale
	}
	if r.doc.Fixed {
		return zero, ErrFeedback
	}
	d := r.doc
	known := map[key]bool{}
	for _, p := range d.Corrections {
		known[unordered(p.Anchor, p.Target)] = true
	}
	seen := map[string]bool{}
	var rev Revision
	for _, item := range wave {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		k := strings.ToLower(strings.Join(strings.Fields(item.Question), " "))
		if seen[k] || len(item.Required) < 1 || len(item.Required) > 2 {
			return zero, ErrFeedback
		}
		seen[k] = true
		hits, err := r.Search(item.Question, r.ids, 2)
		if err != nil || len(hits) != len(item.Returned) {
			return zero, ErrFeedback
		}
		for i, n := range hits {
			if n.ID != item.Returned[i] {
				return zero, ErrFeedback
			}
		}
		missed := false
		for i, id := range item.Required {
			if _, ok := r.notes[id]; !ok || i > 0 && id == item.Required[0] {
				return zero, ErrFeedback
			}
			if !slices.Contains(item.Returned, id) {
				missed = true
			}
		}
		if !missed {
			continue
		}
		rev.Misses++
		if len(item.Required) != 2 {
			continue
		}
		a, b := item.Required[0], item.Required[1]
		pairKey := unordered(a, b)
		if !known[pairKey] {
			d.Corrections = append(d.Corrections, pair{a, b})
			known[pairKey] = true
			rev.Added++
		}
	}
	data, err := serialize(d)
	if err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	rev.Version, err = c.Publish(scope, expected, data)
	if err != nil {
		return zero, err
	}
	return rev, nil
}
