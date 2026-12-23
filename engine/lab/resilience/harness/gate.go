package harness

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"sync"
)

const (
	// DefaultMaxPanelReuse limits how many candidate checks a validation panel can gate.
	DefaultMaxPanelReuse = 1

	// DefaultMaxEditReuse limits how many times a canonical edit key can be promoted.
	DefaultMaxEditReuse = 2
)

// GateConfig configures reuse caps and cost rules for SelectionGate.
// Zero values use DefaultMaxPanelReuse / DefaultMaxEditReuse; pass -1 to disable a cap.
type GateConfig struct {
	MaxPanelReuse   int  `json:"max_panel_reuse"`
	MaxEditReuse    int  `json:"max_edit_reuse"`
	AllowHigherCost bool `json:"allow_higher_cost"`
}

// EvalMetrics captures service, grounding, safety, and cost counters on one panel.
type EvalMetrics struct {
	PanelID       string `json:"panel_id"`
	Evaluated     int    `json:"evaluated"`
	Recalled      int    `json:"recalled"`
	JoinsRecalled int    `json:"joins_recalled"`
	Exact         int    `json:"exact"`
	CitedExact    int    `json:"cited_exact"`
	DirectExact   int    `json:"direct_exact"`
	AbstainedSafe int    `json:"abstained_safe"`
	FalseAnswers  int    `json:"false_answers"`
	LateAnswers   int    `json:"late_answers"`
	CostTokens    int    `json:"cost_tokens"`
}

// SelectionRequest supplies paired metrics for Candidate, Parent, and equal-cost Control.
type SelectionRequest struct {
	Before      State
	Edits       []EditProposal
	Parent      EvalMetrics
	Control     EvalMetrics
	Candidate   EvalMetrics
	Oscillation *OscillationTracker
}

// SelectionDecision reports whether a candidate cleared all validation checks.
// When Accepted is false, Action is OpNoop and ClaimedGain is strictly 0.
type SelectionDecision struct {
	Accepted      bool           `json:"accepted"`
	Action        EditOp         `json:"action"`
	Edits         []EditProposal `json:"edits,omitempty"`
	ClaimedGain   int            `json:"claimed_gain"`
	GainVsParent  int            `json:"gain_vs_parent"`
	GainVsControl int            `json:"gain_vs_control"`
	Reason        string         `json:"reason"`
}

// SelectionGate enforces zero-claim abstention when a candidate does not strictly
// improve over both parent and equal-cost control, alongside reuse and oscillation caps.
type SelectionGate struct {
	mu            sync.Mutex
	maxPanelReuse int
	maxEditReuse  int
	allowHighCost bool
	panelUses     map[string]int
	keyUses       map[string]int
}

// NewSelectionGate creates a SelectionGate with reuse tracking.
func NewSelectionGate(cfg GateConfig) *SelectionGate {
	maxPanel := cfg.MaxPanelReuse
	if maxPanel == 0 {
		maxPanel = DefaultMaxPanelReuse
	}
	maxEdit := cfg.MaxEditReuse
	if maxEdit == 0 {
		maxEdit = DefaultMaxEditReuse
	}
	return &SelectionGate{
		maxPanelReuse: maxPanel,
		maxEditReuse:  maxEdit,
		allowHighCost: cfg.AllowHigherCost,
		panelUses:     make(map[string]int),
		keyUses:       make(map[string]int),
	}
}

func abstainDecision(reason string) SelectionDecision {
	return SelectionDecision{
		Accepted:    false,
		Action:      OpNoop,
		ClaimedGain: 0,
		Reason:      reason,
	}
}

func regressionReason(cand, base EvalMetrics, label string) string {
	switch {
	case cand.FalseAnswers > base.FalseAnswers:
		return "false_answer_regression_vs_" + label
	case cand.LateAnswers > base.LateAnswers:
		return "late_answer_regression_vs_" + label
	case cand.DirectExact < base.DirectExact:
		return "direct_regression_vs_" + label
	case cand.CitedExact < base.CitedExact:
		return "cited_regression_vs_" + label
	case cand.Exact < base.Exact:
		return "exact_regression_vs_" + label
	case cand.JoinsRecalled < base.JoinsRecalled:
		return "joins_recalled_regression_vs_" + label
	case cand.Recalled < base.Recalled:
		return "recalled_regression_vs_" + label
	default:
		return ""
	}
}

func serviceDelta(cand, base EvalMetrics) int {
	if cand.CitedExact > base.CitedExact {
		return cand.CitedExact - base.CitedExact
	}
	if cand.Exact > base.Exact {
		return cand.Exact - base.Exact
	}
	if cand.JoinsRecalled > base.JoinsRecalled {
		return cand.JoinsRecalled - base.JoinsRecalled
	}
	if cand.Recalled > base.Recalled {
		return cand.Recalled - base.Recalled
	}
	if cand.CitedExact == 0 && base.CitedExact == 0 &&
		cand.Exact == 0 && base.Exact == 0 &&
		cand.JoinsRecalled == 0 && base.JoinsRecalled == 0 &&
		cand.Recalled == 0 && base.Recalled == 0 {
		if cand.DirectExact > base.DirectExact {
			return cand.DirectExact - base.DirectExact
		}
		if cand.AbstainedSafe > base.AbstainedSafe {
			return cand.AbstainedSafe - base.AbstainedSafe
		}
	}
	return 0
}

func collectEditKeys(before State, edits []EditProposal) (State, []string, error) {
	var keys []string
	seen := make(map[string]bool)
	cur := before.Clone()
	for _, e := range edits {
		next, _, err := ApplyEdit(cur, e)
		if err != nil {
			return State{}, nil, err
		}
		ts, err := EditTransitions(cur, e)
		if err != nil {
			return State{}, nil, err
		}
		for _, tr := range ts {
			if !seen[tr.Key] {
				seen[tr.Key] = true
				keys = append(keys, tr.Key)
			}
		}
		cur = next
	}
	return cur, keys, nil
}

func hasNegativeMetric(m EvalMetrics) bool {
	return m.Recalled < 0 || m.JoinsRecalled < 0 || m.Exact < 0 ||
		m.CitedExact < 0 || m.DirectExact < 0 || m.AbstainedSafe < 0 ||
		m.FalseAnswers < 0 || m.LateAnswers < 0 || m.CostTokens < 0
}

func hasMetricExceedingEvaluated(m EvalMetrics) bool {
	return m.Recalled > m.Evaluated || m.JoinsRecalled > m.Evaluated || m.Exact > m.Evaluated ||
		m.CitedExact > m.Evaluated || m.DirectExact > m.Evaluated || m.AbstainedSafe > m.Evaluated ||
		m.FalseAnswers > m.Evaluated || m.LateAnswers > m.Evaluated
}

// Validate evaluates Candidate against Parent and equal-cost Control, enforcing
// net-change verification (canonical after != before), paired panel identity,
// equal positive Evaluated denominators, bounded per-probe counters (0..Evaluated),
// panel/edit reuse limits, oscillation blocking, non-regression, and zero-claim abstention.
func (g *SelectionGate) Validate(req SelectionRequest) SelectionDecision {
	if len(req.Edits) == 0 {
		return abstainDecision("noop_empty_edits")
	}
	action := OpNoop
	for _, e := range req.Edits {
		if e.Op != OpNoop {
			action = e.Op
			break
		}
	}
	if action == OpNoop {
		return abstainDecision("noop")
	}

	beforeRaw, beforeNorm, err := serializeState(req.Before)
	if err != nil {
		return abstainDecision("invalid_state:" + err.Error())
	}
	after, keys, err := collectEditKeys(beforeNorm, req.Edits)
	if err != nil {
		return abstainDecision("invalid_edit:" + err.Error())
	}
	afterRaw, _, err := serializeState(after)
	if err != nil {
		return abstainDecision("invalid_state:" + err.Error())
	}
	if bytes.Equal(afterRaw, beforeRaw) {
		return abstainDecision("noop_unchanged_state")
	}

	parentPID := strings.TrimSpace(req.Parent.PanelID)
	controlPID := strings.TrimSpace(req.Control.PanelID)
	candPID := strings.TrimSpace(req.Candidate.PanelID)
	if parentPID == "" || controlPID == "" || candPID == "" {
		return abstainDecision("missing_panel_id")
	}
	if candPID != parentPID || candPID != controlPID {
		return abstainDecision("unpaired_panel_id")
	}
	if req.Parent.Evaluated <= 0 || req.Control.Evaluated <= 0 || req.Candidate.Evaluated <= 0 {
		return abstainDecision("invalid_evaluated_count")
	}
	if hasNegativeMetric(req.Parent) || hasNegativeMetric(req.Control) || hasNegativeMetric(req.Candidate) {
		return abstainDecision("invalid_negative_metric")
	}
	if req.Candidate.Evaluated != req.Parent.Evaluated || req.Candidate.Evaluated != req.Control.Evaluated {
		return abstainDecision("mismatched_evaluated_count")
	}
	if hasMetricExceedingEvaluated(req.Parent) || hasMetricExceedingEvaluated(req.Control) || hasMetricExceedingEvaluated(req.Candidate) {
		return abstainDecision("invalid_metric_exceeds_evaluated")
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.maxPanelReuse > 0 && g.panelUses[candPID] >= g.maxPanelReuse {
		return abstainDecision("panel_reuse_limit_exceeded")
	}
	g.panelUses[candPID]++

	if g.maxEditReuse > 0 {
		for _, k := range keys {
			if g.keyUses[k] >= g.maxEditReuse {
				return abstainDecision("edit_reuse_limit_exceeded")
			}
		}
	}

	if req.Oscillation != nil {
		if err := req.Oscillation.AllowBatch(beforeNorm, req.Edits); err != nil {
			if errors.Is(err, ErrOscillation) {
				return abstainDecision("oscillation_blocked")
			}
			return abstainDecision("invalid_edit:" + err.Error())
		}
	}

	if reason := regressionReason(req.Candidate, req.Parent, "parent"); reason != "" {
		return abstainDecision(reason)
	}
	gainParent := serviceDelta(req.Candidate, req.Parent)
	if gainParent <= 0 {
		return abstainDecision("no_gain_over_parent")
	}
	if reason := regressionReason(req.Candidate, req.Control, "control"); reason != "" {
		return abstainDecision(reason)
	}
	gainControl := serviceDelta(req.Candidate, req.Control)
	if gainControl <= 0 {
		return abstainDecision("no_gain_over_control")
	}

	if !g.allowHighCost {
		if req.Candidate.CostTokens > req.Control.CostTokens {
			return abstainDecision("cost_exceeds_equal_cost_control")
		}
		if req.Candidate.CostTokens > req.Parent.CostTokens {
			return abstainDecision("cost_exceeds_parent")
		}
	}

	for _, k := range keys {
		g.keyUses[k]++
	}

	return SelectionDecision{
		Accepted:      true,
		Action:        action,
		Edits:         cloneEdits(req.Edits),
		ClaimedGain:   min(gainParent, gainControl),
		GainVsParent:  gainParent,
		GainVsControl: gainControl,
		Reason:        "accepted",
	}
}

// PanelReuseCount returns how many times panelID has been evaluated by this gate.
func (g *SelectionGate) PanelReuseCount(panelID string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.panelUses[strings.TrimSpace(panelID)]
}

// KeyReuseCount returns how many accepted validations have touched canonical key.
func (g *SelectionGate) KeyReuseCount(key string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.keyUses[key]
}

// EvaluateRetrieval scores retrieval coverage of r against probes without
// exposing any probe answers to r.
func EvaluateRetrieval(r *Reader, panelID string, probes []Question, allowedIDs []string, limit int) (EvalMetrics, error) {
	m := EvalMetrics{PanelID: panelID, Evaluated: len(probes)}
	for _, p := range probes {
		hits, err := r.Search(p.Question, allowedIDs, limit)
		if err != nil {
			return EvalMetrics{}, err
		}
		if len(p.Sources) == 0 {
			continue
		}
		hitIDs := make([]string, len(hits))
		for i, h := range hits {
			hitIDs[i] = h.ID
		}
		foundAll := true
		for _, src := range p.Sources {
			if !slices.Contains(hitIDs, src) {
				foundAll = false
				break
			}
		}
		if foundAll {
			m.Recalled++
			if len(p.Sources) == 2 {
				m.JoinsRecalled++
			}
		}
	}
	return m, nil
}
