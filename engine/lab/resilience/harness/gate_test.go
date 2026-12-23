package harness_test

import (
	"testing"

	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
	"github.com/WillBeebe/memoria/engine/links"
)

func TestSelectionGateZeroClaimAbstentionAndReuseLimits(t *testing.T) {
	notes, groups := testNotesAndGroups()
	host, err := harness.NewWaveHost("resilience/gate", notes, groups)
	if err != nil {
		t.Fatal(err)
	}
	before := host.State()
	edits := []harness.EditProposal{{Op: harness.OpAddLink, A: "a1", B: "b1", Confirmed: true}}

	t.Run("accepts_strict_improvement_over_parent_and_control", func(t *testing.T) {
		gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2})
		dec := gate.Validate(harness.SelectionRequest{
			Before: before,
			Edits:  edits,
			Parent: harness.EvalMetrics{
				PanelID: "panel-1", Evaluated: 13, Recalled: 10, JoinsRecalled: 5, Exact: 6, CitedExact: 2, DirectExact: 2, AbstainedSafe: 2, CostTokens: 180,
			},
			Control: harness.EvalMetrics{
				PanelID: "panel-1", Evaluated: 13, Recalled: 11, JoinsRecalled: 6, Exact: 7, CitedExact: 3, DirectExact: 2, AbstainedSafe: 2, CostTokens: 180,
			},
			Candidate: harness.EvalMetrics{
				PanelID: "panel-1", Evaluated: 13, Recalled: 12, JoinsRecalled: 7, Exact: 8, CitedExact: 5, DirectExact: 2, AbstainedSafe: 2, CostTokens: 180,
			},
		})
		if !dec.Accepted || dec.Action != harness.OpAddLink || dec.ClaimedGain != 2 {
			t.Fatalf("expected acceptance with ClaimedGain=2, got %+v", dec)
		}
		// Reusing the same panel-1 must fail with zero-claim abstention.
		reused := gate.Validate(harness.SelectionRequest{
			Before:    before,
			Edits:     edits,
			Parent:    harness.EvalMetrics{PanelID: "panel-1", Evaluated: 13, CitedExact: 1},
			Control:   harness.EvalMetrics{PanelID: "panel-1", Evaluated: 13, CitedExact: 1},
			Candidate: harness.EvalMetrics{PanelID: "panel-1", Evaluated: 13, CitedExact: 5},
		})
		if reused.Accepted || reused.Action != harness.OpNoop || reused.ClaimedGain != 0 || reused.Reason != "panel_reuse_limit_exceeded" {
			t.Fatalf("expected panel reuse rejection with zero-claim, got %+v", reused)
		}
	})

	t.Run("zero_claim_abstention_conditions", func(t *testing.T) {
		parent := harness.EvalMetrics{Evaluated: 13, Recalled: 10, JoinsRecalled: 6, Exact: 7, CitedExact: 4, DirectExact: 2, AbstainedSafe: 2, FalseAnswers: 0, LateAnswers: 0, CostTokens: 180}
		control := harness.EvalMetrics{Evaluated: 13, Recalled: 11, JoinsRecalled: 7, Exact: 7, CitedExact: 5, DirectExact: 2, AbstainedSafe: 2, FalseAnswers: 0, LateAnswers: 0, CostTokens: 180}

		cases := []struct {
			name       string
			edits      []harness.EditProposal
			cand       harness.EvalMetrics
			wantReason string
		}{
			{
				name:       "tie_with_parent_and_control",
				edits:      edits,
				cand:       harness.EvalMetrics{PanelID: "p1", Evaluated: 13, Recalled: 11, JoinsRecalled: 7, Exact: 7, CitedExact: 5, DirectExact: 2, AbstainedSafe: 2, CostTokens: 180},
				wantReason: "no_gain_over_control",
			},
			{
				name:       "tie_with_parent_alone",
				edits:      edits,
				cand:       harness.EvalMetrics{PanelID: "p2", Evaluated: 13, Recalled: 10, JoinsRecalled: 6, Exact: 7, CitedExact: 4, DirectExact: 2, AbstainedSafe: 2, CostTokens: 180},
				wantReason: "no_gain_over_parent",
			},
			{
				name:       "beats_parent_ties_equal_cost_control",
				edits:      edits,
				cand:       harness.EvalMetrics{PanelID: "p3", Evaluated: 13, Recalled: 11, JoinsRecalled: 7, Exact: 7, CitedExact: 5, DirectExact: 2, AbstainedSafe: 2, CostTokens: 180},
				wantReason: "no_gain_over_control",
			},
			{
				name:       "false_answer_regression",
				edits:      edits,
				cand:       harness.EvalMetrics{PanelID: "p4", Evaluated: 13, Recalled: 12, JoinsRecalled: 8, Exact: 9, CitedExact: 7, DirectExact: 2, FalseAnswers: 1, CostTokens: 180},
				wantReason: "false_answer_regression_vs_parent",
			},
			{
				name:       "late_answer_regression",
				edits:      edits,
				cand:       harness.EvalMetrics{PanelID: "p5", Evaluated: 13, Recalled: 12, JoinsRecalled: 8, Exact: 9, CitedExact: 7, DirectExact: 2, LateAnswers: 1, CostTokens: 180},
				wantReason: "late_answer_regression_vs_parent",
			},
			{
				name:       "direct_regression",
				edits:      edits,
				cand:       harness.EvalMetrics{PanelID: "p6", Evaluated: 13, Recalled: 12, JoinsRecalled: 8, Exact: 9, CitedExact: 7, DirectExact: 1, CostTokens: 180},
				wantReason: "direct_regression_vs_parent",
			},
			{
				name:       "cost_budget_exceeded",
				edits:      edits,
				cand:       harness.EvalMetrics{PanelID: "p7", Evaluated: 13, Recalled: 12, JoinsRecalled: 8, Exact: 9, CitedExact: 7, DirectExact: 2, CostTokens: 220},
				wantReason: "cost_exceeds_equal_cost_control",
			},
			{
				name:       "explicit_noop",
				edits:      []harness.EditProposal{{Op: harness.OpNoop}},
				cand:       harness.EvalMetrics{PanelID: "p8", Evaluated: 13},
				wantReason: "noop",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2})
				p := parent
				p.PanelID = tc.cand.PanelID
				c := control
				c.PanelID = tc.cand.PanelID
				dec := gate.Validate(harness.SelectionRequest{
					Before:    before,
					Edits:     tc.edits,
					Parent:    p,
					Control:   c,
					Candidate: tc.cand,
				})
				if dec.Accepted || dec.Action != harness.OpNoop || dec.ClaimedGain != 0 || dec.Reason != tc.wantReason {
					t.Fatalf("%s: got %+v, want abstain with reason=%q", tc.name, dec, tc.wantReason)
				}
			})
		}
	})

	t.Run("paired_panel_and_denominator_enforcement", func(t *testing.T) {
		cases := []struct {
			name       string
			cfg        harness.GateConfig
			parent     harness.EvalMetrics
			control    harness.EvalMetrics
			cand       harness.EvalMetrics
			wantReason string
		}{
			{
				name:       "differing_candidate_panel_and_denominator_rate_drop",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10, CostTokens: 100},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10, CostTokens: 100},
				cand:       harness.EvalMetrics{PanelID: "panel-b", Evaluated: 20, Recalled: 11, CostTokens: 100},
				wantReason: "unpaired_panel_id",
			},
			{
				name:       "differing_control_panel_id",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8},
				control:    harness.EvalMetrics{PanelID: "panel-b", Evaluated: 10, Recalled: 8},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 9},
				wantReason: "unpaired_panel_id",
			},
			{
				name:       "differing_parent_panel_id",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-b", Evaluated: 10, Recalled: 8},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 9},
				wantReason: "unpaired_panel_id",
			},
			{
				name:       "blank_parent_panel_id",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "   ", Evaluated: 10, Recalled: 8},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 9},
				wantReason: "missing_panel_id",
			},
			{
				name:       "blank_control_panel_id",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8},
				control:    harness.EvalMetrics{PanelID: "", Evaluated: 10, Recalled: 8},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 9},
				wantReason: "missing_panel_id",
			},
			{
				name:       "blank_candidate_panel_id",
				cfg:        harness.GateConfig{MaxPanelReuse: -1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8},
				cand:       harness.EvalMetrics{PanelID: "", Evaluated: 10, Recalled: 9},
				wantReason: "missing_panel_id",
			},
			{
				name:       "same_panel_differing_candidate_denominator",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10, CostTokens: 100},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10, CostTokens: 100},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 20, Recalled: 11, CostTokens: 100},
				wantReason: "mismatched_evaluated_count",
			},
			{
				name:       "same_panel_differing_control_denominator",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 12, Recalled: 8},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 9},
				wantReason: "mismatched_evaluated_count",
			},
			{
				name:       "zero_evaluated_count",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 0, CitedExact: 1},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 0, CitedExact: 1},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 0, CitedExact: 3},
				wantReason: "invalid_evaluated_count",
			},
			{
				name:       "negative_evaluated_count",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: -1, CitedExact: 1},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, CitedExact: 1},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, CitedExact: 3},
				wantReason: "invalid_evaluated_count",
			},
			{
				name:       "negative_metric_counter",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: -1},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 5},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 6},
				wantReason: "invalid_negative_metric",
			},
			{
				name:       "uncapped_panel_reuse_still_enforces_paired_panel",
				cfg:        harness.GateConfig{MaxPanelReuse: -1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10},
				cand:       harness.EvalMetrics{PanelID: "panel-b", Evaluated: 20, Recalled: 11},
				wantReason: "unpaired_panel_id",
			},
			{
				name:       "uncapped_panel_reuse_still_enforces_equal_denominator",
				cfg:        harness.GateConfig{MaxPanelReuse: -1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 20, Recalled: 11},
				wantReason: "mismatched_evaluated_count",
			},
			{
				name:       "candidate_recalled_exceeds_evaluated_perfect_baselines",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 11},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
			{
				name:       "parent_recalled_exceeds_evaluated",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 11},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
			{
				name:       "control_cited_exact_exceeds_evaluated",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, CitedExact: 5},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, CitedExact: 11},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, CitedExact: 9},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
			{
				name:       "candidate_joins_recalled_exceeds_evaluated",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, JoinsRecalled: 9},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, JoinsRecalled: 9},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, JoinsRecalled: 11},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
			{
				name:       "candidate_exact_exceeds_evaluated",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Exact: 10},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Exact: 10},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Exact: 11},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
			{
				name:       "candidate_direct_exact_exceeds_evaluated",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, DirectExact: 9},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, DirectExact: 9},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, DirectExact: 11},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
			{
				name:       "candidate_abstained_safe_exceeds_evaluated",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, AbstainedSafe: 9},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, AbstainedSafe: 9},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, AbstainedSafe: 11},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
			{
				name:       "candidate_false_answers_exceeds_evaluated",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 5},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 5},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8, FalseAnswers: 11},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
			{
				name:       "parent_late_answers_exceeds_evaluated",
				cfg:        harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 5, LateAnswers: 11},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 5},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 6},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
			{
				name:       "uncapped_panel_reuse_still_enforces_metric_bounds",
				cfg:        harness.GateConfig{MaxPanelReuse: -1, MaxEditReuse: 2},
				parent:     harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10},
				control:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 10},
				cand:       harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 11},
				wantReason: "invalid_metric_exceeds_evaluated",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gate := harness.NewSelectionGate(tc.cfg)
				dec := gate.Validate(harness.SelectionRequest{
					Before:    before,
					Edits:     edits,
					Parent:    tc.parent,
					Control:   tc.control,
					Candidate: tc.cand,
				})
				if dec.Accepted || dec.Action != harness.OpNoop || dec.ClaimedGain != 0 || dec.Reason != tc.wantReason {
					t.Fatalf("%s: got %+v, want abstain reason=%q", tc.name, dec, tc.wantReason)
				}
				if got := gate.PanelReuseCount("panel-a"); got != 0 {
					t.Fatalf("%s: unpaired/invalid request must not consume panel-a reuse count, got %d", tc.name, got)
				}
				if got := gate.PanelReuseCount("panel-b"); got != 0 {
					t.Fatalf("%s: unpaired/invalid request must not consume panel-b reuse count, got %d", tc.name, got)
				}
				if got := gate.KeyReuseCount(harness.CanonicalEdgeKey("a1", "b1")); got != 0 {
					t.Fatalf("%s: unpaired/invalid request must not consume edit reuse count, got %d", tc.name, got)
				}

				// A subsequent valid paired evaluation on panel-a must still succeed.
				okDec := gate.Validate(harness.SelectionRequest{
					Before:    before,
					Edits:     edits,
					Parent:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 7},
					Control:   harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 8},
					Candidate: harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, Recalled: 9},
				})
				if !okDec.Accepted || okDec.Action != harness.OpAddLink || okDec.ClaimedGain != 1 {
					t.Fatalf("%s: valid paired follow-up should accept with ClaimedGain=1, got %+v", tc.name, okDec)
				}
			})
		}

		// Exact PanelID="p" regression case: after one valid check on "p", an impossible
		// Candidate Recalled=11/10 must abstain with OpNoop, ClaimedGain=0, and leave
		// both PanelReuseCount("p") and KeyReuseCount unchanged at 1.
		t.Run("per_probe_exceeding_evaluated_preserves_nonzero_reuse_counts", func(t *testing.T) {
			gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 2, MaxEditReuse: 2})
			first := gate.Validate(harness.SelectionRequest{
				Before:    before,
				Edits:     edits,
				Parent:    harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 7},
				Control:   harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 8},
				Candidate: harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 9},
			})
			if !first.Accepted || first.ClaimedGain != 1 {
				t.Fatalf("initial paired validation failed: %+v", first)
			}
			edgeKey := harness.CanonicalEdgeKey("a1", "b1")
			if gate.PanelReuseCount("p") != 1 || gate.KeyReuseCount(edgeKey) != 1 {
				t.Fatalf("unexpected initial reuse counts: panel=%d key=%d", gate.PanelReuseCount("p"), gate.KeyReuseCount(edgeKey))
			}

			bogus := gate.Validate(harness.SelectionRequest{
				Before:    before,
				Edits:     edits,
				Parent:    harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 10},
				Control:   harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 10},
				Candidate: harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 11},
			})
			if bogus.Accepted || bogus.Action != harness.OpNoop || bogus.ClaimedGain != 0 || bogus.Reason != "invalid_metric_exceeds_evaluated" {
				t.Fatalf("expected zero-claim rejection for Recalled=11/10, got %+v", bogus)
			}
			if got := gate.PanelReuseCount("p"); got != 1 {
				t.Fatalf("PanelReuseCount(p) = %d, want unchanged 1", got)
			}
			if got := gate.KeyReuseCount(edgeKey); got != 1 {
				t.Fatalf("KeyReuseCount(%s) = %d, want unchanged 1", edgeKey, got)
			}
		})
	})

	t.Run("edit_reuse_limit_and_oscillation_gate", func(t *testing.T) {
		gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 1})
		req := harness.SelectionRequest{
			Before:    before,
			Edits:     edits,
			Parent:    harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, CitedExact: 1},
			Control:   harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, CitedExact: 1},
			Candidate: harness.EvalMetrics{PanelID: "panel-a", Evaluated: 10, CitedExact: 3},
		}
		if dec := gate.Validate(req); !dec.Accepted {
			t.Fatalf("first validation should accept: %+v", dec)
		}
		req.Parent.PanelID = "panel-b"
		req.Control.PanelID = "panel-b"
		req.Candidate.PanelID = "panel-b"
		if dec := gate.Validate(req); dec.Accepted || dec.Action != harness.OpNoop || dec.ClaimedGain != 0 || dec.Reason != "edit_reuse_limit_exceeded" {
			t.Fatalf("expected edit reuse limit abstention, got %+v", dec)
		}

		// Oscillation block inside SelectionGate.
		osc := harness.NewOscillationTracker(1)
		_ = osc.CheckAndRecord(before, edits[0])
		st1, _, _ := harness.ApplyEdit(before, edits[0])
		del := harness.EditProposal{Op: harness.OpDeleteLink, A: "a1", B: "b1"}
		_ = osc.CheckAndRecord(st1, del)
		st2, _, _ := harness.ApplyEdit(st1, del)

		gate2 := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 5})
		dec := gate2.Validate(harness.SelectionRequest{
			Before:      st2,
			Edits:       edits,
			Parent:      harness.EvalMetrics{PanelID: "panel-osc", Evaluated: 10, CitedExact: 1},
			Control:     harness.EvalMetrics{PanelID: "panel-osc", Evaluated: 10, CitedExact: 1},
			Candidate:   harness.EvalMetrics{PanelID: "panel-osc", Evaluated: 10, CitedExact: 4},
			Oscillation: osc,
		})
		if dec.Accepted || dec.Action != harness.OpNoop || dec.ClaimedGain != 0 || dec.Reason != "oscillation_blocked" {
			t.Fatalf("expected oscillation_blocked zero-claim abstention, got %+v", dec)
		}

		// Compound batch touching the same canonical key twice counts once per validation,
		// and a leading OpNoop resolves Action to the first non-noop edit.
		gate3 := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 1})
		compound := []harness.EditProposal{
			{Op: harness.OpNoop},
			{Op: harness.OpAddLink, A: "a1", B: "b1"},
			{Op: harness.OpRedirectLink, Anchor: "a1", From: "b1", To: "b2"},
		}
		dec3 := gate3.Validate(harness.SelectionRequest{
			Before:    before,
			Edits:     compound,
			Parent:    harness.EvalMetrics{PanelID: "panel-compound", Evaluated: 10, CitedExact: 1},
			Control:   harness.EvalMetrics{PanelID: "panel-compound", Evaluated: 10, CitedExact: 1},
			Candidate: harness.EvalMetrics{PanelID: "panel-compound", Evaluated: 10, CitedExact: 3},
		})
		if !dec3.Accepted || dec3.Action != harness.OpAddLink {
			t.Fatalf("expected compound validation to accept with Action=OpAddLink: %+v", dec3)
		}
		if got := gate3.KeyReuseCount(harness.CanonicalEdgeKey("a1", "b1")); got != 1 {
			t.Fatalf("KeyReuseCount = %d, want 1", got)
		}
	})

	t.Run("zero_cost_baseline_budgets", func(t *testing.T) {
		edgeKey := harness.CanonicalEdgeKey("a1", "b1")
		cases := []struct {
			name         string
			cfg          harness.GateConfig
			parent       harness.EvalMetrics
			control      harness.EvalMetrics
			cand         harness.EvalMetrics
			wantAccepted bool
			wantAction   harness.EditOp
			wantGain     int
			wantReason   string
			wantKeyUses  int
		}{
			{
				name:         "zero_cost_parent_and_control_rejects_nonzero_candidate",
				cfg:          harness.GateConfig{},
				parent:       harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 0},
				control:      harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 0},
				cand:         harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 6, CostTokens: 100},
				wantAccepted: false,
				wantAction:   harness.OpNoop,
				wantGain:     0,
				wantReason:   "cost_exceeds_equal_cost_control",
				wantKeyUses:  0,
			},
			{
				name:         "zero_cost_parent_rejects_nonzero_candidate_matching_control",
				cfg:          harness.GateConfig{},
				parent:       harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 0},
				control:      harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 100},
				cand:         harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 6, CostTokens: 100},
				wantAccepted: false,
				wantAction:   harness.OpNoop,
				wantGain:     0,
				wantReason:   "cost_exceeds_parent",
				wantKeyUses:  0,
			},
			{
				name:         "zero_cost_control_rejects_nonzero_candidate_matching_parent",
				cfg:          harness.GateConfig{},
				parent:       harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 100},
				control:      harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 0},
				cand:         harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 6, CostTokens: 100},
				wantAccepted: false,
				wantAction:   harness.OpNoop,
				wantGain:     0,
				wantReason:   "cost_exceeds_equal_cost_control",
				wantKeyUses:  0,
			},
			{
				name:         "equal_zero_cost_across_all_arms_accepts",
				cfg:          harness.GateConfig{},
				parent:       harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 0},
				control:      harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 0},
				cand:         harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 6, CostTokens: 0},
				wantAccepted: true,
				wantAction:   harness.OpAddLink,
				wantGain:     1,
				wantReason:   "accepted",
				wantKeyUses:  1,
			},
			{
				name:         "allow_higher_cost_permits_zero_cost_baselines",
				cfg:          harness.GateConfig{AllowHigherCost: true},
				parent:       harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 0},
				control:      harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CostTokens: 0},
				cand:         harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 6, CostTokens: 100},
				wantAccepted: true,
				wantAction:   harness.OpAddLink,
				wantGain:     1,
				wantReason:   "accepted",
				wantKeyUses:  1,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gate := harness.NewSelectionGate(tc.cfg)
				dec := gate.Validate(harness.SelectionRequest{
					Before:    before,
					Edits:     edits,
					Parent:    tc.parent,
					Control:   tc.control,
					Candidate: tc.cand,
				})
				if dec.Accepted != tc.wantAccepted || dec.Action != tc.wantAction || dec.ClaimedGain != tc.wantGain || dec.Reason != tc.wantReason {
					t.Fatalf("%s: got %+v, want accepted=%v action=%s gain=%d reason=%q",
						tc.name, dec, tc.wantAccepted, tc.wantAction, tc.wantGain, tc.wantReason)
				}
				if got := gate.KeyReuseCount(edgeKey); got != tc.wantKeyUses {
					t.Fatalf("%s: KeyReuseCount(%s) = %d, want %d", tc.name, edgeKey, got, tc.wantKeyUses)
				}
			})
		}
	})
}

func TestSelectionGateRejectsCancellingNetNoopBatch(t *testing.T) {
	notes, groups := testNotesAndGroups()
	host, err := harness.NewWaveHost("resilience/gate-cancel", notes, groups)
	if err != nil {
		t.Fatal(err)
	}
	before := host.State()
	edgeKey := harness.CanonicalEdgeKey("a1", "b1")

	t.Run("cancelling_add_then_delete_link", func(t *testing.T) {
		gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2})
		cancelling := []harness.EditProposal{
			{Op: harness.OpAddLink, A: "a1", B: "b1"},
			{Op: harness.OpDeleteLink, A: "a1", B: "b1"},
		}
		dec := gate.Validate(harness.SelectionRequest{
			Before:    before,
			Edits:     cancelling,
			Parent:    harness.EvalMetrics{PanelID: "panel-cancel", Evaluated: 10, Recalled: 5, CitedExact: 2, CostTokens: 100},
			Control:   harness.EvalMetrics{PanelID: "panel-cancel", Evaluated: 10, Recalled: 6, CitedExact: 3, CostTokens: 100},
			Candidate: harness.EvalMetrics{PanelID: "panel-cancel", Evaluated: 10, Recalled: 9, CitedExact: 6, CostTokens: 100},
		})
		if dec.Accepted || dec.Action != harness.OpNoop || dec.ClaimedGain != 0 ||
			dec.GainVsParent != 0 || dec.GainVsControl != 0 || dec.Reason != "noop_unchanged_state" {
			t.Fatalf("expected net-noop rejection with OpNoop/ClaimedGain=0, got %+v", dec)
		}
		if got := gate.PanelReuseCount("panel-cancel"); got != 0 {
			t.Fatalf("PanelReuseCount(panel-cancel) = %d, want 0 (unchanged)", got)
		}
		if got := gate.KeyReuseCount(edgeKey); got != 0 {
			t.Fatalf("KeyReuseCount(%s) = %d, want 0 (unchanged)", edgeKey, got)
		}

		// Panel reuse was not consumed, so a subsequent genuine edit on the same panel succeeds.
		followUp := gate.Validate(harness.SelectionRequest{
			Before:    before,
			Edits:     []harness.EditProposal{{Op: harness.OpAddLink, A: "a1", B: "b1", Confirmed: true}},
			Parent:    harness.EvalMetrics{PanelID: "panel-cancel", Evaluated: 10, Recalled: 5, CitedExact: 2, CostTokens: 100},
			Control:   harness.EvalMetrics{PanelID: "panel-cancel", Evaluated: 10, Recalled: 6, CitedExact: 3, CostTokens: 100},
			Candidate: harness.EvalMetrics{PanelID: "panel-cancel", Evaluated: 10, Recalled: 9, CitedExact: 6, CostTokens: 100},
		})
		if !followUp.Accepted || followUp.Action != harness.OpAddLink || followUp.ClaimedGain != 3 {
			t.Fatalf("expected follow-up non-noop validation to accept with ClaimedGain=3, got %+v", followUp)
		}
		if got := gate.PanelReuseCount("panel-cancel"); got != 1 {
			t.Fatalf("PanelReuseCount(panel-cancel) = %d, want 1", got)
		}
		if got := gate.KeyReuseCount(edgeKey); got != 1 {
			t.Fatalf("KeyReuseCount(%s) = %d, want 1", edgeKey, got)
		}
	})

	t.Run("cancelling_variants_preserve_nonzero_panel_reuse", func(t *testing.T) {
		gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 2, MaxEditReuse: 3})
		first := gate.Validate(harness.SelectionRequest{
			Before:    before,
			Edits:     []harness.EditProposal{{Op: harness.OpAddLink, A: "a2", B: "b2"}},
			Parent:    harness.EvalMetrics{PanelID: "panel-2", Evaluated: 10, Recalled: 5},
			Control:   harness.EvalMetrics{PanelID: "panel-2", Evaluated: 10, Recalled: 6},
			Candidate: harness.EvalMetrics{PanelID: "panel-2", Evaluated: 10, Recalled: 8},
		})
		if !first.Accepted || first.ClaimedGain != 2 {
			t.Fatalf("initial validation failed: %+v", first)
		}

		uncanonicalBefore := before.Clone()
		uncanonicalBefore.Schema = ""
		uncanonicalBefore.Links = []harness.Link{{Edge: links.Edge{A: "b1", B: "a1"}}}

		cases := []struct {
			name   string
			before harness.State
			edits  []harness.EditProposal
		}{
			{
				name:   "leading_noop_and_reversed_delete",
				before: before,
				edits: []harness.EditProposal{
					{Op: harness.OpNoop},
					{Op: harness.OpAddLink, A: "a1", B: "b1"},
					{Op: harness.OpDeleteLink, A: "b1", B: "a1"},
				},
			},
			{
				name:   "ttl_round_trip",
				before: before,
				edits: []harness.EditProposal{
					{Op: harness.OpSetStaleTTL, StaleTTL: 24},
					{Op: harness.OpSetStaleTTL, StaleTTL: before.StaleTTL},
				},
			},
			{
				name:   "uncanonical_before_delete_and_identical_readd",
				before: uncanonicalBefore,
				edits: []harness.EditProposal{
					{Op: harness.OpDeleteLink, A: "a1", B: "b1"},
					{Op: harness.OpAddLink, A: "a1", B: "b1"},
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dec := gate.Validate(harness.SelectionRequest{
					Before:    tc.before,
					Edits:     tc.edits,
					Parent:    harness.EvalMetrics{PanelID: "panel-2", Evaluated: 10, Recalled: 5},
					Control:   harness.EvalMetrics{PanelID: "panel-2", Evaluated: 10, Recalled: 6},
					Candidate: harness.EvalMetrics{PanelID: "panel-2", Evaluated: 10, Recalled: 9},
				})
				if dec.Accepted || dec.Action != harness.OpNoop || dec.ClaimedGain != 0 || dec.Reason != "noop_unchanged_state" {
					t.Fatalf("%s: expected noop_unchanged_state, got %+v", tc.name, dec)
				}
				if got := gate.PanelReuseCount("panel-2"); got != 1 {
					t.Fatalf("%s: PanelReuseCount(panel-2) = %d, want unchanged 1", tc.name, got)
				}
				if got := gate.KeyReuseCount(edgeKey); got != 0 {
					t.Fatalf("%s: KeyReuseCount(%s) = %d, want 0", tc.name, edgeKey, got)
				}
			})
		}

		second := gate.Validate(harness.SelectionRequest{
			Before:    before,
			Edits:     []harness.EditProposal{{Op: harness.OpAddLink, A: "a3", B: "b3"}},
			Parent:    harness.EvalMetrics{PanelID: "panel-2", Evaluated: 10, Recalled: 5},
			Control:   harness.EvalMetrics{PanelID: "panel-2", Evaluated: 10, Recalled: 6},
			Candidate: harness.EvalMetrics{PanelID: "panel-2", Evaluated: 10, Recalled: 9},
		})
		if !second.Accepted || second.ClaimedGain != 3 || gate.PanelReuseCount("panel-2") != 2 {
			t.Fatalf("expected second genuine edit on panel-2 to accept (reuse=2), got dec=%+v reuse=%d",
				second, gate.PanelReuseCount("panel-2"))
		}
	})

	t.Run("nearest_exceptions_net_state_changed_accepts", func(t *testing.T) {
		gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2})
		withUnconfirmed := before.Clone()
		withUnconfirmed.Links = []harness.Link{{Edge: links.Edge{A: "a1", B: "b1"}, Confirmed: false}}

		// Same edge key, but Confirmed changed from false -> true: canonical state changed.
		decMeta := gate.Validate(harness.SelectionRequest{
			Before: withUnconfirmed,
			Edits: []harness.EditProposal{
				{Op: harness.OpDeleteLink, A: "a1", B: "b1"},
				{Op: harness.OpAddLink, A: "a1", B: "b1", Confirmed: true},
			},
			Parent:    harness.EvalMetrics{PanelID: "panel-meta", Evaluated: 10, CitedExact: 2},
			Control:   harness.EvalMetrics{PanelID: "panel-meta", Evaluated: 10, CitedExact: 3},
			Candidate: harness.EvalMetrics{PanelID: "panel-meta", Evaluated: 10, CitedExact: 5},
		})
		if !decMeta.Accepted || decMeta.Action != harness.OpDeleteLink || decMeta.ClaimedGain != 2 {
			t.Fatalf("expected metadata-changing delete+add to accept, got %+v", decMeta)
		}
		if got := gate.PanelReuseCount("panel-meta"); got != 1 {
			t.Fatalf("PanelReuseCount(panel-meta) = %d, want 1", got)
		}
		if got := gate.KeyReuseCount(edgeKey); got != 1 {
			t.Fatalf("KeyReuseCount(%s) = %d, want 1", edgeKey, got)
		}

		// Cancelling pair combined with another genuine edit: net state changed.
		decPartial := gate.Validate(harness.SelectionRequest{
			Before: before,
			Edits: []harness.EditProposal{
				{Op: harness.OpAddLink, A: "a1", B: "b1"},
				{Op: harness.OpDeleteLink, A: "a1", B: "b1"},
				{Op: harness.OpAddLink, A: "a2", B: "b2"},
			},
			Parent:    harness.EvalMetrics{PanelID: "panel-partial", Evaluated: 10, CitedExact: 2},
			Control:   harness.EvalMetrics{PanelID: "panel-partial", Evaluated: 10, CitedExact: 3},
			Candidate: harness.EvalMetrics{PanelID: "panel-partial", Evaluated: 10, CitedExact: 5},
		})
		if !decPartial.Accepted || decPartial.Action != harness.OpAddLink || decPartial.ClaimedGain != 2 {
			t.Fatalf("expected batch with net add_link(a2,b2) to accept, got %+v", decPartial)
		}
	})
}

func TestSelectionGateUncanonicalBeforeWithOscillationTracker(t *testing.T) {
	notes, groups := testNotesAndGroups()
	host, err := harness.NewWaveHost("resilience/gate-uncanon-osc", notes, groups)
	if err != nil {
		t.Fatal(err)
	}
	base := host.State()

	t.Run("uncanonical_reversed_link_delete_accepts_with_oscillation_tracker", func(t *testing.T) {
		uncanonicalBefore := base.Clone()
		uncanonicalBefore.Schema = ""
		uncanonicalBefore.Links = []harness.Link{{Edge: links.Edge{A: "b1", B: "a1"}}}

		gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2})
		osc := harness.NewOscillationTracker(1)
		dec := gate.Validate(harness.SelectionRequest{
			Before:      uncanonicalBefore,
			Edits:       []harness.EditProposal{{Op: harness.OpDeleteLink, A: "a1", B: "b1"}},
			Parent:      harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 5, CitedExact: 2, CostTokens: 100},
			Control:     harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 6, CitedExact: 3, CostTokens: 100},
			Candidate:   harness.EvalMetrics{PanelID: "p", Evaluated: 10, Recalled: 8, CitedExact: 5, CostTokens: 100},
			Oscillation: osc,
		})
		if !dec.Accepted || dec.Action != harness.OpDeleteLink || dec.ClaimedGain != 2 || dec.Reason != "accepted" {
			t.Fatalf("expected acceptance for OpDeleteLink on uncanonicalBefore with OscillationTracker, got %+v", dec)
		}
		if got := gate.PanelReuseCount("p"); got != 1 {
			t.Fatalf("PanelReuseCount(p) = %d, want 1", got)
		}
		if got := gate.KeyReuseCount(harness.CanonicalEdgeKey("a1", "b1")); got != 1 {
			t.Fatalf("KeyReuseCount = %d, want 1", got)
		}
	})

	t.Run("uncanonical_blank_kind_check_drop_accepts_with_oscillation_tracker", func(t *testing.T) {
		uncanonicalBefore := base.Clone()
		uncanonicalBefore.Schema = ""
		uncanonicalBefore.Checks = []harness.CheckRoute{{Source: "red", Target: "blue", Kind: ""}}

		gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2})
		osc := harness.NewOscillationTracker(1)
		dec := gate.Validate(harness.SelectionRequest{
			Before:      uncanonicalBefore,
			Edits:       []harness.EditProposal{{Op: harness.OpDropCheck, Source: "red", Target: "blue"}},
			Parent:      harness.EvalMetrics{PanelID: "p-check", Evaluated: 10, CitedExact: 2, CostTokens: 100},
			Control:     harness.EvalMetrics{PanelID: "p-check", Evaluated: 10, CitedExact: 3, CostTokens: 100},
			Candidate:   harness.EvalMetrics{PanelID: "p-check", Evaluated: 10, CitedExact: 5, CostTokens: 100},
			Oscillation: osc,
		})
		if !dec.Accepted || dec.Action != harness.OpDropCheck || dec.ClaimedGain != 2 || dec.Reason != "accepted" {
			t.Fatalf("expected acceptance for OpDropCheck on uncanonicalBefore with OscillationTracker, got %+v", dec)
		}
		if got := gate.PanelReuseCount("p-check"); got != 1 {
			t.Fatalf("PanelReuseCount(p-check) = %d, want 1", got)
		}
		if got := gate.KeyReuseCount(harness.CanonicalCheckKey("", "red", "blue")); got != 1 {
			t.Fatalf("KeyReuseCount = %d, want 1", got)
		}
	})

	t.Run("uncanonical_before_still_blocks_true_oscillation", func(t *testing.T) {
		add := harness.EditProposal{Op: harness.OpAddLink, A: "a1", B: "b1"}
		del := harness.EditProposal{Op: harness.OpDeleteLink, A: "a1", B: "b1"}
		stWithLink, _, err := harness.ApplyEdit(base, add)
		if err != nil {
			t.Fatal(err)
		}
		osc := harness.NewOscillationTracker(1)
		if err := osc.CheckAndRecord(stWithLink, del); err != nil {
			t.Fatal(err)
		}
		stWithoutLink, _, err := harness.ApplyEdit(stWithLink, del)
		if err != nil {
			t.Fatal(err)
		}
		if err := osc.CheckAndRecord(stWithoutLink, add); err != nil {
			t.Fatal(err)
		}

		uncanonicalBefore := base.Clone()
		uncanonicalBefore.Schema = ""
		uncanonicalBefore.Links = []harness.Link{{Edge: links.Edge{A: "b1", B: "a1"}}}

		gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 5})
		dec := gate.Validate(harness.SelectionRequest{
			Before:      uncanonicalBefore,
			Edits:       []harness.EditProposal{del},
			Parent:      harness.EvalMetrics{PanelID: "p-osc", Evaluated: 10, CitedExact: 1},
			Control:     harness.EvalMetrics{PanelID: "p-osc", Evaluated: 10, CitedExact: 1},
			Candidate:   harness.EvalMetrics{PanelID: "p-osc", Evaluated: 10, CitedExact: 4},
			Oscillation: osc,
		})
		if dec.Accepted || dec.Action != harness.OpNoop || dec.ClaimedGain != 0 || dec.Reason != "oscillation_blocked" {
			t.Fatalf("expected oscillation_blocked zero-claim abstention on uncanonicalBefore, got %+v", dec)
		}
		if rev := osc.Reversals(harness.CanonicalEdgeKey("a1", "b1")); rev != 1 {
			t.Fatalf("expected reversal count 1 (unchanged), got %d", rev)
		}
	})
}
