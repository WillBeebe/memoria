package baseline_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/resilience/baseline"
	"github.com/WillBeebe/memoria/engine/recall"
)

const testScope = "resilience/test"

func sampleCatalog() ([]catalog.Note, []catalog.Group) {
	// Include:
	// - DF=2 phrase ("River Amber") and DF=2 name ("Quartz") -> active in FixedArm (DF<=4)
	// - DF=5 phrase ("Common Harbor") -> excluded by DF<=4 in FixedArm
	// - DF=2 lowercase term ("lantern") -> excluded by FixedArm (only name/phrase)
	notes := []catalog.Note{
		{ID: "a1", Text: "Cobalt dispatch River Amber Common Harbor"},
		{ID: "b1", Text: "River Amber charter 1888 Common Harbor"},
		{ID: "a2", Text: "Opal dispatch Quartz Common Harbor"},
		{ID: "b2", Text: "Quartz charter 1889 Common Harbor"},
		{ID: "a3", Text: "Topaz dispatch lantern Common Harbor"},
		{ID: "b3", Text: "lantern charter 1890"},
	}
	groups := []catalog.Group{
		{Name: "red", IDs: []string{"a1", "b1"}},
		{Name: "blue", IDs: []string{"a2", "b2"}},
		{Name: "green", IDs: []string{"a3", "b3"}},
	}
	return notes, groups
}

func allIDs() []string { return []string{"a1", "a2", "a3", "b1", "b2", "b3"} }

func hitIDs(notes []catalog.Note) []string {
	out := make([]string, len(notes))
	for i, n := range notes {
		out[i] = n.ID
	}
	return out
}

func TestFlatArmLexicalAndWaveInvariance(t *testing.T) {
	notes, groups := sampleCatalog()
	c := engine.New()
	if _, err := c.Publish("eval/keys", 0, []byte(`{"answer":"SECRET_EVAL_KEY"}`)); err != nil {
		t.Fatal(err)
	}

	arm, err := baseline.NewFlatArm(c, testScope, notes, groups)
	if err != nil {
		t.Fatal(err)
	}
	if arm.Kind() != baseline.ArmFlat || arm.Scope() != testScope || arm.Version() != 1 {
		t.Fatalf("unexpected arm metadata: %s %s %d", arm.Kind(), arm.Scope(), arm.Version())
	}
	if _, err := baseline.NewFlatArm(c, testScope, notes, groups); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale on duplicate start, got %v", err)
	}

	// Zero links and invariant graph matching cold adaptive.Start(..., false).
	g := arm.Graph()
	if len(g.Links) != 0 || len(g.Groups) != 3 {
		t.Fatalf("flat arm must have 0 links and 3 groups, got %+v", g)
	}

	// Pure lexical search matches adaptive cold start & recall.Reader identically.
	v, err := c.View(testScope)
	if err != nil {
		t.Fatal(err)
	}
	ar, err := adaptive.Open(v, testScope)
	if err != nil {
		t.Fatal(err)
	}
	queries := []string{"Cobalt", "Opal", "Topaz", "1888"}
	for _, q := range queries {
		gotFlat, err := arm.Search(q, allIDs(), 2)
		if err != nil {
			t.Fatal(err)
		}
		gotAdaptive, err := ar.Search(q, allIDs(), 2)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(gotFlat, gotAdaptive) {
			t.Fatalf("query %q: flat=%v adaptive=%v", q, hitIDs(gotFlat), hitIDs(gotAdaptive))
		}
	}
	// Verify Cobalt alone finds only a1 (no River Amber link).
	hits, err := arm.Search("Cobalt", allIDs(), 2)
	if err != nil || !slices.Equal(hitIDs(hits), []string{"a1"}) {
		t.Fatalf("expected [a1], got %v (%v)", hitIDs(hits), err)
	}

	// Across multiple waves, rankings and graph remain strictly invariant with 0 links.
	var firstHits [][]catalog.Note
	for w := 1; w <= 3; w++ {
		res, err := arm.ObserveWave(t.Context(), 1, queries, allIDs(), 2)
		if err != nil {
			t.Fatal(err)
		}
		if res.Record.Wave != w || res.Record.LinksCount != 0 || res.Record.Version != 1 {
			t.Fatalf("unexpected wave record: %+v", res.Record)
		}
		if w == 1 {
			firstHits = res.Hits
		} else if !reflect.DeepEqual(res.Hits, firstHits) {
			t.Fatalf("rankings drifted on wave %d: %v vs %v", w, res.Hits, firstHits)
		}
	}
	if len(arm.WaveHistory()) != 3 {
		t.Fatalf("expected 3 wave records, got %d", len(arm.WaveHistory()))
	}

	// Learning mutation is rejected and leaves version/graph untouched.
	reviews := []adaptive.Review{{Question: "Cobalt", Returned: []string{"a1"}, Required: []string{"a1", "b1"}}}
	if _, err := arm.Learn(t.Context(), 1, reviews); !errors.Is(err, baseline.ErrFrozen) || !errors.Is(err, adaptive.ErrFeedback) {
		t.Fatalf("expected ErrFrozen + ErrFeedback, got %v", err)
	}
	if _, err := arm.Learn(t.Context(), 99, reviews); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale, got %v", err)
	}
	if _, err := arm.ObserveWave(t.Context(), 2, queries, allIDs(), 2); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale on stale wave, got %v", err)
	}

	// Scope grant isolation and zero evaluation key leakage.
	if _, err := arm.Search("Cobalt", []string{"a1", "foreign"}, 2); !errors.Is(err, baseline.ErrUnauthorized) || !errors.Is(err, recall.ErrQuery) {
		t.Fatalf("expected ErrUnauthorized + ErrQuery, got %v", err)
	}
	if _, err := baseline.OpenFlatArm(v, "eval/keys"); !errors.Is(err, engine.ErrDenied) {
		t.Fatalf("expected ErrDenied on ungranted scope, got %v", err)
	}
	var snap bytes.Buffer
	if err := v.Save(&snap); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(snap.Bytes(), []byte("SECRET_EVAL_KEY")) {
		t.Fatal("evaluation key leaked into flat snapshot")
	}

	// Defensive copies cannot mutate internal state.
	inv, _ := arm.Inventory()
	inv[0].Name = "tampered"
	inv[0].IDs[0] = "tampered"
	gCopy := arm.Graph()
	gCopy.Groups[0].Name = "tampered"
	inv2, _ := arm.Inventory()
	if inv2[0].Name == "tampered" || inv2[0].IDs[0] == "tampered" {
		t.Fatal("Inventory mutated internal state")
	}

	// Reopen from View works identically; opening a fixed=true scope as FlatArm fails.
	reopened, err := baseline.OpenFlatArm(v, testScope)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reopened.Graph(), arm.Graph()) {
		t.Fatal("reopened flat graph differs")
	}
	fixedCoord := engine.New()
	if _, err := adaptive.Start(fixedCoord, testScope, notes, groups, true); err != nil {
		t.Fatal(err)
	}
	fv, _ := fixedCoord.View(testScope)
	if _, err := baseline.OpenFlatArm(fv, testScope); !errors.Is(err, baseline.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState opening fixed scope as FlatArm, got %v", err)
	}
}

func TestFixedArmPolicyAndMutationRejection(t *testing.T) {
	notes, groups := sampleCatalog()
	c := engine.New()
	arm, err := baseline.NewFixedArm(c, testScope, notes, groups)
	if err != nil {
		t.Fatal(err)
	}
	if arm.Kind() != baseline.ArmFixed || arm.Version() != 1 {
		t.Fatalf("unexpected fixed arm: %s %d", arm.Kind(), arm.Version())
	}

	g := arm.Graph()
	// Expect exactly 2 links: (a1,b1) phrase "river amber" DF=2, (a2,b2) name "quartz" DF=2.
	// "common harbor" has DF=5 (>4), and "lantern" has Kind="term" -> both inactive!
	if len(g.Links) != 2 {
		t.Fatalf("expected 2 fixed DF<=4 name/phrase links, got %+v", g.Links)
	}
	for _, e := range g.Links {
		if (e.Kind != "phrase" && e.Kind != "name") || e.DF > 4 || e.Confirmed || e.Boost {
			t.Fatalf("link violated fixed policy: %+v", e)
		}
	}

	// Fixed links boost second slot within allowedIDs, never beyond allowedIDs.
	hits, err := arm.Search("Cobalt", allIDs(), 2)
	if err != nil || !slices.Equal(hitIDs(hits), []string{"a1", "b1"}) {
		t.Fatalf("Cobalt expected [a1 b1], got %v (%v)", hitIDs(hits), err)
	}
	hits, err = arm.Search("Opal", allIDs(), 2)
	if err != nil || !slices.Equal(hitIDs(hits), []string{"a2", "b2"}) {
		t.Fatalf("Opal expected [a2 b2], got %v (%v)", hitIDs(hits), err)
	}
	// Term-only pair ("lantern") stays unlinked!
	hits, err = arm.Search("Topaz", allIDs(), 2)
	if err != nil || !slices.Equal(hitIDs(hits), []string{"a3"}) {
		t.Fatalf("Topaz expected [a3] (term unlinked), got %v (%v)", hitIDs(hits), err)
	}
	// Grant restriction: excluding b1 blocks link traversal to b1.
	hits, err = arm.Search("Cobalt", []string{"a1", "b2"}, 2)
	if err != nil || !slices.Equal(hitIDs(hits), []string{"a1"}) {
		t.Fatalf("restricted grant leaked ungranted neighbor b1: %v (%v)", hitIDs(hits), err)
	}

	// Reject learning mutations and preserve exact coordinator bytes.
	beforeRaw, beforeVer, err := func() ([]byte, uint64, error) {
		v, err := c.View(testScope)
		if err != nil {
			return nil, 0, err
		}
		return v.Read(testScope)
	}()
	if err != nil {
		t.Fatal(err)
	}
	wave := []adaptive.Review{
		{Question: "Topaz", Returned: []string{"a3"}, Required: []string{"a3", "b3"}},
	}
	if _, err := arm.Learn(t.Context(), 1, wave); !errors.Is(err, baseline.ErrFrozen) || !errors.Is(err, adaptive.ErrFeedback) {
		t.Fatalf("expected ErrFrozen + ErrFeedback, got %v", err)
	}
	if _, err := arm.Learn(t.Context(), 9, wave); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale, got %v", err)
	}
	vAfter, _ := c.View(testScope)
	afterRaw, afterVer, _ := vAfter.Read(testScope)
	if afterVer != beforeVer || !bytes.Equal(beforeRaw, afterRaw) {
		t.Fatal("fixed scope mutated after rejected Learn")
	}

	// Wave invariance across waves.
	r1, err := arm.ObserveWave(t.Context(), 1, []string{"Cobalt", "Opal", "Topaz"}, allIDs(), 2)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := arm.ObserveWave(t.Context(), 1, []string{"Cobalt", "Opal", "Topaz"}, allIDs(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r1.Hits, r2.Hits) || r1.Record.GraphDigest != r2.Record.GraphDigest || r1.Record.LinksCount != 2 {
		t.Fatal("fixed arm changed across waves")
	}

	// Opening a flat scope as FixedArm fails.
	flatCoord := engine.New()
	if _, err := adaptive.Start(flatCoord, testScope, notes, groups, false); err != nil {
		t.Fatal(err)
	}
	fv, _ := flatCoord.View(testScope)
	if _, err := baseline.OpenFixedArm(fv, testScope); !errors.Is(err, baseline.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState opening flat scope as FixedArm, got %v", err)
	}
}

func TestFlatAndFixedConcurrency(t *testing.T) {
	notes, groups := sampleCatalog()
	cFlat := engine.New()
	flatArm, err := baseline.NewFlatArm(cFlat, testScope, notes, groups)
	if err != nil {
		t.Fatal(err)
	}
	cFixed := engine.New()
	fixedArm, err := baseline.NewFixedArm(cFixed, testScope, notes, groups)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			for range 5 {
				hits, err := flatArm.Search("Cobalt", allIDs(), 2)
				if err != nil || !slices.Equal(hitIDs(hits), []string{"a1"}) {
					t.Errorf("concurrent flat search failed: %v %v", hits, err)
				}
				hits2, err := fixedArm.Search("Cobalt", allIDs(), 2)
				if err != nil || !slices.Equal(hitIDs(hits2), []string{"a1", "b1"}) {
					t.Errorf("concurrent fixed search failed: %v %v", hits2, err)
				}
				if _, err := flatArm.ObserveWave(context.Background(), 1, []string{"Cobalt"}, allIDs(), 2); err != nil {
					t.Errorf("concurrent flat wave failed: %v", err)
				}
				if _, err := fixedArm.Learn(context.Background(), 1, []adaptive.Review{{Question: "Topaz", Returned: []string{"a3"}, Required: []string{"a3", "b3"}}}); !errors.Is(err, baseline.ErrFrozen) {
					t.Errorf("concurrent fixed learn should fail: %v", err)
				}
			}
		})
	}
	wg.Wait()
}

func TestFlatAndFixedBindRankAllowedIDsAndStaleCoordinator(t *testing.T) {
	notes, groups := sampleCatalog()

	// BindFlatArm retains coordinator and detects external scope mutations via ErrStale.
	cFlat := engine.New()
	flatArm, err := baseline.NewFlatArm(cFlat, testScope, notes, groups)
	if err != nil {
		t.Fatal(err)
	}
	boundFlat, err := baseline.BindFlatArm(cFlat, testScope)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(boundFlat.AllowedIDs(), allIDs()) {
		t.Fatalf("unexpected flat AllowedIDs: %v", boundFlat.AllowedIDs())
	}
	ranked, err := boundFlat.Rank("Cobalt", allIDs())
	if err != nil || len(ranked) != 1 || ranked[0].ID != "a1" || ranked[0].Score <= 0 {
		t.Fatalf("unexpected flat Rank: %+v (%v)", ranked, err)
	}
	if _, err := boundFlat.Rank("Cobalt", []string{"foreign"}); !errors.Is(err, baseline.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on Rank with foreign ID, got %v", err)
	}
	if _, err := adaptive.Learn(t.Context(), cFlat, testScope, 1, []adaptive.Review{
		{Question: "Cobalt", Returned: []string{"a1"}, Required: []string{"a1", "b1"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := boundFlat.ObserveWave(t.Context(), 1, []string{"Cobalt"}, allIDs(), 2); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale on bound flat arm after coordinator advance, got %v", err)
	}

	// BindFixedArm, Scope, AllowedIDs, Inventory, WaveHistory, and stale ObserveWave.
	cFixed := engine.New()
	if _, err := baseline.NewFixedArm(cFixed, testScope, notes, groups); err != nil {
		t.Fatal(err)
	}
	boundFixed, err := baseline.BindFixedArm(cFixed, testScope)
	if err != nil {
		t.Fatal(err)
	}
	if boundFixed.Scope() != testScope || !slices.Equal(boundFixed.AllowedIDs(), allIDs()) {
		t.Fatalf("unexpected fixed metadata: scope=%s ids=%v", boundFixed.Scope(), boundFixed.AllowedIDs())
	}
	inv, ver := boundFixed.Inventory()
	if len(inv) != 3 || ver != 1 {
		t.Fatalf("unexpected fixed inventory: %+v ver=%d", inv, ver)
	}
	if _, err := boundFixed.ObserveWave(t.Context(), 1, []string{"Cobalt"}, allIDs(), 2); err != nil {
		t.Fatal(err)
	}
	if hist := boundFixed.WaveHistory(); len(hist) != 1 || hist[0].LinksCount != 2 {
		t.Fatalf("unexpected fixed wave history: %+v", hist)
	}
	if _, err := boundFixed.ObserveWave(t.Context(), 2, []string{"Cobalt"}, allIDs(), 2); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale on stale fixed ObserveWave, got %v", err)
	}

	// Check helpers and budget validation bounds.
	if !baseline.ValidCheck(baseline.CheckDepth) || baseline.ValidCheck("X") {
		t.Fatal("ValidCheck failed")
	}
	if baseline.CheckDescription(baseline.CheckView360) != "360-Viewpoint" || baseline.CheckDescription("X") != "" {
		t.Fatal("CheckDescription failed")
	}
	cs := baseline.CheckStatus{L: true, C: true}
	if !cs.IsActive(baseline.CheckLateral) || cs.IsActive(baseline.CheckDepth) || cs.IsActive("X") {
		t.Fatal("CheckStatus.IsActive failed")
	}
	badBudget := baseline.DefaultBudget()
	badBudget.MaxChecksPerEpisode = 99
	if err := badBudget.Validate(); !errors.Is(err, baseline.ErrBudget) {
		t.Fatalf("expected ErrBudget on invalid MaxChecksPerEpisode, got %v", err)
	}
	if flatArm.Scope() != testScope {
		t.Fatalf("unexpected scope: %s", flatArm.Scope())
	}
}
