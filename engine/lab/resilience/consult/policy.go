// Package consult implements Memoria's consultation-routing policy,
// deterministic episode simulator, bounded reversible learner, and matched
// 2x2 memory+consultation ablation coordinator.
//
// All persisted state is strictly advisory, content-addressed by SHA-256,
// pinned through immutable engine.View grants, and fails closed to abstention
// on unseen faults, missing authority, or tampered inputs.
package consult

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/WillBeebe/memoria/engine"
)

const (
	// PolicySchema identifies canonical serialized ConsultPolicy documents.
	PolicySchema = "memoria-consult-policy-v1"

	// MaxPolicyBytes bounds persisted policy payloads to protect readers.
	MaxPolicyBytes = 64 << 10

	// MaxBudgetChecks bounds the configurable per-episode check cap.
	MaxBudgetChecks = 4

	// MaxBudgetBytes bounds the configurable per-episode peer byte cap.
	MaxBudgetBytes = 64 << 10

	// MaxBudgetTicks bounds the configurable per-episode deadline ticks.
	MaxBudgetTicks = 1000
)

var (
	ErrInvalidPolicy  = errors.New("consult: invalid consultation policy")
	ErrPolicyTampered = errors.New("consult: policy digest or canonical check failed")
	ErrInvalidEpisode = errors.New("consult: invalid episode specification")
	ErrInvalidWave    = errors.New("consult: invalid practice wave")
	ErrNothingToUndo  = errors.New("consult: no applied edit to undo")
	ErrBudgetExceeded = errors.New("consult: matched ablation budget exceeded")
)

// Check identifies one of the four specialist consultation checks.
type Check string

const (
	CheckD Check = "D"
	CheckN Check = "N"
	CheckL Check = "L"
	CheckC Check = "C"
)

var allChecks = [4]Check{CheckD, CheckN, CheckL, CheckC}

// AllChecks returns a private copy of the four valid checks {D, N, L, C}.
func AllChecks() []Check {
	return slices.Clone(allChecks[:])
}

// ValidCheck reports whether c is one of {D, N, L, C}.
func ValidCheck(c Check) bool {
	return c == CheckD || c == CheckN || c == CheckL || c == CheckC
}

// DisagreementClass categorizes the disagreement / fault observed in an episode.
type DisagreementClass string

const (
	DisagreementMissingField        DisagreementClass = "missing_field"
	DisagreementTemporalFlicker     DisagreementClass = "temporal_flicker"
	DisagreementCrossSourceConflict DisagreementClass = "cross_source_conflict"
	DisagreementCoordinateShift     DisagreementClass = "coordinate_shift"
	DisagreementCorroborationTie    DisagreementClass = "corroboration_tie"
	DisagreementRareAnomaly         DisagreementClass = "rare_anomaly"
	DisagreementUnseenFault         DisagreementClass = "unseen_fault"
)

var allDisagreementClasses = [7]DisagreementClass{
	DisagreementMissingField,
	DisagreementTemporalFlicker,
	DisagreementCrossSourceConflict,
	DisagreementCoordinateShift,
	DisagreementCorroborationTie,
	DisagreementRareAnomaly,
	DisagreementUnseenFault,
}

// AllDisagreementClasses returns a private copy of all seven disagreement classes.
func AllDisagreementClasses() []DisagreementClass {
	return slices.Clone(allDisagreementClasses[:])
}

// ValidDisagreementClass reports whether dc is one of the seven defined classes.
func ValidDisagreementClass(dc DisagreementClass) bool {
	return slices.Contains(allDisagreementClasses[:], dc)
}

// BudgetConfig defines hard per-episode consultation resource bounds.
type BudgetConfig struct {
	MaxChecks     int `json:"max_checks"`
	MaxPeerBytes  int `json:"max_peer_bytes"`
	DeadlineTicks int `json:"deadline_ticks"`
}

// Validate checks that all episode budget limits are positive and within bounds.
func (b BudgetConfig) Validate() error {
	if b.MaxChecks < 1 || b.MaxChecks > MaxBudgetChecks ||
		b.MaxPeerBytes < 1 || b.MaxPeerBytes > MaxBudgetBytes ||
		b.DeadlineTicks < 1 || b.DeadlineTicks > MaxBudgetTicks {
		return ErrInvalidPolicy
	}
	return nil
}

// Clamp returns the stricter bound between b and other per field.
func (b BudgetConfig) Clamp(other BudgetConfig) BudgetConfig {
	return BudgetConfig{
		MaxChecks:     min(b.MaxChecks, other.MaxChecks),
		MaxPeerBytes:  min(b.MaxPeerBytes, other.MaxPeerBytes),
		DeadlineTicks: min(b.DeadlineTicks, other.DeadlineTicks),
	}
}

// ConsultPolicy is a versioned, SHA-256 content-addressed routing policy over
// checks {D, N, L, C} and all seven disagreement classes.
type ConsultPolicy struct {
	Schema           string                        `json:"schema"`
	Version          uint64                        `json:"version"`
	ParentDigest     string                        `json:"parent_digest,omitempty"`
	AbstainOnUnseen  bool                          `json:"abstain_on_unseen"`
	RequireAuthority bool                          `json:"require_authority"`
	Budgets          BudgetConfig                  `json:"budgets"`
	Routes           map[DisagreementClass][]Check `json:"routes"`
	Digest           string                        `json:"digest,omitempty"`
}

// DefaultPolicy returns a baseline fail-safe policy covering all checks and
// disagreement classes. Unseen faults always map to an empty route and abstain.
func DefaultPolicy() ConsultPolicy {
	p := ConsultPolicy{
		Schema:           PolicySchema,
		Version:          0,
		AbstainOnUnseen:  true,
		RequireAuthority: true,
		Budgets: BudgetConfig{
			MaxChecks:     2,
			MaxPeerBytes:  1024,
			DeadlineTicks: 10,
		},
		Routes: map[DisagreementClass][]Check{
			DisagreementMissingField:        {CheckD},
			DisagreementTemporalFlicker:     {CheckN},
			DisagreementCrossSourceConflict: {CheckL},
			DisagreementCoordinateShift:     {CheckC},
			DisagreementCorroborationTie:    {CheckD, CheckN},
			DisagreementRareAnomaly:         {CheckC},
			DisagreementUnseenFault:         {},
		},
	}
	p.Digest = p.ComputeDigest()
	return p
}

// Clone returns a deep private copy of the ConsultPolicy.
func (p ConsultPolicy) Clone() ConsultPolicy {
	out := p
	if p.Routes != nil {
		out.Routes = make(map[DisagreementClass][]Check, len(p.Routes))
		for k, v := range p.Routes {
			if v == nil {
				out.Routes[k] = []Check{}
			} else {
				out.Routes[k] = slices.Clone(v)
			}
		}
	}
	return out
}

func validHexDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func (p ConsultPolicy) normalized() (ConsultPolicy, error) {
	if p.Schema != PolicySchema || !p.AbstainOnUnseen || !p.RequireAuthority {
		return ConsultPolicy{}, ErrInvalidPolicy
	}
	if p.ParentDigest != "" && !validHexDigest(p.ParentDigest) {
		return ConsultPolicy{}, ErrInvalidPolicy
	}
	if err := p.Budgets.Validate(); err != nil {
		return ConsultPolicy{}, err
	}
	if len(p.Routes) != len(allDisagreementClasses) {
		return ConsultPolicy{}, ErrInvalidPolicy
	}
	norm := p.Clone()
	for _, dc := range allDisagreementClasses {
		checks, ok := norm.Routes[dc]
		if !ok {
			return ConsultPolicy{}, ErrInvalidPolicy
		}
		if dc == DisagreementUnseenFault && len(checks) != 0 {
			return ConsultPolicy{}, ErrInvalidPolicy
		}
		if len(checks) > norm.Budgets.MaxChecks {
			return ConsultPolicy{}, ErrInvalidPolicy
		}
		seen := make(map[Check]bool, len(checks))
		clean := make([]Check, 0, len(checks))
		for _, chk := range checks {
			if !ValidCheck(chk) || seen[chk] {
				return ConsultPolicy{}, ErrInvalidPolicy
			}
			seen[chk] = true
			clean = append(clean, chk)
		}
		norm.Routes[dc] = clean
	}
	return norm, nil
}

// Validate verifies all structural, safety, and budget invariants of p.
func (p ConsultPolicy) Validate() error {
	_, err := p.normalized()
	return err
}

func (p ConsultPolicy) marshalWithoutDigest() ([]byte, error) {
	norm, err := p.normalized()
	if err != nil {
		return nil, err
	}
	norm.Digest = ""
	return json.Marshal(norm)
}

// ComputeDigest returns the canonical 64-hex SHA-256 digest of the policy
// (covering Version, ParentDigest, safety flags, Budgets, and Routes).
func (p ConsultPolicy) ComputeDigest() string {
	raw, err := p.marshalWithoutDigest()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ConfigDigest returns the 64-hex SHA-256 digest of the routing configuration
// alone (ignoring monotonic Version, ParentDigest, and Digest) so exact undo
// rollbacks can be verified independently of coordinator version numbers.
func (p ConsultPolicy) ConfigDigest() string {
	norm, err := p.normalized()
	if err != nil {
		return ""
	}
	norm.Version = 0
	norm.ParentDigest = ""
	norm.Digest = ""
	raw, err := json.Marshal(norm)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// VerifyDigest reports whether p is structurally valid and p.Digest matches
// its computed SHA-256 digest.
func (p ConsultPolicy) VerifyDigest() bool {
	want := p.ComputeDigest()
	return want != "" && p.Digest == want
}

func (p ConsultPolicy) marshalCanonical() ([]byte, error) {
	norm, err := p.normalized()
	if err != nil {
		return nil, err
	}
	norm.Digest = norm.ComputeDigest()
	raw, err := json.Marshal(norm)
	if err != nil || len(raw) > MaxPolicyBytes {
		return nil, ErrInvalidPolicy
	}
	return raw, nil
}

// PublishPolicy atomically persists p in c at scope if the current scope
// version equals expected. It rejects stale expected versions with engine.ErrStale,
// sets Version to expected+1, and seals the canonical payload with its SHA-256 digest.
func PublishPolicy(c *engine.Coordinator, scope string, expected uint64, p ConsultPolicy) (ConsultPolicy, error) {
	if c == nil {
		return ConsultPolicy{}, ErrInvalidPolicy
	}
	next, err := p.normalized()
	if err != nil {
		return ConsultPolicy{}, err
	}
	next.Version = expected + 1
	next.Digest = next.ComputeDigest()
	raw, err := next.marshalCanonical()
	if err != nil {
		return ConsultPolicy{}, err
	}
	ver, err := c.Publish(scope, expected, raw)
	if err != nil {
		return ConsultPolicy{}, err
	}
	next.Version = ver
	return next, nil
}

// OpenPolicy reads a pinned ConsultPolicy from an immutable engine.View,
// verifying the scope version, canonical JSON encoding, and SHA-256 digest.
func OpenPolicy(v engine.View, scope string) (ConsultPolicy, error) {
	raw, ver, err := v.Read(scope)
	if err != nil {
		return ConsultPolicy{}, err
	}
	if len(raw) > MaxPolicyBytes {
		return ConsultPolicy{}, ErrPolicyTampered
	}
	var p ConsultPolicy
	if err := json.Unmarshal(raw, &p); err != nil {
		return ConsultPolicy{}, ErrPolicyTampered
	}
	if p.Version != ver || !validHexDigest(p.Digest) {
		return ConsultPolicy{}, ErrPolicyTampered
	}
	canonical, err := p.marshalCanonical()
	if err != nil {
		return ConsultPolicy{}, ErrPolicyTampered
	}
	if !bytes.Equal(raw, canonical) || p.Digest != p.ComputeDigest() {
		return ConsultPolicy{}, ErrPolicyTampered
	}
	return p.Clone(), nil
}

func cloneRoutes(src map[DisagreementClass][]Check) map[DisagreementClass][]Check {
	out := make(map[DisagreementClass][]Check, len(src))
	for _, dc := range slices.Sorted(maps.Keys(src)) {
		out[dc] = slices.Clone(src[dc])
	}
	return out
}
