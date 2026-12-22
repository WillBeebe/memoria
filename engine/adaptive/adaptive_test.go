package adaptive_test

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
	"github.com/WillBeebe/memoria/engine/recall"
)

const scope = "demo/authorized"

func fixture(t *testing.T, names, fixed bool) *engine.Coordinator {
	t.Helper()
	terms := []string{"River Amber", "Quartz Violet", "Maple Junction"}
	if names {
		terms = []string{"River", "Quartz", "Maple"}
	}
	notes := []catalog.Note{
		{ID: "a1", Text: "Cobalt dispatch " + terms[0]},
		{ID: "b1", Text: terms[0] + " charter 1888"},
		{ID: "a2", Text: "Opal dispatch " + terms[1]},
		{ID: "b2", Text: terms[1] + " charter 1889"},
		{ID: "a3", Text: "Topaz dispatch " + terms[2]},
		{ID: "b3", Text: terms[2] + " charter 1890"},
	}
	groups := []catalog.Group{
		{Name: "red", IDs: []string{"a1", "b1"}},
		{Name: "blue", IDs: []string{"a2", "b2"}},
		{Name: "green", IDs: []string{"a3", "b3"}},
	}
	c := engine.New()
	if v, err := adaptive.Start(c, scope, notes, groups, fixed); v != 1 || err != nil {
		t.Fatal(v, err)
	}
	if v, err := adaptive.Start(c, scope, notes, groups, fixed); v != 0 || !errors.Is(err, engine.ErrStale) {
		t.Fatal("start overwrote existing scope", v, err)
	}
	return c
}

func pin(t *testing.T, c *engine.Coordinator) engine.View {
	t.Helper()
	v, err := c.View(scope)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func open(t *testing.T, v engine.View, version uint64) *adaptive.Reader {
	t.Helper()
	r, err := adaptive.Open(v, scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, n := r.Inventory(); n != version {
		t.Fatalf("version %d, want %d", n, version)
	}
	return r
}

func ids() []string { return []string{"a1", "a2", "a3", "b1", "b2", "b3"} }

func misses() []adaptive.Review {
	return []adaptive.Review{
		{Question: "Cobalt", Returned: []string{"a1"}, Required: []string{"a1", "b1"}},
		{Question: "Opal", Returned: []string{"a2"}, Required: []string{"a2", "b2"}},
	}
}

func expect(t *testing.T, r *adaptive.Reader, q string, eligible []string, limit int, want ...string) {
	t.Helper()
	notes, err := r.Search(q, eligible, limit)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range notes {
		got = append(got, n.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%q in %v: got %v, want %v", q, eligible, got, want)
	}
}

func TestTransferToUnreviewedPair(t *testing.T) {
	for _, kind := range []string{"phrase", "name"} {
		t.Run(kind, func(t *testing.T) {
			c := fixture(t, kind == "name", false)
			start := pin(t, c)
			before := open(t, start, 1)
			if g := before.Graph(); len(g.Groups) != 3 || len(g.Links) != 0 {
				t.Fatal("unexpected cold graph", g)
			}
			expect(t, before, "Topaz", ids(), 2, "a3")
			wave := misses()
			for i, item := range wave {
				n := uint64(i + 1)
				got, err := adaptive.Learn(t.Context(), c, scope, n, []adaptive.Review{item})
				want := adaptive.Revision{Version: n + 1, Misses: 1, Added: 1}
				if err != nil || got != want {
					t.Fatal(got, err)
				}
				if i == 0 {
					partial := open(t, pin(t, c), 2)
					expect(t, partial, "Cobalt", ids(), 2, "a1", "b1")
					expect(t, partial, "Topaz", ids(), 2, "a3")
					if g := partial.Graph(); len(g.Groups) != 3 || len(g.Links) != 1 || !g.Links[0].Confirmed || g.Links[0].Boost {
						t.Fatal("one pair caused premature transfer", g)
					}
				}
			}
			// The old reader and another reader opened on its pinned view
			// both retain the original topology while new readers adapt.
			expect(t, before, "Cobalt", ids(), 2, "a1")
			expect(t, open(t, start, 1), "Topaz", ids(), 2, "a3")
			var checkpoint bytes.Buffer
			if err := c.Save(&checkpoint); err != nil {
				t.Fatal(err)
			}
			recovered, err := engine.Load(&checkpoint)
			if err != nil {
				t.Fatal(err)
			}
			r := open(t, pin(t, recovered), 3)
			wantGroups := []catalog.Group{
				{Name: "entry-dispatch", IDs: []string{"a1", "a2", "a3"}},
				{Name: "reference-charter", IDs: []string{"b1", "b2", "b3"}},
			}
			graph := r.Graph()
			if !reflect.DeepEqual(graph.Groups, wantGroups) || len(graph.Links) != 3 {
				t.Fatal("split and merge failed", graph)
			}
			for i, e := range graph.Links {
				if e.A != wantGroups[0].IDs[i] || e.B != wantGroups[1].IDs[i] || e.Kind != kind || e.DF != 2 || e.Confirmed != (i < 2) || !e.Boost {
					t.Fatal("wrong link type, support or boost", e)
				}
			}
			graph.Groups[0].IDs[0] = "other"
			graph.Links[2].A = "other"
			if !reflect.DeepEqual(r.Graph().Groups, wantGroups) || r.Graph().Links[2].A != "a3" {
				t.Fatal("graph alias")
			}
			expect(t, r, "Topaz", ids(), 1, "a3")
			expect(t, r, "Topaz", ids(), 2, "a3", "b3")
			expect(t, r, "1890", ids(), 2, "b3", "a3")
			expect(t, r, "Topaz", []string{"a3", "b2"}, 2, "a3")
			expect(t, r, "notfound", ids(), 2)
			expect(t, r, "Topaz dispatch", ids(), 4, "a3", "b3", "a1", "a2")
		})
	}
}

func TestRepeatedPairsCannotTeachAClass(t *testing.T) {
	c := fixture(t, false, false)
	wave := []adaptive.Review{
		misses()[0],
		{Question: "1888", Returned: []string{"b1"}, Required: []string{"b1", "a1"}},
		{Question: "Cobalt?", Returned: []string{"a1"}, Required: []string{"a1", "b1"}},
	}
	got, err := adaptive.Learn(t.Context(), c, scope, 1, wave)
	if err != nil || got != (adaptive.Revision{Version: 2, Misses: 3, Added: 1}) {
		t.Fatal(got, err)
	}
	r := open(t, pin(t, c), 2)
	if g := r.Graph(); len(g.Links) != 1 || g.Links[0].Boost || len(g.Groups) != 3 {
		t.Fatal(g)
	}
	expect(t, r, "Topaz", ids(), 2, "a3")
	// A repeated miss in a later wave still contributes no second vote.
	again := []adaptive.Review{{Question: "Opal", Returned: []string{"a2"}, Required: []string{"a1", "b1"}}}
	got, err = adaptive.Learn(t.Context(), c, scope, 2, again)
	if err != nil || got.Misses != 1 || got.Added != 0 {
		t.Fatal(got, err)
	}
	if !reflect.DeepEqual(r.Graph(), open(t, pin(t, c), got.Version).Graph()) {
		t.Fatal("duplicate changed graph")
	}
}

func TestRejectWholeInvalidWave(t *testing.T) {
	c := fixture(t, false, false)
	if _, err := c.Publish("private", 0, []byte("other")); err != nil {
		t.Fatal(err)
	}
	first := misses()[0]
	for _, bad := range []adaptive.Review{
		{Question: "  COBALT  ", Returned: []string{"a1"}, Required: []string{"a1"}},
		{Question: "Opal", Returned: []string{"a1"}, Required: []string{"a2"}},
		{Question: "Opal", Required: []string{"a2"}},
		{Question: "Opal", Returned: []string{"a2"}},
		{Question: "Opal", Returned: []string{"a2"}, Required: []string{"a2", "foreign"}},
		{Question: "Opal", Returned: []string{"a2"}, Required: []string{"a2", "a2"}},
		{Question: "Opal", Returned: []string{"a2"}, Required: []string{"a2", "a1", "b2"}},
		{Question: "dispatch", Returned: []string{"a2", "a1"}, Required: []string{"a1"}},
		{Question: " ", Required: []string{"a1"}},
	} {
		rev, err := adaptive.Learn(t.Context(), c, scope, 1, []adaptive.Review{first, bad})
		if !errors.Is(err, adaptive.ErrFeedback) || rev != (adaptive.Revision{}) {
			t.Fatalf("accepted %+v: %+v %v", bad, rev, err)
		}
		if g := open(t, pin(t, c), 1).Graph(); len(g.Links) != 0 {
			t.Fatal("partial publication")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := adaptive.Learn(ctx, c, scope, 1, misses()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := adaptive.Learn(t.Context(), c, scope, 0, misses()); !errors.Is(err, engine.ErrStale) {
		t.Fatal(err)
	}
	if _, err := adaptive.Learn(t.Context(), c, scope, 1, nil); !errors.Is(err, adaptive.ErrFeedback) {
		t.Fatal(err)
	}
	if _, err := adaptive.Open(pin(t, c), "private"); !errors.Is(err, engine.ErrDenied) {
		t.Fatal(err)
	}
	r := open(t, pin(t, c), 1)
	for _, bad := range [][]string{nil, {"a1", "a1"}, {"a1", "foreign"}} {
		if got, err := r.Search("Cobalt", bad, 2); got != nil || !errors.Is(err, recall.ErrQuery) {
			t.Fatal(got, err)
		}
	}
	for _, limit := range []int{0, 17} {
		if got, err := r.Search("Cobalt", ids(), limit); got != nil || !errors.Is(err, recall.ErrQuery) {
			t.Fatal(got, err)
		}
	}
}

func TestFixedGraphRejectsFeedback(t *testing.T) {
	c := fixture(t, false, true)
	r := open(t, pin(t, c), 1)
	expect(t, r, "Cobalt", ids(), 2, "a1", "b1")
	if _, err := adaptive.Learn(t.Context(), c, scope, 1, misses()); !errors.Is(err, adaptive.ErrFeedback) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Graph(), open(t, pin(t, c), 1).Graph()) {
		t.Fatal("fixed graph changed")
	}
}

func TestConcurrentReviewsPublishOnce(t *testing.T) {
	c := fixture(t, false, false)
	pinned := open(t, pin(t, c), 1)
	var wg sync.WaitGroup
	outcomes := make(chan error, 8)
	for range cap(outcomes) {
		wg.Go(func() {
			_, err := adaptive.Learn(t.Context(), c, scope, 1, misses())
			outcomes <- err
			got, err := pinned.Search("Topaz", ids(), 2)
			if err != nil || len(got) != 1 || got[0].ID != "a3" {
				t.Error("pinned result changed", err)
			}
		})
	}
	wg.Wait()
	close(outcomes)
	won := 0
	for err := range outcomes {
		if err == nil {
			won++
		} else if !errors.Is(err, engine.ErrStale) {
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatal("publications", won)
	}
	expect(t, open(t, pin(t, c), 2), "Topaz", ids(), 2, "a3", "b3")
}
