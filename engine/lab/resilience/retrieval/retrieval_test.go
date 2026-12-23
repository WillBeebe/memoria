package retrieval_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/resilience/retrieval"
	"github.com/WillBeebe/memoria/engine/recall"
)

const testScope = "resilience/retrieval"

func fixtureNotes() ([]catalog.Note, []catalog.Group) {
	notes := []catalog.Note{
		{ID: "a1", Text: "Cobalt dispatch River Amber"},
		{ID: "b1", Text: "River Amber charter 1888"},
		{ID: "a2", Text: "Opal dispatch Quartz Violet"},
		{ID: "b2", Text: "Quartz Violet charter 1889"},
		{ID: "a3", Text: "Topaz dispatch Maple Junction"},
		{ID: "b3", Text: "Maple Junction charter 1890"},
		{ID: "x1", Text: "Cobalt ledger decoy station"},
	}
	groups := []catalog.Group{
		{Name: "mixed", IDs: []string{"a1", "x1"}},
		{Name: "blue", IDs: []string{"a2", "b2"}},
		{Name: "green", IDs: []string{"a3", "b3"}},
		{Name: "red", IDs: []string{"b1"}},
	}
	return notes, groups
}

func allIDs(notes []catalog.Note) []string {
	ids := make([]string, len(notes))
	for i, n := range notes {
		ids[i] = n.ID
	}
	slices.Sort(ids)
	return ids
}

func startFixture(t *testing.T, initialLinks []retrieval.OverlayLink) (*engine.Coordinator, []catalog.Note, []catalog.Group, retrieval.Revision) {
	t.Helper()
	c := engine.New()
	notes, groups := fixtureNotes()
	rev, err := retrieval.Start(c, testScope, notes, groups, initialLinks)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	return c, notes, groups, rev
}

func openAt(t *testing.T, c *engine.Coordinator, scope string, wantVer uint64) *retrieval.Reader {
	t.Helper()
	v, err := c.View(scope)
	if err != nil {
		t.Fatalf("View(%q): %v", scope, err)
	}
	r, err := retrieval.OpenReader(v, scope)
	if err != nil {
		t.Fatalf("OpenReader(%q): %v", scope, err)
	}
	if r.Version() != wantVer {
		t.Fatalf("reader version = %d, want %d", r.Version(), wantVer)
	}
	return r
}

func hitIDs(notes []catalog.Note) []string {
	ids := make([]string, len(notes))
	for i, n := range notes {
		ids[i] = n.ID
	}
	return ids
}

func TestCanonicalPersistenceDigestAndTamperRejection(t *testing.T) {
	notes, groups := fixtureNotes()
	initial := []retrieval.OverlayLink{
		{Anchor: "a1", Target: "b1", Kind: "direct", DF: 2, Weight: 150},
		{Anchor: "a2", Target: "b2", Kind: "phrase", Term: "quartz violet", DF: 2, Weight: 120},
	}

	c1 := engine.New()
	rev1, err := retrieval.Start(c1, testScope, notes, groups, initial)
	if err != nil {
		t.Fatal(err)
	}
	if rev1.Version != 1 || len(rev1.StateDigest) != 64 || len(rev1.TopologyDigest) != 64 || len(rev1.DocDigest) != 64 {
		t.Fatalf("unexpected revision: %+v", rev1)
	}

	// Reversed inputs must yield byte-identical canonical JSON and identical digests.
	revNotes := slices.Clone(notes)
	slices.Reverse(revNotes)
	revGroups := make([]catalog.Group, len(groups))
	for i, g := range groups {
		ids := slices.Clone(g.IDs)
		slices.Reverse(ids)
		revGroups[len(groups)-1-i] = catalog.Group{Name: g.Name, IDs: ids}
	}
	revLinks := slices.Clone(initial)
	slices.Reverse(revLinks)

	c2 := engine.New()
	rev2, err := retrieval.Start(c2, testScope, revNotes, revGroups, revLinks)
	if err != nil {
		t.Fatal(err)
	}
	if rev1 != rev2 {
		t.Fatalf("canonical order mismatch: %+v vs %+v", rev1, rev2)
	}

	v1, err := c1.View(testScope)
	if err != nil {
		t.Fatal(err)
	}
	raw1, _, err := v1.Read(testScope)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := c2.View(testScope)
	if err != nil {
		t.Fatal(err)
	}
	raw2, _, err := v2.Read(testScope)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw1, raw2) {
		t.Fatal("persisted JSON differed under input permutation")
	}

	// Check SHA-256 digest in persisted envelope matches canonical state JSON.
	var env struct {
		Format string          `json:"format"`
		Digest string          `json:"digest"`
		State  json.RawMessage `json:"state"`
	}
	if err := json.Unmarshal(raw1, &env); err != nil {
		t.Fatal(err)
	}
	if env.Format != retrieval.Schema || env.Digest != rev1.StateDigest {
		t.Fatalf("envelope mismatch: %+v", env)
	}
	gotSum := fmt.Sprintf("%x", sha256.Sum256(env.State))
	if gotSum != env.Digest {
		t.Fatalf("state sha256 = %s, want %s", gotSum, env.Digest)
	}

	// Verify tamper rejection across fields, digests, extra keys, duplicate keys, and format.
	tamperCases := [][2]string{
		{retrieval.Schema, "memoria-retrieval-overlay-v2"},
		{env.Digest, strings.Repeat("0", 64)},
		{`"weight":150`, `"weight":999`},
		{`"name":"mixed"`, `"name":"tampered"`},
		{`"wave":0`, `"wave":1`},
		{`"wave":0`, `"wave":0,"extra":1`},
		{`"wave":0`, `"wave":1,"wave":0`},
		{`"format":`, `"format": `},
	}
	for _, tc := range tamperCases {
		bad := bytes.Replace(raw1, []byte(tc[0]), []byte(tc[1]), 1)
		if bytes.Equal(raw1, bad) {
			t.Fatalf("tamper pattern missed: %q", tc[0])
		}
		forged := engine.New()
		if _, err := forged.Publish(testScope, 0, bad); err != nil {
			t.Fatal(err)
		}
		fv, err := forged.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		if r, err := retrieval.OpenReader(fv, testScope); r != nil || !errors.Is(err, retrieval.ErrState) {
			t.Fatalf("accepted tampered payload (%v): r=%v err=%v", tc, r, err)
		}
	}

	// Snapshot Save/Load round-trip preserves exact state and digests.
	var snap bytes.Buffer
	if err := c1.Save(&snap); err != nil {
		t.Fatal(err)
	}
	loaded, err := engine.Load(&snap)
	if err != nil {
		t.Fatal(err)
	}
	lr := openAt(t, loaded, testScope, 1)
	if lr.StateDigest() != rev1.StateDigest || lr.TopologyDigest() != rev1.TopologyDigest {
		t.Fatalf("loaded digests mismatch: %s / %s", lr.StateDigest(), lr.TopologyDigest())
	}
}

func TestPinnedViewExactGrantsAndShrinkage(t *testing.T) {
	initial := []retrieval.OverlayLink{
		{Anchor: "a1", Target: "b1", Kind: "direct", DF: 2, Weight: 150},
		{Anchor: "a3", Target: "b3", Kind: "direct", DF: 2, Weight: 150},
	}
	c, notes, _, _ := startFixture(t, initial)
	if _, err := c.Publish("other/scope", 0, []byte("secret")); err != nil {
		t.Fatal(err)
	}

	// Ungranted or missing scope errors.
	vDenied, err := c.View("other/scope", "absent/scope")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := retrieval.OpenReader(vDenied, testScope); !errors.Is(err, engine.ErrDenied) {
		t.Fatalf("expected ErrDenied, got %v", err)
	}
	if _, err := retrieval.OpenReader(vDenied, "absent/scope"); !errors.Is(err, engine.ErrMissing) {
		t.Fatalf("expected ErrMissing, got %v", err)
	}

	v1, err := c.View(testScope)
	if err != nil {
		t.Fatal(err)
	}
	r1, err := retrieval.OpenReader(v1, testScope)
	if err != nil {
		t.Fatal(err)
	}

	// Mutate Coordinator at version 2 (delete a1<->b1); r1 must stay pinned to version 1.
	learner, err := retrieval.NewLearner(retrieval.LearnerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := learner.Apply(t.Context(), c, testScope, 1, retrieval.Edit{
		Kind: retrieval.EditDeleteLink,
		Link: &initial[0],
	}); err != nil {
		t.Fatal(err)
	}
	r2 := openAt(t, c, testScope, 2)

	ids := allIDs(notes)
	// Version 1 has a1<->b1 link: "River Amber" or "Cobalt" with a1 allowed finds b1 in slot 2.
	hitsV1, err := r1.Search("Cobalt", ids, 2)
	if err != nil {
		t.Fatal(err)
	}
	// Cobalt matches a1 (and x1, both have "Cobalt"); with link a1<->b1, b1 outscores x1 for slot 2.
	if got := hitIDs(hitsV1); !slices.Equal(got, []string{"a1", "b1"}) {
		t.Fatalf("pinned r1 hits = %v, want [a1 b1]", got)
	}
	// Version 2 deleted a1<->b1, so Cobalt falls back to lexical [a1, x1].
	hitsV2, err := r2.Search("Cobalt", ids, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := hitIDs(hitsV2); !slices.Equal(got, []string{"a1", "x1"}) {
		t.Fatalf("r2 hits = %v, want [a1 x1]", got)
	}

	// Exact grants: links NEVER expand allowedIDs. Excluding b1 from allowedIDs blocks b1 even on r1.
	restricted := []string{"a1", "a2", "a3"}
	hitsRestricted, err := r1.Search("Cobalt", restricted, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := hitIDs(hitsRestricted); !slices.Equal(got, []string{"a1"}) {
		t.Fatalf("link expanded allowedIDs: got %v, want [a1]", got)
	}
	hitsBudgetRestricted, err := r1.SearchBudgeted("Cobalt", restricted, 2, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if got := hitIDs(hitsBudgetRestricted); !slices.Equal(got, []string{"a1"}) {
		t.Fatalf("SearchBudgeted expanded allowedIDs: got %v, want [a1]", got)
	}

	// Context shrinkage via slot limit & SearchBudgeted maxBytes.
	// Query "Topaz dispatch" matches a3 (Topaz+dispatch), b3 (via link a3<->b3), and a1, a2 (dispatch).
	full, err := r1.SearchBudgeted("Topaz dispatch", ids, 4, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if got := hitIDs(full); !slices.Equal(got, []string{"a3", "b3", "a1", "a2"}) {
		t.Fatalf("full budgeted hits = %v, want [a3 b3 a1 a2]", got)
	}
	slotOne, err := r1.SearchBudgeted("Topaz dispatch", ids, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if got := hitIDs(slotOne); !slices.Equal(got, []string{"a3"}) {
		t.Fatalf("slot=1 hits = %v, want [a3]", got)
	}

	cost0 := len(full[0].ID) + len(full[0].Text)
	cost1 := len(full[1].ID) + len(full[1].Text)
	exactTwo, err := r1.SearchBudgeted("Topaz dispatch", ids, 4, cost0+cost1)
	if err != nil {
		t.Fatal(err)
	}
	if got := hitIDs(exactTwo); !slices.Equal(got, []string{"a3", "b3"}) {
		t.Fatalf("exactTwo hits = %v, want [a3 b3]", got)
	}
	shrinkToOne, err := r1.SearchBudgeted("Topaz dispatch", ids, 4, cost0+cost1-1)
	if err != nil {
		t.Fatal(err)
	}
	if got := hitIDs(shrinkToOne); !slices.Equal(got, []string{"a3"}) {
		t.Fatalf("shrinkToOne hits = %v, want [a3]", got)
	}
	shrinkToZero, err := r1.SearchBudgeted("Topaz dispatch", ids, 4, cost0-1)
	if err != nil {
		t.Fatal(err)
	}
	if shrinkToZero == nil || len(shrinkToZero) != 0 {
		t.Fatalf("shrinkToZero = %#v, want empty non-nil slice", shrinkToZero)
	}

	// Invalid Search / SearchBudgeted requests fail with recall.ErrQuery.
	for _, badIDs := range [][]string{nil, {}, {"a1", "a1"}, {"a1", "foreign"}} {
		if _, err := r1.Search("Cobalt", badIDs, 2); !errors.Is(err, recall.ErrQuery) {
			t.Fatalf("accepted invalid ids %v: %v", badIDs, err)
		}
		if _, err := r1.SearchBudgeted("Cobalt", badIDs, 2, 100); !errors.Is(err, recall.ErrQuery) {
			t.Fatalf("SearchBudgeted accepted invalid ids %v: %v", badIDs, err)
		}
	}
	for _, badLimit := range []int{0, -1, 17} {
		if _, err := r1.Search("Cobalt", ids, badLimit); !errors.Is(err, recall.ErrQuery) {
			t.Fatalf("accepted limit %d: %v", badLimit, err)
		}
	}
	for _, badBytes := range []int{0, -5} {
		if _, err := r1.SearchBudgeted("Cobalt", ids, 2, badBytes); !errors.Is(err, recall.ErrQuery) {
			t.Fatalf("accepted maxBytes %d: %v", badBytes, err)
		}
	}

	// Returned Inventory and Overlay are defensive copies.
	inv, ver := r1.Inventory()
	inv[0].Name = "mutated"
	inv[0].IDs[0] = "mutated"
	ov := r1.Overlay()
	ov.Links[0].Weight = 9999
	inv2, ver2 := r1.Inventory()
	if ver != 1 || ver2 != 1 || inv2[0].Name == "mutated" || r1.Overlay().Links[0].Weight == 9999 {
		t.Fatal("reader internal state aliased")
	}
}

func TestStaleVersionAndConcurrentPublish(t *testing.T) {
	c, notes, groups, _ := startFixture(t, nil)
	if _, err := retrieval.Start(c, testScope, notes, groups, nil); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("duplicate Start err = %v, want ErrStale", err)
	}

	learner, err := retrieval.NewLearner(retrieval.LearnerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	wave := []retrieval.PracticeObservation{
		{
			Question: "Which charter belongs to Cobalt?",
			Returned: []string{"a1", "x1"},
			Required: []string{"a1", "b1"},
			MissKind: retrieval.MissFailedJoin,
		},
	}

	if _, err := learner.LearnWave(t.Context(), c, testScope, 0, wave); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("stale expected=0 err = %v, want ErrStale", err)
	}
	if _, err := learner.LearnWave(t.Context(), c, testScope, 99, wave); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("stale expected=99 err = %v, want ErrStale", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := learner.LearnWave(ctx, c, testScope, 1, wave); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled LearnWave err = %v, want context.Canceled", err)
	}

	pinned := openAt(t, c, testScope, 1)
	ids := allIDs(notes)

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			_, err := learner.LearnWave(t.Context(), c, testScope, 1, wave)
			errs <- err
			// Concurrent reads on pinned version 1 must stay consistent and race-free.
			h, qErr := pinned.Search("Cobalt", ids, 2)
			if qErr != nil || !slices.Equal(hitIDs(h), []string{"a1", "x1"}) {
				t.Errorf("pinned read drifted: hits=%v err=%v", h, qErr)
			}
		})
	}
	wg.Wait()
	close(errs)

	won := 0
	for err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, engine.ErrStale):
		default:
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("concurrent winners = %d, want 1", won)
	}

	r2 := openAt(t, c, testScope, 2)
	h2, err := r2.Search("Cobalt", ids, 2)
	if err != nil || !slices.Equal(hitIDs(h2), []string{"a1", "b1"}) {
		t.Fatalf("post-learn hits = %v, err=%v", hitIDs(h2), err)
	}
}

func TestDiagnosticSelectivityAndEditKindsWithLosslessUndo(t *testing.T) {
	consultCfg := retrieval.ConsultationConfig{MaxConsults: 2, SlotLimit: 2, MaxBytes: 512}
	learner, err := retrieval.NewLearner(retrieval.LearnerConfig{
		CooldownWaves: 3,
		DefaultWeight: 150,
		Consultation:  consultCfg,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("noop on ok unobserved and late_answer without key leakage", func(t *testing.T) {
		c, _, _, rev0 := startFixture(t, nil)
		r0 := openAt(t, c, testScope, 1)
		wave := []retrieval.PracticeObservation{
			{Question: "SENTINEL_OK", Returned: []string{"a1"}, Required: []string{"a1"}, MissKind: retrieval.MissOK},
			{Question: "SENTINEL_ABSTAIN_OK", Returned: nil, Required: nil, MissKind: retrieval.MissOK},
			{Question: "SENTINEL_UNOBSERVED", Returned: []string{"x1"}, Required: nil, MissKind: retrieval.MissUnobserved},
			{Question: "SENTINEL_UNOBSERVED_WITH_REQ", Returned: []string{"x1"}, Required: []string{"a1", "b1"}, MissKind: retrieval.MissUnobserved},
			{Question: "SENTINEL_LATE_ANSWER", Returned: []string{"x1"}, Required: []string{"a1", "b1"}, MissKind: retrieval.MissLateAnswer},
		}
		res, err := learner.LearnWave(t.Context(), c, testScope, 1, wave)
		if err != nil {
			t.Fatal(err)
		}
		if res.Proposal.Edit.Kind != retrieval.EditNoop || !res.Proposal.ConsultationFixed || res.Proposal.Consultation != consultCfg {
			t.Fatalf("unexpected proposal: %+v", res.Proposal)
		}
		if res.Revision.TopologyDigest != rev0.TopologyDigest || res.Revision.Version != 2 {
			t.Fatalf("noop modified topology or version: %+v", res.Revision)
		}
		// Ensure practice question strings never leak into Coordinator state.
		v, err := c.View(testScope)
		if err != nil {
			t.Fatal(err)
		}
		raw, _, err := v.Read(testScope)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("SENTINEL_")) {
			t.Fatal("practice question leaked into Coordinator persisted JSON")
		}
		// Mixed wave ignores unobserved/late_answer and acts on actionable failed_join.
		mixed := append(slices.Clone(wave), retrieval.PracticeObservation{
			Question: "SENTINEL_JOIN",
			Returned: []string{"a2"},
			Required: []string{"a2", "b2"},
			MissKind: retrieval.MissFailedJoin,
		})
		prop, err := learner.Propose(r0, mixed)
		if err != nil {
			t.Fatal(err)
		}
		if prop.Edit.Kind != retrieval.EditAddLink || prop.Edit.Link == nil ||
			prop.Edit.Link.A != "a2" || prop.Edit.Link.B != "b2" {
			t.Fatalf("expected add_link a2<->b2, got %+v", prop.Edit)
		}
		if prop.Diagnostics.Unobserved != 2 || prop.Diagnostics.LateAnswer != 1 || prop.Diagnostics.FailedJoin != 1 {
			t.Fatalf("unexpected diagnostics: %+v", prop.Diagnostics)
		}
	})

	t.Run("add_link from missed_retrieval and lossless undo", func(t *testing.T) {
		c, notes, _, rev0 := startFixture(t, nil)
		r0 := openAt(t, c, testScope, 1)
		beforeLinks := r0.Overlay().Links
		beforeRooms, _ := r0.Inventory()

		res, err := learner.LearnWave(t.Context(), c, testScope, 1, []retrieval.PracticeObservation{
			{
				Question: "Maple charter year?",
				Returned: []string{"a3"},
				Required: []string{"a3", "b3"},
				MissKind: retrieval.MissMissedRetrieval,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Proposal.Edit.Kind != retrieval.EditAddLink || res.Proposal.Edit.Undo == nil || res.Proposal.Edit.Undo.Kind != retrieval.EditDeleteLink {
			t.Fatalf("unexpected add_link edit: %+v", res.Proposal.Edit)
		}
		r1 := openAt(t, c, testScope, 2)
		if r1.TopologyDigest() == rev0.TopologyDigest {
			t.Fatal("topology digest did not change after add_link")
		}
		hits, err := r1.Search("Topaz", allIDs(notes), 2)
		if err != nil || !slices.Equal(hitIDs(hits), []string{"a3", "b3"}) {
			t.Fatalf("after add_link got %v, err=%v", hitIDs(hits), err)
		}

		// Lossless Undo rollback.
		rb, err := learner.Rollback(t.Context(), c, testScope, 2, res.Proposal.Edit)
		if err != nil {
			t.Fatal(err)
		}
		if rb.TopologyDigest != rev0.TopologyDigest {
			t.Fatalf("rollback topology digest = %s, want %s", rb.TopologyDigest, rev0.TopologyDigest)
		}
		r2 := openAt(t, c, testScope, 3)
		afterRooms, _ := r2.Inventory()
		if !reflect.DeepEqual(r2.Overlay().Links, beforeLinks) || !reflect.DeepEqual(afterRooms, beforeRooms) {
			t.Fatal("rollback did not restore exact links and rooms")
		}
		hitsAfter, err := r2.Search("Topaz", allIDs(notes), 2)
		if err != nil || !slices.Equal(hitIDs(hitsAfter), []string{"a3"}) {
			t.Fatalf("after rollback got %v, want [a3]", hitIDs(hitsAfter))
		}
	})

	t.Run("delete_link from wrong_field and lossless undo", func(t *testing.T) {
		badLink := retrieval.OverlayLink{Anchor: "a1", Target: "x1", Kind: "phrase", Term: "cobalt", DF: 2, Weight: 200}
		c, notes, _, rev0 := startFixture(t, []retrieval.OverlayLink{badLink})
		r0 := openAt(t, c, testScope, 1)

		res, err := learner.LearnWave(t.Context(), c, testScope, 1, []retrieval.PracticeObservation{
			{
				Question: "Which Cobalt note holds River Amber?",
				Returned: []string{"a1", "x1"},
				Required: []string{"a1"},
				MissKind: retrieval.MissWrongField,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Proposal.Edit.Kind != retrieval.EditDeleteLink || res.Proposal.Edit.Undo == nil || res.Proposal.Edit.Undo.Kind != retrieval.EditAddLink {
			t.Fatalf("unexpected delete_link edit: %+v", res.Proposal.Edit)
		}
		r1 := openAt(t, c, testScope, 2)
		if len(r1.Overlay().Links) != 0 {
			t.Fatalf("link not deleted: %+v", r1.Overlay().Links)
		}

		// Apply Undo directly via ApplyEdit to verify direct Undo application too.
		rb, err := retrieval.ApplyEdit(t.Context(), c, testScope, 2, *res.Proposal.Edit.Undo)
		if err != nil {
			t.Fatal(err)
		}
		if rb.TopologyDigest != rev0.TopologyDigest {
			t.Fatalf("rollback topology digest = %s, want %s", rb.TopologyDigest, rev0.TopologyDigest)
		}
		r2 := openAt(t, c, testScope, 3)
		if !reflect.DeepEqual(r2.Overlay().Links, r0.Overlay().Links) {
			t.Fatalf("exact deleted link metadata not restored: got %+v, want %+v", r2.Overlay().Links, r0.Overlay().Links)
		}
		if hits, err := r2.Search("Cobalt", allIDs(notes), 2); err != nil || !slices.Equal(hitIDs(hits), []string{"a1", "x1"}) {
			t.Fatalf("restored hits = %v, err=%v", hitIDs(hits), err)
		}
	})

	t.Run("redirect_link from failed_join and lossless undo", func(t *testing.T) {
		wrongLink := retrieval.OverlayLink{Anchor: "a1", Target: "x1", Kind: "term", Term: "cobalt", DF: 2, Weight: 200}
		c, notes, _, rev0 := startFixture(t, []retrieval.OverlayLink{wrongLink})
		r0 := openAt(t, c, testScope, 1)

		res, err := learner.LearnWave(t.Context(), c, testScope, 1, []retrieval.PracticeObservation{
			{
				Question: "Cobalt dispatch charter year?",
				Returned: []string{"a1", "x1"},
				Required: []string{"a1", "b1"},
				MissKind: retrieval.MissFailedJoin,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Proposal.Edit.Kind != retrieval.EditRedirectLink || res.Proposal.Edit.OldLink == nil || res.Proposal.Edit.NewLink == nil {
			t.Fatalf("expected redirect_link, got %+v", res.Proposal.Edit)
		}
		if res.Proposal.Edit.NewLink.A != "a1" || res.Proposal.Edit.NewLink.B != "b1" {
			t.Fatalf("redirect target = %+v, want a1<->b1", res.Proposal.Edit.NewLink)
		}

		r1 := openAt(t, c, testScope, 2)
		hits, err := r1.Search("Cobalt", allIDs(notes), 2)
		if err != nil || !slices.Equal(hitIDs(hits), []string{"a1", "b1"}) {
			t.Fatalf("after redirect got %v, want [a1 b1], err=%v", hitIDs(hits), err)
		}

		rb, err := learner.Rollback(t.Context(), c, testScope, 2, res.Proposal.Edit)
		if err != nil {
			t.Fatal(err)
		}
		if rb.TopologyDigest != rev0.TopologyDigest {
			t.Fatalf("redirect rollback digest = %s, want %s", rb.TopologyDigest, rev0.TopologyDigest)
		}
		r2 := openAt(t, c, testScope, 3)
		if !reflect.DeepEqual(r2.Overlay().Links, r0.Overlay().Links) {
			t.Fatalf("redirect rollback links = %+v, want %+v", r2.Overlay().Links, r0.Overlay().Links)
		}
	})

	t.Run("split_confused on mixed room and lossless undo", func(t *testing.T) {
		c, _, _, rev0 := startFixture(t, nil)
		r0 := openAt(t, c, testScope, 1)
		beforeRooms, _ := r0.Inventory()

		res, err := learner.LearnWave(t.Context(), c, testScope, 1, []retrieval.PracticeObservation{
			{
				Question: "River Amber dispatch",
				Returned: []string{"x1"},
				Required: []string{"a1"},
				MissKind: retrieval.MissWrongField,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Proposal.Edit.Kind != retrieval.EditSplitConfused || res.Proposal.Edit.Split == nil ||
			res.Proposal.Edit.Undo == nil || res.Proposal.Edit.Undo.Kind != retrieval.EditMergeRoom {
			t.Fatalf("expected split_confused with merge_room undo, got %+v", res.Proposal.Edit)
		}
		sp := res.Proposal.Edit.Split
		if sp.FromRoom != "mixed" || !slices.Equal(sp.MovedIDs, []string{"x1"}) || !catalog.ValidName(sp.ToRoom) {
			t.Fatalf("unexpected split details: %+v", sp)
		}

		r1 := openAt(t, c, testScope, 2)
		if r1.NoteRoom("a1") != "mixed" || r1.NoteRoom("x1") != sp.ToRoom {
			t.Fatalf("rooms after split: a1=%q x1=%q", r1.NoteRoom("a1"), r1.NoteRoom("x1"))
		}

		rb, err := learner.Rollback(t.Context(), c, testScope, 2, res.Proposal.Edit)
		if err != nil {
			t.Fatal(err)
		}
		if rb.TopologyDigest != rev0.TopologyDigest {
			t.Fatalf("split rollback digest = %s, want %s", rb.TopologyDigest, rev0.TopologyDigest)
		}
		r2 := openAt(t, c, testScope, 3)
		afterRooms, _ := r2.Inventory()
		if !reflect.DeepEqual(afterRooms, beforeRooms) {
			t.Fatalf("rooms after undo = %+v, want %+v", afterRooms, beforeRooms)
		}
	})
}

func TestOscillationSkipAndCooldownExpiry(t *testing.T) {
	learner, err := retrieval.NewLearner(retrieval.LearnerConfig{CooldownWaves: 2})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("skips add->delete reversal symmetrically and expires after cooldown", func(t *testing.T) {
		c, _, _, _ := startFixture(t, nil)

		// Wave 1: add a1<->b1.
		r1, err := learner.LearnWave(t.Context(), c, testScope, 1, []retrieval.PracticeObservation{
			{Question: "Cobalt charter?", Returned: []string{"a1"}, Required: []string{"a1", "b1"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil || r1.Proposal.Edit.Kind != retrieval.EditAddLink {
			t.Fatalf("wave 1 failed: %+v %v", r1, err)
		}

		// Wave 2: wrong_field deletes a1<->b1 (triggers reversal cooldown through wave 2+2 = 4).
		r2, err := learner.LearnWave(t.Context(), c, testScope, 2, []retrieval.PracticeObservation{
			{Question: "Cobalt only?", Returned: []string{"a1", "b1"}, Required: []string{"a1"}, MissKind: retrieval.MissWrongField},
		})
		if err != nil || r2.Proposal.Edit.Kind != retrieval.EditDeleteLink {
			t.Fatalf("wave 2 failed: %+v %v", r2, err)
		}

		// Wave 3 (nextWave=3 <= 4): reversed order b1->a1 maps to same canonical edge {a1, b1}; must skip!
		r3, err := learner.LearnWave(t.Context(), c, testScope, 3, []retrieval.PracticeObservation{
			{Question: "Charter dispatch?", Returned: []string{"b1"}, Required: []string{"b1", "a1"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil {
			t.Fatal(err)
		}
		if r3.Proposal.Edit.Kind != retrieval.EditNoop || r3.Proposal.Diagnostics.SkippedOsc == 0 {
			t.Fatalf("expected oscillating canonical edge skip, got %+v", r3.Proposal)
		}

		// Wave 4 (nextWave=4 <= 4): still in cooldown -> noop.
		r4, err := learner.LearnWave(t.Context(), c, testScope, 4, []retrieval.PracticeObservation{
			{Question: "Charter dispatch?", Returned: []string{"b1"}, Required: []string{"b1", "a1"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil || r4.Proposal.Edit.Kind != retrieval.EditNoop {
			t.Fatalf("wave 4 expected noop during cooldown, got %+v %v", r4.Proposal, err)
		}

		// Wave 5 (nextWave=5 > 4): cooldown expired -> eligible again.
		r5, err := learner.LearnWave(t.Context(), c, testScope, 5, []retrieval.PracticeObservation{
			{Question: "Charter dispatch?", Returned: []string{"b1"}, Required: []string{"b1", "a1"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil || r5.Proposal.Edit.Kind != retrieval.EditAddLink {
			t.Fatalf("wave 5 expected add_link after cooldown expiry, got %+v %v", r5.Proposal, err)
		}
	})

	t.Run("skips undone edge and falls back to non-oscillating edge", func(t *testing.T) {
		c, _, _, _ := startFixture(t, nil)

		res1, err := learner.LearnWave(t.Context(), c, testScope, 1, []retrieval.PracticeObservation{
			{Question: "Cobalt charter?", Returned: []string{"a1"}, Required: []string{"a1", "b1"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := learner.Rollback(t.Context(), c, testScope, 2, res1.Proposal.Edit); err != nil {
			t.Fatal(err)
		}

		// Next wave has BOTH reversed {a1, b1} and fresh {a2, b2}; learner skips {a1, b1} and chooses {a2, b2}.
		res3, err := learner.LearnWave(t.Context(), c, testScope, 3, []retrieval.PracticeObservation{
			{Question: "Cobalt charter?", Returned: []string{"a1"}, Required: []string{"a1", "b1"}, MissKind: retrieval.MissFailedJoin},
			{Question: "Opal charter?", Returned: []string{"a2"}, Required: []string{"a2", "b2"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res3.Proposal.Diagnostics.SkippedOsc == 0 {
			t.Fatalf("expected skipped oscillating edge count > 0: %+v", res3.Proposal.Diagnostics)
		}
		if res3.Proposal.Edit.Kind != retrieval.EditAddLink || res3.Proposal.Edit.Link.A != "a2" || res3.Proposal.Edit.Link.B != "b2" {
			t.Fatalf("expected fallback add_link a2<->b2, got %+v", res3.Proposal.Edit)
		}
	})

	t.Run("skips undone split_confused within cooldown", func(t *testing.T) {
		c, _, _, _ := startFixture(t, nil)
		wave := []retrieval.PracticeObservation{
			{Question: "River Amber dispatch", Returned: []string{"x1"}, Required: []string{"a1"}, MissKind: retrieval.MissWrongField},
		}
		res1, err := learner.LearnWave(t.Context(), c, testScope, 1, wave)
		if err != nil || res1.Proposal.Edit.Kind != retrieval.EditSplitConfused {
			t.Fatalf("wave 1 failed: %+v %v", res1, err)
		}
		if _, err := learner.Rollback(t.Context(), c, testScope, 2, res1.Proposal.Edit); err != nil {
			t.Fatal(err)
		}
		res3, err := learner.LearnWave(t.Context(), c, testScope, 3, wave)
		if err != nil {
			t.Fatal(err)
		}
		if res3.Proposal.Edit.Kind != retrieval.EditNoop || res3.Proposal.Diagnostics.SkippedOsc == 0 {
			t.Fatalf("expected noop with SkippedOsc>0 on recently undone room split, got %+v", res3.Proposal)
		}
	})

	t.Run("skips redirect reversal and verifies overlay digest rollback", func(t *testing.T) {
		c, _, _, _ := startFixture(t, nil)
		// Wave 1: add a1<->x1.
		w1, err := learner.LearnWave(t.Context(), c, testScope, 1, []retrieval.PracticeObservation{
			{Question: "Cobalt", Returned: []string{"a1"}, Required: []string{"a1", "x1"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil || w1.Proposal.Edit.Kind != retrieval.EditAddLink {
			t.Fatalf("wave 1 failed: %+v %v", w1, err)
		}
		// Wave 2: redirect a1<->x1 to a1<->b1 (reverses {a1, x1}).
		w2, err := learner.LearnWave(t.Context(), c, testScope, 2, []retrieval.PracticeObservation{
			{Question: "Cobalt charter", Returned: []string{"a1", "x1"}, Required: []string{"a1", "b1"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil || w2.Proposal.Edit.Kind != retrieval.EditRedirectLink {
			t.Fatalf("wave 2 failed: %+v %v", w2, err)
		}
		// Wave 3: asking to redirect back onto {a1, x1} skips oscillating {a1, x1}
		// and falls back to deleting the unreversed wrong link {a1, b1}.
		w3, err := learner.LearnWave(t.Context(), c, testScope, 3, []retrieval.PracticeObservation{
			{Question: "Cobalt decoy", Returned: []string{"a1", "b1"}, Required: []string{"a1", "x1"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil || w3.Proposal.Edit.Kind != retrieval.EditDeleteLink || w3.Proposal.Diagnostics.SkippedOsc == 0 {
			t.Fatalf("wave 3 expected delete_link fallback with SkippedOsc>0, got %+v %v", w3.Proposal, err)
		}
		// Wave 4: now {a1, b1} has also been reversed, so re-adding {a1, b1} is skipped -> noop.
		w4, err := learner.LearnWave(t.Context(), c, testScope, 4, []retrieval.PracticeObservation{
			{Question: "Cobalt charter", Returned: []string{"a1"}, Required: []string{"a1", "b1"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil || w4.Proposal.Edit.Kind != retrieval.EditNoop || w4.Proposal.Diagnostics.SkippedOsc == 0 {
			t.Fatalf("wave 4 expected oscillation skip noop for {a1, b1}, got %+v %v", w4.Proposal, err)
		}

		// Verify pure in-memory State.Apply + Undo restores Overlay.Digest() losslessly.
		r4 := openAt(t, c, testScope, 5)
		s0 := r4.State()
		d0, err := s0.Overlay.Digest()
		if err != nil {
			t.Fatal(err)
		}
		prop, err := learner.Propose(r4, []retrieval.PracticeObservation{
			{Question: "Opal charter", Returned: []string{"a2"}, Required: []string{"a2", "b2"}, MissKind: retrieval.MissFailedJoin},
		})
		if err != nil || prop.Edit.Kind != retrieval.EditAddLink {
			t.Fatalf("propose failed: %+v %v", prop, err)
		}
		s1, err := s0.Apply(prop.Edit)
		if err != nil {
			t.Fatal(err)
		}
		d1, err := s1.Overlay.Digest()
		if err != nil || d1 == d0 {
			t.Fatalf("expected changed overlay digest, got %s vs %s (%v)", d1, d0, err)
		}
		s2, err := s1.Apply(*prop.Edit.Undo)
		if err != nil {
			t.Fatal(err)
		}
		d2, err := s2.Overlay.Digest()
		if err != nil || d2 != d0 {
			t.Fatalf("overlay digest after undo = %s, want %s (%v)", d2, d0, err)
		}
	})
}

func TestInvalidObservationsAndEditsRejected(t *testing.T) {
	c, _, _, _ := startFixture(t, nil)
	r := openAt(t, c, testScope, 1)
	learner, err := retrieval.NewLearner(retrieval.LearnerConfig{})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := retrieval.NewLearner(retrieval.LearnerConfig{CooldownWaves: -1}); !errors.Is(err, retrieval.ErrState) {
		t.Fatalf("negative cooldown err = %v", err)
	}
	if _, err := retrieval.NewLearner(retrieval.LearnerConfig{DefaultWeight: retrieval.MaxLinkWeight + 1}); !errors.Is(err, retrieval.ErrState) {
		t.Fatalf("excessive weight err = %v", err)
	}
	dupOverlay := retrieval.LinkOverlay{
		Links: []retrieval.OverlayLink{
			{Anchor: "a1", Target: "b1"},
			{Anchor: "b1", Target: "a1"},
		},
	}
	if _, err := dupOverlay.Digest(); !errors.Is(err, retrieval.ErrState) {
		t.Fatalf("duplicate overlay digest err = %v, want ErrState", err)
	}
	var nilReader *retrieval.Reader
	if nilReader.Version() != 0 || nilReader.Digest() != "" || nilReader.StateDigest() != "" ||
		nilReader.TopologyDigest() != "" || nilReader.NoteRoom("a1") != "" {
		t.Fatal("nil reader returned non-zero metadata")
	}
	if _, err := nilReader.Search("Cobalt", []string{"a1"}, 1); !errors.Is(err, recall.ErrQuery) {
		t.Fatalf("nil reader Search err = %v, want ErrQuery", err)
	}
	if _, err := nilReader.SearchBudgeted("Cobalt", []string{"a1"}, 1, 100); !errors.Is(err, recall.ErrQuery) {
		t.Fatalf("nil reader SearchBudgeted err = %v, want ErrQuery", err)
	}
	badReversalState := r.State()
	badReversalState.Overlay.Reversals = []retrieval.EdgeCooldown{
		{A: "a1", B: "b1", LastOp: "added", LastWave: 0},
	}
	if _, err := badReversalState.Digest(); !errors.Is(err, retrieval.ErrState) {
		t.Fatalf("zero LastWave reversal err = %v, want ErrState", err)
	}
	badSplitState := r.State()
	badSplitState.Overlay.SplitReversals = []retrieval.SplitCooldown{
		{Room: "mixed", ID: "x1", CooldownUntil: 0, Reversals: 0},
	}
	if _, err := badSplitState.Digest(); !errors.Is(err, retrieval.ErrState) {
		t.Fatalf("zero split reversal err = %v, want ErrState", err)
	}
	if _, err := learner.Propose(r, nil); !errors.Is(err, retrieval.ErrFeedback) {
		t.Fatalf("nil wave err = %v", err)
	}
	for _, bad := range []retrieval.PracticeObservation{
		{Question: "valid", Returned: []string{"a1"}, Required: []string{"a1"}, MissKind: "bogus"},
		{Question: "   ", Returned: []string{"a1"}, Required: []string{"a1"}, MissKind: retrieval.MissOK},
		{Question: "\xff", Returned: []string{"a1"}, Required: []string{"a1"}, MissKind: retrieval.MissOK},
		{Question: "valid", Returned: []string{"unknown"}, Required: []string{"a1"}, MissKind: retrieval.MissFailedJoin},
		{Question: "valid", Returned: []string{"a1", "a1"}, Required: []string{"a1"}, MissKind: retrieval.MissFailedJoin},
		{Question: "valid", Returned: []string{"a1"}, Required: []string{"unknown"}, MissKind: retrieval.MissFailedJoin},
		{Question: "valid", Returned: []string{"a1"}, Required: []string{"a1", "a1"}, MissKind: retrieval.MissFailedJoin},
		{Question: "valid", Returned: []string{"a1"}, Required: nil, MissKind: retrieval.MissFailedJoin},
		{Question: "valid", Returned: []string{"a1"}, Required: nil, MissKind: retrieval.MissWrongField},
	} {
		if _, err := learner.Propose(r, []retrieval.PracticeObservation{bad}); !errors.Is(err, retrieval.ErrFeedback) {
			t.Fatalf("accepted invalid observation %+v: %v", bad, err)
		}
	}

	// Invalid edits must be rejected cleanly without changing state.
	for _, badEdit := range []retrieval.Edit{
		{Kind: "bogus"},
		{Kind: retrieval.EditAddLink},
		{Kind: retrieval.EditAddLink, Link: &retrieval.OverlayLink{Anchor: "a1", Target: "a1"}},
		{Kind: retrieval.EditAddLink, Link: &retrieval.OverlayLink{Anchor: "a1", Target: "b1", Term: "\xff"}},
		{Kind: retrieval.EditAddLink, Link: &retrieval.OverlayLink{Anchor: "a1", Target: "b1", Weight: retrieval.MaxLinkWeight + 1}},
		{Kind: retrieval.EditAddLink, Link: &retrieval.OverlayLink{Anchor: "a1", Target: "unknown"}},
		{Kind: retrieval.EditDeleteLink, Link: &retrieval.OverlayLink{Anchor: "a1", Target: "b1"}},
		{Kind: retrieval.EditRedirectLink, OldLink: &retrieval.OverlayLink{Anchor: "a1", Target: "x1"}, NewLink: &retrieval.OverlayLink{Anchor: "a1", Target: "b1"}},
		{Kind: retrieval.EditSplitConfused, Split: &retrieval.RoomSplit{FromRoom: "mixed", ToRoom: "blue", MovedIDs: []string{"x1"}}},
		{Kind: retrieval.EditSplitConfused, Split: &retrieval.RoomSplit{FromRoom: "mixed", ToRoom: "new-room", MovedIDs: []string{"a1", "x1"}}},
		{Kind: retrieval.EditMergeRoom, Split: &retrieval.RoomSplit{FromRoom: "mixed", ToRoom: "red", MovedIDs: []string{"missing"}}},
	} {
		if _, err := learner.Apply(t.Context(), c, testScope, 1, badEdit); !errors.Is(err, retrieval.ErrEdit) {
			t.Fatalf("accepted invalid edit %+v: err=%v", badEdit, err)
		}
	}
	if _, err := learner.Rollback(t.Context(), c, testScope, 1, retrieval.Edit{Kind: retrieval.EditAddLink}); !errors.Is(err, retrieval.ErrEdit) {
		t.Fatalf("rollback without Undo err = %v", err)
	}
}

func TestLosslessRollbackMetadataAndInverseValidation(t *testing.T) {
	persisted := retrieval.OverlayLink{
		Anchor: "x1",
		Target: "a1",
		Kind:   "term",
		Term:   "cobalt",
		DF:     2,
		Weight: 100,
	}
	newTarget := retrieval.OverlayLink{
		Anchor: "a1",
		Target: "b1",
		Kind:   "direct",
		DF:     2,
		Weight: 150,
	}

	mismatchedCandidates := []struct {
		name string
		link retrieval.OverlayLink
	}{
		{
			name: "weight_mismatch",
			link: retrieval.OverlayLink{Anchor: "x1", Target: "a1", Kind: "term", Term: "cobalt", DF: 2, Weight: 1},
		},
		{
			name: "default_weight_mismatch",
			link: retrieval.OverlayLink{Anchor: "x1", Target: "a1", Kind: "term", Term: "cobalt", DF: 2},
		},
		{
			name: "term_mismatch",
			link: retrieval.OverlayLink{Anchor: "x1", Target: "a1", Kind: "term", Term: "amber", DF: 2, Weight: 100},
		},
		{
			name: "empty_term_mismatch",
			link: retrieval.OverlayLink{Anchor: "x1", Target: "a1", Kind: "term", Term: "", DF: 2, Weight: 100},
		},
		{
			name: "orientation_mismatch",
			link: retrieval.OverlayLink{Anchor: "a1", Target: "x1", Kind: "term", Term: "cobalt", DF: 2, Weight: 100},
		},
		{
			name: "endpoint_only_orientation_mismatch",
			link: retrieval.OverlayLink{A: "a1", B: "x1", Kind: "term", Term: "cobalt", DF: 2, Weight: 100},
		},
		{
			name: "kind_mismatch",
			link: retrieval.OverlayLink{Anchor: "x1", Target: "a1", Kind: "direct", Term: "cobalt", DF: 2, Weight: 100},
		},
		{
			name: "df_mismatch",
			link: retrieval.OverlayLink{Anchor: "x1", Target: "a1", Kind: "term", Term: "cobalt", DF: 3, Weight: 100},
		},
	}

	learner, err := retrieval.NewLearner(retrieval.LearnerConfig{})
	if err != nil {
		t.Fatal(err)
	}

	assertUnchanged := func(t *testing.T, c *engine.Coordinator, wantRev retrieval.Revision, wantLinks []retrieval.OverlayLink) {
		t.Helper()
		r := openAt(t, c, testScope, wantRev.Version)
		if r.TopologyDigest() != wantRev.TopologyDigest {
			t.Fatalf("topology digest changed: got %s, want %s", r.TopologyDigest(), wantRev.TopologyDigest)
		}
		if !reflect.DeepEqual(r.Overlay().Links, wantLinks) {
			t.Fatalf("links changed: got %+v, want %+v", r.Overlay().Links, wantLinks)
		}
	}

	t.Run("rejects mismatched old link metadata on delete and redirect", func(t *testing.T) {
		c, _, _, rev0 := startFixture(t, []retrieval.OverlayLink{persisted})
		r0 := openAt(t, c, testScope, 1)
		wantLinks := r0.Overlay().Links
		st0 := r0.State()

		for _, mc := range mismatchedCandidates {
			badLink := mc.link
			badUndoLink := mc.link
			delEdit := retrieval.Edit{
				Kind: retrieval.EditDeleteLink,
				Link: &badLink,
				Undo: &retrieval.Edit{
					Kind: retrieval.EditAddLink,
					Link: &badUndoLink,
				},
			}
			if _, err := st0.Apply(delEdit); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("State.Apply(delete/%s) err = %v, want ErrEdit", mc.name, err)
			}
			if _, err := learner.Apply(t.Context(), c, testScope, 1, delEdit); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("learner.Apply(delete/%s) err = %v, want ErrEdit", mc.name, err)
			}
			assertUnchanged(t, c, rev0, wantLinks)

			badOld := mc.link
			newCopy := newTarget
			undoOld := newTarget
			undoNew := mc.link
			redirEdit := retrieval.Edit{
				Kind:    retrieval.EditRedirectLink,
				OldLink: &badOld,
				NewLink: &newCopy,
				Undo: &retrieval.Edit{
					Kind:    retrieval.EditRedirectLink,
					OldLink: &undoOld,
					NewLink: &undoNew,
				},
			}
			if _, err := st0.Apply(redirEdit); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("State.Apply(redirect/%s) err = %v, want ErrEdit", mc.name, err)
			}
			if _, err := learner.Apply(t.Context(), c, testScope, 1, redirEdit); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("learner.Apply(redirect/%s) err = %v, want ErrEdit", mc.name, err)
			}
			assertUnchanged(t, c, rev0, wantLinks)
		}
	})

	t.Run("rejects mismatched inverse undo against preimage on all edit kinds", func(t *testing.T) {
		c, _, _, rev0 := startFixture(t, []retrieval.OverlayLink{persisted})
		r0 := openAt(t, c, testScope, 1)
		wantLinks := r0.Overlay().Links
		st0 := r0.State()

		for _, mc := range mismatchedCandidates {
			p := persisted
			badUndo := mc.link
			badDelUndo := retrieval.Edit{
				Kind: retrieval.EditDeleteLink,
				Link: &p,
				Undo: &retrieval.Edit{
					Kind: retrieval.EditAddLink,
					Link: &badUndo,
				},
			}
			if _, err := st0.Apply(badDelUndo); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("State.Apply(delete/bad-undo-%s) err = %v, want ErrEdit", mc.name, err)
			}
			if _, err := learner.Apply(t.Context(), c, testScope, 1, badDelUndo); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("learner.Apply(delete/bad-undo-%s) err = %v, want ErrEdit", mc.name, err)
			}
			if _, err := learner.Rollback(t.Context(), c, testScope, 1, badDelUndo); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("Rollback(delete/bad-undo-%s) err = %v, want ErrEdit", mc.name, err)
			}

			nCopy := newTarget
			uOld := newTarget
			uNew := mc.link
			badRedirUndo := retrieval.Edit{
				Kind:    retrieval.EditRedirectLink,
				OldLink: &p,
				NewLink: &nCopy,
				Undo: &retrieval.Edit{
					Kind:    retrieval.EditRedirectLink,
					OldLink: &uOld,
					NewLink: &uNew,
				},
			}
			if _, err := st0.Apply(badRedirUndo); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("State.Apply(redirect/bad-undo-%s) err = %v, want ErrEdit", mc.name, err)
			}
			if _, err := learner.Apply(t.Context(), c, testScope, 1, badRedirUndo); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("learner.Apply(redirect/bad-undo-%s) err = %v, want ErrEdit", mc.name, err)
			}
			if _, err := learner.Rollback(t.Context(), c, testScope, 1, badRedirUndo); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("Rollback(redirect/bad-undo-%s) err = %v, want ErrEdit", mc.name, err)
			}
		}

		// Also reject wrong Undo kind, mismatched Undo.OldLink on redirect, bad add/split/noop Undo, and nested Undo.
		addTarget := retrieval.OverlayLink{Anchor: "a2", Target: "b2", Kind: "term", Term: "quartz", DF: 2, Weight: 120}
		addBadUndo := retrieval.OverlayLink{Anchor: "b2", Target: "a2", Kind: "term", Term: "quartz", DF: 2, Weight: 120}
		swappedNewTarget := retrieval.OverlayLink{Anchor: "b1", Target: "a1", Kind: "direct", DF: 2, Weight: 150}
		p := persisted
		nCopy := newTarget
		extraBadEdits := []retrieval.Edit{
			{
				Kind: retrieval.EditDeleteLink,
				Link: &p,
				Undo: &retrieval.Edit{Kind: retrieval.EditNoop},
			},
			{
				Kind:    retrieval.EditRedirectLink,
				OldLink: &p,
				NewLink: &nCopy,
				Undo: &retrieval.Edit{
					Kind:    retrieval.EditRedirectLink,
					OldLink: &swappedNewTarget,
					NewLink: &p,
				},
			},
			{
				Kind: retrieval.EditAddLink,
				Link: &addTarget,
				Undo: &retrieval.Edit{
					Kind: retrieval.EditDeleteLink,
					Link: &addBadUndo,
				},
			},
			{
				Kind:  retrieval.EditSplitConfused,
				Split: &retrieval.RoomSplit{FromRoom: "mixed", ToRoom: "mixed-split-1", MovedIDs: []string{"x1"}},
				Undo: &retrieval.Edit{
					Kind:  retrieval.EditMergeRoom,
					Split: &retrieval.RoomSplit{FromRoom: "mixed-split-1", ToRoom: "blue", MovedIDs: []string{"x1"}},
				},
			},
			{
				Kind: retrieval.EditNoop,
				Undo: &retrieval.Edit{Kind: retrieval.EditAddLink, Link: &addTarget},
			},
			{
				Kind: retrieval.EditNoop,
				Link: &addTarget,
			},
			{
				Kind: retrieval.EditDeleteLink,
				Link: &p,
				Undo: &retrieval.Edit{
					Kind: retrieval.EditAddLink,
					Link: &p,
					Undo: &retrieval.Edit{Kind: retrieval.EditDeleteLink, Link: &p},
				},
			},
		}
		for i, bad := range extraBadEdits {
			if _, err := learner.Apply(t.Context(), c, testScope, 1, bad); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("extraBadEdits[%d] accepted: %v", i, err)
			}
		}
		assertUnchanged(t, c, rev0, wantLinks)
	})

	t.Run("exact metadata delete and redirect rollback losslessly", func(t *testing.T) {
		c, _, _, rev0 := startFixture(t, []retrieval.OverlayLink{persisted})
		r0 := openAt(t, c, testScope, 1)
		wantLinks := r0.Overlay().Links

		p := persisted
		pUndo := persisted
		delEdit := retrieval.Edit{
			Kind: retrieval.EditDeleteLink,
			Link: &p,
			Undo: &retrieval.Edit{Kind: retrieval.EditAddLink, Link: &pUndo},
		}
		if _, err := learner.Apply(t.Context(), c, testScope, 1, delEdit); err != nil {
			t.Fatalf("exact delete failed: %v", err)
		}
		for _, mc := range mismatchedCandidates {
			badUndo := mc.link
			tampered := retrieval.Edit{
				Kind: retrieval.EditDeleteLink,
				Link: &p,
				Undo: &retrieval.Edit{Kind: retrieval.EditAddLink, Link: &badUndo},
			}
			if _, err := learner.Rollback(t.Context(), c, testScope, 2, tampered); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("Rollback accepted tampered delete Undo (%s): %v", mc.name, err)
			}
		}
		rbDel, err := learner.Rollback(t.Context(), c, testScope, 2, delEdit)
		if err != nil {
			t.Fatalf("exact delete rollback failed: %v", err)
		}
		if rbDel.TopologyDigest != rev0.TopologyDigest {
			t.Fatalf("delete rollback topology digest = %s, want %s", rbDel.TopologyDigest, rev0.TopologyDigest)
		}
		r2 := openAt(t, c, testScope, 3)
		if !reflect.DeepEqual(r2.Overlay().Links, wantLinks) {
			t.Fatalf("delete rollback links = %+v, want %+v", r2.Overlay().Links, wantLinks)
		}

		nCopy := newTarget
		uOld := newTarget
		uNew := persisted
		redirEdit := retrieval.Edit{
			Kind:    retrieval.EditRedirectLink,
			OldLink: &p,
			NewLink: &nCopy,
			Undo: &retrieval.Edit{
				Kind:    retrieval.EditRedirectLink,
				OldLink: &uOld,
				NewLink: &uNew,
			},
		}
		if _, err := learner.Apply(t.Context(), c, testScope, 3, redirEdit); err != nil {
			t.Fatalf("exact redirect failed: %v", err)
		}
		for _, mc := range mismatchedCandidates {
			badUndo := mc.link
			tampered := retrieval.Edit{
				Kind:    retrieval.EditRedirectLink,
				OldLink: &p,
				NewLink: &nCopy,
				Undo: &retrieval.Edit{
					Kind:    retrieval.EditRedirectLink,
					OldLink: &uOld,
					NewLink: &badUndo,
				},
			}
			if _, err := learner.Rollback(t.Context(), c, testScope, 4, tampered); !errors.Is(err, retrieval.ErrEdit) {
				t.Fatalf("Rollback accepted tampered redirect Undo (%s): %v", mc.name, err)
			}
		}
		rbRedir, err := learner.Rollback(t.Context(), c, testScope, 4, redirEdit)
		if err != nil {
			t.Fatalf("exact redirect rollback failed: %v", err)
		}
		if rbRedir.TopologyDigest != rev0.TopologyDigest {
			t.Fatalf("redirect rollback topology digest = %s, want %s", rbRedir.TopologyDigest, rev0.TopologyDigest)
		}
		r4 := openAt(t, c, testScope, 5)
		if !reflect.DeepEqual(r4.Overlay().Links, wantLinks) {
			t.Fatalf("redirect rollback links = %+v, want %+v", r4.Overlay().Links, wantLinks)
		}
	})
}
