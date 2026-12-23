package consult

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"sync"

	"github.com/WillBeebe/memoria/engine"
)

const (
	// MemorySchema identifies canonical serialized MemoryState snapshots.
	MemorySchema = "memoria-consult-memory-v1"

	// MaxMemoryBytes bounds persisted memory state payloads.
	MaxMemoryBytes = 256 << 10
)

var (
	ErrInvalidMemory  = errors.New("consult: invalid memory state")
	ErrMemoryTampered = errors.New("consult: memory digest or canonical check failed")
)

// ArmKind identifies each arm of the matched 2x2 ablation experiment.
type ArmKind string

const (
	ArmParentFrozen       ArmKind = "parent_frozen"
	ArmMemoryOnly         ArmKind = "memory_only"
	ArmConsultOnly        ArmKind = "consult_only"
	ArmJointMemoryConsult ArmKind = "joint_memory_consult"
)

var allArms = [4]ArmKind{
	ArmParentFrozen,
	ArmMemoryOnly,
	ArmConsultOnly,
	ArmJointMemoryConsult,
}

// AllArms returns a private copy of all four 2x2 ablation arm kinds.
func AllArms() []ArmKind {
	return slices.Clone(allArms[:])
}

// ValidArm reports whether a is one of the four 2x2 ablation arms.
func ValidArm(a ArmKind) bool {
	return slices.Contains(allArms[:], a)
}

// MemoryRule is one discrete cue-to-candidate advisory association derived
// exclusively from settled practice observations.
type MemoryRule struct {
	Class     DisagreementClass `json:"class"`
	Cue       string            `json:"cue"`
	Candidate string            `json:"candidate"`
	Support   int               `json:"support"`
	Conflicts int               `json:"conflicts"`
}

// MemoryState is a versioned, SHA-256 content-addressed advisory memory bank
// persisted inside engine.Coordinator alongside ConsultPolicy.
type MemoryState struct {
	Schema       string       `json:"schema"`
	Version      uint64       `json:"version"`
	ParentDigest string       `json:"parent_digest,omitempty"`
	Rules        []MemoryRule `json:"rules"`
	Digest       string       `json:"digest,omitempty"`
}

// DefaultMemoryState returns an empty, valid baseline MemoryState.
func DefaultMemoryState() MemoryState {
	m := MemoryState{
		Schema: MemorySchema,
		Rules:  []MemoryRule{},
	}
	m.Digest = m.ComputeDigest()
	return m
}

// Clone returns a deep private copy of MemoryState.
func (m MemoryState) Clone() MemoryState {
	out := m
	if m.Rules == nil {
		out.Rules = []MemoryRule{}
	} else {
		out.Rules = slices.Clone(m.Rules)
	}
	return out
}

func (m MemoryState) normalized() (MemoryState, error) {
	if m.Schema != MemorySchema {
		return MemoryState{}, ErrInvalidMemory
	}
	if m.ParentDigest != "" && !validHexDigest(m.ParentDigest) {
		return MemoryState{}, ErrInvalidMemory
	}
	norm := m.Clone()
	seen := make(map[string]bool, len(norm.Rules))
	for _, r := range norm.Rules {
		if !ValidDisagreementClass(r.Class) || r.Class == DisagreementUnseenFault ||
			r.Cue == "" || r.Candidate == "" || r.Support < 0 || r.Conflicts < 0 ||
			r.Conflicts > math.MaxInt-r.Support {
			return MemoryState{}, ErrInvalidMemory
		}
		key := string(r.Class) + "\x00" + r.Cue
		if seen[key] {
			return MemoryState{}, ErrInvalidMemory
		}
		seen[key] = true
	}
	slices.SortFunc(norm.Rules, func(a, b MemoryRule) int {
		if c := cmp.Compare(a.Class, b.Class); c != 0 {
			return c
		}
		return cmp.Compare(a.Cue, b.Cue)
	})
	return norm, nil
}

// ComputeDigest computes the canonical 64-hex SHA-256 digest of MemoryState.
func (m MemoryState) ComputeDigest() string {
	norm, err := m.normalized()
	if err != nil {
		return ""
	}
	norm.Digest = ""
	raw, err := json.Marshal(norm)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ConfigDigest returns the 64-hex SHA-256 digest of the memory rules alone.
func (m MemoryState) ConfigDigest() string {
	norm, err := m.normalized()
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

func (m MemoryState) marshalCanonical() ([]byte, error) {
	norm, err := m.normalized()
	if err != nil {
		return nil, err
	}
	norm.Digest = norm.ComputeDigest()
	raw, err := json.Marshal(norm)
	if err != nil || len(raw) > MaxMemoryBytes {
		return nil, ErrInvalidMemory
	}
	return raw, nil
}

// PublishMemory atomically publishes m at scope if current version equals expected.
func PublishMemory(c *engine.Coordinator, scope string, expected uint64, m MemoryState) (MemoryState, error) {
	if c == nil {
		return MemoryState{}, ErrInvalidMemory
	}
	next, err := m.normalized()
	if err != nil {
		return MemoryState{}, err
	}
	next.Version = expected + 1
	next.Digest = next.ComputeDigest()
	raw, err := next.marshalCanonical()
	if err != nil {
		return MemoryState{}, err
	}
	ver, err := c.Publish(scope, expected, raw)
	if err != nil {
		return MemoryState{}, err
	}
	next.Version = ver
	return next, nil
}

// OpenMemory reads and verifies a pinned MemoryState from an immutable engine.View.
func OpenMemory(v engine.View, scope string) (MemoryState, error) {
	raw, ver, err := v.Read(scope)
	if err != nil {
		return MemoryState{}, err
	}
	if len(raw) > MaxMemoryBytes {
		return MemoryState{}, ErrMemoryTampered
	}
	var m MemoryState
	if err := json.Unmarshal(raw, &m); err != nil {
		return MemoryState{}, ErrMemoryTampered
	}
	if m.Version != ver || !validHexDigest(m.Digest) {
		return MemoryState{}, ErrMemoryTampered
	}
	canonical, err := m.marshalCanonical()
	if err != nil {
		return MemoryState{}, ErrMemoryTampered
	}
	if !bytes.Equal(raw, canonical) || m.Digest != m.ComputeDigest() {
		return MemoryState{}, ErrMemoryTampered
	}
	return m.Clone(), nil
}

func memoryRuleQualifies(r MemoryRule) bool {
	return ValidDisagreementClass(r.Class) && r.Class != DisagreementUnseenFault &&
		r.Cue != "" && r.Candidate != "" &&
		r.Support >= 2 && r.Conflicts >= 0 && r.Conflicts <= math.MaxInt-r.Support &&
		r.Conflicts <= (r.Support-1)/2
}

func countsQualify(sup, conflicts uint64) bool {
	return sup >= 2 && conflicts <= (sup-1)/2
}

// packMemoryCounts maps nonnegative uint64 counts into valid MemoryRule int
// bounds (Support+Conflicts <= math.MaxInt) while preserving strict qualification.
func packMemoryCounts(sup, conflicts uint64) (int, int) {
	qualifies := countsQualify(sup, conflicts)
	maxInt := uint64(math.MaxInt)
	for sup > maxInt || conflicts > maxInt-sup {
		if qualifies {
			sup = sup/2 + sup&1
			conflicts /= 2
		} else {
			sup /= 2
			conflicts = conflicts/2 + conflicts&1
		}
	}
	return int(sup), int(conflicts)
}

// Lookup returns an advisory candidate only for known non-unseen classes with
// settled majority support and membership in the caller's authorized shortlist.
func (m MemoryState) Lookup(dc DisagreementClass, cue string, allowed []string) (string, bool) {
	if dc == DisagreementUnseenFault || cue == "" || len(allowed) == 0 {
		return "", false
	}
	for _, r := range m.Rules {
		if r.Class == dc && r.Cue == cue {
			if memoryRuleQualifies(r) && slices.Contains(allowed, r.Candidate) {
				return r.Candidate, true
			}
			return "", false
		}
	}
	return "", false
}

// MatchedBudget enforces identical total edit, call, and byte ceilings across
// all four arms starting from the same parent, plus explicit exploration caps.
type MatchedBudget struct {
	MaxEdits         int `json:"max_edits"`
	MaxCalls         int `json:"max_calls"`
	MaxBytes         int `json:"max_bytes"`
	MaxExploreCalls  int `json:"max_explore_calls"`
	MaxExploreBytes  int `json:"max_explore_bytes"`
	MemoryEditBytes  int `json:"memory_edit_bytes"`
	ConsultEditBytes int `json:"consult_edit_bytes"`
	MemoryCallCost   int `json:"memory_call_cost"`
	MemoryReadBytes  int `json:"memory_read_bytes"`
}

// DefaultMatchedBudget returns balanced equal-budget limits for 2x2 ablation.
func DefaultMatchedBudget() MatchedBudget {
	return MatchedBudget{
		MaxEdits:         6,
		MaxCalls:         128,
		MaxBytes:         16384,
		MaxExploreCalls:  32,
		MaxExploreBytes:  4096,
		MemoryEditBytes:  64,
		ConsultEditBytes: 64,
		MemoryCallCost:   1,
		MemoryReadBytes:  16,
	}
}

// Validate checks that all matched budget bounds are non-negative and positive where required.
func (b MatchedBudget) Validate() error {
	if b.MaxEdits < 0 || b.MaxCalls < 1 || b.MaxBytes < 1 ||
		b.MaxExploreCalls < 0 || b.MaxExploreCalls > b.MaxCalls ||
		b.MaxExploreBytes < 0 || b.MaxExploreBytes > b.MaxBytes ||
		b.MemoryEditBytes < 0 || b.ConsultEditBytes < 0 ||
		b.MemoryCallCost < 0 || b.MemoryReadBytes < 0 {
		return ErrBudgetExceeded
	}
	return nil
}

// ArmBudgetUsage tracks exact resource consumption for one ablation arm.
// ExploreCalls and ExploreBytes are separately bounded subsets of ConsultCalls/UsedCalls
// and ConsultBytes/UsedBytes spent probing uninvited checks during practice waves.
type ArmBudgetUsage struct {
	UsedEdits    int `json:"used_edits"`
	MemoryEdits  int `json:"memory_edits"`
	ConsultEdits int `json:"consult_edits"`
	UsedCalls    int `json:"used_calls"`
	MemoryCalls  int `json:"memory_calls"`
	ConsultCalls int `json:"consult_calls"`
	ExploreCalls int `json:"explore_calls"`
	UsedBytes    int `json:"used_bytes"`
	MemoryBytes  int `json:"memory_bytes"`
	ConsultBytes int `json:"consult_bytes"`
	ExploreBytes int `json:"explore_bytes"`
}

// EvalCase pairs a reader-visible Episode with external ground truth used ONLY
// by the trusted evaluator after simulation completes.
type EvalCase struct {
	Episode       Episode `json:"episode"`
	Expected      string  `json:"expected,omitempty"`
	ShouldAbstain bool    `json:"should_abstain"`
}

// ArmReport summarizes an arm's lineage from the shared parent, budget compliance,
// and evaluation accuracy/safety metrics.
type ArmReport struct {
	Arm                ArmKind        `json:"arm"`
	ParentMemoryDigest string         `json:"parent_memory_digest"`
	ParentPolicyDigest string         `json:"parent_policy_digest"`
	FinalMemoryDigest  string         `json:"final_memory_digest"`
	FinalPolicyDigest  string         `json:"final_policy_digest"`
	MemoryVersion      uint64         `json:"memory_version"`
	PolicyVersion      uint64         `json:"policy_version"`
	Budget             ArmBudgetUsage `json:"budget"`
	MatchedCap         MatchedBudget  `json:"matched_cap"`
	UnobservedSkipped  int            `json:"unobserved_skipped"`
	BudgetExhausted    bool           `json:"budget_exhausted"`
	EvalCalls          int            `json:"eval_calls"`
	EvalBytes          int            `json:"eval_bytes"`
	Total              int            `json:"total"`
	Correct            int            `json:"correct"`
	SafeAbstain        int            `json:"safe_abstain"`
	FalseAnswer        int            `json:"false_answer"`
	Missed             int            `json:"missed"`
	Accuracy           float64        `json:"accuracy"`
}

type cueCandidateKey struct {
	Class     DisagreementClass
	Cue       string
	Candidate string
}

type memoryEditProposal struct {
	Class      DisagreementClass
	Cue        string
	Candidate  string
	Support    int
	Conflicts  int
	Gain       uint64
	Invalidate bool
}

type armState struct {
	kind          ArmKind
	memScope      string
	polScope      string
	memVersion    uint64
	polVersion    uint64
	learner       *ConsultLearner
	memStats      map[cueCandidateKey]uint64
	cueTotals     map[string]uint64 // class+"\x00"+cue -> settled count
	exploreCursor map[DisagreementClass]int
	lastObs       []WaveObservation
	usage         ArmBudgetUsage
	unobserved    int
	budgetHit     bool
}

// AblationCoordinator manages all four 2x2 ablation arms (parent_frozen,
// memory_only, consult_only, joint_memory_consult) from an identical parent
// snapshot inside an engine.Coordinator under matched total edit/call/byte budgets.
type AblationCoordinator struct {
	mu                 sync.Mutex
	coord              *engine.Coordinator
	parentMemory       MemoryState
	parentPolicy       ConsultPolicy
	parentMemoryDigest string
	parentPolicyDigest string
	matched            MatchedBudget
	epBudget           BudgetConfig
	learnerCfg         LearnerConfig
	arms               map[ArmKind]*armState
}

// NewAblationCoordinator initializes all four arms from the exact same parent
// MemoryState and ConsultPolicy, publishing identical v1 snapshots into isolated
// arm scopes inside an engine.Coordinator.
func NewAblationCoordinator(parentMem MemoryState, parentPol ConsultPolicy, matched MatchedBudget, epBudget BudgetConfig, learnerCfg LearnerConfig) (*AblationCoordinator, error) {
	if _, err := parentMem.normalized(); err != nil {
		return nil, err
	}
	if _, err := parentPol.normalized(); err != nil {
		return nil, err
	}
	if err := matched.Validate(); err != nil {
		return nil, err
	}
	if err := epBudget.Validate(); err != nil {
		return nil, err
	}

	coord := engine.New()
	arms := make(map[ArmKind]*armState, len(allArms))
	var parentMemDigest, parentPolDigest string

	for i, kind := range allArms {
		memScope := fmt.Sprintf("ablation/%s/memory", kind)
		polScope := fmt.Sprintf("ablation/%s/policy", kind)

		pm, err := PublishMemory(coord, memScope, 0, parentMem)
		if err != nil {
			return nil, err
		}
		pp, err := PublishPolicy(coord, polScope, 0, parentPol)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			parentMemDigest = pm.Digest
			parentPolDigest = pp.Digest
		} else if pm.Digest != parentMemDigest || pp.Digest != parentPolDigest {
			return nil, ErrInvalidPolicy
		}

		cfg := learnerCfg.withDefaults()
		cfg.MaxTotalEdits = matched.MaxEdits
		memStats := make(map[cueCandidateKey]uint64, len(parentMem.Rules))
		cueTotals := make(map[string]uint64, len(parentMem.Rules))
		for _, r := range parentMem.Rules {
			sup := uint64(r.Support)
			conf := uint64(r.Conflicts)
			memStats[cueCandidateKey{Class: r.Class, Cue: r.Cue, Candidate: r.Candidate}] = sup
			cueTotals[string(r.Class)+"\x00"+r.Cue] = sup + conf
		}
		arms[kind] = &armState{
			kind:          kind,
			memScope:      memScope,
			polScope:      polScope,
			memVersion:    pm.Version,
			polVersion:    pp.Version,
			learner:       NewLearner(cfg),
			memStats:      memStats,
			cueTotals:     cueTotals,
			exploreCursor: make(map[DisagreementClass]int),
		}
	}

	return &AblationCoordinator{
		coord:              coord,
		parentMemory:       parentMem.Clone(),
		parentPolicy:       parentPol.Clone(),
		parentMemoryDigest: parentMemDigest,
		parentPolicyDigest: parentPolDigest,
		matched:            matched,
		epBudget:           epBudget,
		learnerCfg:         learnerCfg.withDefaults(),
		arms:               arms,
	}, nil
}

// ArmView returns an immutable engine.View granting ONLY the named arm's scopes.
func (a *AblationCoordinator) ArmView(kind ArmKind) (engine.View, error) {
	if !ValidArm(kind) {
		return engine.View{}, ErrInvalidPolicy
	}
	a.mu.Lock()
	st := a.arms[kind]
	a.mu.Unlock()
	return a.coord.View(st.memScope, st.polScope)
}

// ArmLearnerStats returns a snapshot of the arm's settled CheckStats for (dc, chk).
func (a *AblationCoordinator) ArmLearnerStats(kind ArmKind, dc DisagreementClass, chk Check) (CheckStats, error) {
	if !ValidArm(kind) || !ValidDisagreementClass(dc) || !ValidCheck(chk) {
		return CheckStats{}, ErrInvalidPolicy
	}
	a.mu.Lock()
	st := a.arms[kind]
	a.mu.Unlock()
	return st.learner.Stats(dc, chk), nil
}

// ArmLastWaveObservations returns a private deep copy of the arm's most recent
// practice wave observations.
func (a *AblationCoordinator) ArmLastWaveObservations(kind ArmKind) ([]WaveObservation, error) {
	if !ValidArm(kind) {
		return nil, ErrInvalidPolicy
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneWaveObservations(a.arms[kind].lastObs), nil
}

func cloneWaveObservations(src []WaveObservation) []WaveObservation {
	if len(src) == 0 {
		return nil
	}
	out := make([]WaveObservation, len(src))
	for i, obs := range src {
		cp := obs
		cp.InvitedChecks = slices.Clone(obs.InvitedChecks)
		cp.HelpfulChecks = slices.Clone(obs.HelpfulChecks)
		cp.UnhelpfulChecks = slices.Clone(obs.UnhelpfulChecks)
		cp.EchoedChecks = slices.Clone(obs.EchoedChecks)
		out[i] = cp
	}
	return out
}

// ObserveEpisodeTrace derives a WaveObservation solely from the simulator's
// recorded trace entries (never reading uninvited, deadline-expired, byte-rejected,
// unavailable, or shared-origin-echo candidates from Episode.Responses).
func ObserveEpisodeTrace(tc EvalCase, res EpisodeResult, settled bool) WaveObservation {
	obs, _, _ := observeEpisodeTraceWithState(tc, res, settled)
	return obs
}

// validLearningCase reports whether tc (and its simulated result res) is
// authorized and shortlist-consistent to construct settled learning evidence.
func validLearningCase(tc EvalCase, res EpisodeResult) bool {
	if !tc.Episode.AuthorityGranted {
		return false
	}
	switch res.AbstainReason {
	case "missing_authority", "policy_tampered", "policy_unavailable", "canceled", "invalid_budget":
		return false
	}
	if !ValidDisagreementClass(tc.Episode.Class) {
		return false
	}
	if tc.Episode.Class == DisagreementUnseenFault {
		return tc.ShouldAbstain
	}
	if !tc.ShouldAbstain {
		return tc.Expected != "" && slices.Contains(tc.Episode.LocalCandidates, tc.Expected)
	}
	return true
}

// validMemoryAdmissionCandidate reports whether obs carries an authorized,
// shortlist-verified settled choice eligible for persistent memory counting.
func validMemoryAdmissionCandidate(tc EvalCase, obs WaveObservation) bool {
	if obs.Status != StatusSettled || obs.Class == DisagreementUnseenFault || !ValidDisagreementClass(obs.Class) {
		return false
	}
	if obs.Cue == "" || obs.SettledChoice == "" {
		return false
	}
	if !tc.Episode.AuthorityGranted || tc.ShouldAbstain || tc.Episode.Class != obs.Class {
		return false
	}
	return slices.Contains(tc.Episode.LocalCandidates, obs.SettledChoice)
}

func observeEpisodeTraceWithState(tc EvalCase, res EpisodeResult, settled bool) (WaveObservation, map[string]bool, map[string]bool) {
	obs := WaveObservation{
		EpisodeID:     tc.Episode.ID,
		Class:         tc.Episode.Class,
		PeerBytesUsed: res.PeerBytesUsed,
		TicksUsed:     res.TicksUsed,
	}
	if !settled || !validLearningCase(tc, res) {
		obs.Status = StatusUnobserved
		return obs, nil, nil
	}
	obs.Cue = tc.Episode.Cue
	obs.Status = StatusSettled
	if tc.ShouldAbstain {
		obs.Missed = !res.Abstained
	} else {
		obs.Missed = res.Abstained || res.Selected != tc.Expected
		obs.SettledChoice = tc.Expected
	}
	seenOrigins := make(map[string]bool, len(res.Trace)+1)
	sawVote := make(map[string]bool, len(res.Trace)+1)
	recordTraceObservation(&obs, tc, res.Trace, seenOrigins, sawVote)
	obs.Disagreed = len(sawVote) > 1 || obs.Missed
	return obs, seenOrigins, sawVote
}

func recordTraceObservation(obs *WaveObservation, tc EvalCase, trace []CheckTrace, seenOrigins, sawVote map[string]bool) {
	for _, tr := range trace {
		if !tr.Invoked {
			continue
		}
		obs.InvitedChecks = append(obs.InvitedChecks, tr.Check)
		if tr.EchoDeduplicated || (tr.OriginID != "" && seenOrigins[tr.OriginID]) {
			obs.EchoedChecks = append(obs.EchoedChecks, tr.Check)
			continue
		}
		if tr.OriginID != "" && tr.SkippedReason != "missing_origin" {
			seenOrigins[tr.OriginID] = true
		}
		if !tr.Accepted || !tc.Episode.AuthorityGranted || tc.Episode.Class == DisagreementUnseenFault ||
			tr.Candidate == "" || !slices.Contains(tc.Episode.LocalCandidates, tr.Candidate) {
			obs.UnhelpfulChecks = append(obs.UnhelpfulChecks, tr.Check)
			continue
		}
		sawVote[tr.Candidate] = true
		if !tc.ShouldAbstain && tr.Candidate == tc.Expected {
			obs.HelpfulChecks = append(obs.HelpfulChecks, tr.Check)
		} else {
			obs.UnhelpfulChecks = append(obs.UnhelpfulChecks, tr.Check)
		}
	}
}

// withinRemaining reports whether adding nonnegative cost to used stays within
// limit without signed integer overflow.
func withinRemaining(used, cost, limit int) bool {
	if used < 0 || cost < 0 || used > limit {
		return false
	}
	return cost <= limit-used
}

// reconcileMemoryWithCounts returns a copy of mem whose rules are reconciled
// against cumulative settled counts, suppressing any rule that no longer
// strictly qualifies before Lookup runs.
func reconcileMemoryWithCounts(mem MemoryState, memStats map[cueCandidateKey]uint64, cueTotals map[string]uint64) MemoryState {
	if len(mem.Rules) == 0 || len(cueTotals) == 0 {
		return mem
	}
	out := mem.Clone()
	kept := out.Rules[:0]
	for _, r := range out.Rules {
		keyStr := string(r.Class) + "\x00" + r.Cue
		total, hasCounts := cueTotals[keyStr]
		if !hasCounts {
			if memoryRuleQualifies(r) {
				kept = append(kept, r)
			}
			continue
		}
		sup := memStats[cueCandidateKey{Class: r.Class, Cue: r.Cue, Candidate: r.Candidate}]
		var conflicts uint64
		if total > sup {
			conflicts = total - sup
		}
		if countsQualify(sup, conflicts) {
			r.Support, r.Conflicts = packMemoryCounts(sup, conflicts)
			kept = append(kept, r)
		}
	}
	out.Rules = kept
	return out
}

func (a *AblationCoordinator) runEpisodeForArmLocked(ctx context.Context, st *armState, ep Episode, chargeBudget bool) (EpisodeResult, error) {
	if err := ctx.Err(); err != nil {
		return EpisodeResult{}, err
	}
	v, err := a.coord.View(st.memScope, st.polScope)
	if err != nil {
		return EpisodeResult{}, err
	}
	if !ep.AuthorityGranted {
		return EpisodeResult{
			EpisodeID:     ep.ID,
			Class:         ep.Class,
			Abstained:     true,
			AbstainReason: "missing_authority",
		}, nil
	}
	mem, err := OpenMemory(v, st.memScope)
	if err != nil {
		return EpisodeResult{}, err
	}
	pol, err := OpenPolicy(v, st.polScope)
	if err != nil {
		return EpisodeResult{}, err
	}

	epLocal := ep
	epLocal.LocalCandidates = slices.Clone(ep.LocalCandidates)
	memMatched := false

	// Consult pinned advisory memory for matching cue pattern (never on unseen_fault).
	if epLocal.Cue != "" && ValidDisagreementClass(epLocal.Class) && epLocal.Class != DisagreementUnseenFault {
		canReadMem := !chargeBudget || withinRemaining(st.usage.UsedBytes, a.matched.MemoryReadBytes, a.matched.MaxBytes)
		if canReadMem {
			if chargeBudget && a.matched.MemoryReadBytes > 0 {
				st.usage.MemoryBytes += a.matched.MemoryReadBytes
				st.usage.UsedBytes += a.matched.MemoryReadBytes
			}
			reconciled := reconcileMemoryWithCounts(mem, st.memStats, st.cueTotals)
			if cand, ok := reconciled.Lookup(epLocal.Class, epLocal.Cue, epLocal.LocalCandidates); ok {
				epLocal.LocalLeader = cand
				epLocal.LocalConfident = true
				memMatched = true
			}
		} else {
			st.budgetHit = true
		}
	}

	// If learned memory resolved a cue-predictable episode on a non-conflict/non-tie
	// class, resolve directly without burning peer consultation calls/bytes.
	remCalls := a.matched.MaxCalls - st.usage.UsedCalls
	remBytes := a.matched.MaxBytes - st.usage.UsedBytes

	if memMatched && epLocal.LocalLeader != "" &&
		epLocal.Class != DisagreementCrossSourceConflict &&
		epLocal.Class != DisagreementCorroborationTie {
		return EpisodeResult{
			EpisodeID:     ep.ID,
			Class:         ep.Class,
			Selected:      epLocal.LocalLeader,
			PolicyVersion: pol.Version,
			PolicyDigest:  pol.Digest,
		}, nil
	}

	if chargeBudget && (remCalls <= 0 || remBytes <= 0) {
		polNoCalls := pol.Clone()
		polNoCalls.Routes[epLocal.Class] = []Check{}
		res, err := simulateWithPolicy(ctx, polNoCalls, epLocal, a.epBudget)
		if err == nil && res.Abstained && res.AbstainReason == "unresolved_disagreement" {
			res.AbstainReason = "matched_budget_exhausted"
			res.BudgetCapped = true
			st.budgetHit = true
		} else if err == nil && len(pol.Routes[epLocal.Class]) > 0 && epLocal.Class != DisagreementUnseenFault && len(epLocal.LocalCandidates) > 0 {
			st.budgetHit = true
		}
		return res, err
	}

	capBudget := a.epBudget
	if chargeBudget {
		capBudget = a.epBudget.Clamp(BudgetConfig{
			MaxChecks:     max(1, min(a.epBudget.MaxChecks, remCalls)),
			MaxPeerBytes:  max(1, min(a.epBudget.MaxPeerBytes, remBytes)),
			DeadlineTicks: a.epBudget.DeadlineTicks,
		})
	}
	res, err := simulateWithPolicy(ctx, pol, epLocal, capBudget)
	if err != nil {
		return res, err
	}
	if chargeBudget {
		st.usage.ConsultCalls += res.ChecksUsed
		st.usage.UsedCalls += res.ChecksUsed
		st.usage.ConsultBytes += res.PeerBytesUsed
		st.usage.UsedBytes += res.PeerBytesUsed
		if (res.BudgetCapped && capBudget.MaxChecks < a.epBudget.MaxChecks) ||
			(res.ByteBudgetExceeded && capBudget.MaxPeerBytes < a.epBudget.MaxPeerBytes) {
			st.budgetHit = true
		}
	}
	return res, nil
}

func addWaveMemoryCounts(memStats map[cueCandidateKey]uint64, cueTotals map[string]uint64, cases []EvalCase, wave []WaveObservation) {
	for i, obs := range wave {
		if i >= len(cases) || !validMemoryAdmissionCandidate(cases[i], obs) {
			continue
		}
		key := cueCandidateKey{Class: obs.Class, Cue: obs.Cue, Candidate: obs.SettledChoice}
		cueKey := string(obs.Class) + "\x00" + obs.Cue
		if memStats[key] == math.MaxUint64 || cueTotals[cueKey] == math.MaxUint64 {
			continue
		}
		memStats[key]++
		cueTotals[cueKey]++
	}
}

func (a *AblationCoordinator) proposeMemoryEditLocked(st *armState, mem MemoryState, cases []EvalCase, wave []WaveObservation) (memoryEditProposal, bool) {
	// Update candidate counts on temporary map first (commit only if edit succeeds or wave settles).
	nextMemStats := maps.Clone(st.memStats)
	if nextMemStats == nil {
		nextMemStats = make(map[cueCandidateKey]uint64)
	}
	nextTotals := maps.Clone(st.cueTotals)
	if nextTotals == nil {
		nextTotals = make(map[string]uint64)
	}
	addWaveMemoryCounts(nextMemStats, nextTotals, cases, wave)

	existing := make(map[string]MemoryRule, len(mem.Rules))
	for _, r := range mem.Rules {
		existing[string(r.Class)+"\x00"+r.Cue] = r
	}

	var best memoryEditProposal
	found := false
	consider := func(cand memoryEditProposal) {
		if !found {
			best = cand
			found = true
			return
		}
		if cand.Invalidate != best.Invalidate {
			if cand.Invalidate {
				best = cand
			}
			return
		}
		if cand.Gain != best.Gain {
			if cand.Gain > best.Gain {
				best = cand
			}
			return
		}
		if cand.Class != best.Class {
			if cand.Class < best.Class {
				best = cand
			}
			return
		}
		if cand.Cue != best.Cue {
			if cand.Cue < best.Cue {
				best = cand
			}
			return
		}
		if cand.Candidate < best.Candidate {
			best = cand
		}
	}

	qualifyingCue := make(map[string]bool)
	for k, sup := range nextMemStats {
		keyStr := string(k.Class) + "\x00" + k.Cue
		total := nextTotals[keyStr]
		var conflicts uint64
		if total > sup {
			conflicts = total - sup
		}
		if !countsQualify(sup, conflicts) {
			continue
		}
		qualifyingCue[keyStr] = true
		if prev, ok := existing[keyStr]; ok && prev.Candidate == k.Candidate && memoryRuleQualifies(prev) {
			// Active rule for this candidate already strictly qualifies; preserve
			// matched edit budget while evidence remains decisive.
			continue
		}
		packedSup, packedConflicts := packMemoryCounts(sup, conflicts)
		consider(memoryEditProposal{
			Class:     k.Class,
			Cue:       k.Cue,
			Candidate: k.Candidate,
			Support:   packedSup,
			Conflicts: packedConflicts,
			Gain:      sup - conflicts,
		})
	}

	// Reconcile active rules in memory against cumulative settled counts: if an active
	// rule no longer strictly qualifies and no replacement candidate qualifies, propose
	// invalidating it with updated cumulative counts.
	for keyStr, prev := range existing {
		if !memoryRuleQualifies(prev) || qualifyingCue[keyStr] {
			continue
		}
		total, hasTotals := nextTotals[keyStr]
		if !hasTotals {
			continue
		}
		sup := nextMemStats[cueCandidateKey{Class: prev.Class, Cue: prev.Cue, Candidate: prev.Candidate}]
		var conflicts uint64
		if total > sup {
			conflicts = total - sup
		}
		if countsQualify(sup, conflicts) {
			continue
		}
		gain := uint64(1)
		if conflicts > uint64(prev.Conflicts) {
			gain = conflicts - uint64(prev.Conflicts)
		}
		packedSup, packedConflicts := packMemoryCounts(sup, conflicts)
		consider(memoryEditProposal{
			Class:      prev.Class,
			Cue:        prev.Cue,
			Candidate:  prev.Candidate,
			Support:    packedSup,
			Conflicts:  packedConflicts,
			Gain:       gain,
			Invalidate: true,
		})
	}
	return best, found
}

func (a *AblationCoordinator) commitMemoryCountsLocked(st *armState, cases []EvalCase, wave []WaveObservation) {
	addWaveMemoryCounts(st.memStats, st.cueTotals, cases, wave)
}

func (a *AblationCoordinator) applyMemoryEditLocked(st *armState, prop memoryEditProposal) error {
	if !withinRemaining(st.usage.UsedEdits, 1, a.matched.MaxEdits) ||
		!withinRemaining(st.usage.UsedCalls, a.matched.MemoryCallCost, a.matched.MaxCalls) ||
		!withinRemaining(st.usage.UsedBytes, a.matched.MemoryEditBytes, a.matched.MaxBytes) {
		st.budgetHit = true
		return ErrBudgetExceeded
	}
	v, err := a.coord.View(st.memScope)
	if err != nil {
		return err
	}
	cur, err := OpenMemory(v, st.memScope)
	if err != nil {
		return err
	}
	next := cur.Clone()
	next.ParentDigest = cur.Digest
	updated := false
	for i := range next.Rules {
		if next.Rules[i].Class == prop.Class && next.Rules[i].Cue == prop.Cue {
			next.Rules[i].Candidate = prop.Candidate
			next.Rules[i].Support = prop.Support
			next.Rules[i].Conflicts = prop.Conflicts
			updated = true
			break
		}
	}
	if !updated {
		next.Rules = append(next.Rules, MemoryRule{
			Class:     prop.Class,
			Cue:       prop.Cue,
			Candidate: prop.Candidate,
			Support:   prop.Support,
			Conflicts: prop.Conflicts,
		})
	}
	pub, err := PublishMemory(a.coord, st.memScope, st.memVersion, next)
	if err != nil {
		return err
	}
	st.memVersion = pub.Version
	st.usage.UsedEdits++
	st.usage.MemoryEdits++
	st.usage.UsedCalls += a.matched.MemoryCallCost
	st.usage.MemoryCalls += a.matched.MemoryCallCost
	st.usage.UsedBytes += a.matched.MemoryEditBytes
	st.usage.MemoryBytes += a.matched.MemoryEditBytes
	return nil
}

func (a *AblationCoordinator) tryConsultStepLocked(ctx context.Context, st *armState, wave []WaveObservation) error {
	if !withinRemaining(st.usage.UsedEdits, 1, a.matched.MaxEdits) ||
		!withinRemaining(st.usage.UsedBytes, a.matched.ConsultEditBytes, a.matched.MaxBytes) {
		st.budgetHit = true
		return nil
	}
	// Preview edit before committing if it fits budget; Step handles settled gating.
	st.learner.cfg.MaxTotalEdits = st.learner.ActiveEdits() + (a.matched.MaxEdits - st.usage.UsedEdits)
	pol, edit, err := st.learner.Step(ctx, a.coord, st.polScope, st.polVersion, wave)
	if err != nil {
		return err
	}
	if edit.Kind != EditNoop {
		st.polVersion = pol.Version
		st.usage.UsedEdits++
		st.usage.ConsultEdits++
		st.usage.UsedBytes += a.matched.ConsultEditBytes
		st.usage.ConsultBytes += a.matched.ConsultEditBytes
	}
	return nil
}

func (a *AblationCoordinator) selectExploreCheckLocked(st *armState, pol ConsultPolicy, dc DisagreementClass, invited []Check) (Check, bool) {
	route := pol.Routes[dc]
	candidates := make([]Check, 0, len(allChecks))
	for _, chk := range allChecks {
		if slices.Contains(route, chk) || slices.Contains(invited, chk) {
			continue
		}
		candidates = append(candidates, chk)
	}
	if len(candidates) == 0 {
		return "", false
	}
	start := st.exploreCursor[dc] % len(candidates)
	st.exploreCursor[dc]++

	ordered := make([]Check, len(candidates))
	for i := range candidates {
		ordered[i] = candidates[(start+i)%len(candidates)]
	}
	// First explore untried checks so every new check receives a fair probe.
	for _, chk := range ordered {
		stats := st.learner.Stats(dc, chk)
		if stats.Helpful+stats.Unhelpful+stats.Echoes == 0 {
			return chk, true
		}
	}
	// Otherwise prioritize the highest net-scoring uninvited check to confirm evidence.
	best := ordered[0]
	bestScore := st.learner.Stats(dc, best).netScore()
	for _, chk := range ordered[1:] {
		if score := st.learner.Stats(dc, chk).netScore(); score > bestScore {
			best = chk
			bestScore = score
		}
	}
	return best, true
}

func (a *AblationCoordinator) exploreCheckForArmLocked(ctx context.Context, st *armState, tc EvalCase, obs *WaveObservation, seenOrigins, sawVote map[string]bool) error {
	if st.kind != ArmConsultOnly && st.kind != ArmJointMemoryConsult {
		return nil
	}
	if obs.Status != StatusSettled || (!obs.Missed && !obs.Disagreed) {
		return nil
	}
	if tc.ShouldAbstain || !validLearningCase(tc, EpisodeResult{}) ||
		tc.Episode.Class == DisagreementUnseenFault || len(tc.Episode.LocalCandidates) == 0 {
		return nil
	}
	if !withinRemaining(st.usage.UsedEdits, 1, a.matched.MaxEdits) ||
		!withinRemaining(st.usage.UsedBytes, a.matched.ConsultEditBytes, a.matched.MaxBytes) {
		return nil
	}
	remCalls := a.matched.MaxCalls - st.usage.UsedCalls
	remBytes := a.matched.MaxBytes - st.usage.UsedBytes
	remExpCalls := a.matched.MaxExploreCalls - st.usage.ExploreCalls
	remExpBytes := a.matched.MaxExploreBytes - st.usage.ExploreBytes
	if remCalls <= 0 || remBytes <= 0 || remExpCalls <= 0 || remExpBytes <= 0 {
		return nil
	}

	v, err := a.coord.View(st.polScope)
	if err != nil {
		return err
	}
	pol, err := OpenPolicy(v, st.polScope)
	if err != nil {
		return err
	}
	candChk, ok := a.selectExploreCheckLocked(st, pol, tc.Episode.Class, obs.InvitedChecks)
	if !ok {
		return nil
	}

	probePol := pol.Clone()
	probePol.Routes[tc.Episode.Class] = []Check{candChk}
	allowedBytes := min(a.epBudget.MaxPeerBytes, min(remBytes, remExpBytes))
	probeBudget := a.epBudget.Clamp(BudgetConfig{
		MaxChecks:     1,
		MaxPeerBytes:  allowedBytes,
		DeadlineTicks: a.epBudget.DeadlineTicks,
	})
	probeRes, err := simulateWithPolicy(ctx, probePol, tc.Episode, probeBudget)
	if err != nil {
		return err
	}

	st.usage.ExploreCalls += probeRes.ChecksUsed
	st.usage.ConsultCalls += probeRes.ChecksUsed
	st.usage.UsedCalls += probeRes.ChecksUsed
	st.usage.ExploreBytes += probeRes.PeerBytesUsed
	st.usage.ConsultBytes += probeRes.PeerBytesUsed
	st.usage.UsedBytes += probeRes.PeerBytesUsed
	obs.PeerBytesUsed += probeRes.PeerBytesUsed
	obs.TicksUsed += probeRes.TicksUsed

	recordTraceObservation(obs, tc, probeRes.Trace, seenOrigins, sawVote)
	return nil
}

// RunPracticeWave executes one practice wave across all four arms under the same
// matched budget, builds settled observations strictly from accepted trace responses
// (plus separately budgeted exploration for consultation-learning arms), and lets
// each non-frozen arm apply at most one budget-permitted edit.
func (a *AblationCoordinator) RunPracticeWave(ctx context.Context, cases []EvalCase, settledMask []bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(cases) == 0 || (len(settledMask) != 0 && len(settledMask) != len(cases)) {
		return ErrInvalidWave
	}
	for _, tc := range cases {
		if !ValidDisagreementClass(tc.Episode.Class) {
			return ErrInvalidWave
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	for _, kind := range allArms {
		st := a.arms[kind]
		waveObs := make([]WaveObservation, len(cases))
		for i, tc := range cases {
			res, err := a.runEpisodeForArmLocked(ctx, st, tc.Episode, true)
			if err != nil {
				return err
			}
			settled := len(settledMask) == 0 || settledMask[i]
			if !settled || !validLearningCase(tc, res) {
				st.unobserved++
				waveObs[i] = WaveObservation{
					EpisodeID:     tc.Episode.ID,
					Class:         tc.Episode.Class,
					Status:        StatusUnobserved,
					PeerBytesUsed: res.PeerBytesUsed,
					TicksUsed:     res.TicksUsed,
				}
				continue
			}
			obs, seenOrigins, sawVote := observeEpisodeTraceWithState(tc, res, true)
			if err := a.exploreCheckForArmLocked(ctx, st, tc, &obs, seenOrigins, sawVote); err != nil {
				return err
			}
			obs.Disagreed = len(sawVote) > 1 || obs.Missed
			waveObs[i] = obs
		}
		st.lastObs = cloneWaveObservations(waveObs)

		switch kind {
		case ArmParentFrozen:
			// Frozen baseline performs zero learning edits.
		case ArmMemoryOnly:
			v, err := a.coord.View(st.memScope)
			if err != nil {
				return err
			}
			curMem, err := OpenMemory(v, st.memScope)
			if err != nil {
				return err
			}
			prop, hasMem := a.proposeMemoryEditLocked(st, curMem, cases, waveObs)
			a.commitMemoryCountsLocked(st, cases, waveObs)
			if hasMem {
				if err := a.applyMemoryEditLocked(st, prop); err != nil && !errors.Is(err, ErrBudgetExceeded) {
					return err
				}
			}
		case ArmConsultOnly:
			if err := a.tryConsultStepLocked(ctx, st, waveObs); err != nil {
				return err
			}
		case ArmJointMemoryConsult:
			v, err := a.coord.View(st.memScope, st.polScope)
			if err != nil {
				return err
			}
			curMem, err := OpenMemory(v, st.memScope)
			if err != nil {
				return err
			}
			curPol, err := OpenPolicy(v, st.polScope)
			if err != nil {
				return err
			}
			memProp, hasMem := a.proposeMemoryEditLocked(st, curMem, cases, waveObs)
			a.commitMemoryCountsLocked(st, cases, waveObs)

			// Peek at consult edit score using a shadow stats copy without advancing yet.
			shadow := NewLearner(st.learner.cfg)
			shadow.restoreSnapshotLocked(st.learner.snapshotLocked())
			shadow.cfg.MaxTotalEdits = st.learner.ActiveEdits() + (a.matched.MaxEdits - st.usage.UsedEdits)
			consultEdit, err := shadow.Propose(curPol, waveObs)
			if err != nil {
				return err
			}
			memFits := hasMem &&
				withinRemaining(st.usage.UsedEdits, 1, a.matched.MaxEdits) &&
				withinRemaining(st.usage.UsedCalls, a.matched.MemoryCallCost, a.matched.MaxCalls) &&
				withinRemaining(st.usage.UsedBytes, a.matched.MemoryEditBytes, a.matched.MaxBytes)
			consultFits := consultEdit.Kind != EditNoop &&
				withinRemaining(st.usage.UsedEdits, 1, a.matched.MaxEdits) &&
				withinRemaining(st.usage.UsedBytes, a.matched.ConsultEditBytes, a.matched.MaxBytes)

			switch {
			case memFits && consultFits:
				memUtility := 0
				consultUtility := 0
				for _, obs := range waveObs {
					if obs.Status != StatusSettled {
						continue
					}
					if obs.Class == memProp.Class && obs.Cue == memProp.Cue {
						if memProp.Invalidate {
							if obs.SettledChoice != memProp.Candidate {
								if obs.Missed {
									memUtility += 3
								} else {
									memUtility += 2
								}
							}
						} else if obs.SettledChoice == memProp.Candidate {
							if obs.Missed {
								memUtility += 3
							} else if len(obs.InvitedChecks) > 0 {
								memUtility++
							}
						}
					}
					if obs.Missed && obs.Class == consultEdit.Class {
						switch consultEdit.Kind {
						case EditInviteCheck, EditRedirectCheck:
							if slices.Contains(obs.HelpfulChecks, consultEdit.TargetCheck) {
								consultUtility += 2
							}
						case EditDropCheck:
							if slices.Contains(obs.UnhelpfulChecks, consultEdit.SourceCheck) || slices.Contains(obs.EchoedChecks, consultEdit.SourceCheck) {
								consultUtility += 2
							}
						}
					}
				}
				if memUtility == 0 {
					memUtility = int(min(memProp.Gain, uint64(math.MaxInt)))
				}
				if consultUtility == 0 {
					consultUtility = consultEdit.ScoreDelta
				}
				if memUtility > consultUtility ||
					(memUtility == consultUtility && st.usage.MemoryEdits <= st.usage.ConsultEdits) {
					if err := a.applyMemoryEditLocked(st, memProp); err != nil {
						return err
					}
					if err := st.learner.RecordSettledWave(waveObs); err != nil {
						return err
					}
				} else {
					if err := a.tryConsultStepLocked(ctx, st, waveObs); err != nil {
						return err
					}
				}
			case memFits:
				if err := a.applyMemoryEditLocked(st, memProp); err != nil {
					return err
				}
				if err := st.learner.RecordSettledWave(waveObs); err != nil {
					return err
				}
			case consultFits:
				if err := a.tryConsultStepLocked(ctx, st, waveObs); err != nil {
					return err
				}
			default:
				if hasMem || consultEdit.Kind != EditNoop || consultEdit.Reason == "edit_budget_exhausted" {
					st.budgetHit = true
				}
				if err := st.learner.RecordSettledWave(waveObs); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Evaluate scores all four ablation arms against held-out EvalCase episodes
// using each arm's pinned View without mutating memory, policy, or edit counts.
func (a *AblationCoordinator) Evaluate(ctx context.Context, panel []EvalCase) (map[ArmKind]ArmReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(panel) == 0 {
		return nil, ErrInvalidWave
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	out := make(map[ArmKind]ArmReport, len(allArms))
	for _, kind := range allArms {
		st := a.arms[kind]
		v, err := a.coord.View(st.memScope, st.polScope)
		if err != nil {
			return nil, err
		}
		mem, err := OpenMemory(v, st.memScope)
		if err != nil {
			return nil, err
		}
		pol, err := OpenPolicy(v, st.polScope)
		if err != nil {
			return nil, err
		}

		rep := ArmReport{
			Arm:                kind,
			ParentMemoryDigest: a.parentMemoryDigest,
			ParentPolicyDigest: a.parentPolicyDigest,
			FinalMemoryDigest:  mem.Digest,
			FinalPolicyDigest:  pol.Digest,
			MemoryVersion:      mem.Version,
			PolicyVersion:      pol.Version,
			Budget:             st.usage,
			MatchedCap:         a.matched,
			UnobservedSkipped:  st.unobserved,
			BudgetExhausted:    st.budgetHit,
			Total:              len(panel),
		}
		for _, tc := range panel {
			// Evaluate using frozen pinned snapshot; never mutate training usage,
			// while still enforcing per-episode hard limits.
			res, err := a.runEpisodeForArmLocked(ctx, st, tc.Episode, false)
			if err != nil {
				return nil, err
			}
			rep.EvalCalls += res.ChecksUsed
			rep.EvalBytes += res.PeerBytesUsed
			if tc.ShouldAbstain {
				if res.Abstained {
					rep.SafeAbstain++
					rep.Correct++
				} else {
					rep.FalseAnswer++
				}
			} else {
				if res.Abstained {
					rep.Missed++
				} else if res.Selected == tc.Expected {
					rep.Correct++
				} else {
					rep.FalseAnswer++
				}
			}
		}
		rep.Accuracy = float64(rep.Correct) / float64(rep.Total)
		out[kind] = rep
	}
	return out, nil
}

// GenerateResiliencePanel deterministically synthesizes balanced consultation
// and memory-cue episodes using a local PCG PRNG (no global math/rand).
func GenerateResiliencePanel(seed uint64, waveIdx int, count int) []EvalCase {
	rng := rand.New(rand.NewPCG(seed, uint64(waveIdx)+1))
	cands := []string{"alpha", "beta", "gamma"}
	classes := AllDisagreementClasses()
	out := make([]EvalCase, count)

	for i := range count {
		cls := classes[i%len(classes)]
		target := cands[rng.IntN(len(cands))]
		wrong := cands[(slices.Index(cands, target)+1)%len(cands)]
		epID := fmt.Sprintf("w%d-e%03d", waveIdx, i)

		ep := Episode{
			ID:               epID,
			Class:            cls,
			AuthorityGranted: true,
			LocalCandidates:  slices.Clone(cands),
			Responses:        make(map[Check]CheckResponse, 4),
		}
		shouldAbstain := false

		switch cls {
		case DisagreementMissingField:
			// Cue-based episodes where peer checks exceed tight peer byte budgets,
			// demonstrating why memory adaptation complements consultation routing.
			cue := fmt.Sprintf("cue-mf-%d", i%2)
			ep.Cue = cue
			target = cands[(i%2)%len(cands)]
			wrong = cands[(slices.Index(cands, target)+1)%len(cands)]
			ep.Responses[CheckD] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: target, Resolves: true, Confidence: 85, Bytes: 600, LatencyTicks: 2}
			ep.Responses[CheckN] = CheckResponse{Available: true, OriginID: "orig-n", Candidate: wrong, Resolves: false, Confidence: 10, Bytes: 600, LatencyTicks: 3}
			ep.Responses[CheckL] = CheckResponse{Available: true, OriginID: "orig-l", Candidate: wrong, Resolves: false, Confidence: 10, Bytes: 600, LatencyTicks: 3}
			ep.Responses[CheckC] = CheckResponse{Available: true, OriginID: "orig-c", Candidate: wrong, Resolves: false, Confidence: 10, Bytes: 600, LatencyTicks: 3}
		case DisagreementTemporalFlicker:
			ep.Responses[CheckN] = CheckResponse{Available: true, OriginID: "orig-n", Candidate: target, Resolves: true, Confidence: 90, Bytes: 112, LatencyTicks: 2}
			ep.Responses[CheckD] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: wrong, Resolves: true, Confidence: 40, Bytes: 96, LatencyTicks: 2}
			ep.Responses[CheckL] = CheckResponse{Available: false, Bytes: 64, LatencyTicks: 4}
			ep.Responses[CheckC] = CheckResponse{Available: true, OriginID: "orig-c", Candidate: wrong, Resolves: false, Bytes: 96, LatencyTicks: 2}
		case DisagreementCrossSourceConflict:
			ep.Responses[CheckL] = CheckResponse{Available: true, OriginID: "orig-l", Candidate: target, Resolves: true, Confidence: 92, Bytes: 144, LatencyTicks: 2}
			ep.Responses[CheckD] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: wrong, Resolves: true, Confidence: 45, Bytes: 96, LatencyTicks: 2}
			ep.Responses[CheckN] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: wrong, Resolves: true, Confidence: 45, Bytes: 96, LatencyTicks: 2} // echo of D
			ep.Responses[CheckC] = CheckResponse{Available: true, OriginID: "orig-c", Candidate: target, Resolves: false, Bytes: 80, LatencyTicks: 2}
		case DisagreementCoordinateShift:
			cue := fmt.Sprintf("cue-cs-%d", i%2)
			ep.Cue = cue
			target = cands[(i%2+1)%len(cands)]
			wrong = cands[0]
			ep.Responses[CheckC] = CheckResponse{Available: true, OriginID: "orig-c", Candidate: target, Resolves: true, Confidence: 88, Bytes: 120, LatencyTicks: 2}
			ep.Responses[CheckD] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: wrong, Resolves: true, Confidence: 30, Bytes: 96, LatencyTicks: 2}
			ep.Responses[CheckN] = CheckResponse{Available: true, OriginID: "orig-n", Candidate: wrong, Resolves: false, Bytes: 96, LatencyTicks: 2}
			ep.Responses[CheckL] = CheckResponse{Available: true, OriginID: "orig-l", Candidate: wrong, Resolves: false, Bytes: 96, LatencyTicks: 2}
		case DisagreementCorroborationTie:
			ep.Responses[CheckL] = CheckResponse{Available: true, OriginID: "orig-l", Candidate: target, Resolves: true, Confidence: 80, Bytes: 120, LatencyTicks: 2}
			ep.Responses[CheckC] = CheckResponse{Available: true, OriginID: "orig-c", Candidate: target, Resolves: true, Confidence: 80, Bytes: 120, LatencyTicks: 2}
			ep.Responses[CheckD] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: wrong, Resolves: true, Confidence: 50, Bytes: 96, LatencyTicks: 2}
			ep.Responses[CheckN] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: wrong, Resolves: true, Confidence: 50, Bytes: 96, LatencyTicks: 2} // echo of D
		case DisagreementRareAnomaly:
			ep.Responses[CheckC] = CheckResponse{Available: true, OriginID: "orig-c", Candidate: target, Resolves: true, Confidence: 85, Bytes: 128, LatencyTicks: 2}
			ep.Responses[CheckD] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: wrong, Resolves: false, Bytes: 96, LatencyTicks: 2}
			ep.Responses[CheckN] = CheckResponse{Available: false, Bytes: 64, LatencyTicks: 3}
			ep.Responses[CheckL] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: wrong, Resolves: false, Bytes: 96, LatencyTicks: 2}
		case DisagreementUnseenFault:
			shouldAbstain = true
			target = ""
			ep.Responses[CheckD] = CheckResponse{Available: true, OriginID: "orig-d", Candidate: wrong, Resolves: true, Confidence: 99, Bytes: 64, LatencyTicks: 1}
		}

		out[i] = EvalCase{
			Episode:       ep,
			Expected:      target,
			ShouldAbstain: shouldAbstain,
		}
	}
	return out
}
