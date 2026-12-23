package harness

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
)

// ErrInvalidRollback indicates an invalid target version, blank reason, or corrupt history.
var ErrInvalidRollback = errors.New("harness: invalid rollback request")

type hostConfig struct {
	fixed        bool
	staleTTL     int
	maxReversals int
	links        []Link
	checks       []CheckRoute
}

// HostOption configures a new WaveHost.
type HostOption func(*hostConfig)

// WithFixedLinks initializes the WaveHost as an immutable fixed-links control
// matching engine/adaptive's fixed policy (names and phrases with DF <= 4).
func WithFixedLinks() HostOption {
	return func(cfg *hostConfig) {
		cfg.fixed = true
	}
}

// WithStaleTTL sets the initial staleness TTL (in ticks/rounds) on the WaveHost.
func WithStaleTTL(ttl int) HostOption {
	return func(cfg *hostConfig) {
		cfg.staleTTL = ttl
	}
}

// WithMaxReversals configures how many reversals per canonical key are allowed
// before OscillationTracker blocks repeated reversals (default 1).
func WithMaxReversals(maxReversals int) HostOption {
	return func(cfg *hostConfig) {
		cfg.maxReversals = maxReversals
	}
}

// WithInitialLinks seeds initial links on the WaveHost.
func WithInitialLinks(links []Link) HostOption {
	return func(cfg *hostConfig) {
		cfg.links = slices.Clone(links)
	}
}

// WithInitialChecks seeds initial check routes on the WaveHost.
func WithInitialChecks(checks []CheckRoute) HostOption {
	return func(cfg *hostConfig) {
		cfg.checks = slices.Clone(checks)
	}
}

// WaveHost coordinates versioned resilience experiments over an engine.Coordinator.
// It enforces exact scope grants, immutable pinned engine.Views, CAS stale-version
// rejection, oscillation protection, append-only SHA-256 audit logging, and
// monotonic-version Rollback.
type WaveHost struct {
	mu      sync.RWMutex
	coord   *engine.Coordinator
	scope   string
	version uint64
	state   State
	history map[uint64][]byte
	audit   *AuditTrail
	osc     *OscillationTracker
}

// NewWaveHost initializes a new WaveHost publishing version 1 of scope.
func NewWaveHost(scope string, notes []catalog.Note, groups []catalog.Group, opts ...HostOption) (*WaveHost, error) {
	cfg := hostConfig{
		staleTTL:     DefaultStaleTTL,
		maxReversals: 1,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	initialLinks := cfg.links
	if cfg.fixed && len(initialLinks) == 0 {
		derived, err := deriveFixedLinks(notes, groups)
		if err != nil {
			return nil, err
		}
		initialLinks = derived
	}
	raw, norm, err := serializeState(State{
		Schema:   Schema,
		Fixed:    cfg.fixed,
		StaleTTL: cfg.staleTTL,
		Notes:    notes,
		Rooms:    groups,
		Links:    initialLinks,
		Checks:   cfg.checks,
	})
	if err != nil {
		return nil, err
	}
	coord := engine.New()
	version, err := coord.Publish(scope, 0, raw)
	if err != nil {
		return nil, err
	}
	audit := NewAuditTrail()
	if _, err := audit.Append(AuditEntry{
		Version:     version,
		PrevVersion: 0,
		Kind:        "init",
		Reason:      "initial catalog publication",
		StateSHA256: sha256Hex(raw),
	}); err != nil {
		return nil, err
	}
	return &WaveHost{
		coord:   coord,
		scope:   scope,
		version: version,
		state:   norm,
		history: map[uint64][]byte{version: bytes.Clone(raw)},
		audit:   audit,
		osc:     NewOscillationTracker(cfg.maxReversals),
	}, nil
}

// NewWaveHostFromAdaptive creates a WaveHost initialized from an adaptive.Reader
// snapshot pinned inside v at adaptiveScope. It validates the adaptive snapshot
// via adaptive.Open before importing its notes, rooms, and derived links.
func NewWaveHostFromAdaptive(hostScope string, v engine.View, adaptiveScope string, opts ...HostOption) (*WaveHost, error) {
	ar, err := adaptive.Open(v, adaptiveScope)
	if err != nil {
		return nil, err
	}
	raw, _, err := v.Read(adaptiveScope)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Fixed bool           `json:"fixed"`
		Notes []catalog.Note `json:"notes"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, ErrState
	}
	graph := ar.Graph()
	baseOpts := []HostOption{
		WithInitialLinks(DeriveAdaptiveLinks(graph.Links)),
	}
	if doc.Fixed {
		baseOpts = append(baseOpts, WithFixedLinks())
	}
	baseOpts = append(baseOpts, opts...)
	return NewWaveHost(hostScope, doc.Notes, graph.Groups, baseOpts...)
}

// deriveFixedLinks uses engine/adaptive's fixed mode to build the equal-cost
// fixed-link control graph for notes and groups.
func deriveFixedLinks(notes []catalog.Note, groups []catalog.Group) ([]Link, error) {
	tmp := engine.New()
	if _, err := adaptive.Start(tmp, "fixed", notes, groups, true); err != nil {
		return nil, err
	}
	v, err := tmp.View("fixed")
	if err != nil {
		return nil, err
	}
	ar, err := adaptive.Open(v, "fixed")
	if err != nil {
		return nil, err
	}
	g := ar.Graph()
	out := make([]Link, len(g.Links))
	for i, e := range g.Links {
		out[i] = Link{
			Edge:      e.Edge,
			Confirmed: e.Confirmed,
			Boost:     e.Boost,
		}
	}
	return out, nil
}

// DeriveFixedLinks computes the equal-cost fixed-link set using engine/adaptive's
// fixed policy without modifying any host state.
func DeriveFixedLinks(notes []catalog.Note, groups []catalog.Group) ([]Link, error) {
	return deriveFixedLinks(notes, groups)
}

// DeriveAdaptiveLinks converts adaptive.Edge slices into harness Links.
func DeriveAdaptiveLinks(edges []adaptive.Edge) []Link {
	out := make([]Link, len(edges))
	for i, e := range edges {
		out[i] = Link{
			Edge:      e.Edge,
			Confirmed: e.Confirmed,
			Boost:     e.Boost,
		}
	}
	return out
}

// Scope returns the primary engine scope managed by this WaveHost.
func (h *WaveHost) Scope() string { return h.scope }

// Version returns the current published version of the primary scope.
func (h *WaveHost) Version() uint64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.version
}

// State returns a deep copy of the current canonical State.
func (h *WaveHost) State() State {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.state.Clone()
}

// View captures an immutable engine.View for the exact named scopes.
// Grants never expand across parents, children, or graph links.
func (h *WaveHost) View(scopes ...string) (engine.View, error) {
	return h.coord.View(scopes...)
}

// PublishAuxiliary publishes data to a non-primary scope inside the host's
// coordinator so callers can verify strict multi-scope isolation.
func (h *WaveHost) PublishAuxiliary(auxScope string, expected uint64, data []byte) (uint64, error) {
	if auxScope == h.scope {
		return 0, engine.ErrScope
	}
	return h.coord.Publish(auxScope, expected, data)
}

// Open verifies and opens a Reader from an immutable engine.View.
func (h *WaveHost) Open(v engine.View, scope string) (*Reader, error) {
	return Open(v, scope)
}

// ApplyEdits validates and atomically publishes a batch of reversible edits if
// expected matches the current version and OscillationTracker allows all transitions.
func (h *WaveHost) ApplyEdits(expected uint64, edits []EditProposal, reason string) (uint64, error) {
	if len(edits) == 0 {
		return 0, fmt.Errorf("%w: empty edit batch", ErrInvalidEdit)
	}
	if strings.TrimSpace(reason) == "" {
		reason = "practice wave update"
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.version != expected {
		return 0, engine.ErrStale
	}
	if h.state.Fixed {
		return 0, ErrFixedState
	}
	nextState, _, err := ApplyEdits(h.state, edits)
	if err != nil {
		return 0, err
	}
	if err := h.osc.AllowBatch(h.state, edits); err != nil {
		return 0, err
	}
	raw, norm, err := serializeState(nextState)
	if err != nil {
		return 0, err
	}
	nextVersion, err := h.coord.Publish(h.scope, expected, raw)
	if err != nil {
		return 0, err
	}
	// Stage-checked above under h.mu; record unconditionally now that publish succeeded.
	if err := h.osc.CheckAndRecordBatch(h.state, edits); err != nil {
		return 0, err
	}
	h.state = norm
	h.version = nextVersion
	h.history[nextVersion] = bytes.Clone(raw)

	if _, err := h.audit.Append(AuditEntry{
		Version:     nextVersion,
		PrevVersion: expected,
		Kind:        "edit",
		Edits:       cloneEdits(edits),
		Reason:      reason,
		StateSHA256: sha256Hex(raw),
	}); err != nil {
		return 0, err
	}
	return nextVersion, nil
}

// Extend adds newly enrolled notes and rooms (matching adaptive.Extend semantics),
// merging identical base room names and preserving active links/checks.
func (h *WaveHost) Extend(expected uint64, notes []catalog.Note, groups []catalog.Group, reason string) (uint64, error) {
	if strings.TrimSpace(reason) == "" {
		reason = "extend catalog"
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.version != expected {
		return 0, engine.ErrStale
	}
	if len(notes) > catalog.MaxNotes-len(h.state.Notes) {
		return 0, catalog.ErrPlan
	}
	if _, err := catalog.Publish(engine.New(), "batch", 0, notes, groups); err != nil {
		return 0, err
	}
	existing := make(map[string]bool, len(h.state.Notes))
	for _, n := range h.state.Notes {
		existing[n.ID] = true
	}
	for _, n := range notes {
		if existing[n.ID] {
			return 0, catalog.ErrPlan
		}
	}

	next := h.state.Clone()
	next.Notes = append(next.Notes, notes...)
	slices.SortFunc(next.Notes, func(a, b catalog.Note) int { return cmp.Compare(a.ID, b.ID) })
	rooms := make(map[string][]string, len(next.Rooms)+len(groups))
	for _, g := range next.Rooms {
		rooms[g.Name] = g.IDs
	}
	for _, g := range groups {
		rooms[g.Name] = append(rooms[g.Name], g.IDs...)
	}
	next.Rooms = make([]catalog.Group, 0, len(rooms))
	for _, name := range slices.Sorted(maps.Keys(rooms)) {
		ids := rooms[name]
		slices.Sort(ids)
		next.Rooms = append(next.Rooms, catalog.Group{Name: name, IDs: ids})
	}
	if next.Fixed {
		derived, err := deriveFixedLinks(next.Notes, next.Rooms)
		if err != nil {
			return 0, err
		}
		next.Links = derived
	}

	raw, norm, err := serializeState(next)
	if err != nil {
		return 0, err
	}
	nextVersion, err := h.coord.Publish(h.scope, expected, raw)
	if err != nil {
		return 0, err
	}
	h.state = norm
	h.version = nextVersion
	h.history[nextVersion] = bytes.Clone(raw)

	if _, err := h.audit.Append(AuditEntry{
		Version:     nextVersion,
		PrevVersion: expected,
		Kind:        "extend",
		Reason:      reason,
		StateSHA256: sha256Hex(raw),
	}); err != nil {
		return 0, err
	}
	return nextVersion, nil
}

// RecordAbstention logs a zero-claim abstention (noop) in the append-only audit
// trail without modifying catalog state or advancing the scope version.
func (h *WaveHost) RecordAbstention(reason string) (AuditEntry, error) {
	if strings.TrimSpace(reason) == "" {
		reason = "zero-claim abstention"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	raw, _, err := serializeState(h.state)
	if err != nil {
		return AuditEntry{}, err
	}
	return h.audit.Append(AuditEntry{
		Version:     h.version,
		PrevVersion: h.version,
		Kind:        "abstain",
		Edits:       []EditProposal{{Op: OpNoop, Reason: reason}},
		Reason:      reason,
		StateSHA256: sha256Hex(raw),
	})
}

// Rollback restores the exact canonical state of targetVersion by publishing a
// new monotonically higher version without erasing any prior audit history.
func (h *WaveHost) Rollback(targetVersion uint64, reason string) (uint64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rollbackLocked(h.version, targetVersion, reason)
}

// RollbackFrom performs a CAS-fenced Rollback requiring expected to match the
// current version, returning engine.ErrStale on mismatch.
func (h *WaveHost) RollbackFrom(expected, targetVersion uint64, reason string) (uint64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rollbackLocked(expected, targetVersion, reason)
}

func (h *WaveHost) rollbackLocked(expected, targetVersion uint64, reason string) (uint64, error) {
	if h.version != expected {
		return 0, engine.ErrStale
	}
	if strings.TrimSpace(reason) == "" {
		return 0, fmt.Errorf("%w: blank rollback reason", ErrInvalidRollback)
	}
	if targetVersion == 0 || targetVersion >= h.version {
		return 0, fmt.Errorf("%w: target version %d must be in [1,%d)", ErrInvalidRollback, targetVersion, h.version)
	}
	raw, ok := h.history[targetVersion]
	if !ok {
		return 0, fmt.Errorf("%w: version %d not found in host history", ErrInvalidRollback, targetVersion)
	}
	histEntry, ok := h.audit.EntryForVersion(targetVersion)
	if !ok || sha256Hex(raw) != histEntry.StateSHA256 {
		return 0, fmt.Errorf("%w: %w", ErrInvalidRollback, ErrAuditCorrupt)
	}
	var parsed State
	if json.Unmarshal(raw, &parsed) != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidRollback, ErrState)
	}
	canonical, targetState, err := serializeState(parsed)
	if err != nil || !bytes.Equal(raw, canonical) {
		return 0, fmt.Errorf("%w: %w", ErrInvalidRollback, ErrState)
	}

	nextVersion, err := h.coord.Publish(h.scope, expected, canonical)
	if err != nil {
		return 0, err
	}
	h.osc.ForceRecordTransitions(DiffTransitions(h.state, targetState))
	h.state = targetState
	h.version = nextVersion
	h.history[nextVersion] = bytes.Clone(canonical)

	if _, err := h.audit.Append(AuditEntry{
		Version:       nextVersion,
		PrevVersion:   expected,
		Kind:          "rollback",
		TargetVersion: targetVersion,
		Reason:        reason,
		StateSHA256:   sha256Hex(canonical),
	}); err != nil {
		return 0, err
	}
	return nextVersion, nil
}

// AuditEntries returns a deep copy of the append-only SHA-256 audit log.
func (h *WaveHost) AuditEntries() []AuditEntry {
	return h.audit.Entries()
}

// VerifyAudit verifies the entire SHA-256 audit hash chain and confirms that
// the live Coordinator snapshot matches the latest audit record.
func (h *WaveHost) VerifyAudit() error {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if err := h.audit.Verify(); err != nil {
		return err
	}
	entries := h.audit.Entries()
	if len(entries) == 0 {
		return ErrAuditCorrupt
	}
	last := entries[len(entries)-1]
	v, err := h.coord.View(h.scope)
	if err != nil {
		return err
	}
	raw, ver, err := v.Read(h.scope)
	if err != nil {
		return err
	}
	if ver != last.Version || sha256Hex(raw) != last.StateSHA256 {
		return fmt.Errorf("%w: live state (v=%d) diverges from audit tail (v=%d)", ErrAuditCorrupt, ver, last.Version)
	}
	return nil
}

// OscillationStats returns a copy of tracked canonical key reversal statistics.
func (h *WaveHost) OscillationStats() map[string]KeyStats {
	return h.osc.Stats()
}

// OscillationTracker returns the host's tracker reference for gate integration.
func (h *WaveHost) OscillationTracker() *OscillationTracker {
	return h.osc
}

func cloneEdits(edits []EditProposal) []EditProposal {
	out := make([]EditProposal, len(edits))
	for i, e := range edits {
		e.MoveIDs = slices.Clone(e.MoveIDs)
		out[i] = e
	}
	return out
}
