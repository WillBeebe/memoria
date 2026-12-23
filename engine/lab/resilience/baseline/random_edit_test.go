package baseline_test

import (
	"bytes"
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/resilience/baseline"
	"github.com/WillBeebe/memoria/engine/links"
)

func runDeterministicWaves(t *testing.T, seed uint64, waves int) ([]baseline.EditOp, adaptive.Graph, []baseline.InvitedCheck) {
	t.Helper()
	notes, groups := sampleCatalog()
	c := engine.New()
	budget := baseline.DefaultBudget()
	budget.MaxEditsTotal = waves + 2
	budget.MaxCalls = waves + 2
	cfg := baseline.RandomEditConfig{
		Seed:       seed,
		Budget:     budget,
		AllowedIDs: allIDs(),
	}
	ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var ops []baseline.EditOp
	for range waves {
		res, err := ctrl.StepWave(t.Context(), ver)
		if err != nil {
			t.Fatal(err)
		}
		ver = res.Version
		ops = append(ops, res.Applied)
	}
	return ops, ctrl.Graph(), ctrl.InvitedChecks()
}

func TestRandomEditDeterminismAndCheckpointResume(t *testing.T) {
	ops1, g1, chk1 := runDeterministicWaves(t, 42, 8)
	ops2, g2, chk2 := runDeterministicWaves(t, 42, 8)
	if !reflect.DeepEqual(ops1, ops2) || !reflect.DeepEqual(g1, g2) || !reflect.DeepEqual(chk1, chk2) {
		t.Fatalf("same seed diverged:\nops1=%+v\nops2=%+v", ops1, ops2)
	}

	opsDiff, _, _ := runDeterministicWaves(t, 99, 8)
	if reflect.DeepEqual(ops1, opsDiff) {
		t.Fatal("different seeds produced identical sequence")
	}

	// Verify checkpoint Save/Load resumes the exact same local math/rand/v2 PRNG stream.
	notes, groups := sampleCatalog()
	budget := baseline.DefaultBudget()
	budget.MaxEditsTotal = 10
	budget.MaxCalls = 10
	cfg := baseline.RandomEditConfig{Seed: 42, Budget: budget, AllowedIDs: allIDs()}

	c := engine.New()
	ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		res, err := ctrl.StepWave(t.Context(), ver)
		if err != nil {
			t.Fatal(err)
		}
		ver = res.Version
	}
	var snap bytes.Buffer
	if err := c.Save(&snap); err != nil {
		t.Fatal(err)
	}
	loadedCoord, err := engine.Load(&snap)
	if err != nil {
		t.Fatal(err)
	}
	v, err := loadedCoord.View(testScope)
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := baseline.OpenRandomEditControl(loadedCoord, v, testScope)
	if err != nil {
		t.Fatal(err)
	}
	for i := 4; i < 8; i++ {
		res, err := resumed.StepWave(t.Context(), ver)
		if err != nil {
			t.Fatal(err)
		}
		ver = res.Version
		if !reflect.DeepEqual(res.Applied, ops1[i]) {
			t.Fatalf("resumed wave %d diverged: got %+v, want %+v", i+1, res.Applied, ops1[i])
		}
	}
	if !reflect.DeepEqual(resumed.Graph(), g1) || !reflect.DeepEqual(resumed.InvitedChecks(), chk1) {
		t.Fatal("resumed final state differs from uninterrupted run")
	}
}

func TestRandomEditAllFiveOpsReversibilityAndRollback(t *testing.T) {
	notes, groups := sampleCatalog()
	c := engine.New()
	budget := baseline.DefaultBudget()
	budget.MaxEditsPerWave = 1
	budget.MaxEditsTotal = 10
	budget.MaxCalls = 10

	initLink := adaptive.Edge{
		Edge: links.Edge{A: "a1", B: "b1", Term: "river amber", Kind: "phrase", DF: 2},
	}
	initCheck := baseline.InvitedCheck{Check: baseline.CheckLateral, Disagreement: baseline.DisagreeRetrievalMiss}
	ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
		Seed:          7,
		Budget:        budget,
		AllowedIDs:    allIDs(),
		InitialLinks:  []adaptive.Edge{initLink},
		InitialChecks: []baseline.InvitedCheck{initCheck},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify baseline Cobalt search sees a1 -> b1 via initLink.
	hits, err := ctrl.Search("Cobalt", allIDs(), 2)
	if err != nil || !slices.Equal(hitIDs(hits), []string{"a1", "b1"}) {
		t.Fatalf("initial Cobalt expected [a1 b1], got %v (%v)", hitIDs(hits), err)
	}

	explicitOps := []baseline.EditOp{
		{
			Kind: baseline.EditAddLink,
			Edge: adaptive.Edge{Edge: links.Edge{A: "a2", B: "b2", Term: "quartz", Kind: "name", DF: 2}},
		},
		{
			Kind:     baseline.EditRedirectLink,
			FromEdge: initLink,
			Edge:     adaptive.Edge{Edge: links.Edge{A: "a1", B: "b3", Kind: "direct", DF: 2}},
		},
		{
			Kind: baseline.EditDeleteLink,
			Edge: adaptive.Edge{Edge: links.Edge{A: "a2", B: "b2", Term: "quartz", Kind: "name", DF: 2}},
		},
		{
			Kind:         baseline.EditInviteCheck,
			Check:        baseline.CheckDepth,
			Disagreement: baseline.DisagreeCrossRoom,
		},
		{
			Kind:         baseline.EditDropCheck,
			Check:        baseline.CheckLateral,
			Disagreement: baseline.DisagreeRetrievalMiss,
		},
	}

	type snapshot struct {
		links  []adaptive.Edge
		checks []baseline.InvitedCheck
	}
	history := []snapshot{{
		links:  ctrl.Graph().Links,
		checks: ctrl.InvitedChecks(),
	}}

	for i, op := range explicitOps {
		ver, err = ctrl.BeginWave(t.Context(), ver)
		if err != nil {
			t.Fatal(err)
		}
		ver, err = ctrl.ApplyEdit(t.Context(), ver, op)
		if err != nil {
			t.Fatalf("op %d (%s) failed: %v", i, op.Kind, err)
		}
		// Equal cost: second edit in the same wave must fail with ErrBudget.
		if _, err := ctrl.ApplyEdit(t.Context(), ver, op); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget for 2nd edit in wave, got %v", err)
		}
		history = append(history, snapshot{
			links:  ctrl.Graph().Links,
			checks: ctrl.InvitedChecks(),
		})
	}

	// Redirected link changed Cobalt's second hit from b1 to b3.
	hitsAfter, err := ctrl.Search("Cobalt", allIDs(), 2)
	if err != nil || !slices.Equal(hitIDs(hitsAfter), []string{"a1", "b3"}) {
		t.Fatalf("redirected Cobalt expected [a1 b3], got %v (%v)", hitIDs(hitsAfter), err)
	}
	// Check evaluation runs only currently invited check {D} and charges coordinator budget.
	chkRep, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator)
	if err != nil || len(chkRep.Outcomes) != 1 || chkRep.Outcomes[0].Check != baseline.CheckDepth {
		t.Fatalf("expected only invited check D, got %+v (%v)", chkRep, err)
	}
	if chkRep.Version == 0 || chkRep.Version != ctrl.Version() {
		t.Fatalf("expected updated CheckReport version matching ctrl.Version(): rep=%d ctrl=%d", chkRep.Version, ctrl.Version())
	}
	ver = chkRep.Version
	if u := ctrl.Usage(); u.CallsUsed != len(explicitOps)+1 || u.BytesUsed <= chkRep.BytesUsed {
		t.Fatalf("unexpected usage after check evaluation: %+v", u)
	}

	// Rollback in LIFO order and verify exact restoration at each step.
	for i := len(explicitOps) - 1; i >= 0; i-- {
		inv, nextVer, err := ctrl.Rollback(t.Context(), ver)
		if err != nil {
			t.Fatalf("rollback %d failed: %v", i, err)
		}
		ver = nextVer
		if inv.Cost.Edits != 1 || inv.Cost.Calls != budget.CallCostPerEdit || inv.Cost.Bytes <= 0 {
			t.Fatalf("unexpected inverse cost: %+v", inv.Cost)
		}
		if !slices.Equal(ctrl.Graph().Links, history[i].links) {
			t.Fatalf("rollback %d links mismatch: got %+v, want %+v", i, ctrl.Graph().Links, history[i].links)
		}
		if !slices.Equal(ctrl.InvitedChecks(), history[i].checks) {
			t.Fatalf("rollback %d checks mismatch: got %+v, want %+v", i, ctrl.InvitedChecks(), history[i].checks)
		}
	}

	// Extra rollback returns ErrEmptyRollback.
	if _, _, err := ctrl.Rollback(t.Context(), ver); !errors.Is(err, baseline.ErrEmptyRollback) {
		t.Fatalf("expected ErrEmptyRollback, got %v", err)
	}
	// Search reverted back to initial [a1 b1].
	hitsFinal, err := ctrl.Search("Cobalt", allIDs(), 2)
	if err != nil || !slices.Equal(hitIDs(hitsFinal), []string{"a1", "b1"}) {
		t.Fatalf("rolled-back Cobalt expected [a1 b1], got %v (%v)", hitIDs(hitsFinal), err)
	}

	// Verify all 5 edit kinds appear naturally across seeded StepWave runs.
	seenKinds := make(map[baseline.EditKind]bool)
	for seed := uint64(1); seed <= 25 && len(seenKinds) < 5; seed++ {
		c2 := engine.New()
		b2 := baseline.DefaultBudget()
		b2.MaxEditsTotal = 12
		b2.MaxCalls = 12
		ctrl2, v2, err := baseline.NewRandomEditControl(c2, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       seed,
			Budget:     b2,
			AllowedIDs: allIDs(),
		})
		if err != nil {
			t.Fatal(err)
		}
		for range 10 {
			res, err := ctrl2.StepWave(t.Context(), v2)
			if err != nil {
				t.Fatal(err)
			}
			v2 = res.Version
			seenKinds[res.Applied.Kind] = true
			if res.Applied.Inverse == nil {
				t.Fatalf("sampled op missing Inverse: %+v", res.Applied)
			}
			if res.Applied.Cost.Edits != 1 || res.Applied.Cost.Calls != b2.CallCostPerEdit || res.Applied.Cost.Bytes <= 0 {
				t.Fatalf("sampled op missing equal-cost accounting: %+v", res.Applied.Cost)
			}
		}
	}
	if len(seenKinds) != 5 {
		t.Fatalf("expected all 5 edit kinds across seeded runs, saw %+v", seenKinds)
	}
}

func TestRandomEditGrantsAndZeroEvaluationKeyAccess(t *testing.T) {
	notes, groups := sampleCatalog()
	c := engine.New()
	if _, err := c.Publish("eval/keys", 0, []byte(`{"held_out_answer":"SECRET_ANSWER_991"}`)); err != nil {
		t.Fatal(err)
	}

	// Restrict grants to only a subset of catalog IDs (exclude a3, b3 as held-out).
	grantedIDs := []string{"a1", "b1", "a2", "b2"}
	budget := baseline.DefaultBudget()
	budget.MaxEditsTotal = 16
	budget.MaxCalls = 16
	ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
		Seed:       123,
		Budget:     budget,
		AllowedIDs: grantedIDs,
	})
	if err != nil {
		t.Fatal(err)
	}

	for range 12 {
		res, err := ctrl.StepWave(t.Context(), ver)
		if err != nil {
			t.Fatal(err)
		}
		ver = res.Version
		for _, e := range res.Graph.Links {
			if !slices.Contains(grantedIDs, e.A) || !slices.Contains(grantedIDs, e.B) {
				t.Fatalf("link touched ungranted note ID: %+v", e)
			}
		}
	}

	// Explicit edit or search referencing ungranted note ID a3 is rejected.
	badEdit := baseline.EditOp{
		Kind: baseline.EditAddLink,
		Edge: adaptive.Edge{Edge: links.Edge{A: "a1", B: "a3", Kind: "direct", DF: 2}},
	}
	ver, err = ctrl.BeginWave(t.Context(), ver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ApplyEdit(t.Context(), ver, badEdit); !errors.Is(err, baseline.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on foreign note ID edit, got %v", err)
	}
	if _, err := ctrl.Search("Cobalt", []string{"a1", "a3"}, 2); !errors.Is(err, baseline.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on ungranted search ID, got %v", err)
	}

	// Verify view-level isolation against eval/keys scope.
	v, err := c.View(testScope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := baseline.OpenRandomEditView(v, "eval/keys"); !errors.Is(err, engine.ErrDenied) {
		t.Fatalf("expected ErrDenied opening eval/keys scope, got %v", err)
	}
	var snap bytes.Buffer
	if err := v.Save(&snap); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(snap.Bytes(), []byte("SECRET_ANSWER_991")) {
		t.Fatal("held-out evaluation key leaked into snapshot")
	}
}

func TestRandomEditBudgetsStaleTamperAndConcurrency(t *testing.T) {
	notes, groups := sampleCatalog()

	t.Run("byte and total budgets", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxEditsTotal = 5
		b.MaxCalls = 3
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       11,
			Budget:     b,
			AllowedIDs: allIDs(),
		})
		if err != nil {
			t.Fatal(err)
		}
		for range 3 {
			res, err := ctrl.StepWave(t.Context(), ver)
			if err != nil {
				t.Fatal(err)
			}
			ver = res.Version
		}
		if _, err := ctrl.StepWave(t.Context(), ver); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on exhausted calls, got %v", err)
		}

		// Tight byte budget check.
		cByte := engine.New()
		bByte := baseline.DefaultBudget()
		bByte.MaxBytes = 40
		ctrlByte, verByte, err := baseline.NewRandomEditControl(cByte, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       11,
			Budget:     bByte,
			AllowedIDs: allIDs(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrlByte.StepWave(t.Context(), verByte); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on tight MaxBytes, got %v", err)
		}
	})

	t.Run("MaxChecksPerEpisode cap", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxChecksPerEpisode = 1
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       5,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrl.ApplyEdit(t.Context(), ver, baseline.EditOp{
			Kind:         baseline.EditInviteCheck,
			Check:        baseline.CheckNoise,
			Disagreement: baseline.DisagreeCrossRoom,
		}); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget exceeding MaxChecksPerEpisode, got %v", err)
		}
	})

	t.Run("tamper detection", func(t *testing.T) {
		c := engine.New()
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       3,
			Budget:     baseline.DefaultBudget(),
			AllowedIDs: allIDs(),
		})
		if err != nil {
			t.Fatal(err)
		}
		// Initial snapshot rejects seed tampering because PCGState is pinned to Seed.
		v0, _ := c.View(testScope)
		raw0, _, _ := v0.Read(testScope)
		forgedInit := bytes.Replace(raw0, []byte(`"seed":3`), []byte(`"seed":4`), 1)
		c0 := engine.New()
		if _, err := c0.Publish(testScope, 0, forgedInit); err != nil {
			t.Fatal(err)
		}
		fv0, _ := c0.View(testScope)
		if _, err := baseline.OpenRandomEditView(fv0, testScope); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatal("accepted tampered initial seed")
		}

		if _, err := ctrl.StepWave(t.Context(), ver); err != nil {
			t.Fatal(err)
		}
		v, _ := c.View(testScope)
		raw, _, _ := v.Read(testScope)

		for _, mod := range [][2]string{
			{`"total_edits":1`, `"total_edits":2`},
			{`"calls_used":1`, `"calls_used":0`},
			{`"format":"memoria-resilience-random-edit-v1"`, `"format":"memoria-resilience-random-edit-v2"`},
			{`"wave_edits":1`, `"wave_edits":0`},
			{`"wave_edits":1`, `"wave_edits":1,"extra":0`},
			{`"pcg_state":"`, `"pcg_state":"00`},
		} {
			forgedRaw := bytes.Replace(raw, []byte(mod[0]), []byte(mod[1]), 1)
			if bytes.Equal(raw, forgedRaw) {
				t.Fatalf("tamper pattern missed: %v", mod)
			}
			forged := engine.New()
			if _, err := forged.Publish(testScope, 0, forgedRaw); err != nil {
				t.Fatal(err)
			}
			fv, _ := forged.View(testScope)
			if _, err := baseline.OpenRandomEditView(fv, testScope); !errors.Is(err, baseline.ErrInvalidState) {
				t.Fatalf("accepted tampered state %v: %v", mod, err)
			}
		}
	})

	t.Run("propose edge cases and stale checks", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxChecksPerEpisode = 0
		singleNote := []catalog.Note{{ID: "only1", Text: "lone note"}}
		singleGroup := []catalog.Group{{Name: "solo", IDs: []string{"only1"}}}
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, singleNote, singleGroup, baseline.RandomEditConfig{
			Seed:       1,
			Budget:     b,
			AllowedIDs: []string{"only1"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrl.ProposeEdit(); !errors.Is(err, baseline.ErrIllegalEdit) {
			t.Fatalf("expected ErrIllegalEdit with 1 note and 0 checks, got %v", err)
		}
		if _, err := ctrl.StepWave(t.Context(), ver+10); !errors.Is(err, engine.ErrStale) {
			t.Fatalf("expected ErrStale on StepWave, got %v", err)
		}
		if _, err := ctrl.BeginWave(t.Context(), ver+10); !errors.Is(err, engine.ErrStale) {
			t.Fatalf("expected ErrStale on BeginWave, got %v", err)
		}
		if _, _, err := ctrl.Rollback(t.Context(), ver+10); !errors.Is(err, engine.ErrStale) {
			t.Fatalf("expected ErrStale on Rollback, got %v", err)
		}

		// ProposeEdit + ApplyEdit path respects MaxEditsPerWave=1.
		c2 := engine.New()
		ctrl2, ver2, err := baseline.NewRandomEditControl(c2, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       9,
			Budget:     baseline.DefaultBudget(),
			AllowedIDs: allIDs(),
		})
		if err != nil {
			t.Fatal(err)
		}
		ver2, err = ctrl2.BeginWave(t.Context(), ver2)
		if err != nil {
			t.Fatal(err)
		}
		op, err := ctrl2.ProposeEdit()
		if err != nil {
			t.Fatal(err)
		}
		ver2, err = ctrl2.ApplyEdit(t.Context(), ver2, op)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrl2.ProposeEdit(); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on second ProposeEdit in same wave, got %v", err)
		}
		_ = ver2
	})

	t.Run("concurrent stale CAS race", func(t *testing.T) {
		c := engine.New()
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       19,
			Budget:     baseline.DefaultBudget(),
			AllowedIDs: allIDs(),
		})
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for range cap(errs) {
			wg.Go(func() {
				_, err := ctrl.StepWave(context.Background(), ver)
				errs <- err
				if _, sErr := ctrl.Search("Cobalt", allIDs(), 2); sErr != nil {
					t.Errorf("concurrent search error: %v", sErr)
				}
			})
		}
		wg.Wait()
		close(errs)
		wins := 0
		for err := range errs {
			if err == nil {
				wins++
			} else if !errors.Is(err, engine.ErrStale) {
				t.Fatalf("expected nil or ErrStale, got %v", err)
			}
		}
		if wins != 1 {
			t.Fatalf("expected exactly 1 CAS winner, got %d", wins)
		}
	})

	t.Run("exact reversibility mismatches MaxLinks read-only view and rollback tampering", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxLinks = 1
		initLink := adaptive.Edge{
			Edge: links.Edge{A: "a1", B: "b1", Term: "river amber", Kind: "phrase", DF: 2},
		}
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:         29,
			Budget:       b,
			AllowedIDs:   allIDs(),
			InitialLinks: []adaptive.Edge{initLink},
		})
		if err != nil {
			t.Fatal(err)
		}
		if ctrl.Kind() != baseline.ArmRandomEdit || ctrl.Scope() != testScope || ctrl.Version() != ver ||
			!slices.Equal(ctrl.AllowedIDs(), allIDs()) || ctrl.Budget() != b {
			t.Fatalf("unexpected control metadata: kind=%s scope=%s ver=%d", ctrl.Kind(), ctrl.Scope(), ctrl.Version())
		}
		inv, invVer := ctrl.Inventory()
		if len(inv) != 3 || invVer != ver {
			t.Fatalf("unexpected inventory: %+v ver=%d", inv, invVer)
		}

		// MaxLinks=1 blocks adding a second link, while redirecting the single link stays within cap.
		if _, err := ctrl.ApplyEdit(t.Context(), ver, baseline.EditOp{
			Kind: baseline.EditAddLink,
			Edge: adaptive.Edge{Edge: links.Edge{A: "a2", B: "b2", Kind: "direct", DF: 2}},
		}); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget exceeding MaxLinks=1, got %v", err)
		}

		// Delete/Redirect must match the active edge's full metadata to preserve exact reversibility.
		mismatchedDelete := baseline.EditOp{
			Kind: baseline.EditDeleteLink,
			Edge: adaptive.Edge{Edge: links.Edge{A: "a1", B: "b1", Kind: "direct", DF: 2}},
		}
		if _, err := ctrl.ApplyEdit(t.Context(), ver, mismatchedDelete); !errors.Is(err, baseline.ErrIllegalEdit) {
			t.Fatalf("expected ErrIllegalEdit on mismatched EditDeleteLink, got %v", err)
		}
		mismatchedRedirect := baseline.EditOp{
			Kind:     baseline.EditRedirectLink,
			FromEdge: adaptive.Edge{Edge: links.Edge{A: "a1", B: "b1", Kind: "direct", DF: 2}},
			Edge:     adaptive.Edge{Edge: links.Edge{A: "a1", B: "b2", Kind: "direct", DF: 2}},
		}
		if _, err := ctrl.ApplyEdit(t.Context(), ver, mismatchedRedirect); !errors.Is(err, baseline.ErrIllegalEdit) {
			t.Fatalf("expected ErrIllegalEdit on mismatched EditRedirectLink, got %v", err)
		}

		// Valid redirect then rollback, verifying Usage, UndoHistory, and post-rollback tamper rejection.
		ver, err = ctrl.ApplyEdit(t.Context(), ver, baseline.EditOp{
			Kind:     baseline.EditRedirectLink,
			FromEdge: initLink,
			Edge:     adaptive.Edge{Edge: links.Edge{A: "a1", B: "b2", Kind: "direct", DF: 2}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if hist := ctrl.UndoHistory(); len(hist) != 1 || hist[0].Op.Kind != baseline.EditRedirectLink {
			t.Fatalf("unexpected UndoHistory before rollback: %+v", hist)
		}
		vBeforeRB, _ := c.View(testScope)
		rawWithUndo, _, _ := vBeforeRB.Read(testScope)
		forgedInvCost := bytes.Replace(rawWithUndo, []byte(`"inverse":{"kind":"redirect_link","edge":{"a":"a1","b":"b1","term":"river amber","kind":"phrase","df":2,"confirmed":false,"boost":false},"from_edge":{"a":"a1","b":"b2","term":"","kind":"direct","df":2,"confirmed":false,"boost":false},"cost":{"edits":1`), []byte(`"inverse":{"kind":"redirect_link","edge":{"a":"a1","b":"b1","term":"river amber","kind":"phrase","df":2,"confirmed":false,"boost":false},"from_edge":{"a":"a1","b":"b2","term":"","kind":"direct","df":2,"confirmed":false,"boost":false},"cost":{"edits":9`), 1)
		if bytes.Equal(rawWithUndo, forgedInvCost) {
			t.Fatal("tamper pattern missed inverse cost")
		}
		forgedCoord := engine.New()
		if _, err := forgedCoord.Publish(testScope, 0, forgedInvCost); err != nil {
			t.Fatal(err)
		}
		fvCost, _ := forgedCoord.View(testScope)
		if _, err := baseline.OpenRandomEditView(fvCost, testScope); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on tampered inverse cost, got %v", err)
		}

		// Read-only view rejects mutations.
		roCtrl, err := baseline.OpenRandomEditView(vBeforeRB, testScope)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := roCtrl.BeginWave(t.Context(), ver); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on read-only BeginWave, got %v", err)
		}
		if _, err := roCtrl.StepWave(t.Context(), ver); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on read-only StepWave, got %v", err)
		}
		if _, _, err := roCtrl.Rollback(t.Context(), ver); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on read-only Rollback, got %v", err)
		}
		if _, err := roCtrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on unreserved read-only EvaluateInvitedChecks, got %v", err)
		}

		// Rollback succeeds and post-rollback calls_used tampering is rejected.
		if _, ver, err = ctrl.Rollback(t.Context(), ver); err != nil {
			t.Fatal(err)
		}
		usage := ctrl.Usage()
		if usage.Rollbacks != 1 || usage.TotalEdits != 1 || usage.CallsUsed != 1 || len(ctrl.UndoHistory()) != 0 {
			t.Fatalf("unexpected usage after rollback: %+v", usage)
		}
		vAfterRB, _ := c.View(testScope)
		rawAfterRB, _, _ := vAfterRB.Read(testScope)
		forgedCalls := bytes.Replace(rawAfterRB, []byte(`"calls_used":1`), []byte(`"calls_used":0`), 1)
		if bytes.Equal(rawAfterRB, forgedCalls) {
			t.Fatal("tamper pattern missed calls_used after rollback")
		}
		cCalls := engine.New()
		if _, err := cCalls.Publish(testScope, 0, forgedCalls); err != nil {
			t.Fatal(err)
		}
		fvCalls, _ := cCalls.View(testScope)
		if _, err := baseline.OpenRandomEditView(fvCalls, testScope); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on tampered post-rollback calls_used, got %v", err)
		}
		_ = ver
	})
}

func TestRandomEditCheckBudgetSequentialAndConcurrentExhaustion(t *testing.T) {
	notes, groups := sampleCatalog()

	t.Run("sequential call exhaustion across edits checks handles and checkpoint", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxEditsTotal = 4
		b.MaxCalls = 2
		b.MaxBytes = 4096
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       17,
			Budget:     b,
			AllowedIDs: allIDs(),
		})
		if err != nil {
			t.Fatal(err)
		}
		// 1 edit invites 1 check -> CallsUsed=1 out of MaxCalls=2.
		ver, err = ctrl.BeginWave(t.Context(), ver)
		if err != nil {
			t.Fatal(err)
		}
		ver, err = ctrl.ApplyEdit(t.Context(), ver, baseline.EditOp{
			Kind:         baseline.EditInviteCheck,
			Check:        baseline.CheckDepth,
			Disagreement: baseline.DisagreeScoreTie,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := ctrl.Usage().CallsUsed; got != 1 {
			t.Fatalf("expected CallsUsed=1 after 1 edit, got %d", got)
		}

		// Invalid query does not consume remaining budget.
		if _, err := ctrl.EvaluateInvitedChecks(t.Context(), " ", allIDs(), 2, baseline.DefaultCheckEvaluator); err == nil {
			t.Fatal("expected error on blank question")
		}
		if got := ctrl.Usage().CallsUsed; got != 1 {
			t.Fatalf("invalid query modified CallsUsed: got %d", got)
		}

		var invocations atomic.Int32
		evalFn := func(ctx context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			invocations.Add(1)
			return baseline.DefaultCheckEvaluator(ctx, in)
		}

		// First evaluation consumes the single remaining call (CallsUsed: 1 -> 2).
		rep1, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, evalFn)
		if err != nil {
			t.Fatalf("first EvaluateInvitedChecks failed: %v", err)
		}
		if rep1.CallsUsed != 1 || invocations.Load() != 1 {
			t.Fatalf("unexpected first check report: %+v invocations=%d", rep1, invocations.Load())
		}
		if u := ctrl.Usage(); u.CallsUsed != 2 {
			t.Fatalf("expected cumulative CallsUsed=2, got %+v", u)
		}

		// Second sequential evaluation must fail with ErrBudget without calling evalFn.
		if _, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, evalFn); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on second EvaluateInvitedChecks, got %v", err)
		}
		if invocations.Load() != 1 {
			t.Fatalf("evalFn called despite exhausted budget: invocations=%d", invocations.Load())
		}

		// Subsequent edits on the same coordinator also observe exhausted MaxCalls.
		if _, err := ctrl.StepWave(t.Context(), ctrl.Version()); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on StepWave after check exhaustion, got %v", err)
		}

		// A freshly opened coordinator handle sees the exhausted budget.
		v, err := c.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		ctrl2, err := baseline.OpenRandomEditControl(c, v, testScope)
		if err != nil {
			t.Fatal(err)
		}
		if ctrl2.Usage().CallsUsed != 2 {
			t.Fatalf("reopened control lost check usage: %+v", ctrl2.Usage())
		}
		if _, err := ctrl2.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, evalFn); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on second handle, got %v", err)
		}

		// Checkpointed Save/Load preserves check expenditure and tamper checks reject check_calls_used tampering.
		var snap bytes.Buffer
		if err := c.Save(&snap); err != nil {
			t.Fatal(err)
		}
		loaded, err := engine.Load(&snap)
		if err != nil {
			t.Fatal(err)
		}
		lv, err := loaded.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		resumed, err := baseline.OpenRandomEditControl(loaded, lv, testScope)
		if err != nil {
			t.Fatal(err)
		}
		if resumed.Usage().CallsUsed != 2 {
			t.Fatalf("checkpoint resume lost check usage: %+v", resumed.Usage())
		}
		if _, err := resumed.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, evalFn); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on resumed handle, got %v", err)
		}

		rawDoc, _, _ := v.Read(testScope)
		for _, mod := range [][2]string{
			{`"check_calls_used":1`, `"check_calls_used":0`},
			{`"check_bytes_used":`, `"check_bytes_used":999999`},
		} {
			forgedCheck := bytes.Replace(rawDoc, []byte(mod[0]), []byte(mod[1]), 1)
			if bytes.Equal(rawDoc, forgedCheck) {
				t.Fatalf("tamper pattern missed: %v", mod)
			}
			fc := engine.New()
			if _, err := fc.Publish(testScope, 0, forgedCheck); err != nil {
				t.Fatal(err)
			}
			fv, _ := fc.View(testScope)
			if _, err := baseline.OpenRandomEditView(fv, testScope); !errors.Is(err, baseline.ErrInvalidState) {
				t.Fatalf("expected ErrInvalidState on tampered %v, got %v", mod, err)
			}
		}
		_ = ver
	})

	t.Run("concurrent call exhaustion on single and multiple handles", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxCalls = 2
		b.MaxBytes = 4096
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       23,
			Budget:     b,
			AllowedIDs: allIDs(),
		})
		if err != nil {
			t.Fatal(err)
		}
		// 1 edit invites CheckDepth -> CallsUsed=1, 1 call remaining for checks.
		ver, err = ctrl.BeginWave(t.Context(), ver)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrl.ApplyEdit(t.Context(), ver, baseline.EditOp{
			Kind:         baseline.EditInviteCheck,
			Check:        baseline.CheckDepth,
			Disagreement: baseline.DisagreeScoreTie,
		}); err != nil {
			t.Fatal(err)
		}

		v, err := c.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		ctrl2, err := baseline.OpenRandomEditControl(c, v, testScope)
		if err != nil {
			t.Fatal(err)
		}

		var invocations atomic.Int32
		evalFn := func(ctx context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			invocations.Add(1)
			return baseline.DefaultCheckEvaluator(ctx, in)
		}

		const workers = 12
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for i := range workers {
			target := ctrl
			if i%2 == 1 {
				target = ctrl2
			}
			wg.Go(func() {
				<-start
				_, err := target.EvaluateInvitedChecks(context.Background(), "Cobalt", allIDs(), 2, evalFn)
				errs <- err
			})
		}
		close(start)
		wg.Wait()
		close(errs)

		wins := 0
		budgetRejects := 0
		for err := range errs {
			if err == nil {
				wins++
			} else if errors.Is(err, baseline.ErrBudget) {
				budgetRejects++
			} else {
				t.Fatalf("unexpected concurrent error: %v", err)
			}
		}
		if wins != 1 || budgetRejects != workers-1 || invocations.Load() != 1 {
			t.Fatalf("expected 1 win / %d ErrBudget / 1 evalFn call, got wins=%d rejects=%d invocations=%d",
				workers-1, wins, budgetRejects, invocations.Load())
		}
		vAfter, _ := c.View(testScope)
		fresh, err := baseline.OpenRandomEditControl(c, vAfter, testScope)
		if err != nil {
			t.Fatal(err)
		}
		if fresh.Usage().CallsUsed != 2 {
			t.Fatalf("expected CallsUsed=2 after concurrent check exhaustion, got %+v", fresh.Usage())
		}
	})

	t.Run("sequential and concurrent byte exhaustion and error refund", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxCalls = 10
		b.MaxBytes = 100
		ctrl, _, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       31,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
				{Check: baseline.CheckNoise, Disagreement: baseline.DisagreeCrossRoom},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		// Mid-loop error on 2nd check refunds uninvoked calls? Here both run, 2nd errors.
		// Test error on 1st check refunds the 2nd uninvoked call while charging the 1st invoked call.
		boom := errors.New("eval failed")
		var step atomic.Int32
		if _, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, _ baseline.CheckInput) (baseline.CheckOutcome, error) {
			if step.Add(1) == 1 {
				return baseline.CheckOutcome{}, boom
			}
			return baseline.CheckOutcome{Passed: true, Bytes: 10}, nil
		}); !errors.Is(err, boom) {
			t.Fatalf("expected boom error, got %v", err)
		}
		if u := ctrl.Usage(); u.CallsUsed != 1 || u.BytesUsed != 0 {
			t.Fatalf("expected CallsUsed=1 BytesUsed=0 after check-1 error refund, got %+v", u)
		}

		// Sequential byte cap: 2 checks * 30B = 60B succeeds (total 60/100); next needs 60B -> check 2 hits ErrBudget (total 90/100).
		rep, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 30}, nil
		})
		if err != nil || rep.BytesUsed != 60 {
			t.Fatalf("expected 60B check report, got %+v (%v)", rep, err)
		}
		if _, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 30}, nil
		}); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on byte exhaustion, got %v", err)
		}
		if u := ctrl.Usage(); u.BytesUsed != 90 {
			t.Fatalf("expected BytesUsed=90 after partial byte charge, got %+v", u)
		}

		// Concurrent byte exhaustion race on remaining 10B out of 100B (1 check, 6B per call -> only 1 wins).
		c2 := engine.New()
		b2 := baseline.DefaultBudget()
		b2.MaxCalls = 20
		b2.MaxBytes = 10
		ctrlB, _, err := baseline.NewRandomEditControl(c2, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       37,
			Budget:     b2,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		const workers = 6
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				<-start
				_, err := ctrlB.EvaluateInvitedChecks(context.Background(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
					return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 6}, nil
				})
				errs <- err
			})
		}
		close(start)
		wg.Wait()
		close(errs)
		wins := 0
		for err := range errs {
			if err == nil {
				wins++
			} else if !errors.Is(err, baseline.ErrBudget) {
				t.Fatalf("unexpected byte race error: %v", err)
			}
		}
		if wins != 1 || ctrlB.Usage().BytesUsed != 6 {
			t.Fatalf("expected exactly 1 byte-race winner (BytesUsed=6), got wins=%d usage=%+v", wins, ctrlB.Usage())
		}
	})

	t.Run("read-only view requires explicit reservation and enforces exhaustion", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxCalls = 3
		b.MaxBytes = 500
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       41,
			Budget:     b,
			AllowedIDs: allIDs(),
		})
		if err != nil {
			t.Fatal(err)
		}
		// 1 edit invites CheckDepth -> CallsUsed=1, MaxCalls=3 (2 calls left).
		ver, err = ctrl.BeginWave(t.Context(), ver)
		if err != nil {
			t.Fatal(err)
		}
		ver, err = ctrl.ApplyEdit(t.Context(), ver, baseline.EditOp{
			Kind:         baseline.EditInviteCheck,
			Check:        baseline.CheckDepth,
			Disagreement: baseline.DisagreeScoreTie,
		})
		if err != nil {
			t.Fatal(err)
		}
		editBytes := ctrl.Usage().BytesUsed

		// Owner reserves 1 call and 50 bytes -> CallsUsed=2 in coordinator, ver advances.
		resOwner, ver, err := ctrl.ReserveChecks(t.Context(), ver, 1, 50)
		if err != nil {
			t.Fatal(err)
		}
		if ctrl.Usage().CallsUsed != 2 || ctrl.Usage().BytesUsed != editBytes+50 {
			t.Fatalf("unexpected usage after ReserveChecks: %+v", ctrl.Usage())
		}
		// Cannot exceed remaining coordinator budget with another reservation of 2 calls.
		if _, _, err := ctrl.ReserveChecks(t.Context(), ver, 2, 10); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on over-reservation, got %v", err)
		}

		v, err := c.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		ro, err := baseline.OpenRandomEditView(v, testScope)
		if err != nil {
			t.Fatal(err)
		}
		// Unreserved read-only call rejected.
		if _, err := ro.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on unreserved read-only EvaluateInvitedChecks, got %v", err)
		}

		// Concurrent read-only checks sharing owner reservation: only 1 succeeds!
		var invocations atomic.Int32
		const workers = 6
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				<-start
				_, err := ro.EvaluateInvitedChecksWithReservation(context.Background(), resOwner, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
					invocations.Add(1)
					return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 25}, nil
				})
				errs <- err
			})
		}
		close(start)
		wg.Wait()
		close(errs)
		wins := 0
		for err := range errs {
			if err == nil {
				wins++
			} else if !errors.Is(err, baseline.ErrBudget) {
				t.Fatalf("unexpected reserved read-only error: %v", err)
			}
		}
		if wins != 1 || invocations.Load() != 1 {
			t.Fatalf("expected 1 reserved win and 1 invocation, got wins=%d invocations=%d", wins, invocations.Load())
		}
		cLeft, bLeft := resOwner.Remaining()
		cUsed, bUsed := resOwner.Used()
		if cLeft != 0 || bLeft != 25 || cUsed != 1 || bUsed != 25 {
			t.Fatalf("unexpected reservation counters: left=(%d,%d) used=(%d,%d)", cLeft, bLeft, cUsed, bUsed)
		}

		// External CheckReservation on read-only view is capped by snapshot Budget - Usage (here 1 call left).
		extRes, err := baseline.NewCheckReservation(testScope, b, 3, 50)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), extRes, "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); err != nil {
			t.Fatalf("expected 1 remaining call under snapshot cap to succeed: %v", err)
		}
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), extRes, "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget exceeding snapshot MaxCalls with external reservation, got %v", err)
		}
		// Coordinator-backed control rejects unowned external reservation.
		if _, err := ctrl.EvaluateInvitedChecksWithReservation(t.Context(), extRes, "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized on external reservation against coordinator control, got %v", err)
		}
	})

	t.Run("copied reservation handles share one allocation", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxCalls = 5
		b.MaxBytes = 500
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       43,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		// Reserve 1 call and immediately copy the unused reservation value before evaluation.
		res, ver, err := ctrl.ReserveChecks(t.Context(), ver, 1, 50)
		if err != nil {
			t.Fatal(err)
		}
		copied := *res

		v, err := c.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		ro, err := baseline.OpenRandomEditView(v, testScope)
		if err != nil {
			t.Fatal(err)
		}

		var invocations atomic.Int32
		evalFn := func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			invocations.Add(1)
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 25}, nil
		}

		rep, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), res, "Cobalt", allIDs(), 2, evalFn)
		if err != nil {
			t.Fatalf("first evaluation with original reservation failed: %v", err)
		}
		if rep.CallsUsed != 1 || invocations.Load() != 1 {
			t.Fatalf("expected 1 call and 1 callback after first evaluation, got %+v invocations=%d", rep, invocations.Load())
		}
		if copied.Scope() != testScope {
			t.Fatalf("unexpected copied scope: %q", copied.Scope())
		}
		if cLeft, bLeft := copied.Remaining(); cLeft != 0 || bLeft != 25 {
			t.Fatalf("expected copied.Remaining()=(0,25), got (%d,%d)", cLeft, bLeft)
		}
		if cUsed, bUsed := copied.Used(); cUsed != 1 || bUsed != 25 {
			t.Fatalf("expected copied.Used()=(1,25), got (%d,%d)", cUsed, bUsed)
		}

		// Evaluating the same one-check view with &copied must fail with ErrBudget and zero extra callbacks.
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), &copied, "Cobalt", allIDs(), 2, evalFn); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on copied reservation evaluation, got %v", err)
		}
		if invocations.Load() != 1 {
			t.Fatalf("expected exactly 1 callback across original and copied reservation, got %d", invocations.Load())
		}

		// Reverse order: evaluate &copied first, then original res.
		res2, ver, err := ctrl.ReserveChecks(t.Context(), ver, 1, 50)
		if err != nil {
			t.Fatal(err)
		}
		copied2 := *res2
		var invocations2 atomic.Int32
		evalFn2 := func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			invocations2.Add(1)
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 25}, nil
		}
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), &copied2, "Cobalt", allIDs(), 2, evalFn2); err != nil {
			t.Fatalf("first evaluation with copied reservation failed: %v", err)
		}
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), res2, "Cobalt", allIDs(), 2, evalFn2); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on original reservation after copied consumption, got %v", err)
		}
		if invocations2.Load() != 1 {
			t.Fatalf("expected exactly 1 callback in reverse order, got %d", invocations2.Load())
		}

		// Concurrent race across original and copied reservations: exactly 1 succeeds.
		res3, ver, err := ctrl.ReserveChecks(t.Context(), ver, 1, 50)
		if err != nil {
			t.Fatal(err)
		}
		const workers = 6
		handles := make([]*baseline.CheckReservation, workers)
		handles[0] = res3
		for i := 1; i < workers; i++ {
			cp := *res3
			handles[i] = &cp
		}
		var raceInvocations atomic.Int32
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for _, h := range handles {
			wg.Go(func() {
				<-start
				_, err := ro.EvaluateInvitedChecksWithReservation(context.Background(), h, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
					raceInvocations.Add(1)
					return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 15}, nil
				})
				errs <- err
			})
		}
		close(start)
		wg.Wait()
		close(errs)
		wins := 0
		for err := range errs {
			if err == nil {
				wins++
			} else if !errors.Is(err, baseline.ErrBudget) {
				t.Fatalf("unexpected concurrent copied reservation error: %v", err)
			}
		}
		if wins != 1 || raceInvocations.Load() != 1 {
			t.Fatalf("expected 1 win and 1 callback across concurrent copied reservations, got wins=%d invocations=%d", wins, raceInvocations.Load())
		}

		// External reservation copies also share one allocation, and zero-value reservations fail cleanly.
		extRes, err := baseline.NewCheckReservation(testScope, b, 1, 50)
		if err != nil {
			t.Fatal(err)
		}
		extCopy := *extRes
		var extInvocations atomic.Int32
		extEval := func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			extInvocations.Add(1)
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 10}, nil
		}
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), extRes, "Cobalt", allIDs(), 2, extEval); err != nil {
			t.Fatalf("expected external reservation first call to succeed: %v", err)
		}
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), &extCopy, "Cobalt", allIDs(), 2, extEval); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on copied external reservation, got %v", err)
		}
		if extInvocations.Load() != 1 {
			t.Fatalf("expected 1 callback across external reservation copies, got %d", extInvocations.Load())
		}

		var zeroRes baseline.CheckReservation
		if zeroRes.Scope() != "" {
			t.Fatalf("expected empty Scope on zero reservation, got %q", zeroRes.Scope())
		}
		if cl, bl := zeroRes.Remaining(); cl != 0 || bl != 0 {
			t.Fatalf("expected (0,0) Remaining on zero reservation, got (%d,%d)", cl, bl)
		}
		if cu, bu := zeroRes.Used(); cu != 0 || bu != 0 {
			t.Fatalf("expected (0,0) Used on zero reservation, got (%d,%d)", cu, bu)
		}
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), &zeroRes, "Cobalt", allIDs(), 2, extEval); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on zero-value CheckReservation, got %v", err)
		}
		_ = ver
	})

	t.Run("two-coordinator same-scope reservation isolation", func(t *testing.T) {
		b := baseline.DefaultBudget()
		b.MaxCalls = 2
		b.MaxBytes = 500
		cfg := baseline.RandomEditConfig{
			Seed:       59,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
			},
		}

		cA := engine.New()
		ctrlA, verA, err := baseline.NewRandomEditControl(cA, testScope, notes, groups, cfg)
		if err != nil {
			t.Fatal(err)
		}
		cB := engine.New()
		ctrlB, _, err := baseline.NewRandomEditControl(cB, testScope, notes, groups, cfg)
		if err != nil {
			t.Fatal(err)
		}

		// Exhaust B's MaxCalls completely.
		for i := range b.MaxCalls {
			if _, err := ctrlB.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); err != nil {
				t.Fatalf("ctrlB check %d failed: %v", i+1, err)
			}
		}
		if ctrlB.Usage().CallsUsed != b.MaxCalls {
			t.Fatalf("expected ctrlB MaxCalls=%d exhausted, got %+v", b.MaxCalls, ctrlB.Usage())
		}
		if _, err := ctrlB.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on exhausted ctrlB, got %v", err)
		}

		// Reserve 1 call and 50 bytes on A, then try substituting it into B (both original and copied handle).
		resA, verA, err := ctrlA.ReserveChecks(t.Context(), verA, 1, 50)
		if err != nil {
			t.Fatal(err)
		}
		resACopy := *resA

		var callbacksB atomic.Int32
		evalB := func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			callbacksB.Add(1)
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 10}, nil
		}
		if _, err := ctrlB.EvaluateInvitedChecksWithReservation(t.Context(), resA, "Cobalt", allIDs(), 2, evalB); !errors.Is(err, baseline.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized passing A reservation to B, got %v", err)
		}
		if _, err := ctrlB.EvaluateInvitedChecksWithReservation(t.Context(), &resACopy, "Cobalt", allIDs(), 2, evalB); !errors.Is(err, baseline.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized passing copied A reservation to B, got %v", err)
		}
		if callbacksB.Load() != 0 {
			t.Fatalf("expected 0 callbacks on B, got %d", callbacksB.Load())
		}
		if cLeft, bLeft := resA.Remaining(); cLeft != 1 || bLeft != 50 {
			t.Fatalf("expected A reservation untouched (1,50), got (%d,%d)", cLeft, bLeft)
		}
		if cUsed, bUsed := resA.Used(); cUsed != 0 || bUsed != 0 {
			t.Fatalf("expected A reservation unused (0,0), got (%d,%d)", cUsed, bUsed)
		}
		if ctrlB.Usage().CallsUsed != b.MaxCalls {
			t.Fatalf("expected ctrlB usage unchanged, got %+v", ctrlB.Usage())
		}

		// A fresh third coordinator with unexhausted budget and a snapshot-cloned coordinator also reject resA.
		cC := engine.New()
		ctrlC, _, err := baseline.NewRandomEditControl(cC, testScope, notes, groups, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrlC.EvaluateInvitedChecksWithReservation(t.Context(), resA, "Cobalt", allIDs(), 2, evalB); !errors.Is(err, baseline.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized on independent unexhausted coordinator C, got %v", err)
		}

		var snap bytes.Buffer
		if err := cA.Save(&snap); err != nil {
			t.Fatal(err)
		}
		cClone, err := engine.Load(&snap)
		if err != nil {
			t.Fatal(err)
		}
		vClone, err := cClone.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		ctrlClone, err := baseline.OpenRandomEditControl(cClone, vClone, testScope)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrlClone.EvaluateInvitedChecksWithReservation(t.Context(), resA, "Cobalt", allIDs(), 2, evalB); !errors.Is(err, baseline.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized on snapshot-cloned coordinator, got %v", err)
		}

		// Different scope on the originating coordinator cA is also rejected.
		ctrlOtherScope, _, err := baseline.NewRandomEditControl(cA, "resilience/other", notes, groups, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrlOtherScope.EvaluateInvitedChecksWithReservation(t.Context(), resA, "Cobalt", allIDs(), 2, evalB); !errors.Is(err, baseline.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized on different scope in same coordinator, got %v", err)
		}
		if callbacksB.Load() != 0 {
			t.Fatalf("expected 0 mismatched callbacks across all checks, got %d", callbacksB.Load())
		}

		// Originating coordinator ctrlA can consume its own reservation once, then hits ErrBudget.
		var callbacksA atomic.Int32
		evalA := func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			callbacksA.Add(1)
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 20}, nil
		}
		repA, err := ctrlA.EvaluateInvitedChecksWithReservation(t.Context(), resA, "Cobalt", allIDs(), 2, evalA)
		if err != nil || repA.CallsUsed != 1 || repA.BytesUsed != 20 || callbacksA.Load() != 1 {
			t.Fatalf("expected originating ctrlA to consume resA once, got rep=%+v callbacks=%d err=%v", repA, callbacksA.Load(), err)
		}
		if _, err := ctrlA.EvaluateInvitedChecksWithReservation(t.Context(), resA, "Cobalt", allIDs(), 2, evalA); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on second ctrlA use of exhausted resA, got %v", err)
		}
		if callbacksA.Load() != 1 {
			t.Fatalf("expected 1 callback on ctrlA, got %d", callbacksA.Load())
		}
		_ = verA
	})
}

func TestRandomEditByteAndCallOverflowProtection(t *testing.T) {
	notes, groups := sampleCatalog()

	t.Run("2-call 50-byte reservation Bytes=1 then Bytes=math.MaxInt returns ErrBudget and keeps byte usage at 1", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxCalls = 10
		b.MaxBytes = 500
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       61,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		// Owner-backed 2-call, 50-byte reservation tested via read-only view.
		resOwner, ver, err := ctrl.ReserveChecks(t.Context(), ver, 2, 50)
		if err != nil {
			t.Fatal(err)
		}
		v, err := c.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		ro, err := baseline.OpenRandomEditView(v, testScope)
		if err != nil {
			t.Fatal(err)
		}

		rep1, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), resOwner, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 1}, nil
		})
		if err != nil || rep1.BytesUsed != 1 {
			t.Fatalf("call 1 expected success with BytesUsed=1, got rep=%+v err=%v", rep1, err)
		}
		if cu, bu := resOwner.Used(); cu != 1 || bu != 1 {
			t.Fatalf("expected Used=(1,1) after call 1, got (%d,%d)", cu, bu)
		}
		if cl, bl := resOwner.Remaining(); cl != 1 || bl != 49 {
			t.Fatalf("expected Remaining=(1,49) after call 1, got (%d,%d)", cl, bl)
		}

		_, err = ro.EvaluateInvitedChecksWithReservation(t.Context(), resOwner, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: math.MaxInt}, nil
		})
		if !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("call 2 expected ErrBudget on math.MaxInt bytes after Bytes=1, got %v", err)
		}
		if cu, bu := resOwner.Used(); cu != 2 || bu != 1 {
			t.Fatalf("expected Used=(2,1) after rejected call 2, got (%d,%d)", cu, bu)
		}
		if cl, bl := resOwner.Remaining(); cl != 0 || bl != 49 {
			t.Fatalf("expected Remaining=(0,49) after rejected call 2, got (%d,%d)", cl, bl)
		}

		// Same 2-call, 50-byte sequence on coordinator control directly and on external CheckReservation.
		resCtrl, ver, err := ctrl.ReserveChecks(t.Context(), ver, 2, 50)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrl.EvaluateInvitedChecksWithReservation(t.Context(), resCtrl, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 1}, nil
		}); err != nil {
			t.Fatalf("ctrl reservation call 1 failed: %v", err)
		}
		if _, err := ctrl.EvaluateInvitedChecksWithReservation(t.Context(), resCtrl, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: math.MaxInt}, nil
		}); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("ctrl reservation call 2 expected ErrBudget, got %v", err)
		}
		if cu, bu := resCtrl.Used(); cu != 2 || bu != 1 {
			t.Fatalf("expected ctrl reservation Used=(2,1), got (%d,%d)", cu, bu)
		}

		extRes, err := baseline.NewCheckReservation(testScope, b, 2, 50)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), extRes, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 1}, nil
		}); err != nil {
			t.Fatalf("external reservation call 1 failed: %v", err)
		}
		if _, err := ro.EvaluateInvitedChecksWithReservation(t.Context(), extRes, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: math.MaxInt}, nil
		}); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("external reservation call 2 expected ErrBudget, got %v", err)
		}
		if cu, bu := extRes.Used(); cu != 2 || bu != 1 {
			t.Fatalf("expected external reservation Used=(2,1), got (%d,%d)", cu, bu)
		}
		_ = ver
	})

	t.Run("coordinator EvaluateInvitedChecks sequential and cumulative loop overflow protection", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxCalls = 10
		b.MaxBytes = 50
		ctrl, _, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       67,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 1}, nil
		}); err != nil {
			t.Fatalf("call 1 failed: %v", err)
		}
		if _, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: math.MaxInt}, nil
		}); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("call 2 expected ErrBudget on math.MaxInt bytes, got %v", err)
		}
		if u := ctrl.Usage(); u.BytesUsed != 1 || u.CallsUsed != 2 {
			t.Fatalf("expected BytesUsed=1 CallsUsed=2 after rejected math.MaxInt call, got %+v", u)
		}

		// Cumulative multi-check loop in a single evaluation: check 1 returns 1B, check 2 returns math.MaxInt.
		c2 := engine.New()
		ctrl2, _, err := baseline.NewRandomEditControl(c2, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       71,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
				{Check: baseline.CheckNoise, Disagreement: baseline.DisagreeCrossRoom},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ctrl2.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			if in.Check == baseline.CheckDepth {
				return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 1}, nil
			}
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: math.MaxInt}, nil
		}); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on cumulative loop overflow, got %v", err)
		}
		if u := ctrl2.Usage(); u.BytesUsed != 1 || u.CallsUsed != 2 {
			t.Fatalf("expected BytesUsed=1 CallsUsed=2 after multi-check partial charge, got %+v", u)
		}
	})

	t.Run("concurrent reservation and coordinator settlement checks", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxCalls = 10
		b.MaxBytes = 50
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       73,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		res, ver, err := ctrl.ReserveChecks(t.Context(), ver, 2, 50)
		if err != nil {
			t.Fatal(err)
		}
		v, err := c.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		ro, err := baseline.OpenRandomEditView(v, testScope)
		if err != nil {
			t.Fatal(err)
		}

		// Both workers start loop at bytesBaseline=0. Worker 1 commits 1B first; worker 2 returns 50B and must fail at settlement.
		entered1 := make(chan struct{})
		entered2 := make(chan struct{})
		release2 := make(chan struct{})
		done1 := make(chan error, 1)
		done2 := make(chan error, 1)
		var idx atomic.Int32
		go func() {
			_, err := ro.EvaluateInvitedChecksWithReservation(context.Background(), res, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
				if idx.Add(1) == 1 {
					close(entered1)
					<-entered2
					return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 1}, nil
				}
				close(entered2)
				<-release2
				return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 50}, nil
			})
			done1 <- err
		}()
		go func() {
			_, err := ro.EvaluateInvitedChecksWithReservation(context.Background(), res, "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
				if idx.Add(1) == 1 {
					close(entered1)
					<-entered2
					return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 1}, nil
				}
				close(entered2)
				<-release2
				return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 50}, nil
			})
			done2 <- err
		}()
		<-entered1
		<-entered2
		// Wait for the 1B worker to finish and settle before releasing the 50B worker.
		var firstErr, secondErr error
		select {
		case firstErr = <-done1:
			close(release2)
			secondErr = <-done2
		case firstErr = <-done2:
			close(release2)
			secondErr = <-done1
		}
		if firstErr != nil {
			t.Fatalf("first concurrent reservation worker failed: %v", firstErr)
		}
		if !errors.Is(secondErr, baseline.ErrBudget) {
			t.Fatalf("second concurrent reservation worker expected ErrBudget at settlement, got %v", secondErr)
		}
		if cu, bu := res.Used(); cu != 2 || bu != 1 {
			t.Fatalf("expected reservation Used=(2,1) after concurrent settlement reject, got (%d,%d)", cu, bu)
		}

		// Same concurrent settlement check on coordinator-backed EvaluateInvitedChecks (:760).
		cCoord := engine.New()
		ctrlCoord, _, err := baseline.NewRandomEditControl(cCoord, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       79,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		cEntered1 := make(chan struct{})
		cEntered2 := make(chan struct{})
		cRelease2 := make(chan struct{})
		cDone1 := make(chan error, 1)
		cDone2 := make(chan error, 1)
		var cIdx atomic.Int32
		evalCoord := func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			if cIdx.Add(1) == 1 {
				close(cEntered1)
				<-cEntered2
				return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 1}, nil
			}
			close(cEntered2)
			<-cRelease2
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 50}, nil
		}
		go func() {
			_, err := ctrlCoord.EvaluateInvitedChecks(context.Background(), "Cobalt", allIDs(), 2, evalCoord)
			cDone1 <- err
		}()
		go func() {
			_, err := ctrlCoord.EvaluateInvitedChecks(context.Background(), "Cobalt", allIDs(), 2, evalCoord)
			cDone2 <- err
		}()
		<-cEntered1
		<-cEntered2
		select {
		case firstErr = <-cDone1:
			close(cRelease2)
			secondErr = <-cDone2
		case firstErr = <-cDone2:
			close(cRelease2)
			secondErr = <-cDone1
		}
		if firstErr != nil {
			t.Fatalf("first concurrent coord worker failed: %v", firstErr)
		}
		if !errors.Is(secondErr, baseline.ErrBudget) {
			t.Fatalf("second concurrent coord worker expected ErrBudget at settlement, got %v", secondErr)
		}
		if u := ctrlCoord.Usage(); u.BytesUsed != 1 || u.CallsUsed != 2 {
			t.Fatalf("expected coord Usage BytesUsed=1 CallsUsed=2, got %+v", u)
		}
		_ = ver
	})

	t.Run("negative bytes CallCostPerEdit=math.MaxInt and forged check_calls_used overflow rejection", func(t *testing.T) {
		c := engine.New()
		b := baseline.DefaultBudget()
		b.MaxCalls = 10
		b.MaxBytes = 50
		b.CallCostPerEdit = math.MaxInt
		ctrl, ver, err := baseline.NewRandomEditControl(c, testScope, notes, groups, baseline.RandomEditConfig{
			Seed:       83,
			Budget:     b,
			AllowedIDs: allIDs(),
			InitialChecks: []baseline.InvitedCheck{
				{Check: baseline.CheckDepth, Disagreement: baseline.DisagreeScoreTie},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		// Negative bytes rejected cleanly as ErrInvalidState without mutating BytesUsed.
		if _, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: -1}, nil
		}); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on negative check bytes, got %v", err)
		}
		if _, err := ctrl.EvaluateInvitedChecks(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: 1}, nil
		}); err != nil {
			t.Fatalf("expected valid 1-byte check after negative rejection, got %v", err)
		}
		if u := ctrl.Usage(); u.CallsUsed != 2 || u.BytesUsed != 1 {
			t.Fatalf("expected CallsUsed=2 BytesUsed=1 after invoked check calls, got %+v", u)
		}
		ver = ctrl.Version()
		// CallCostPerEdit=math.MaxInt with CallsUsed=2 must return ErrBudget (not wrap signed int).
		if _, err := ctrl.StepWave(t.Context(), ver); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on CallCostPerEdit=math.MaxInt StepWave, got %v", err)
		}
		if _, err := ctrl.ApplyEdit(t.Context(), ver, baseline.EditOp{
			Kind: baseline.EditAddLink,
			Edge: adaptive.Edge{Edge: links.Edge{A: "a1", B: "b2", Kind: "direct", DF: 2}},
		}); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on CallCostPerEdit=math.MaxInt ApplyEdit, got %v", err)
		}

		// Negative reservation limits rejected cleanly.
		if _, _, err := ctrl.ReserveChecks(t.Context(), ver, 1, -1); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on negative maxBytes in ReserveChecks, got %v", err)
		}
		if _, err := baseline.NewCheckReservation(testScope, b, 1, -1); !errors.Is(err, baseline.ErrBudget) {
			t.Fatalf("expected ErrBudget on negative maxBytes in NewCheckReservation, got %v", err)
		}

		// Tampered math.MaxInt check_calls_used rejected cleanly as ErrInvalidState.
		v, _ := c.View(testScope)
		rawDoc, _, _ := v.Read(testScope)
		forged := bytes.Replace(rawDoc, []byte(`"check_calls_used":2`), []byte(`"check_calls_used":9223372036854775807`), 1)
		if bytes.Equal(rawDoc, forged) {
			t.Fatal("tamper pattern missed check_calls_used")
		}
		fc := engine.New()
		if _, err := fc.Publish(testScope, 0, forged); err != nil {
			t.Fatal(err)
		}
		fv, _ := fc.View(testScope)
		if _, err := baseline.OpenRandomEditView(fv, testScope); !errors.Is(err, baseline.ErrInvalidState) {
			t.Fatalf("expected ErrInvalidState on math.MaxInt check_calls_used, got %v", err)
		}
	})
}
