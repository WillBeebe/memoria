package harness_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
	"github.com/WillBeebe/memoria/engine/recall"
)

func testNotesAndGroups() ([]catalog.Note, []catalog.Group) {
	notes := []catalog.Note{
		{ID: "a1", Text: "Cobalt dispatch River Amber"},
		{ID: "b1", Text: "River Amber charter 1888"},
		{ID: "a2", Text: "Opal dispatch Quartz Violet"},
		{ID: "b2", Text: "Quartz Violet charter 1889"},
		{ID: "a3", Text: "Topaz dispatch Maple Junction"},
		{ID: "b3", Text: "Maple Junction charter 1890"},
	}
	groups := []catalog.Group{
		{Name: "red", IDs: []string{"a1", "b1"}},
		{Name: "blue", IDs: []string{"a2", "b2"}},
		{Name: "green", IDs: []string{"a3", "b3"}},
	}
	return notes, groups
}

func TestWaveHostImmutableViewAndExactScopeGrants(t *testing.T) {
	notes, groups := testNotesAndGroups()
	if _, err := harness.NewWaveHost("Invalid/Scope", notes, groups); !errors.Is(err, engine.ErrScope) {
		t.Fatalf("expected ErrScope on invalid scope, got %v", err)
	}

	const primary = "resilience/wave"
	host, err := harness.NewWaveHost(primary, notes, groups, harness.WithStaleTTL(10))
	if err != nil {
		t.Fatal(err)
	}
	// Publish parent, child, and sibling scopes in the same coordinator.
	for _, aux := range []string{"resilience", "resilience/wave/child", "resilience/private"} {
		if _, err := host.PublishAuxiliary(aux, 0, []byte("secret-payload")); err != nil {
			t.Fatal(err)
		}
	}
	// Adding a check route pointing to "resilience/private" and a link a1<->b1 must never expand scope grants.
	v2, err := host.ApplyEdits(1, []harness.EditProposal{
		{Op: harness.OpAddLink, A: "a1", B: "b1", Kind: "direct", Confirmed: true, Boost: true, Reason: "join"},
		{Op: harness.OpInviteCheck, Source: "red", Target: "resilience/private", CheckKind: "probe", Reason: "route"},
	}, "seed link and check")
	if err != nil || v2 != 2 {
		t.Fatalf("ApplyEdits: version=%d err=%v", v2, err)
	}

	pinnedV2, err := host.View(primary)
	if err != nil {
		t.Fatal(err)
	}
	for _, ungranted := range []string{"resilience", "resilience/wave/child", "resilience/private", "other"} {
		if b, ver, err := pinnedV2.Read(ungranted); !errors.Is(err, engine.ErrDenied) || b != nil || ver != 0 {
			t.Fatalf("ungranted scope %q leaked: ver=%d err=%v", ungranted, ver, err)
		}
		if r, err := host.Open(pinnedV2, ungranted); !errors.Is(err, engine.ErrDenied) || r != nil {
			t.Fatalf("Open(%q) should return ErrDenied, got r=%v err=%v", ungranted, r, err)
		}
	}

	rV2, err := host.Open(pinnedV2, primary)
	if err != nil {
		t.Fatal(err)
	}
	// No grant expansion across links within Search: b1 is linked to a1, but omitted from allowedIDs.
	hits, err := rV2.Search("Cobalt", []string{"a1", "a2"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "a1" {
		t.Fatalf("link expanded grant to unauthorized note: %+v", hits)
	}
	// When both endpoints are granted, the link promotes b1 to slot 2.
	hits, err = rV2.Search("Cobalt", rV2.AllIDs(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].ID != "a1" || hits[1].ID != "b1" {
		t.Fatalf("expected [a1 b1], got %+v", hits)
	}

	// Mutate host to v3 and verify pinnedV2 and rV2 stay completely immutable.
	v3, err := host.ApplyEdits(2, []harness.EditProposal{
		{Op: harness.OpSetStaleTTL, StaleTTL: 24, Reason: "raise ttl"},
	}, "bump ttl")
	if err != nil || v3 != 3 {
		t.Fatalf("v3=%d err=%v", v3, err)
	}
	if rV2.Version() != 2 || rV2.StaleTTL() != 10 {
		t.Fatalf("pinned reader mutated: ver=%d ttl=%d", rV2.Version(), rV2.StaleTTL())
	}
	rV2Again, err := host.Open(pinnedV2, primary)
	if err != nil || rV2Again.Version() != 2 || rV2Again.StaleTTL() != 10 {
		t.Fatalf("pinned view mutated: ver=%d ttl=%d err=%v", rV2Again.Version(), rV2Again.StaleTTL(), err)
	}

	// Verify SearchWithAge respects StaleTTL and per-link TTL.
	staleHits, err := rV2.SearchWithAge("Cobalt", rV2.AllIDs(), 2, func(l harness.Link) int {
		return 15 // > StaleTTL 10
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(staleHits) != 1 || staleHits[0].ID != "a1" {
		t.Fatalf("stale link should have been skipped: %+v", staleHits)
	}

	// Verify private copy isolation on Reader accessors.
	inv, ver := rV2.Inventory()
	inv[0].IDs[0] = "tampered"
	links := rV2.Links()
	links[0].A = "tampered"
	checks := rV2.Checks()
	checks[0].Source = "tampered"
	inv2, ver2 := rV2.Inventory()
	if ver != 2 || ver2 != 2 || inv2[0].IDs[0] == "tampered" || rV2.Links()[0].A == "tampered" || rV2.Checks()[0].Source == "tampered" {
		t.Fatal("Reader accessor leaked mutable internal slice")
	}

	// Dispatch workers via engine.Run over immutable Views.
	v3View, err := host.View(primary)
	if err != nil {
		t.Fatal(err)
	}
	results, err := engine.Run(t.Context(), []engine.Task{
		{
			ID: "read-v2", View: pinnedV2,
			Work: func(_ context.Context, v engine.View) ([]byte, error) {
				r, err := harness.Open(v, primary)
				if err != nil {
					return nil, err
				}
				return []byte{byte(r.Version())}, nil
			},
		},
		{
			ID: "read-v3", View: v3View,
			Work: func(_ context.Context, v engine.View) ([]byte, error) {
				r, err := harness.Open(v, primary)
				if err != nil {
					return nil, err
				}
				return []byte{byte(r.Version())}, nil
			},
		},
	})
	if err != nil || results[0][0] != 2 || results[1][0] != 3 {
		t.Fatalf("engine.Run results=%v err=%v", results, err)
	}
}

func TestWaveHostStaleVersionAndConcurrentPublish(t *testing.T) {
	notes, groups := testNotesAndGroups()
	host, err := harness.NewWaveHost("resilience/race", notes, groups)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := host.ApplyEdits(0, []harness.EditProposal{{Op: harness.OpSetStaleTTL, StaleTTL: 20}}, "stale 0"); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale on expected=0, got %v", err)
	}
	if _, err := host.Extend(0, []catalog.Note{{ID: "c1", Text: "extra"}}, []catalog.Group{{Name: "red", IDs: []string{"c1"}}}, "stale extend"); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale on Extend, got %v", err)
	}

	pinned, err := host.View("resilience/race")
	if err != nil {
		t.Fatal(err)
	}

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Go(func() {
			_, err := host.ApplyEdits(1, []harness.EditProposal{
				{Op: harness.OpSetStaleTTL, StaleTTL: 20 + i, Reason: "race ttl"},
			}, "concurrent wave")
			errs <- err

			// Concurrent reads on pinned v1 must always see version 1 and initial TTL.
			r, rerr := host.Open(pinned, "resilience/race")
			if rerr != nil {
				t.Errorf("pinned read error: %v", rerr)
				return
			}
			if r.Version() != 1 || r.StaleTTL() != harness.DefaultStaleTTL {
				t.Errorf("pinned read corrupted: ver=%d ttl=%d", r.Version(), r.StaleTTL())
			}
		})
	}
	wg.Wait()
	close(errs)

	wins := 0
	for err := range errs {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, engine.ErrStale):
		default:
			t.Fatalf("unexpected error during concurrent CAS race: %v", err)
		}
	}
	if wins != 1 || host.Version() != 2 {
		t.Fatalf("expected exactly 1 CAS winner and version=2, got wins=%d version=%d", wins, host.Version())
	}
	if err := host.VerifyAudit(); err != nil {
		t.Fatalf("audit verify failed: %v", err)
	}
}

func TestWaveHostAuditTrailRollbackAndTamperDetection(t *testing.T) {
	notes, groups := testNotesAndGroups()
	host, err := harness.NewWaveHost("resilience/audit", notes, groups)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := host.ApplyEdits(1, []harness.EditProposal{
		{Op: harness.OpAddLink, A: "a1", B: "b1", Confirmed: true},
	}, "wave 1 add a1-b1")
	if err != nil || v2 != 2 {
		t.Fatal(v2, err)
	}
	v3, err := host.ApplyEdits(2, []harness.EditProposal{
		{Op: harness.OpSetStaleTTL, StaleTTL: 30},
		{Op: harness.OpInviteCheck, Source: "red", Target: "blue", CheckKind: "probe"},
	}, "wave 2 ttl and check")
	if err != nil || v3 != 3 {
		t.Fatal(v3, err)
	}

	abEntry, err := host.RecordAbstention("wave 3 no gain over equal-cost control")
	if err != nil || abEntry.Version != 3 || abEntry.Kind != "abstain" {
		t.Fatalf("RecordAbstention: %+v err=%v", abEntry, err)
	}

	// Invalid rollbacks must fail cleanly without mutating state or audit trail.
	for _, tc := range []struct {
		target uint64
		reason string
	}{
		{0, "zero target"},
		{3, "current version"},
		{99, "future version"},
		{1, "   "},
	} {
		if _, err := host.Rollback(tc.target, tc.reason); !errors.Is(err, harness.ErrInvalidRollback) {
			t.Fatalf("Rollback(%d, %q) expected ErrInvalidRollback, got %v", tc.target, tc.reason, err)
		}
	}
	if _, err := host.RollbackFrom(2, 1, "stale expected"); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("RollbackFrom expected ErrStale, got %v", err)
	}

	// Rollback to version 1 must publish version 4 (monotonically higher) without erasing history.
	v4, err := host.Rollback(1, "restore baseline after wave 2 regression")
	if err != nil || v4 != 4 {
		t.Fatalf("Rollback(1) = %d, %v", v4, err)
	}
	v4View, err := host.View("resilience/audit")
	if err != nil {
		t.Fatal(err)
	}
	r4, err := host.Open(v4View, "resilience/audit")
	if err != nil {
		t.Fatal(err)
	}
	if len(r4.Links()) != 0 || len(r4.Checks()) != 0 || r4.StaleTTL() != harness.DefaultStaleTTL {
		t.Fatalf("v4 did not restore v1 topology: links=%v checks=%v ttl=%d", r4.Links(), r4.Checks(), r4.StaleTTL())
	}

	// Second rollback to version 2 publishes version 5.
	v5, err := host.RollbackFrom(4, 2, "restore v2 link only")
	if err != nil || v5 != 5 {
		t.Fatalf("RollbackFrom(4, 2) = %d, %v", v5, err)
	}
	v5View, err := host.View("resilience/audit")
	if err != nil {
		t.Fatal(err)
	}
	r5, err := host.Open(v5View, "resilience/audit")
	if err != nil {
		t.Fatal(err)
	}
	if len(r5.Links()) != 1 || r5.Links()[0].A != "a1" || r5.Links()[0].B != "b1" {
		t.Fatalf("v5 did not restore v2 link: %+v", r5.Links())
	}

	entries := host.AuditEntries()
	if len(entries) != 6 {
		t.Fatalf("expected 6 preserved audit entries, got %d", len(entries))
	}
	wantKinds := []string{"init", "edit", "edit", "abstain", "rollback", "rollback"}
	wantVers := []uint64{1, 2, 3, 3, 4, 5}
	for i, e := range entries {
		if e.Seq != uint64(i+1) || e.Kind != wantKinds[i] || e.Version != wantVers[i] {
			t.Fatalf("entry %d mismatch: %+v", i, e)
		}
	}
	if entries[4].StateSHA256 != entries[0].StateSHA256 || entries[4].TargetVersion != 1 {
		t.Fatalf("rollback v4 digest did not match v1: %+v vs %+v", entries[4], entries[0])
	}
	if entries[5].StateSHA256 != entries[1].StateSHA256 || entries[5].TargetVersion != 2 {
		t.Fatalf("rollback v5 digest did not match v2: %+v vs %+v", entries[5], entries[1])
	}
	if err := host.VerifyAudit(); err != nil {
		t.Fatalf("VerifyAudit failed: %v", err)
	}

	// Tamper checks on exported audit entries.
	for _, mutate := range []func([]harness.AuditEntry){
		func(es []harness.AuditEntry) { es[1].Reason = "forged" },
		func(es []harness.AuditEntry) { es[2].StateSHA256 = strings.Repeat("a", 64) },
		func(es []harness.AuditEntry) { es[3].PrevEntrySHA256 = strings.Repeat("b", 64) },
		func(es []harness.AuditEntry) { es[4].Version = 2 },
		func(es []harness.AuditEntry) { es[1].Seq = 9 },
		func(es []harness.AuditEntry) { es[1].Edits[0].A = "a2" },
	} {
		tampered := host.AuditEntries()
		mutate(tampered)
		if err := harness.VerifyEntries(tampered); !errors.Is(err, harness.ErrAuditCorrupt) {
			t.Fatalf("expected ErrAuditCorrupt on tampered audit trail, got %v", err)
		}
	}
}

func TestOpenRejectsNoncanonicalOrLeakedPayloadsAndBridgeFromAdaptive(t *testing.T) {
	notes, groups := testNotesAndGroups()
	host, err := harness.NewWaveHost("resilience/canon", notes, groups)
	if err != nil {
		t.Fatal(err)
	}
	v, err := host.View("resilience/canon")
	if err != nil {
		t.Fatal(err)
	}
	raw, _, err := v.Read("resilience/canon")
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"question", "answer_key", "transcript"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("state payload leaked forbidden token %q", secret)
		}
	}

	for _, change := range [][2]string{
		{`"schema":"memoria-resilience-v1"`, `"schema":"memoria-resilience-v2"`},
		{`"stale_ttl":12`, `"stale_ttl":12,"answer_key":"312"`},
		{`"fixed":false`, `"fixed":true,"fixed":false`},
		{`"links":[]`, `"links":[{"a":"a1","b":"a1","term":"","kind":"direct","df":2,"confirmed":false,"boost":false}]`},
		{`"links":[]`, `"links":[{"a":"a1","b":"foreign","term":"","kind":"direct","df":2,"confirmed":false,"boost":false}]`},
	} {
		bad := bytes.Replace(raw, []byte(change[0]), []byte(change[1]), 1)
		if bytes.Equal(raw, bad) {
			t.Fatalf("replacement %v did not match raw", change)
		}
		forged := engine.New()
		if _, err := forged.Publish("resilience/canon", 0, bad); err != nil {
			t.Fatal(err)
		}
		fv, err := forged.View("resilience/canon")
		if err != nil {
			t.Fatal(err)
		}
		if r, err := harness.Open(fv, "resilience/canon"); r != nil || !errors.Is(err, harness.ErrState) {
			t.Fatalf("accepted forged payload %v: err=%v", change, err)
		}
	}

	// Bridge from adaptive.Start + adaptive.Learn into WaveHost.
	ac := engine.New()
	if _, err := adaptive.Start(ac, "adaptive/demo", notes, groups, false); err != nil {
		t.Fatal(err)
	}
	if _, err := adaptive.Learn(t.Context(), ac, "adaptive/demo", 1, []adaptive.Review{
		{Question: "Cobalt", Returned: []string{"a1"}, Required: []string{"a1", "b1"}},
		{Question: "Opal", Returned: []string{"a2"}, Required: []string{"a2", "b2"}},
	}); err != nil {
		t.Fatal(err)
	}
	av, err := ac.View("adaptive/demo")
	if err != nil {
		t.Fatal(err)
	}
	bridged, err := harness.NewWaveHostFromAdaptive("resilience/bridged", av, "adaptive/demo")
	if err != nil {
		t.Fatal(err)
	}
	bv, err := bridged.View("resilience/bridged")
	if err != nil {
		t.Fatal(err)
	}
	br, err := bridged.Open(bv, "resilience/bridged")
	if err != nil {
		t.Fatal(err)
	}
	hits, err := br.Search("Topaz", br.AllIDs(), 2)
	if err != nil || len(hits) != 2 || hits[0].ID != "a3" || hits[1].ID != "b3" {
		t.Fatalf("bridged host did not preserve adaptive generalization: hits=%+v err=%v", hits, err)
	}

	// Verify Fixed control rejects edits and Extend works cleanly.
	fixedHost, err := harness.NewWaveHost("resilience/fixed", notes, groups, harness.WithFixedLinks())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixedHost.ApplyEdits(1, []harness.EditProposal{{Op: harness.OpSetStaleTTL, StaleTTL: 20}}, "blocked"); !errors.Is(err, harness.ErrFixedState) {
		t.Fatalf("expected ErrFixedState, got %v", err)
	}
	newNotes := []catalog.Note{{ID: "a4", Text: "Ruby dispatch Canyon Rose"}, {ID: "b4", Text: "Canyon Rose charter 1891"}}
	newGroups := []catalog.Group{{Name: "red", IDs: []string{"a4", "b4"}}}
	vExt, err := fixedHost.Extend(1, newNotes, newGroups, "challenge intake")
	if err != nil || vExt != 2 {
		t.Fatalf("Extend failed: v=%d err=%v", vExt, err)
	}
	ev, err := fixedHost.View("resilience/fixed")
	if err != nil {
		t.Fatal(err)
	}
	er, err := fixedHost.Open(ev, "resilience/fixed")
	if err != nil {
		t.Fatal(err)
	}
	ehits, err := er.Search("Ruby", er.AllIDs(), 2)
	if err != nil || len(ehits) != 2 || ehits[0].ID != "a4" || ehits[1].ID != "b4" {
		t.Fatalf("extended fixed host search mismatch: hits=%+v err=%v", ehits, err)
	}
	// Verify portable View.Save -> engine.Load round-trip preserves exact scope without leaking other scopes.
	var snapBuf bytes.Buffer
	if err := bv.Save(&snapBuf); err != nil {
		t.Fatal(err)
	}
	loadedCoord, err := engine.Load(&snapBuf)
	if err != nil {
		t.Fatal(err)
	}
	lv, err := loadedCoord.View("resilience/bridged", "resilience/private")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := lv.Read("resilience/private"); !errors.Is(err, engine.ErrMissing) {
		t.Fatalf("expected ErrMissing for unexported scope, got %v", err)
	}
	if lr, err := harness.Open(lv, "resilience/bridged"); err != nil || lr.Version() != 1 {
		t.Fatalf("Open after Save/Load failed: lr=%v err=%v", lr, err)
	}
	if _, err := er.Search("", er.AllIDs(), 2); !errors.Is(err, recall.ErrQuery) {
		t.Fatalf("expected ErrQuery for blank question, got %v", err)
	}
}
