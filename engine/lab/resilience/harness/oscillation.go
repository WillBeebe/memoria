package harness

import (
	"errors"
	"fmt"
	"maps"
	"sync"
)

// ErrOscillation reports an edit blocked because it repeats a prior reversal on
// the same canonical edge, check route, room split, or staleness key.
var ErrOscillation = errors.New("harness: oscillation detected (repeated reversal)")

// KeyStats reports the oscillation tracking history for one canonical key.
type KeyStats struct {
	LastDirection string `json:"last_direction"`
	Reversals     int    `json:"reversals"`
	Edits         int    `json:"edits"`
}

// OscillationTracker blocks repeated reversals on canonical edge/route keys.
// By default MaxReversals is 1, allowing one corrective reversal (undo) while
// blocking any second reversal back to the prior direction.
type OscillationTracker struct {
	mu           sync.Mutex
	maxReversals int
	records      map[string]KeyStats
}

// NewOscillationTracker returns a concurrency-safe OscillationTracker.
// A negative maxReversals defaults to 1.
func NewOscillationTracker(maxReversals int) *OscillationTracker {
	if maxReversals < 0 {
		maxReversals = 1
	}
	return &OscillationTracker{
		maxReversals: maxReversals,
		records:      make(map[string]KeyStats),
	}
}

// Clone returns an independent copy of the tracker's state.
func (t *OscillationTracker) Clone() *OscillationTracker {
	t.mu.Lock()
	defer t.mu.Unlock()
	return &OscillationTracker{
		maxReversals: t.maxReversals,
		records:      maps.Clone(t.records),
	}
}

// Stats returns a snapshot copy of all tracked canonical keys.
func (t *OscillationTracker) Stats() map[string]KeyStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return maps.Clone(t.records)
}

// Reversals returns the reversal count recorded for key.
func (t *OscillationTracker) Reversals(key string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.records[key].Reversals
}

func checkTransitionsLocked(records map[string]KeyStats, maxReversals int, ts []Transition) error {
	staged := maps.Clone(records)
	for _, tr := range ts {
		rec := staged[tr.Key]
		if rec.LastDirection != "" && rec.LastDirection != tr.Direction {
			rec.Reversals++
			if rec.Reversals > maxReversals {
				return fmt.Errorf("%w on %s (direction %s->%s, reversals=%d > max=%d)",
					ErrOscillation, tr.Key, rec.LastDirection, tr.Direction, rec.Reversals, maxReversals)
			}
		}
		rec.LastDirection = tr.Direction
		rec.Edits++
		staged[tr.Key] = rec
	}
	return nil
}

func applyTransitionsLocked(records map[string]KeyStats, ts []Transition) {
	for _, tr := range ts {
		rec := records[tr.Key]
		if rec.LastDirection != "" && rec.LastDirection != tr.Direction {
			rec.Reversals++
		}
		rec.LastDirection = tr.Direction
		rec.Edits++
		records[tr.Key] = rec
	}
}

// Allow checks whether applying prop to before would violate reversal bounds,
// without mutating the tracker.
func (t *OscillationTracker) Allow(before State, prop EditProposal) error {
	ts, err := EditTransitions(before, prop)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return checkTransitionsLocked(t.records, t.maxReversals, ts)
}

// AllowBatch checks whether applying all props sequentially from before would
// violate reversal bounds, without mutating the tracker.
func (t *OscillationTracker) AllowBatch(before State, props []EditProposal) error {
	var all []Transition
	cur := before.Clone()
	for _, p := range props {
		next, _, err := ApplyEdit(cur, p)
		if err != nil {
			return err
		}
		ts, err := EditTransitions(cur, p)
		if err != nil {
			return err
		}
		all = append(all, ts...)
		cur = next
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return checkTransitionsLocked(t.records, t.maxReversals, all)
}

// CheckAndRecord validates prop against before and records its transitions if allowed.
func (t *OscillationTracker) CheckAndRecord(before State, prop EditProposal) error {
	if _, _, err := ApplyEdit(before, prop); err != nil {
		return err
	}
	ts, err := EditTransitions(before, prop)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := checkTransitionsLocked(t.records, t.maxReversals, ts); err != nil {
		return err
	}
	applyTransitionsLocked(t.records, ts)
	return nil
}

// CheckAndRecordBatch validates and records an entire batch atomically.
func (t *OscillationTracker) CheckAndRecordBatch(before State, props []EditProposal) error {
	var all []Transition
	cur := before.Clone()
	for _, p := range props {
		next, _, err := ApplyEdit(cur, p)
		if err != nil {
			return err
		}
		ts, err := EditTransitions(cur, p)
		if err != nil {
			return err
		}
		all = append(all, ts...)
		cur = next
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := checkTransitionsLocked(t.records, t.maxReversals, all); err != nil {
		return err
	}
	applyTransitionsLocked(t.records, all)
	return nil
}

// ForceRecordTransitions records transitions unconditionally (used after a host
// Rollback so future proposals see the restored direction).
func (t *OscillationTracker) ForceRecordTransitions(ts []Transition) {
	t.mu.Lock()
	defer t.mu.Unlock()
	applyTransitionsLocked(t.records, ts)
}
