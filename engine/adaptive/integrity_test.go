package adaptive_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/adaptive/internal/policy"
	"github.com/WillBeebe/memoria/engine/catalog"
)

func TestPolicyPinAndEligibility(t *testing.T) {
	source, err := os.ReadFile("policy.fari")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(source)) != policy.SourceSHA256 {
		t.Fatal("regenerate the activation decision")
	}
	for bits := range 8 {
		fixed, named, confirmed := bits&1 != 0, bits&2 != 0, bits&4 != 0
		for df := uint64(0); df <= 17; df++ {
			for votes := uint64(0); votes <= 3; votes++ {
				got, err := policy.Activate(fixed, named, df, confirmed, votes)
				invalid := df < 2 || df > 16 || votes > 2
				want := confirmed || votes == 2
				if fixed {
					want = named && df <= 4
				}
				if invalid != (err != nil) || got != (!invalid && want) {
					t.Fatalf("fixed=%t named=%t confirmed=%t DF=%d votes=%d got=%t err=%v", fixed, named, confirmed, df, votes, got, err)
				}
			}
		}
	}
}

func TestReconstructGraphBeforeOpening(t *testing.T) {
	c := fixture(t, false, false)
	wave := misses()
	wave[0].Question += " sentinel"
	if _, err := adaptive.Learn(t.Context(), c, scope, 1, wave); err != nil {
		t.Fatal(err)
	}
	raw, _, err := pin(t, c).Read(scope)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("sentinel")) || bytes.Contains(raw, []byte(`"returned"`)) {
		t.Fatal("review text leaked into graph")
	}
	// Republish each forged payload through the engine so this checks the
	// adaptive reader's reconstruction, independently of transport checksums.
	for _, change := range [][2]string{
		{`"confirmed":false`, `"confirmed":true`},
		{`"boost":true`, `"boost":false`},
		{`"df":2`, `"df":3`},
		{`"kind":"phrase"`, `"kind":"direct"`},
		{`"term":"maple junction"`, `"term":"unseen"`},
		{`"name":"entry-dispatch"`, `"name":"untrusted"`},
		{`"target":"b2"`, `"target":"foreign"`},
		{`"target":"b2"`, `"target":"a2"`},
		{`"anchor":"a2","target":"b2"`, `"anchor":"b1","target":"a1"`},
		{`"fixed":false`, `"fixed":true`},
		{`"fixed":false`, `"fixed":true,"fixed":false`},
		{`"fixed":false`, `"fixed":false,"extra":0`},
		{`"format":"memoria-adaptive-v1"`, `"format":"memoria-adaptive-v2"`},
		{`"graph":`, `"graph":!`},
	} {
		modified := bytes.Replace(raw, []byte(change[0]), []byte(change[1]), 1)
		if bytes.Equal(raw, modified) {
			t.Fatal("tamper test missed field", change)
		}
		forged := engine.New()
		if _, err := forged.Publish(scope, 0, modified); err != nil {
			t.Fatal(err)
		}
		if r, err := adaptive.Open(pin(t, forged), scope); r != nil || !errors.Is(err, adaptive.ErrState) {
			t.Fatal("accepted altered record", change, err)
		}
	}
}

func TestNoChangesAdvanceVersionAndUnrelatedDirectAssociation(t *testing.T) {
	c := fixture(t, false, false)
	raw, _, err := pin(t, c).Read(scope)
	if err != nil {
		t.Fatal(err)
	}
	wave := []adaptive.Review{
		{Question: "Cobalt", Returned: []string{"a1"}, Required: []string{"a1"}},
		{Question: "Opal", Returned: []string{"a2"}, Required: []string{"b2"}},
		{Question: "Topaz 1890", Returned: []string{"a3", "b3"}, Required: []string{"a3", "b3"}},
	}
	rev, err := adaptive.Learn(t.Context(), c, scope, 1, wave)
	if err != nil || rev != (adaptive.Revision{Version: 2, Misses: 1}) {
		t.Fatal(rev, err)
	}
	fresh, n, err := pin(t, c).Read(scope)
	if err != nil || n != 2 || !bytes.Equal(raw, fresh) {
		t.Fatal("unchanged payload lost version or identity", n, err)
	}

	direct := []adaptive.Review{{Question: "Cobalt", Returned: []string{"a1"}, Required: []string{"a1", "b2"}}}
	rev, err = adaptive.Learn(t.Context(), c, scope, 2, direct)
	if err != nil || rev != (adaptive.Revision{Version: 3, Misses: 1, Added: 1}) {
		t.Fatal(rev, err)
	}
	r := open(t, pin(t, c), 3)
	g := r.Graph()
	if len(g.Links) != 1 || g.Links[0].Kind != "direct" || !g.Links[0].Confirmed || g.Links[0].Boost || g.Links[0].Term != "" {
		t.Fatal(g.Links)
	}
	expect(t, r, "Cobalt", ids(), 2, "a1", "b2")
	expect(t, r, "Cobalt", []string{"a1", "b1"}, 2, "a1")
}

func TestGeneralizationUsesClassAndFrequency(t *testing.T) {
	for _, commonTraining := range []bool{false, true} {
		notes := []catalog.Note{
			{ID: "a1", Text: "Cobalt River"}, {ID: "b1", Text: "River 1888"},
			{ID: "a2", Text: "Opal Quartz"}, {ID: "b2", Text: "Quartz 1889"},
			{ID: "a3", Text: "Topaz Maple"}, {ID: "b3", Text: "Maple 1890"},
			{ID: "a4", Text: "Slate Blue Rapids"}, {ID: "b4", Text: "Blue Rapids 1891"},
		}
		if commonTraining {
			// Two DF=3 names should also support a new DF=2 name.
			notes = append(notes, catalog.Note{ID: "x", Text: "River. Quartz."})
		} else {
			// Two DF=2 names should not activate a more common DF=3 name.
			notes = append(notes, catalog.Note{ID: "x", Text: "Maple."})
		}
		group := catalog.Group{Name: "all"}
		for _, n := range notes {
			group.IDs = append(group.IDs, n.ID)
		}
		slices.Sort(group.IDs)
		c := engine.New()
		if _, err := adaptive.Start(c, scope, notes, []catalog.Group{group}, false); err != nil {
			t.Fatal(err)
		}
		if _, err := adaptive.Learn(t.Context(), c, scope, 1, misses()); err != nil {
			t.Fatal(err)
		}
		r := open(t, pin(t, c), 2)
		if commonTraining {
			expect(t, r, "Topaz", group.IDs, 2, "a3", "b3")
		} else {
			expect(t, r, "Topaz", group.IDs, 2, "a3")
		}
		expect(t, r, "Slate", group.IDs, 2, "a4")
		if !reflect.DeepEqual(r.Graph().Groups, []catalog.Group{group}) {
			t.Fatal("invented a room without role support")
		}
		for _, e := range r.Graph().Links {
			if e.Boost || e.Kind != "name" {
				t.Fatal("unexpected same-room boost or class", e)
			}
		}
	}
}

func TestGeneratedNamesCannotAbsorbOriginalRooms(t *testing.T) {
	notes := []catalog.Note{
		{ID: "a1", Text: "Cobalt dispatch River"}, {ID: "b1", Text: "River charter 1888"},
		{ID: "a2", Text: "Opal dispatch Quartz"}, {ID: "b2", Text: "Quartz charter 1889"},
		{ID: "x", Text: "keepsake"}, {ID: "y", Text: "warehouse"}, {ID: "z", Text: "archive"},
	}
	base := []catalog.Group{
		{Name: "entry-dispatch", IDs: []string{"x"}},
		{Name: "entry-dispatch-1", IDs: []string{"y"}},
		{Name: "reference-charter", IDs: []string{"z"}},
		{Name: "mixed", IDs: []string{"a1", "b1", "a2", "b2"}},
	}
	c := engine.New()
	if _, err := adaptive.Start(c, scope, notes, base, false); err != nil {
		t.Fatal(err)
	}
	if _, err := adaptive.Learn(t.Context(), c, scope, 1, misses()); err != nil {
		t.Fatal(err)
	}
	groups, _ := open(t, pin(t, c), 2).Inventory()
	if len(groups) != 5 {
		t.Fatal("unrelated rooms merged", groups)
	}
	for _, original := range base[:3] {
		if !slices.ContainsFunc(groups, func(g catalog.Group) bool {
			return g.Name == original.Name && slices.Equal(g.IDs, original.IDs)
		}) {
			t.Fatal("overwrote", original.Name)
		}
	}
	for _, pair := range [][]string{{"a1", "a2"}, {"b1", "b2"}} {
		if !slices.ContainsFunc(groups, func(g catalog.Group) bool { return slices.Equal(g.IDs, pair) }) {
			t.Fatal("lost role grouping after collision", pair)
		}
	}
}

func TestRepeatedAnchorCountsOnceForRegrouping(t *testing.T) {
	c := fixture(t, false, false)
	wave := []adaptive.Review{
		misses()[0],
		{Question: "Cobalt?", Returned: []string{"a1"}, Required: []string{"a1", "b2"}},
	}
	if _, err := adaptive.Learn(t.Context(), c, scope, 1, wave); err != nil {
		t.Fatal(err)
	}
	groups, _ := open(t, pin(t, c), 2).Inventory()
	want := []catalog.Group{
		{Name: "blue", IDs: []string{"a2"}},
		{Name: "green", IDs: []string{"a3"}},
		{Name: "red", IDs: []string{"a1"}},
		{Name: "reference-charter", IDs: []string{"b1", "b2", "b3"}},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Fatal("one anchor invented an entry room", groups)
	}
}
