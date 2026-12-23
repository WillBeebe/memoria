// Package baseline implements Pkg 10 non-adaptive baselines and an equal-cost
// random legal edit control under the Memoria Advisory Invariant.
//
// It is a standalone Go package depending only on the Go standard library and
// existing memoria/engine/... packages, with zero Nectere or external dependencies.
package baseline

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/recall"
)

var (
	// ErrFrozen indicates a mutation or learning attempt on a non-learning baseline.
	ErrFrozen = errors.New("baseline: non-learning baseline rejects mutations")
	// ErrBudget indicates an edit, call, check, or byte budget cap was reached or invalid.
	ErrBudget = errors.New("baseline: budget exceeded or invalid")
	// ErrIllegalEdit indicates an edit operation is malformed or illegal in the current state.
	ErrIllegalEdit = errors.New("baseline: illegal or non-reversible edit")
	// ErrEmptyRollback indicates Rollback was requested with no prior applied edits.
	ErrEmptyRollback = errors.New("baseline: no applied edit to roll back")
	// ErrInvalidState indicates noncanonical, tampered, or inconsistent baseline state.
	ErrInvalidState = errors.New("baseline: invalid or tampered state")
	// ErrUnauthorized indicates access outside explicit scope or note ID grants.
	ErrUnauthorized = errors.New("baseline: outside authorized scope or IDs")
)

// ArmKind identifies each baseline or control arm.
type ArmKind string

const (
	ArmFlat           ArmKind = "flat"
	ArmFixed          ArmKind = "fixed"
	ArmPrivateLC      ArmKind = "private_LC"
	ArmSparseGDNLCe05 ArmKind = "g-DNLC-e05"
	ArmRepeatedReader ArmKind = "repeated_reader"
	ArmRandomEdit     ArmKind = "random_edit"
)

// CheckID identifies one of the four frozen Pkg 05/08 resilience verification controls.
type CheckID string

const (
	CheckDepth   CheckID = "D" // Depth
	CheckNoise   CheckID = "N" // Noise
	CheckLateral CheckID = "L" // Lateral
	CheckView360 CheckID = "C" // 360-Viewpoint
)

// AllChecks lists the four frozen Pkg 05/08 control checks in canonical D, N, L, C order.
var AllChecks = [4]CheckID{CheckDepth, CheckNoise, CheckLateral, CheckView360}

// ValidCheck reports whether c is one of {D, N, L, C}.
func ValidCheck(c CheckID) bool {
	switch c {
	case CheckDepth, CheckNoise, CheckLateral, CheckView360:
		return true
	default:
		return false
	}
}

// CheckDescription returns the human-readable name for a CheckID.
func CheckDescription(c CheckID) string {
	switch c {
	case CheckDepth:
		return "Depth"
	case CheckNoise:
		return "Noise"
	case CheckLateral:
		return "Lateral"
	case CheckView360:
		return "360-Viewpoint"
	default:
		return ""
	}
}

// CheckStatus records which of {D, N, L, C} controls are active.
type CheckStatus struct {
	D bool `json:"D"`
	N bool `json:"N"`
	L bool `json:"L"`
	C bool `json:"C"`
}

// ActiveList returns active check IDs in canonical D, N, L, C order.
func (s CheckStatus) ActiveList() []CheckID {
	var out []CheckID
	if s.D {
		out = append(out, CheckDepth)
	}
	if s.N {
		out = append(out, CheckNoise)
	}
	if s.L {
		out = append(out, CheckLateral)
	}
	if s.C {
		out = append(out, CheckView360)
	}
	return out
}

// IsActive reports whether id is active.
func (s CheckStatus) IsActive(id CheckID) bool {
	switch id {
	case CheckDepth:
		return s.D
	case CheckNoise:
		return s.N
	case CheckLateral:
		return s.L
	case CheckView360:
		return s.C
	default:
		return false
	}
}

// UndirectedCheckEdge represents an undirected challenge edge between two checks.
type UndirectedCheckEdge struct {
	A CheckID `json:"a"`
	B CheckID `json:"b"`
}

// DirectedCheckEdge represents a directed challenge edge From -> To.
type DirectedCheckEdge struct {
	From CheckID `json:"from"`
	To   CheckID `json:"to"`
}

// ReviewMode identifies how active checks communicate during evaluation.
type ReviewMode string

const (
	ReviewPrivate     ReviewMode = "private"
	ReviewSparseGraph ReviewMode = "sparse_graph"
	ReviewRepeated    ReviewMode = "repeated_vote"
)

// CheckTopology describes the frozen control and edge topology of a baseline.
type CheckTopology struct {
	Kind            ArmKind               `json:"kind"`
	ReviewMode      ReviewMode            `json:"review_mode"`
	Active          CheckStatus           `json:"active"`
	UndirectedEdges []UndirectedCheckEdge `json:"undirected_edges"`
	DirectedEdges   []DirectedCheckEdge   `json:"directed_edges"`
	Learning        bool                  `json:"learning"`
}

// DisagreementClass classifies the uncertainty or mismatch type that triggers or
// scopes a check invitation/drop edit.
type DisagreementClass string

const (
	DisagreeRetrievalMiss DisagreementClass = "retrieval_miss"
	DisagreeCitationGap   DisagreementClass = "citation_gap"
	DisagreeCrossRoom     DisagreementClass = "cross_room"
	DisagreeScoreTie      DisagreementClass = "score_tie"
	DisagreeAdjacentAlert DisagreementClass = "adjacent_alert"
)

// DefaultDisagreementClasses returns a fresh copy of the canonical disagreement classes.
func DefaultDisagreementClasses() []DisagreementClass {
	return []DisagreementClass{
		DisagreeAdjacentAlert,
		DisagreeCitationGap,
		DisagreeCrossRoom,
		DisagreeRetrievalMiss,
		DisagreeScoreTie,
	}
}

// Budget specifies matched edit, call, check, and byte limits for an episode.
type Budget struct {
	MaxEditsPerWave     int `json:"max_edits_per_wave"`
	MaxEditsTotal       int `json:"max_edits_total"`
	MaxCalls            int `json:"max_calls"`
	MaxBytes            int `json:"max_bytes"`
	MaxChecksPerEpisode int `json:"max_checks_per_episode"`
	MaxLinks            int `json:"max_links,omitempty"`
	CallCostPerEdit     int `json:"call_cost_per_edit"`
}

// DefaultBudget returns a balanced, matched budget with MaxEditsPerWave=1.
func DefaultBudget() Budget {
	return Budget{
		MaxEditsPerWave:     1,
		MaxEditsTotal:       16,
		MaxCalls:            64,
		MaxBytes:            64 << 10,
		MaxChecksPerEpisode: len(AllChecks),
		CallCostPerEdit:     1,
	}
}

// Validate checks that all budget bounds are well-formed and within Memoria caps.
func (b Budget) Validate() error {
	if b.MaxEditsPerWave < 1 || b.MaxEditsTotal < b.MaxEditsPerWave {
		return fmt.Errorf("%w: invalid edit limits (%d/wave, %d total)", ErrBudget, b.MaxEditsPerWave, b.MaxEditsTotal)
	}
	if b.MaxCalls < 1 || b.CallCostPerEdit < 0 {
		return fmt.Errorf("%w: invalid call budget (%d max, %d/edit)", ErrBudget, b.MaxCalls, b.CallCostPerEdit)
	}
	if b.MaxBytes <= 0 || b.MaxBytes > catalog.MaxCatalogBytes {
		return fmt.Errorf("%w: invalid byte budget %d", ErrBudget, b.MaxBytes)
	}
	if b.MaxChecksPerEpisode < 0 || b.MaxChecksPerEpisode > len(AllChecks) {
		return fmt.Errorf("%w: max_checks_per_episode %d out of [0,%d]", ErrBudget, b.MaxChecksPerEpisode, len(AllChecks))
	}
	if b.MaxLinks < 0 || b.MaxLinks > catalog.MaxNotes {
		return fmt.Errorf("%w: max_links %d out of [0,%d]", ErrBudget, b.MaxLinks, catalog.MaxNotes)
	}
	return nil
}

// remainingBudget computes limit - used - extra using subtraction-based checks,
// reporting whether all inputs are non-negative and used+extra <= limit without
// signed integer overflow.
func remainingBudget(used, extra, limit int) (int, bool) {
	if used < 0 || extra < 0 || limit < 0 || used > limit {
		return 0, false
	}
	rem := limit - used
	if extra > rem {
		return 0, false
	}
	return rem - extra, true
}

// exceedsBudget reports whether used+add exceeds limit (or any input is negative)
// without signed integer overflow.
func exceedsBudget(used, add, limit int) bool {
	_, ok := remainingBudget(used, add, limit)
	return !ok
}

// checkCumulativeBudget verifies baseline+accepted+add <= limit without signed
// integer overflow, returning a non-overflowing baseline+accepted sum (or
// baseline when baseline+accepted already exceeds limit) and whether add fits.
func checkCumulativeBudget(baseline, accepted, add, limit int) (int, bool) {
	rem, ok := remainingBudget(baseline, accepted, limit)
	if !ok {
		return baseline, false
	}
	curUsed := baseline + accepted
	if add < 0 || add > rem {
		return curUsed, false
	}
	return curUsed, true
}

// BudgetUsage records cumulative resource consumption across waves.
type BudgetUsage struct {
	Wave       int `json:"wave"`
	WaveEdits  int `json:"wave_edits"`
	TotalEdits int `json:"total_edits"`
	CallsUsed  int `json:"calls_used"`
	BytesUsed  int `json:"bytes_used"`
	Rollbacks  int `json:"rollbacks"`
}

// WaveRecord summarizes one non-mutating wave observation for invariant baselines.
type WaveRecord struct {
	Wave        int      `json:"wave"`
	Version     uint64   `json:"version"`
	Queries     int      `json:"queries"`
	LinksCount  int      `json:"links_count"`
	GraphDigest [32]byte `json:"graph_digest"`
}

// WaveResult holds the ranked retrieval outputs from observing one wave.
type WaveResult struct {
	Record WaveRecord       `json:"record"`
	Hits   [][]catalog.Note `json:"hits"`
}

// adaptiveHeader captures the public JSON fields of memoria-adaptive-v1 after
// canonical verification by adaptive.Open.
type adaptiveHeader struct {
	Format      string            `json:"format"`
	Fixed       bool              `json:"fixed"`
	Notes       []catalog.Note    `json:"notes"`
	Base        []catalog.Group   `json:"base"`
	Corrections []json.RawMessage `json:"corrections"`
	Graph       adaptive.Graph    `json:"graph"`
}

func unmarshalJSONStrictHeader(raw []byte, dst *adaptiveHeader) error {
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidState, err)
	}
	return nil
}

func checkExpectedVersion(coord *engine.Coordinator, scope string, pinned, expected uint64) error {
	if expected != pinned {
		return fmt.Errorf("%w: expected version %d, pinned %d", engine.ErrStale, expected, pinned)
	}
	if coord != nil {
		v, err := coord.View(scope)
		if err != nil {
			return err
		}
		_, liveVer, err := v.Read(scope)
		if err != nil {
			return err
		}
		if liveVer != expected {
			return fmt.Errorf("%w: expected version %d, live %d", engine.ErrStale, expected, liveVer)
		}
	}
	return nil
}

// buildRecallFromNotes constructs a private immutable recall.Reader from validated
// notes and groups so lexical retrieval uses engine/recall directly.
func buildRecallFromNotes(scope string, notes []catalog.Note, groups []catalog.Group) (*recall.Reader, error) {
	c := engine.New()
	if _, err := catalog.Publish(c, scope, 0, notes, groups); err != nil {
		return nil, err
	}
	v, err := c.View(scope)
	if err != nil {
		return nil, err
	}
	return recall.Open(v, scope)
}

// graphDigest computes a deterministic SHA-256 digest of an adaptive.Graph.
func graphDigest(g adaptive.Graph) ([32]byte, error) {
	raw, err := json.Marshal(g)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(raw), nil
}

// validateAllowedSubset checks that ids is nonempty, duplicate-free, and strictly
// contained in allowedSet.
func validateAllowedSubset(ids []string, allowedSet map[string]bool) error {
	if len(ids) == 0 || len(ids) > len(allowedSet) {
		return fmt.Errorf("%w: %w", ErrUnauthorized, recall.ErrQuery)
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if len(id) > 128 || !allowedSet[id] || seen[id] {
			return fmt.Errorf("%w: %w", ErrUnauthorized, recall.ErrQuery)
		}
		seen[id] = true
	}
	return nil
}

// canonicalNotesAndSet clones and sorts notes by ID and constructs the allowed ID set.
func canonicalNotesAndSet(notes []catalog.Note) ([]catalog.Note, []string, map[string]bool) {
	cp := slices.Clone(notes)
	slices.SortFunc(cp, func(a, b catalog.Note) int { return cmp.Compare(a.ID, b.ID) })
	ids := make([]string, len(cp))
	set := make(map[string]bool, len(cp))
	for i, n := range cp {
		ids[i] = n.ID
		set[n.ID] = true
	}
	return cp, ids, set
}

// cloneGroups returns a deep copy of groups.
func cloneGroups(groups []catalog.Group) []catalog.Group {
	out := slices.Clone(groups)
	for i := range out {
		out[i].IDs = slices.Clone(out[i].IDs)
	}
	return out
}

// normalizeAnswer normalizes answer text identically to Memoria graders
// (case-folded with collapsed whitespace).
func normalizeAnswer(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// pinnedReader abstracts recall.Reader and adaptive.Reader for read-only baselines.
type pinnedReader interface {
	Inventory() ([]catalog.Group, uint64)
	Search(question string, ids []string, limit int) ([]catalog.Note, error)
}

// openPinnedReader opens an immutable recall or adaptive reader from a pinned engine.View.
func openPinnedReader(v engine.View, scope string) (pinnedReader, []string, error) {
	rr, err := recall.Open(v, scope)
	if err == nil {
		groups, _ := rr.Inventory()
		var ids []string
		for _, g := range groups {
			ids = append(ids, g.IDs...)
		}
		slices.Sort(ids)
		return rr, ids, nil
	}
	if !errors.Is(err, catalog.ErrCatalog) {
		return nil, nil, err
	}
	ar, err := adaptive.Open(v, scope)
	if err != nil {
		return nil, nil, err
	}
	groups, _ := ar.Inventory()
	var ids []string
	for _, g := range groups {
		ids = append(ids, g.IDs...)
	}
	slices.Sort(ids)
	return ar, ids, nil
}
