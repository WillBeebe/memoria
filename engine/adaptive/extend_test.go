package adaptive_test

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/recall"
)

func TestExtendTransferToNewNotes(t *testing.T) {
	for _, mode := range []string{"learned", "flat", "fixed"} {
		t.Run(mode, func(t *testing.T) {
			c := fixture(t, false, mode == "fixed")
			version := uint64(1)
			if mode == "learned" {
				rev, err := adaptive.Learn(t.Context(), c, scope, version, misses())
				if err != nil || rev.Added != 2 {
					t.Fatal(rev, err)
				}
				version = rev.Version
			}
			old := pin(t, c)
			before := open(t, old, version)
			notes := []catalog.Note{{ID: "a4", Text: "Ruby dispatch Canyon Rose"}, {ID: "b4", Text: "Canyon Rose charter 1891"}}
			groups := []catalog.Group{{Name: "new", IDs: []string{"a4", "b4"}}}
			v, err := adaptive.Extend(c, scope, version, notes, groups)
			if err != nil || v != version+1 {
				t.Fatal(v, err)
			}
			for _, r := range []*adaptive.Reader{before, open(t, old, version)} {
				if hits, err := r.Search("Ruby", []string{"a4"}, 2); hits != nil || !errors.Is(err, recall.ErrQuery) {
					t.Fatal("later note entered pinned reader")
				}
			}
			r := open(t, pin(t, c), v)
			selection := append(ids(), "a4", "b4")
			expect(t, r, "Ruby", []string{"a4"}, 2, "a4")
			if mode == "flat" {
				expect(t, r, "Ruby", selection, 2, "a4")
				if len(r.Graph().Links) != 0 {
					t.Fatal("flat reader acquired links")
				}
				return
			}
			expect(t, r, "Ruby", selection, 2, "a4", "b4")
			g := r.Graph()
			if len(g.Links) != 4 {
				t.Fatal(g.Links)
			}
			learned := mode == "learned"
			for i, e := range g.Links {
				if e.Confirmed != (learned && i < 2) || e.Boost != learned {
					t.Fatal("wrong correction history", e)
				}
			}
			if learned {
				want := []catalog.Group{
					{Name: "entry-dispatch", IDs: []string{"a1", "a2", "a3", "a4"}},
					{Name: "reference-charter", IDs: []string{"b1", "b2", "b3", "b4"}},
				}
				if !reflect.DeepEqual(g.Groups, want) {
					t.Fatal("new notes lost learned roles", g.Groups)
				}
			} else if _, err := adaptive.Learn(t.Context(), c, scope, v, misses()); !errors.Is(err, adaptive.ErrFeedback) {
				t.Fatal("fixed reader accepted feedback", err)
			}
		})
	}
}

func TestExtendMergesOnlyMatchingBaseNames(t *testing.T) {
	notes := []catalog.Note{{ID: "z", Text: "ambergris"}, {ID: "c", Text: "clover"}, {ID: "d", Text: "elm"}}
	groups := []catalog.Group{{Name: "red", IDs: []string{"z", "c"}}, {Name: "new", IDs: []string{"d"}}}
	var original []byte
	for range 2 {
		c := fixture(t, false, false)
		if _, err := adaptive.Extend(c, scope, 1, notes, groups); err != nil {
			t.Fatal(err)
		}
		v := pin(t, c)
		raw, _, err := v.Read(scope)
		if err != nil {
			t.Fatal(err)
		}
		if original != nil && !bytes.Equal(original, raw) {
			t.Fatal("batch order changed snapshot")
		}
		original = raw
		r := open(t, v, 2)
		want := []catalog.Group{
			{Name: "blue", IDs: []string{"a2", "b2"}}, {Name: "green", IDs: []string{"a3", "b3"}},
			{Name: "new", IDs: []string{"d"}}, {Name: "red", IDs: []string{"a1", "b1", "c", "z"}},
		}
		if !reflect.DeepEqual(r.Graph().Groups, want) {
			t.Fatal("incorrect base merge", r.Graph().Groups)
		}
		if hits, err := r.Search("Cobalt", ids(), 1); err != nil || len(hits) != 1 || hits[0].Text != "Cobalt dispatch River Amber" {
			t.Fatal("original note changed")
		}
		slices.Reverse(notes)
		for _, g := range groups {
			slices.Reverse(g.IDs)
		}
		slices.Reverse(groups)
	}
}

func TestExtendRejectsInvalidBatchAtomically(t *testing.T) {
	c := fixture(t, false, false)
	note := catalog.Note{ID: "x", Text: "new note"}
	valid := []catalog.Group{{Name: "red", IDs: []string{"x"}}}
	original, _, err := pin(t, c).Read(scope)
	if err != nil {
		t.Fatal(err)
	}
	reject := func(expected uint64, notes []catalog.Note, groups []catalog.Group, want error) {
		t.Helper()
		if v, err := adaptive.Extend(c, scope, expected, notes, groups); v != 0 || !errors.Is(err, want) {
			t.Fatal(v, err)
		}
		raw, v, err := pin(t, c).Read(scope)
		if err != nil || v != 1 || !bytes.Equal(raw, original) {
			t.Fatal("rejected extension mutated state")
		}
	}
	reject(0, []catalog.Note{note}, valid, engine.ErrStale)
	reject(1, nil, nil, catalog.ErrPlan)
	reject(1, []catalog.Note{note, note}, valid, catalog.ErrPlan)
	reject(1, []catalog.Note{{ID: "a1", Text: "overwrite"}}, []catalog.Group{{Name: "red", IDs: []string{"a1"}}}, catalog.ErrPlan)
	reject(1, []catalog.Note{note}, []catalog.Group{{Name: "blue", IDs: []string{"a1", "x"}}}, catalog.ErrPlan)
	reject(1, []catalog.Note{note}, nil, catalog.ErrPlan)
	reject(1, []catalog.Note{note}, []catalog.Group{{Name: "red", IDs: []string{"x"}}, {Name: "blue", IDs: []string{"x"}}}, catalog.ErrPlan)
	if _, err := adaptive.Extend(c, scope, 1, []catalog.Note{note}, valid); err != nil {
		t.Fatal(err)
	}
	if _, err := adaptive.Extend(c, scope, 1, []catalog.Note{note}, valid); !errors.Is(err, engine.ErrStale) {
		t.Fatal(err)
	}
	if _, err := adaptive.Extend(c, scope, 2, []catalog.Note{note}, valid); !errors.Is(err, catalog.ErrPlan) {
		t.Fatal(err)
	}
}
