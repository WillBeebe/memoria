package baseline

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/recall"
)

// FixedArm implements the non-learning fixed-graph baseline initialized with
// adaptive.Start(..., fixed=true), activating DF<=4 name/phrase links per
// engine/adaptive/policy.fari and rejecting all learning mutations.
type FixedArm struct {
	mu          sync.RWMutex
	coord       *engine.Coordinator
	scope       string
	version     uint64
	adaptive    *adaptive.Reader
	allowedIDs  []string
	allowedSet  map[string]bool
	initialHash [32]byte
	waves       []WaveRecord
}

// NewFixedArm initializes a fixed-graph baseline in c under scope with fixed=true.
func NewFixedArm(c *engine.Coordinator, scope string, notes []catalog.Note, base []catalog.Group) (*FixedArm, error) {
	if c == nil {
		return nil, ErrInvalidState
	}
	if _, err := adaptive.Start(c, scope, notes, base, true); err != nil {
		return nil, err
	}
	v, err := c.View(scope)
	if err != nil {
		return nil, err
	}
	return openFixedFromView(c, v, scope)
}

// OpenFixedArm opens an existing fixed-graph baseline from a pinned immutable engine.View.
func OpenFixedArm(v engine.View, scope string) (*FixedArm, error) {
	return openFixedFromView(nil, v, scope)
}

// BindFixedArm opens an existing fixed-graph baseline from c while retaining c for stale checks.
func BindFixedArm(c *engine.Coordinator, scope string) (*FixedArm, error) {
	if c == nil {
		return nil, ErrInvalidState
	}
	v, err := c.View(scope)
	if err != nil {
		return nil, err
	}
	return openFixedFromView(c, v, scope)
}

func openFixedFromView(c *engine.Coordinator, v engine.View, scope string) (*FixedArm, error) {
	ar, err := adaptive.Open(v, scope)
	if err != nil {
		return nil, err
	}
	raw, version, err := v.Read(scope)
	if err != nil {
		return nil, err
	}
	var hdr adaptiveHeader
	if err := unmarshalJSONStrictHeader(raw, &hdr); err != nil {
		return nil, err
	}
	if !hdr.Fixed || len(hdr.Corrections) != 0 {
		return nil, fmt.Errorf("%w: fixed arm requires fixed=true and zero corrections", ErrInvalidState)
	}
	g := ar.Graph()
	for _, e := range g.Links {
		if (e.Kind != "phrase" && e.Kind != "name") || e.DF < 2 || e.DF > 4 || e.Confirmed || e.Boost {
			return nil, fmt.Errorf("%w: link %+v violates fixed policy (DF<=4 name/phrase only)", ErrInvalidState, e)
		}
	}
	_, allowedIDs, allowedSet := canonicalNotesAndSet(hdr.Notes)
	digest, err := graphDigest(g)
	if err != nil {
		return nil, err
	}
	return &FixedArm{
		coord:       c,
		scope:       scope,
		version:     version,
		adaptive:    ar,
		allowedIDs:  allowedIDs,
		allowedSet:  allowedSet,
		initialHash: digest,
	}, nil
}

// Kind returns ArmFixed.
func (f *FixedArm) Kind() ArmKind { return ArmFixed }

// Scope returns the authorized engine scope bound to this baseline.
func (f *FixedArm) Scope() string {
	if f == nil {
		return ""
	}
	return f.scope
}

// Version returns the pinned scope version.
func (f *FixedArm) Version() uint64 {
	if f == nil {
		return 0
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.version
}

// AllowedIDs returns a sorted defensive copy of authorized catalog note IDs.
func (f *FixedArm) AllowedIDs() []string {
	if f == nil {
		return nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return slices.Clone(f.allowedIDs)
}

// Inventory returns a defensive copy of rooms and the pinned version.
func (f *FixedArm) Inventory() ([]catalog.Group, uint64) {
	if f == nil {
		return nil, 0
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.adaptive.Inventory()
}

// Graph returns a defensive copy of the fixed DF<=4 name/phrase graph.
func (f *FixedArm) Graph() adaptive.Graph {
	if f == nil {
		return adaptive.Graph{}
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.adaptive.Graph()
}

// Search retrieves notes within authorized IDs using the fixed DF<=4 graph.
func (f *FixedArm) Search(question string, ids []string, limit int) ([]catalog.Note, error) {
	if f == nil {
		return nil, recall.ErrQuery
	}
	f.mu.RLock()
	ar := f.adaptive
	allowed := f.allowedSet
	f.mu.RUnlock()
	if err := validateAllowedSubset(ids, allowed); err != nil {
		return nil, err
	}
	return ar.Search(question, ids, limit)
}

// Learn rejects all learning mutations on FixedArm, delegating to adaptive.Learn
// when bound to a coordinator so both ErrFrozen and adaptive.ErrFeedback are enforced.
func (f *FixedArm) Learn(ctx context.Context, expected uint64, wave []adaptive.Review) (adaptive.Revision, error) {
	if f == nil {
		return adaptive.Revision{}, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return adaptive.Revision{}, err
	}
	f.mu.RLock()
	coord := f.coord
	scope := f.scope
	ver := f.version
	f.mu.RUnlock()

	if err := checkExpectedVersion(coord, scope, ver, expected); err != nil {
		return adaptive.Revision{}, err
	}
	if coord != nil {
		rev, err := adaptive.Learn(ctx, coord, scope, expected, wave)
		if err == nil {
			return rev, fmt.Errorf("%w: fixed coordinator unexpectedly accepted mutation", ErrInvalidState)
		}
		return adaptive.Revision{}, fmt.Errorf("%w: %w", ErrFrozen, err)
	}
	return adaptive.Revision{}, fmt.Errorf("%w: %w", ErrFrozen, adaptive.ErrFeedback)
}

// ObserveWave evaluates a practice wave against the fixed graph without mutating it.
func (f *FixedArm) ObserveWave(ctx context.Context, expected uint64, questions []string, ids []string, limit int) (WaveResult, error) {
	if f == nil {
		return WaveResult{}, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return WaveResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := checkExpectedVersion(f.coord, f.scope, f.version, expected); err != nil {
		return WaveResult{}, err
	}
	if err := validateAllowedSubset(ids, f.allowedSet); err != nil {
		return WaveResult{}, err
	}
	hits := make([][]catalog.Note, len(questions))
	for i, q := range questions {
		if err := ctx.Err(); err != nil {
			return WaveResult{}, err
		}
		res, err := f.adaptive.Search(q, ids, limit)
		if err != nil {
			return WaveResult{}, err
		}
		hits[i] = res
	}
	g := f.adaptive.Graph()
	digest, err := graphDigest(g)
	if err != nil {
		return WaveResult{}, err
	}
	if digest != f.initialHash {
		return WaveResult{}, fmt.Errorf("%w: fixed graph mutated across waves", ErrInvalidState)
	}
	rec := WaveRecord{
		Wave:        len(f.waves) + 1,
		Version:     f.version,
		Queries:     len(questions),
		LinksCount:  len(g.Links),
		GraphDigest: digest,
	}
	f.waves = append(f.waves, rec)
	return WaveResult{Record: rec, Hits: hits}, nil
}

// WaveHistory returns a defensive copy of observed wave records.
func (f *FixedArm) WaveHistory() []WaveRecord {
	if f == nil {
		return nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return slices.Clone(f.waves)
}
