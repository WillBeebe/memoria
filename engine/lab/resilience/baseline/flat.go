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

// FlatArm implements the non-learning flat lexical baseline using engine/recall
// paired with adaptive.Start(..., fixed=false). It enforces zero links and
// invariant rankings across all practice waves.
type FlatArm struct {
	mu          sync.RWMutex
	coord       *engine.Coordinator
	scope       string
	version     uint64
	adaptive    *adaptive.Reader
	lexical     *recall.Reader
	allowedIDs  []string
	allowedSet  map[string]bool
	initialHash [32]byte
	waves       []WaveRecord
}

// NewFlatArm initializes a flat baseline in c under scope with fixed=false,
// zero links, and pure lexical ranking via engine/recall.
func NewFlatArm(c *engine.Coordinator, scope string, notes []catalog.Note, base []catalog.Group) (*FlatArm, error) {
	if c == nil {
		return nil, ErrInvalidState
	}
	if _, err := adaptive.Start(c, scope, notes, base, false); err != nil {
		return nil, err
	}
	v, err := c.View(scope)
	if err != nil {
		return nil, err
	}
	return openFlatFromView(c, v, scope)
}

// OpenFlatArm opens an existing flat baseline from a pinned immutable engine.View.
func OpenFlatArm(v engine.View, scope string) (*FlatArm, error) {
	return openFlatFromView(nil, v, scope)
}

// BindFlatArm opens an existing flat baseline from c while retaining c for stale-version checks.
func BindFlatArm(c *engine.Coordinator, scope string) (*FlatArm, error) {
	if c == nil {
		return nil, ErrInvalidState
	}
	v, err := c.View(scope)
	if err != nil {
		return nil, err
	}
	return openFlatFromView(c, v, scope)
}

func openFlatFromView(c *engine.Coordinator, v engine.View, scope string) (*FlatArm, error) {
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
	g := ar.Graph()
	if hdr.Fixed || len(hdr.Corrections) != 0 || len(g.Links) != 0 {
		return nil, fmt.Errorf("%w: flat arm must start unfixed with zero links or corrections", ErrInvalidState)
	}
	lex, err := buildRecallFromNotes(scope, hdr.Notes, g.Groups)
	if err != nil {
		return nil, err
	}
	_, allowedIDs, allowedSet := canonicalNotesAndSet(hdr.Notes)
	digest, err := graphDigest(g)
	if err != nil {
		return nil, err
	}
	return &FlatArm{
		coord:       c,
		scope:       scope,
		version:     version,
		adaptive:    ar,
		lexical:     lex,
		allowedIDs:  allowedIDs,
		allowedSet:  allowedSet,
		initialHash: digest,
	}, nil
}

// Kind returns ArmFlat.
func (a *FlatArm) Kind() ArmKind { return ArmFlat }

// Scope returns the authorized engine scope bound to this baseline.
func (a *FlatArm) Scope() string {
	if a == nil {
		return ""
	}
	return a.scope
}

// Version returns the pinned scope version.
func (a *FlatArm) Version() uint64 {
	if a == nil {
		return 0
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.version
}

// AllowedIDs returns a sorted defensive copy of authorized catalog note IDs.
func (a *FlatArm) AllowedIDs() []string {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return slices.Clone(a.allowedIDs)
}

// Inventory returns a defensive copy of rooms and the pinned version.
func (a *FlatArm) Inventory() ([]catalog.Group, uint64) {
	if a == nil {
		return nil, 0
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	groups, _ := a.lexical.Inventory()
	return groups, a.version
}

// Graph returns a defensive copy of the invariant flat graph (zero links).
func (a *FlatArm) Graph() adaptive.Graph {
	if a == nil {
		return adaptive.Graph{}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.adaptive.Graph()
}

// Search performs pure lexical retrieval over the authorized IDs via engine/recall.
func (a *FlatArm) Search(question string, ids []string, limit int) ([]catalog.Note, error) {
	if a == nil {
		return nil, recall.ErrQuery
	}
	a.mu.RLock()
	lex := a.lexical
	allowed := a.allowedSet
	a.mu.RUnlock()
	if err := validateAllowedSubset(ids, allowed); err != nil {
		return nil, err
	}
	return lex.Search(question, ids, limit)
}

// Rank returns pure lexical scores for authorized IDs via engine/recall.
func (a *FlatArm) Rank(question string, ids []string) ([]recall.Match, error) {
	if a == nil {
		return nil, recall.ErrQuery
	}
	a.mu.RLock()
	lex := a.lexical
	allowed := a.allowedSet
	a.mu.RUnlock()
	if err := validateAllowedSubset(ids, allowed); err != nil {
		return nil, err
	}
	return lex.Rank(question, ids)
}

// Learn always rejects learning mutations on FlatArm without modifying state.
func (a *FlatArm) Learn(ctx context.Context, expected uint64, _ []adaptive.Review) (adaptive.Revision, error) {
	if a == nil {
		return adaptive.Revision{}, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return adaptive.Revision{}, err
	}
	if err := a.checkExpectedVersion(expected); err != nil {
		return adaptive.Revision{}, err
	}
	return adaptive.Revision{}, fmt.Errorf("%w: %w", ErrFrozen, adaptive.ErrFeedback)
}

// ObserveWave evaluates a practice wave using pure lexical search while keeping
// zero links and an invariant graph across waves.
func (a *FlatArm) ObserveWave(ctx context.Context, expected uint64, questions []string, ids []string, limit int) (WaveResult, error) {
	if a == nil {
		return WaveResult{}, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return WaveResult{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.checkExpectedVersionLocked(expected); err != nil {
		return WaveResult{}, err
	}
	if err := validateAllowedSubset(ids, a.allowedSet); err != nil {
		return WaveResult{}, err
	}
	hits := make([][]catalog.Note, len(questions))
	for i, q := range questions {
		if err := ctx.Err(); err != nil {
			return WaveResult{}, err
		}
		res, err := a.lexical.Search(q, ids, limit)
		if err != nil {
			return WaveResult{}, err
		}
		hits[i] = res
	}
	g := a.adaptive.Graph()
	if len(g.Links) != 0 {
		return WaveResult{}, fmt.Errorf("%w: flat arm acquired links", ErrInvalidState)
	}
	digest, err := graphDigest(g)
	if err != nil {
		return WaveResult{}, err
	}
	if digest != a.initialHash {
		return WaveResult{}, fmt.Errorf("%w: flat graph mutated across waves", ErrInvalidState)
	}
	rec := WaveRecord{
		Wave:        len(a.waves) + 1,
		Version:     a.version,
		Queries:     len(questions),
		LinksCount:  0,
		GraphDigest: digest,
	}
	a.waves = append(a.waves, rec)
	return WaveResult{Record: rec, Hits: hits}, nil
}

// WaveHistory returns a defensive copy of observed wave records.
func (a *FlatArm) WaveHistory() []WaveRecord {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return slices.Clone(a.waves)
}

func (a *FlatArm) checkExpectedVersion(expected uint64) error {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.checkExpectedVersionLocked(expected)
}

func (a *FlatArm) checkExpectedVersionLocked(expected uint64) error {
	return checkExpectedVersion(a.coord, a.scope, a.version, expected)
}
