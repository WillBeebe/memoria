package consult

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/WillBeebe/memoria/engine"
)

// EditKind identifies the single reversible change proposed by ConsultLearner.
type EditKind string

const (
	EditInviteCheck   EditKind = "invite_check"
	EditDropCheck     EditKind = "drop_check"
	EditRedirectCheck EditKind = "redirect_check"
	EditNoop          EditKind = "noop"
)

// ObservationStatus indicates whether a practice episode outcome has been
// independently settled. Only settled observations may influence learning.
type ObservationStatus string

const (
	StatusSettled    ObservationStatus = "settled"
	StatusUnobserved ObservationStatus = "unobserved"
	StatusPending    ObservationStatus = "pending"
)

// WaveObservation records discrete, non-transcript metadata for one practice
// episode. Unobserved or pending misses are never used to update statistics.
type WaveObservation struct {
	EpisodeID       string            `json:"episode_id"`
	Class           DisagreementClass `json:"class"`
	Cue             string            `json:"cue,omitempty"`
	Status          ObservationStatus `json:"status"`
	Missed          bool              `json:"missed"`
	Disagreed       bool              `json:"disagreed"`
	InvitedChecks   []Check           `json:"invited_checks,omitempty"`
	HelpfulChecks   []Check           `json:"helpful_checks,omitempty"`
	UnhelpfulChecks []Check           `json:"unhelpful_checks,omitempty"`
	EchoedChecks    []Check           `json:"echoed_checks,omitempty"`
	SettledChoice   string            `json:"settled_choice,omitempty"`
	PeerBytesUsed   int               `json:"peer_bytes_used"`
	TicksUsed       int               `json:"ticks_used"`
}

func validateWave(wave []WaveObservation) error {
	if len(wave) == 0 {
		return ErrInvalidWave
	}
	for _, obs := range wave {
		if !ValidDisagreementClass(obs.Class) {
			return ErrInvalidWave
		}
		switch obs.Status {
		case StatusSettled, StatusUnobserved, StatusPending:
		default:
			return ErrInvalidWave
		}
		for _, list := range [][]Check{obs.InvitedChecks, obs.HelpfulChecks, obs.UnhelpfulChecks, obs.EchoedChecks} {
			for _, chk := range list {
				if !ValidCheck(chk) {
					return ErrInvalidWave
				}
			}
		}
	}
	return nil
}

// LearnerConfig tunes ConsultLearner's thresholds, budgets, and oscillation guards.
type LearnerConfig struct {
	MaxChecksPerClass int `json:"max_checks_per_class"`
	MaxTotalEdits     int `json:"max_total_edits"`
	MinHelpfulCount   int `json:"min_helpful_count"`
	MinScoreMargin    int `json:"min_score_margin"`
	CooldownWaves     int `json:"cooldown_waves"`
	MaxReversals      int `json:"max_reversals"`
}

// DefaultLearnerConfig returns conservative hysteresis and oscillation limits.
func DefaultLearnerConfig() LearnerConfig {
	return LearnerConfig{
		MaxChecksPerClass: 2,
		MaxTotalEdits:     0,
		MinHelpfulCount:   2,
		MinScoreMargin:    2,
		CooldownWaves:     2,
		MaxReversals:      1,
	}
}

func (c LearnerConfig) withDefaults() LearnerConfig {
	def := DefaultLearnerConfig()
	if c.MaxChecksPerClass <= 0 {
		c.MaxChecksPerClass = def.MaxChecksPerClass
	}
	if c.MinHelpfulCount <= 0 {
		c.MinHelpfulCount = def.MinHelpfulCount
	}
	if c.MinScoreMargin <= 0 {
		c.MinScoreMargin = def.MinScoreMargin
	}
	if c.CooldownWaves < 0 {
		c.CooldownWaves = def.CooldownWaves
	}
	if c.MaxReversals < 0 {
		c.MaxReversals = def.MaxReversals
	}
	return c
}

// CheckStats tracks discrete settled evidence counts for a (Class, Check) pair.
type CheckStats struct {
	Helpful   int `json:"helpful"`
	Unhelpful int `json:"unhelpful"`
	Echoes    int `json:"echoes"`
}

func (s CheckStats) netScore() int {
	return s.Helpful - s.Unhelpful - s.Echoes
}

// PolicyEdit describes one reversible check-invitation edit proposed for a wave.
type PolicyEdit struct {
	Wave        int               `json:"wave"`
	Kind        EditKind          `json:"kind"`
	Class       DisagreementClass `json:"class,omitempty"`
	SourceCheck Check             `json:"source_check,omitempty"`
	TargetCheck Check             `json:"target_check,omitempty"`
	ScoreDelta  int               `json:"score_delta"`
	Reason      string            `json:"reason"`
	Reversible  bool              `json:"reversible"`
}

// Inverse returns the symbolic inverse PolicyEdit for a reversible edit.
func (e PolicyEdit) Inverse() PolicyEdit {
	switch e.Kind {
	case EditInviteCheck:
		return PolicyEdit{
			Wave:        e.Wave,
			Kind:        EditDropCheck,
			Class:       e.Class,
			SourceCheck: e.TargetCheck,
			ScoreDelta:  -e.ScoreDelta,
			Reason:      "undo:" + e.Reason,
			Reversible:  true,
		}
	case EditDropCheck:
		return PolicyEdit{
			Wave:        e.Wave,
			Kind:        EditInviteCheck,
			Class:       e.Class,
			TargetCheck: e.SourceCheck,
			ScoreDelta:  -e.ScoreDelta,
			Reason:      "undo:" + e.Reason,
			Reversible:  true,
		}
	case EditRedirectCheck:
		return PolicyEdit{
			Wave:        e.Wave,
			Kind:        EditRedirectCheck,
			Class:       e.Class,
			SourceCheck: e.TargetCheck,
			TargetCheck: e.SourceCheck,
			ScoreDelta:  -e.ScoreDelta,
			Reason:      "undo:" + e.Reason,
			Reversible:  true,
		}
	default:
		return PolicyEdit{Wave: e.Wave, Kind: EditNoop, Reason: "undo:noop"}
	}
}

type classCheckKey struct {
	Class DisagreementClass
	Check Check
}

type oscTracker struct {
	LastDir   int // +1 added/invited, -1 removed/dropped
	LastWave  int
	Reversals int
}

type learnerSnapshot struct {
	wave              int
	activeEdits       int
	unobservedSkipped int
	stats             map[classCheckKey]CheckStats
	osc               map[classCheckKey]oscTracker
}

// AppliedEdit records an edit committed to an engine.Coordinator along with the
// exact pre-edit policy state needed for lossless LIFO rollback.
type AppliedEdit struct {
	Edit               PolicyEdit
	BeforeVersion      uint64
	AfterVersion       uint64
	BeforeDigest       string
	AfterDigest        string
	BeforeConfigDigest string
	AfterConfigDigest  string
	BeforeRoutes       map[DisagreementClass][]Check
	snap               learnerSnapshot
}

// ConsultLearner proposes and commits single reversible check-invitation edits
// per practice wave from settled misses/disagreements while avoiding oscillation
// and supporting exact Undo rollback.
type ConsultLearner struct {
	mu                sync.Mutex
	cfg               LearnerConfig
	wave              int
	activeEdits       int
	unobservedSkipped int
	stats             map[classCheckKey]CheckStats
	osc               map[classCheckKey]oscTracker
	applied           []AppliedEdit
}

// NewLearner constructs a ConsultLearner with the given configuration.
func NewLearner(cfg LearnerConfig) *ConsultLearner {
	return &ConsultLearner{
		cfg:   cfg.withDefaults(),
		stats: make(map[classCheckKey]CheckStats),
		osc:   make(map[classCheckKey]oscTracker),
	}
}

// Stats returns a private snapshot of settled CheckStats for a (Class, Check).
func (l *ConsultLearner) Stats(dc DisagreementClass, chk Check) CheckStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stats[classCheckKey{Class: dc, Check: chk}]
}

// UnobservedSkipped returns the total count of unobserved/pending observations
// ignored by the learner across all waves.
func (l *ConsultLearner) UnobservedSkipped() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.unobservedSkipped
}

// ActiveEdits returns the number of currently applied, non-undone edits.
func (l *ConsultLearner) ActiveEdits() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.activeEdits
}

// History returns a private copy of the currently active applied edit stack.
func (l *ConsultLearner) History() []AppliedEdit {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]AppliedEdit, len(l.applied))
	for i, item := range l.applied {
		cp := item
		cp.BeforeRoutes = cloneRoutes(item.BeforeRoutes)
		cp.snap = learnerSnapshot{}
		out[i] = cp
	}
	return out
}

func (l *ConsultLearner) snapshotLocked() learnerSnapshot {
	return learnerSnapshot{
		wave:              l.wave,
		activeEdits:       l.activeEdits,
		unobservedSkipped: l.unobservedSkipped,
		stats:             maps.Clone(l.stats),
		osc:               maps.Clone(l.osc),
	}
}

func (l *ConsultLearner) restoreSnapshotLocked(s learnerSnapshot) {
	l.wave = s.wave
	l.activeEdits = s.activeEdits
	l.unobservedSkipped = s.unobservedSkipped
	l.stats = maps.Clone(s.stats)
	if l.stats == nil {
		l.stats = make(map[classCheckKey]CheckStats)
	}
	l.osc = maps.Clone(s.osc)
	if l.osc == nil {
		l.osc = make(map[classCheckKey]oscTracker)
	}
}

func uniqueChecks(in []Check) []Check {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[Check]bool, len(in))
	var out []Check
	for _, c := range in {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

func ingestWaveStats(stats map[classCheckKey]CheckStats, wave []WaveObservation) (settledUsed, skipped int) {
	for _, obs := range wave {
		if obs.Status != StatusSettled {
			skipped++
			continue
		}
		if obs.Class == DisagreementUnseenFault {
			continue
		}
		if !obs.Missed && !obs.Disagreed {
			continue
		}
		settledUsed++
		helpful := uniqueChecks(obs.HelpfulChecks)
		helpfulSet := make(map[Check]bool, len(helpful))
		for _, chk := range helpful {
			helpfulSet[chk] = true
			k := classCheckKey{Class: obs.Class, Check: chk}
			s := stats[k]
			s.Helpful++
			stats[k] = s
		}
		for _, chk := range uniqueChecks(obs.UnhelpfulChecks) {
			if helpfulSet[chk] {
				continue
			}
			k := classCheckKey{Class: obs.Class, Check: chk}
			s := stats[k]
			s.Unhelpful++
			stats[k] = s
		}
		for _, chk := range uniqueChecks(obs.EchoedChecks) {
			k := classCheckKey{Class: obs.Class, Check: chk}
			s := stats[k]
			s.Echoes++
			stats[k] = s
		}
	}
	return settledUsed, skipped
}

func (l *ConsultLearner) allowDirLocked(wave int, dc DisagreementClass, chk Check, dir int) (bool, string) {
	tr, ok := l.osc[classCheckKey{Class: dc, Check: chk}]
	if !ok || tr.LastDir == 0 || tr.LastDir == dir {
		return true, ""
	}
	if wave-tr.LastWave <= l.cfg.CooldownWaves {
		return false, "oscillation_cooldown"
	}
	if tr.Reversals >= l.cfg.MaxReversals {
		return false, "oscillation_reversal_cap"
	}
	return true, ""
}

func (l *ConsultLearner) recordDirLocked(wave int, dc DisagreementClass, chk Check, dir int) {
	k := classCheckKey{Class: dc, Check: chk}
	tr := l.osc[k]
	if tr.LastDir != 0 && tr.LastDir != dir {
		tr.Reversals++
	}
	tr.LastDir = dir
	tr.LastWave = wave
	l.osc[k] = tr
}

func (l *ConsultLearner) proposeOnSnapshotLocked(pol ConsultPolicy, waveNum int, stats map[classCheckKey]CheckStats) PolicyEdit {
	if l.cfg.MaxTotalEdits > 0 && l.activeEdits >= l.cfg.MaxTotalEdits {
		return PolicyEdit{Wave: waveNum, Kind: EditNoop, Reason: "edit_budget_exhausted"}
	}
	maxChecks := min(pol.Budgets.MaxChecks, l.cfg.MaxChecksPerClass)
	type scoredCandidate struct {
		edit   PolicyEdit
		kindOk int // tie-break priority
	}
	var best scoredCandidate
	found := false
	oscBlocked := false

	consider := func(ed PolicyEdit, prio int) {
		cand := scoredCandidate{edit: ed, kindOk: prio}
		if !found {
			best = cand
			found = true
			return
		}
		if cand.edit.ScoreDelta != best.edit.ScoreDelta {
			if cand.edit.ScoreDelta > best.edit.ScoreDelta {
				best = cand
			}
			return
		}
		if cand.kindOk != best.kindOk {
			if cand.kindOk < best.kindOk {
				best = cand
			}
			return
		}
		if c := cmp.Compare(cand.edit.Class, best.edit.Class); c != 0 {
			if c < 0 {
				best = cand
			}
			return
		}
		if c := cmp.Compare(cand.edit.SourceCheck, best.edit.SourceCheck); c != 0 {
			if c < 0 {
				best = cand
			}
			return
		}
		if cmp.Compare(cand.edit.TargetCheck, best.edit.TargetCheck) < 0 {
			best = cand
		}
	}

	for _, dc := range allDisagreementClasses {
		if dc == DisagreementUnseenFault {
			continue
		}
		route := pol.Routes[dc]
		inRoute := make(map[Check]bool, len(route))
		for _, chk := range route {
			inRoute[chk] = true
		}

		// 1. Candidate invite_check when route has remaining capacity.
		if len(route) < maxChecks {
			for _, chk := range allChecks {
				if inRoute[chk] {
					continue
				}
				st := stats[classCheckKey{Class: dc, Check: chk}]
				gain := st.netScore()
				if st.Helpful < l.cfg.MinHelpfulCount || gain < l.cfg.MinScoreMargin {
					continue
				}
				ok, _ := l.allowDirLocked(waveNum, dc, chk, +1)
				if !ok {
					oscBlocked = true
					continue
				}
				consider(PolicyEdit{
					Wave:        waveNum,
					Kind:        EditInviteCheck,
					Class:       dc,
					TargetCheck: chk,
					ScoreDelta:  gain,
					Reason:      "settled_helpful_evidence",
					Reversible:  true,
				}, 1)
			}
		}

		// 2. Candidate drop_check when an existing check is harmful or echoing.
		for _, src := range route {
			st := stats[classCheckKey{Class: dc, Check: src}]
			gain := -st.netScore()
			if gain < l.cfg.MinScoreMargin {
				continue
			}
			ok, _ := l.allowDirLocked(waveNum, dc, src, -1)
			if !ok {
				oscBlocked = true
				continue
			}
			consider(PolicyEdit{
				Wave:        waveNum,
				Kind:        EditDropCheck,
				Class:       dc,
				SourceCheck: src,
				ScoreDelta:  gain,
				Reason:      "settled_unhelpful_or_echo",
				Reversible:  true,
			}, 2)
		}

		// 3. Candidate redirect_check swapping an underperforming check (or any check when full).
		for _, src := range route {
			srcSt := stats[classCheckKey{Class: dc, Check: src}]
			srcScore := srcSt.netScore()
			if srcScore >= 0 && len(route) < maxChecks {
				continue
			}
			for _, dst := range allChecks {
				if inRoute[dst] {
					continue
				}
				dstSt := stats[classCheckKey{Class: dc, Check: dst}]
				dstScore := dstSt.netScore()
				if dstSt.Helpful < l.cfg.MinHelpfulCount || dstScore <= 0 {
					continue
				}
				delta := dstScore - srcScore
				if delta < l.cfg.MinScoreMargin {
					continue
				}
				okSrc, _ := l.allowDirLocked(waveNum, dc, src, -1)
				okDst, _ := l.allowDirLocked(waveNum, dc, dst, +1)
				if !okSrc || !okDst {
					oscBlocked = true
					continue
				}
				consider(PolicyEdit{
					Wave:        waveNum,
					Kind:        EditRedirectCheck,
					Class:       dc,
					SourceCheck: src,
					TargetCheck: dst,
					ScoreDelta:  delta,
					Reason:      "settled_redirect_improvement",
					Reversible:  true,
				}, 0)
			}
		}
	}

	if found && best.edit.ScoreDelta > 0 {
		return best.edit
	}
	if oscBlocked {
		return PolicyEdit{Wave: waveNum, Kind: EditNoop, Reason: "oscillation_avoidance"}
	}
	return PolicyEdit{Wave: waveNum, Kind: EditNoop, Reason: "insufficient_settled_gain"}
}

func applyEditToPolicy(pol ConsultPolicy, edit PolicyEdit, maxChecksPerClass int) (ConsultPolicy, error) {
	norm, err := pol.normalized()
	if err != nil {
		return ConsultPolicy{}, err
	}
	if edit.Kind == EditNoop {
		return norm, nil
	}
	if !ValidDisagreementClass(edit.Class) || edit.Class == DisagreementUnseenFault {
		return ConsultPolicy{}, ErrInvalidPolicy
	}
	maxChecks := norm.Budgets.MaxChecks
	if maxChecksPerClass > 0 && maxChecksPerClass < maxChecks {
		maxChecks = maxChecksPerClass
	}
	route := slices.Clone(norm.Routes[edit.Class])
	switch edit.Kind {
	case EditInviteCheck:
		if !ValidCheck(edit.TargetCheck) || slices.Contains(route, edit.TargetCheck) || len(route) >= maxChecks {
			return ConsultPolicy{}, ErrInvalidPolicy
		}
		route = append(route, edit.TargetCheck)
	case EditDropCheck:
		idx := slices.Index(route, edit.SourceCheck)
		if !ValidCheck(edit.SourceCheck) || idx < 0 {
			return ConsultPolicy{}, ErrInvalidPolicy
		}
		route = slices.Delete(route, idx, idx+1)
	case EditRedirectCheck:
		idx := slices.Index(route, edit.SourceCheck)
		if !ValidCheck(edit.SourceCheck) || !ValidCheck(edit.TargetCheck) || edit.SourceCheck == edit.TargetCheck || idx < 0 || slices.Contains(route, edit.TargetCheck) {
			return ConsultPolicy{}, ErrInvalidPolicy
		}
		route[idx] = edit.TargetCheck
	default:
		return ConsultPolicy{}, ErrInvalidPolicy
	}
	norm.Routes[edit.Class] = route
	norm.ParentDigest = pol.Digest
	return norm, nil
}

// Propose evaluates a practice wave against pol without publishing to an
// engine.Coordinator. Only StatusSettled misses/disagreements contribute evidence.
func (l *ConsultLearner) Propose(pol ConsultPolicy, wave []WaveObservation) (PolicyEdit, error) {
	if err := validateWave(wave); err != nil {
		return PolicyEdit{}, err
	}
	if _, err := pol.normalized(); err != nil {
		return PolicyEdit{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.wave++
	settled, skipped := ingestWaveStats(l.stats, wave)
	l.unobservedSkipped += skipped
	if settled == 0 {
		return PolicyEdit{
			Wave:   l.wave,
			Kind:   EditNoop,
			Reason: "no_settled_observations",
		}, nil
	}
	return l.proposeOnSnapshotLocked(pol, l.wave, l.stats), nil
}

// RecordSettledWave advances the learner wave counter and ingests settled
// observations without proposing or applying a policy edit.
func (l *ConsultLearner) RecordSettledWave(wave []WaveObservation) error {
	if err := validateWave(wave); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wave++
	_, skipped := ingestWaveStats(l.stats, wave)
	l.unobservedSkipped += skipped
	return nil
}

// Step ingests one practice wave, proposes at most one reversible edit against
// the policy pinned at expected in c, and atomically publishes any policy update.
// Stale versions are rejected with engine.ErrStale without mutating learner state.
func (l *ConsultLearner) Step(ctx context.Context, c *engine.Coordinator, scope string, expected uint64, wave []WaveObservation) (ConsultPolicy, PolicyEdit, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}
	if c == nil {
		return ConsultPolicy{}, PolicyEdit{}, ErrInvalidPolicy
	}
	if err := validateWave(wave); err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	v, err := c.View(scope)
	if err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}
	cur, err := OpenPolicy(v, scope)
	if err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}
	if cur.Version != expected {
		return ConsultPolicy{}, PolicyEdit{}, engine.ErrStale
	}

	snap := l.snapshotLocked()
	nextWave := l.wave + 1
	nextStats := maps.Clone(l.stats)
	settled, skipped := ingestWaveStats(nextStats, wave)

	var edit PolicyEdit
	if settled == 0 {
		edit = PolicyEdit{Wave: nextWave, Kind: EditNoop, Reason: "no_settled_observations"}
	} else {
		edit = l.proposeOnSnapshotLocked(cur, nextWave, nextStats)
	}

	if edit.Kind == EditNoop {
		l.wave = nextWave
		l.stats = nextStats
		l.unobservedSkipped += skipped
		return cur, edit, nil
	}

	nextPol, err := applyEditToPolicy(cur, edit, l.cfg.MaxChecksPerClass)
	if err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}
	if err := ctx.Err(); err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}
	published, err := PublishPolicy(c, scope, expected, nextPol)
	if err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}

	l.commitAppliedLocked(cur, published, edit, snap, nextWave, nextStats, skipped)
	return published, edit, nil
}

func (l *ConsultLearner) commitAppliedLocked(cur, published ConsultPolicy, edit PolicyEdit, snap learnerSnapshot, nextWave int, nextStats map[classCheckKey]CheckStats, skipped int) {
	l.wave = nextWave
	if nextStats != nil {
		l.stats = nextStats
	}
	l.unobservedSkipped += skipped
	l.activeEdits++
	switch edit.Kind {
	case EditInviteCheck:
		l.recordDirLocked(nextWave, edit.Class, edit.TargetCheck, +1)
	case EditDropCheck:
		l.recordDirLocked(nextWave, edit.Class, edit.SourceCheck, -1)
	case EditRedirectCheck:
		l.recordDirLocked(nextWave, edit.Class, edit.SourceCheck, -1)
		l.recordDirLocked(nextWave, edit.Class, edit.TargetCheck, +1)
	}
	l.applied = append(l.applied, AppliedEdit{
		Edit:               edit,
		BeforeVersion:      cur.Version,
		AfterVersion:       published.Version,
		BeforeDigest:       cur.Digest,
		AfterDigest:        published.Digest,
		BeforeConfigDigest: cur.ConfigDigest(),
		AfterConfigDigest:  published.ConfigDigest(),
		BeforeRoutes:       cloneRoutes(cur.Routes),
		snap:               snap,
	})
}

// ApplyEdit validates and commits a single PolicyEdit to c at expected,
// recording it on the Undo stack and updating oscillation tracking.
func (l *ConsultLearner) ApplyEdit(ctx context.Context, c *engine.Coordinator, scope string, expected uint64, edit PolicyEdit) (ConsultPolicy, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ConsultPolicy{}, err
	}
	if c == nil {
		return ConsultPolicy{}, ErrInvalidPolicy
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	v, err := c.View(scope)
	if err != nil {
		return ConsultPolicy{}, err
	}
	cur, err := OpenPolicy(v, scope)
	if err != nil {
		return ConsultPolicy{}, err
	}
	if cur.Version != expected {
		return ConsultPolicy{}, engine.ErrStale
	}
	if edit.Kind == EditNoop {
		return cur, nil
	}
	if l.cfg.MaxTotalEdits > 0 && l.activeEdits >= l.cfg.MaxTotalEdits {
		return ConsultPolicy{}, ErrBudgetExceeded
	}
	nextPol, err := applyEditToPolicy(cur, edit, l.cfg.MaxChecksPerClass)
	if err != nil {
		return ConsultPolicy{}, err
	}
	if err := ctx.Err(); err != nil {
		return ConsultPolicy{}, err
	}
	snap := l.snapshotLocked()
	published, err := PublishPolicy(c, scope, expected, nextPol)
	if err != nil {
		return ConsultPolicy{}, err
	}
	waveNum := edit.Wave
	if waveNum <= 0 {
		waveNum = l.wave
	}
	l.commitAppliedLocked(cur, published, edit, snap, waveNum, nil, 0)
	return published, nil
}

// Undo performs an exact LIFO rollback of the most recent applied policy edit,
// publishing the restored routes at expected in c and verifying ConfigDigest parity.
func (l *ConsultLearner) Undo(ctx context.Context, c *engine.Coordinator, scope string, expected uint64) (ConsultPolicy, PolicyEdit, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}
	if c == nil {
		return ConsultPolicy{}, PolicyEdit{}, ErrInvalidPolicy
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.applied) == 0 {
		return ConsultPolicy{}, PolicyEdit{}, ErrNothingToUndo
	}
	last := l.applied[len(l.applied)-1]

	v, err := c.View(scope)
	if err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}
	cur, err := OpenPolicy(v, scope)
	if err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}
	if cur.Version != expected || cur.Version < last.AfterVersion || cur.ConfigDigest() != last.AfterConfigDigest {
		return ConsultPolicy{}, PolicyEdit{}, engine.ErrStale
	}

	restored := cur.Clone()
	restored.Routes = cloneRoutes(last.BeforeRoutes)
	restored.ParentDigest = cur.Digest
	if restored.ConfigDigest() != last.BeforeConfigDigest {
		return ConsultPolicy{}, PolicyEdit{}, ErrPolicyTampered
	}
	if err := ctx.Err(); err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}
	published, err := PublishPolicy(c, scope, expected, restored)
	if err != nil {
		return ConsultPolicy{}, PolicyEdit{}, err
	}

	l.applied = l.applied[:len(l.applied)-1]
	l.restoreSnapshotLocked(last.snap)
	return published, last.Edit.Inverse(), nil
}
