package harness_test

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
	"github.com/WillBeebe/memoria/engine/links"
)

func baseState(t *testing.T) harness.State {
	t.Helper()
	notes, groups := testNotesAndGroups()
	h, err := harness.NewWaveHost("resilience/edits", notes, groups,
		harness.WithInitialLinks([]harness.Link{
			{Edge: links.Edge{A: "a1", B: "b1", Term: "River Amber", Kind: "phrase", DF: 2}, Confirmed: true},
		}),
		harness.WithInitialChecks([]harness.CheckRoute{
			{Source: "red", Target: "blue", Kind: "probe", TTL: 6},
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return h.State()
}

func TestAllReversibleEditsRoundTrip(t *testing.T) {
	before := baseState(t)

	cases := []struct {
		name string
		prop harness.EditProposal
	}{
		{
			name: "noop",
			prop: harness.EditProposal{Op: harness.OpNoop, Reason: "no change"},
		},
		{
			name: "add_link",
			prop: harness.EditProposal{Op: harness.OpAddLink, A: "b2", B: "a2", Term: "Quartz Violet", Kind: "phrase", DF: 2, Confirmed: true, Boost: true},
		},
		{
			name: "delete_link",
			prop: harness.EditProposal{Op: harness.OpDeleteLink, A: "b1", B: "a1"},
		},
		{
			name: "redirect_link",
			prop: harness.EditProposal{Op: harness.OpRedirectLink, Anchor: "a1", From: "b1", To: "b2"},
		},
		{
			name: "redirect_link_with_ttl_and_term_from_zero",
			prop: harness.EditProposal{Op: harness.OpRedirectLink, Anchor: "a1", From: "b1", To: "b2", Term: "Charter", TTL: 15},
		},
		{
			name: "redirect_link_clear_term",
			prop: harness.EditProposal{Op: harness.OpRedirectLink, Anchor: "a1", From: "b1", To: "b2", ClearTerm: true},
		},
		{
			name: "split_confused",
			prop: harness.EditProposal{Op: harness.OpSplitConfused, SourceRoom: "red", TargetRoom: "red-split", MoveIDs: []string{"b1"}},
		},
		{
			name: "set_stale_ttl",
			prop: harness.EditProposal{Op: harness.OpSetStaleTTL, StaleTTL: 36},
		},
		{
			name: "invite_check",
			prop: harness.EditProposal{Op: harness.OpInviteCheck, Source: "blue", Target: "green", CheckKind: "probe", CheckTTL: 8},
		},
		{
			name: "drop_check",
			prop: harness.EditProposal{Op: harness.OpDropCheck, Source: "red", Target: "blue", CheckKind: "probe"},
		},
		{
			name: "redirect_check",
			prop: harness.EditProposal{Op: harness.OpRedirectCheck, Source: "red", From: "blue", To: "green", CheckKind: "probe", CheckTTL: 9},
		},
		{
			name: "redirect_check_clear_ttl",
			prop: harness.EditProposal{Op: harness.OpRedirectCheck, Source: "red", From: "blue", To: "green", CheckKind: "probe", ClearTTL: true},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			next, inv, err := harness.ApplyEdit(before, tc.prop)
			if err != nil {
				t.Fatalf("ApplyEdit(%s) failed: %v", tc.name, err)
			}
			if tc.prop.Op != harness.OpNoop && reflect.DeepEqual(next, before) {
				t.Fatalf("%s produced identical state", tc.name)
			}
			restored, _, err := harness.ApplyEdit(next, inv)
			if err != nil {
				t.Fatalf("ApplyEdit(inverse of %s) failed: %v (inv=%+v)", tc.name, err, inv)
			}
			if !reflect.DeepEqual(restored, before) {
				t.Fatalf("%s round-trip failed:\ngot:  %+v\nwant: %+v", tc.name, restored, before)
			}
		})
	}

	// Batch atomicity check: failure on second edit rejects whole batch.
	if _, _, err := harness.ApplyEdits(before, []harness.EditProposal{
		{Op: harness.OpSetStaleTTL, StaleTTL: 40},
		{Op: harness.OpDeleteLink, A: "a3", B: "b3"}, // missing link
	}); !errors.Is(err, harness.ErrInvalidEdit) {
		t.Fatalf("expected ErrInvalidEdit on partial batch failure, got %v", err)
	}

	// Zero-TTL and empty-Term redirects must also round-trip back to zero/empty.
	zeroMeta, _, err := harness.ApplyEdits(before, []harness.EditProposal{
		{Op: harness.OpAddLink, A: "a2", B: "b2"},
		{Op: harness.OpInviteCheck, Source: "green", Target: "blue", CheckKind: "probe"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, prop := range []harness.EditProposal{
		{Op: harness.OpRedirectLink, Anchor: "a2", From: "b2", To: "b3", Term: "New Term", TTL: 14},
		{Op: harness.OpRedirectCheck, Source: "green", From: "blue", To: "red", CheckKind: "probe", CheckTTL: 11},
	} {
		next, inv, err := harness.ApplyEdit(zeroMeta, prop)
		if err != nil {
			t.Fatalf("ApplyEdit(%+v): %v", prop, err)
		}
		restored, _, err := harness.ApplyEdit(next, inv)
		if err != nil {
			t.Fatalf("ApplyEdit(inverse %+v): %v", inv, err)
		}
		if !reflect.DeepEqual(restored, zeroMeta) {
			t.Fatalf("zero-metadata redirect round-trip mismatch:\ngot:  %+v\nwant: %+v", restored, zeroMeta)
		}
	}

	// Invalid edits rejected cleanly.
	for _, bad := range []harness.EditProposal{
		{Op: harness.OpAddLink, A: "a1", B: "a1"},
		{Op: harness.OpAddLink, A: "a1", B: "unknown"},
		{Op: harness.OpAddLink, A: "a1", B: "b1"},
		{Op: harness.OpDeleteLink, A: "a3", B: "b3"},
		{Op: harness.OpRedirectLink, Anchor: "a1", From: "b2", To: "b3"},
		{Op: harness.OpRedirectLink, Anchor: "a1", From: "b1", To: "b2", TTL: -1},
		{Op: harness.OpRedirectLink, Anchor: "a1", From: "b1", To: "b2", TTL: 5, ClearTTL: true},
		{Op: harness.OpRedirectLink, Anchor: "a1", From: "b1", To: "b2", Term: "x", ClearTerm: true},
		{Op: harness.OpSplitConfused, SourceRoom: "red", TargetRoom: "red-new", MoveIDs: []string{"a1", "b1"}},
		{Op: harness.OpSplitConfused, SourceRoom: "red", TargetRoom: "BAD", MoveIDs: []string{"a1"}},
		{Op: harness.OpSetStaleTTL, StaleTTL: 0},
		{Op: harness.OpSetStaleTTL, StaleTTL: harness.DefaultStaleTTL},
		{Op: harness.OpInviteCheck, Source: "red", Target: "blue"},
		{Op: harness.OpDropCheck, Source: "green", Target: "red"},
		{Op: harness.OpRedirectCheck, Source: "red", From: "green", To: "blue"},
		{Op: harness.OpRedirectCheck, Source: "red", From: "blue", To: "green", CheckTTL: -1},
		{Op: harness.OpRedirectCheck, Source: "red", From: "blue", To: "green", CheckTTL: 5, ClearTTL: true},
		{Op: harness.EditOp("unknown")},
	} {
		if _, _, err := harness.ApplyEdit(before, bad); !errors.Is(err, harness.ErrInvalidEdit) {
			t.Fatalf("accepted invalid edit %+v: err=%v", bad, err)
		}
	}
}

func TestOscillationTrackerBlocksRepeatedReversals(t *testing.T) {
	t.Run("link_add_delete_add", func(t *testing.T) {
		st := baseState(t)
		tr := harness.NewOscillationTracker(1)

		add := harness.EditProposal{Op: harness.OpAddLink, A: "a2", B: "b2"}
		del := harness.EditProposal{Op: harness.OpDeleteLink, A: "b2", B: "a2"} // reversed endpoint order!

		if err := tr.CheckAndRecord(st, add); err != nil {
			t.Fatal(err)
		}
		st1, _, err := harness.ApplyEdit(st, add)
		if err != nil {
			t.Fatal(err)
		}
		// 1st reversal allowed.
		if err := tr.CheckAndRecord(st1, del); err != nil {
			t.Fatalf("first reversal should be allowed: %v", err)
		}
		st2, _, err := harness.ApplyEdit(st1, del)
		if err != nil {
			t.Fatal(err)
		}
		// 2nd reversal on canonical key blocked.
		if err := tr.Allow(st2, add); !errors.Is(err, harness.ErrOscillation) {
			t.Fatalf("expected ErrOscillation on repeated reversal, got %v", err)
		}
		if err := tr.CheckAndRecord(st2, add); !errors.Is(err, harness.ErrOscillation) {
			t.Fatalf("expected ErrOscillation in CheckAndRecord, got %v", err)
		}
		if rev := tr.Reversals(harness.CanonicalEdgeKey("a2", "b2")); rev != 1 {
			t.Fatalf("expected reversal count 1 (blocked edit must not mutate tracker), got %d", rev)
		}
	})

	t.Run("redirect_link_flip_flop", func(t *testing.T) {
		st := baseState(t)
		tr := harness.NewOscillationTracker(1)

		r1 := harness.EditProposal{Op: harness.OpRedirectLink, Anchor: "a1", From: "b1", To: "b2"}
		r2 := harness.EditProposal{Op: harness.OpRedirectLink, Anchor: "a1", From: "b2", To: "b1"}
		if err := tr.CheckAndRecord(st, r1); err != nil {
			t.Fatal(err)
		}
		st1, _, _ := harness.ApplyEdit(st, r1)
		if err := tr.CheckAndRecord(st1, r2); err != nil {
			t.Fatal(err)
		}
		st2, _, _ := harness.ApplyEdit(st1, r2)
		if err := tr.CheckAndRecord(st2, r1); !errors.Is(err, harness.ErrOscillation) {
			t.Fatalf("expected ErrOscillation on redirect flip-flop, got %v", err)
		}
	})

	t.Run("check_invite_drop_redirect", func(t *testing.T) {
		st := baseState(t)
		tr := harness.NewOscillationTracker(1)

		inv := harness.EditProposal{Op: harness.OpInviteCheck, Source: "blue", Target: "green"}
		drop := harness.EditProposal{Op: harness.OpDropCheck, Source: "blue", Target: "green"}
		if err := tr.CheckAndRecord(st, inv); err != nil {
			t.Fatal(err)
		}
		st1, _, _ := harness.ApplyEdit(st, inv)
		if err := tr.CheckAndRecord(st1, drop); err != nil {
			t.Fatal(err)
		}
		st2, _, _ := harness.ApplyEdit(st1, drop)
		if err := tr.CheckAndRecord(st2, inv); !errors.Is(err, harness.ErrOscillation) {
			t.Fatalf("expected ErrOscillation on check invite/drop cycle, got %v", err)
		}

		rc1 := harness.EditProposal{Op: harness.OpRedirectCheck, Source: "red", From: "blue", To: "green"}
		rc2 := harness.EditProposal{Op: harness.OpRedirectCheck, Source: "red", From: "green", To: "blue"}
		if err := tr.CheckAndRecord(st, rc1); err != nil {
			t.Fatal(err)
		}
		rcSt1, _, _ := harness.ApplyEdit(st, rc1)
		if err := tr.CheckAndRecord(rcSt1, rc2); err != nil {
			t.Fatal(err)
		}
		rcSt2, _, _ := harness.ApplyEdit(rcSt1, rc2)
		if err := tr.CheckAndRecord(rcSt2, rc1); !errors.Is(err, harness.ErrOscillation) {
			t.Fatalf("expected ErrOscillation on redirect_check cycle, got %v", err)
		}
	})

	t.Run("split_confused_even_with_renamed_room", func(t *testing.T) {
		st := baseState(t)
		tr := harness.NewOscillationTracker(1)

		s1 := harness.EditProposal{Op: harness.OpSplitConfused, SourceRoom: "red", TargetRoom: "red-split", MoveIDs: []string{"b1"}}
		m1 := harness.EditProposal{Op: harness.OpSplitConfused, SourceRoom: "red-split", TargetRoom: "red", MoveIDs: []string{"b1"}}
		s2 := harness.EditProposal{Op: harness.OpSplitConfused, SourceRoom: "red", TargetRoom: "red-renamed", MoveIDs: []string{"b1"}}

		if err := tr.CheckAndRecord(st, s1); err != nil {
			t.Fatal(err)
		}
		st1, _, _ := harness.ApplyEdit(st, s1)
		if err := tr.CheckAndRecord(st1, m1); err != nil {
			t.Fatal(err)
		}
		st2, _, _ := harness.ApplyEdit(st1, m1)
		if err := tr.CheckAndRecord(st2, s2); !errors.Is(err, harness.ErrOscillation) {
			t.Fatalf("expected ErrOscillation on repeated split of same note set, got %v", err)
		}
	})

	t.Run("ttl_monotonic_ok_reversal_blocked", func(t *testing.T) {
		st := baseState(t)
		tr := harness.NewOscillationTracker(1)

		// Monotonic increases (12 -> 24 -> 48) do not oscillate.
		for _, ttl := range []int{24, 48} {
			p := harness.EditProposal{Op: harness.OpSetStaleTTL, StaleTTL: ttl}
			if err := tr.CheckAndRecord(st, p); err != nil {
				t.Fatalf("monotonic TTL %d should be allowed: %v", ttl, err)
			}
			st, _, _ = harness.ApplyEdit(st, p)
		}
		// One reversal down (48 -> 12) is allowed.
		down := harness.EditProposal{Op: harness.OpSetStaleTTL, StaleTTL: 12}
		if err := tr.CheckAndRecord(st, down); err != nil {
			t.Fatal(err)
		}
		st, _, _ = harness.ApplyEdit(st, down)
		// Second reversal back up (12 -> 24) is blocked.
		upAgain := harness.EditProposal{Op: harness.OpSetStaleTTL, StaleTTL: 24}
		if err := tr.CheckAndRecord(st, upAgain); !errors.Is(err, harness.ErrOscillation) {
			t.Fatalf("expected ErrOscillation on TTL oscillation, got %v", err)
		}
	})

	t.Run("wavehost_rollback_prevents_immediate_readd", func(t *testing.T) {
		notes, groups := testNotesAndGroups()
		host, err := harness.NewWaveHost("resilience/osc-rollback", notes, groups)
		if err != nil {
			t.Fatal(err)
		}
		add := harness.EditProposal{Op: harness.OpAddLink, A: "a2", B: "b2"}
		v2, err := host.ApplyEdits(1, []harness.EditProposal{add}, "add a2-b2")
		if err != nil || v2 != 2 {
			t.Fatal(v2, err)
		}
		v3, err := host.Rollback(1, "reverted harmful edge")
		if err != nil || v3 != 3 {
			t.Fatal(v3, err)
		}
		// Re-proposing the rolled-back link triggers ErrOscillation!
		if _, err := host.ApplyEdits(3, []harness.EditProposal{add}, "re-add"); !errors.Is(err, harness.ErrOscillation) {
			t.Fatalf("expected ErrOscillation re-adding rolled-back edge, got %v", err)
		}
	})

	t.Run("diff_transitions_deterministic_multi_room", func(t *testing.T) {
		st := baseState(t)
		after, _, err := harness.ApplyEdits(st, []harness.EditProposal{
			{Op: harness.OpSplitConfused, SourceRoom: "red", TargetRoom: "red-split", MoveIDs: []string{"b1"}},
			{Op: harness.OpSplitConfused, SourceRoom: "blue", TargetRoom: "green", MoveIDs: []string{"a2", "b2"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		first := harness.DiffTransitions(after, st)
		for range 16 {
			got := harness.DiffTransitions(after, st)
			if !reflect.DeepEqual(got, first) {
				t.Fatalf("DiffTransitions not deterministic: got=%+v want=%+v", got, first)
			}
		}
		wantMergeKey := harness.CanonicalSplitIDsKey([]string{"b1"})
		var sawMerge bool
		for _, tr := range first {
			if tr.Key == wantMergeKey && tr.Direction == "merge" {
				sawMerge = true
			}
		}
		if !sawMerge {
			t.Fatalf("expected per-pair merge direction for red-split->red even with unchanged room count, got %+v", first)
		}
	})

	t.Run("concurrent_tracker_race", func(t *testing.T) {
		st := baseState(t)
		tr := harness.NewOscillationTracker(1)
		var wg sync.WaitGroup
		for i := range 16 {
			wg.Go(func() {
				_ = tr.Allow(st, harness.EditProposal{Op: harness.OpSetStaleTTL, StaleTTL: 20 + i})
				_ = tr.Stats()
			})
		}
		wg.Wait()
	})
}
