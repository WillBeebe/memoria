package association

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

func observe(t *testing.T, writer, source, property, text, vote string) Record {
	t.Helper()
	r, err := Observe(writer, Observation{Source: source, Property: property, Text: text, Nomination: vote})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func fit(t *testing.T, records []Record, advice bool) Vocabulary {
	t.Helper()
	v, err := Fit(records, advice)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestObserve(t *testing.T) {
	for _, tc := range []struct{ vote, want string }{
		{"HIGH!", "high"},
		{"hôtel", "hôtel"},
		{"missing", ""},
		{"high top", ""},
		{"the", ""},
		{"number", ""},
	} {
		r := observe(t, "one", "book", " Peak-HEIGHT! ", "The HIGH top, high, hôtel and low. 17 [number]", tc.vote)
		want := Record{
			Source: "book", Writer: "one", Property: "peak height",
			Terms: []string{"high", "hôtel", "low", "top"}, Nomination: tc.want,
		}
		if !reflect.DeepEqual(r, want) {
			t.Errorf("vote %q produced %+v, want %+v", tc.vote, r, want)
		}
	}
	for _, tc := range []struct{ writer, source, property string }{
		{"", "book", "height"}, {"one", "", "height"}, {"one", "book", "123!"},
	} {
		if _, err := Observe(tc.writer, Observation{Source: tc.source, Property: tc.property}); err == nil {
			t.Errorf("accepted missing identity or property %+v", tc)
		}
	}
}

func TestSourceMajority(t *testing.T) {
	a := observe(t, "one", "a", "height", "feet feet feet", "feet")
	b := observe(t, "one", "b", "height", "feet", "feet")
	c := observe(t, "two", "c", "height", "meters", "feet")
	d := observe(t, "two", "d", "height", "[number]", "feet")

	// Even the empty passage is an observation in the denominator.
	for _, records := range [][]Record{nil, {a}, {a, b, c, d}, {a, c, d}} {
		if v := fit(t, records, true); len(v) != 0 {
			t.Errorf("insufficient support gave %+v", v)
		}
	}
	// The one-writer control needs to count two distinct books.
	for _, advice := range []bool{false, true} {
		want := Match{Term: "feet", Sources: 2, Total: 3, Writers: 1}
		if advice {
			want.Votes = 2
		}
		v := fit(t, []Record{a, b, c}, advice)
		if got, ok := v.Lookup("height"); !ok || got != want {
			t.Errorf("advice %t yielded %+v, want %+v", advice, got, want)
		}
	}
}

func TestAdviceAndPoolingOrder(t *testing.T) {
	rows := []Record{
		observe(t, "one", "a", "birth date", "born year", "born"),
		observe(t, "two", "b", "birth date", "born year", "absent"),
		observe(t, "two", "c", "birth date", "year", ""),
	}
	if v := fit(t, rows[:2], false); len(v) != 0 {
		t.Fatalf("equal support without advice produced %+v", v)
	}
	if v := fit(t, rows, false); v["birth date"] != (Match{Term: "year", Sources: 3, Total: 3, Writers: 2}) {
		t.Fatalf("wrong count-only result %+v", v)
	}
	// Both options have a majority. A verified vote has weight two.
	want := Match{Term: "born", Sources: 2, Total: 3, Writers: 2, Votes: 1}
	expected := Vocabulary{"birth date": want, "birth": want, "date": want}
	for i := range rows {
		for j := range rows {
			if i == j {
				continue
			}
			shuffled := []Record{rows[i], rows[j], rows[3-i-j]}
			if got := fit(t, shuffled, true); !maps.Equal(got, expected) {
				t.Errorf("permutation starting %d,%d produced %+v", i, j, got)
			}
		}
	}
	rows[1].Nomination = "year"
	if v := fit(t, rows[:2], true); len(v) != 0 {
		t.Fatalf("a tie after voting produced %+v", v)
	}
}

func TestRejectForgedOrRepeatedEvidence(t *testing.T) {
	a := observe(t, "one", "a", "height", "high peak", "peak")
	b := observe(t, "two", "b", "height", "high peak", "")
	for name, corrupt := range map[string]func(*Record){
		"missing writer":                     func(r *Record) { r.Writer = "" },
		"missing source":                     func(r *Record) { r.Source = "" },
		"missing property":                   func(r *Record) { r.Property = "" },
		"unprocessed property":               func(r *Record) { r.Property = "Height!" },
		"copied source under another writer": func(r *Record) { r.Source = a.Source },
		"forged vote":                        func(r *Record) { r.Nomination = "tall" },
		"duplicate term":                     func(r *Record) { r.Terms = []string{"high", "high"} },
		"unsorted terms":                     func(r *Record) { r.Terms = []string{"peak", "high"} },
		"phrase as term":                     func(r *Record) { r.Terms = []string{"high peak"} },
		"redaction marker":                   func(r *Record) { r.Terms = []string{"number"} },
		"unprocessed term":                   func(r *Record) { r.Terms = []string{"HIGH"} },
	} {
		r := b
		corrupt(&r)
		for _, advice := range []bool{false, true} {
			if v, err := Fit([]Record{a, r}, advice); err == nil || len(v) > 0 {
				t.Errorf("%s with advice %t produced vocabulary %+v, error %v", name, advice, v, err)
			}
		}
	}
}

func TestSourceCannotConfirmItselfThroughOverlappingPhrases(t *testing.T) {
	a := observe(t, "one", "book", "tree height", "feet", "feet")
	for _, prop := range []string{"bridge height", "height"} {
		b := observe(t, "one", "book", prop, "feet", "feet")
		rows := []Record{a, b}
		for range 2 {
			if v, err := Fit(rows, true); err == nil || len(v) != 0 {
				t.Errorf("one source supplied both votes through %q: %+v", prop, v)
			}
			slices.Reverse(rows)
		}
	}
	// Distinct keys from the same book are fine. A repeated token within
	// one property still gives its source a single contribution.
	b := observe(t, "one", "book", "ring by ring", "growth", "")
	c := observe(t, "two", "other", "ring", "growth", "")
	v := fit(t, []Record{a, b, c}, false)
	if got := v["ring"]; got.Term != "growth" || got.Sources != 2 || got.Total != 2 {
		t.Fatalf("repeated token changed the source count: %+v", got)
	}
}

func TestLookup(t *testing.T) {
	v := Vocabulary{
		"peak height": {Term: "summit", Sources: 2, Total: 3},
		"peak":        {Term: "mountain", Sources: 12, Total: 15, Votes: 9},
		"height":      {Term: "feet", Sources: 3, Total: 3},
		"length":      {Term: "miles", Sources: 6, Total: 6},
		"distance":    {Term: "yards", Sources: 2, Total: 2, Votes: 2},
	}
	for _, tc := range []struct{ query, key string }{
		{"PEAK-height!", "peak height"},    // Full phrase wins even with less support.
		{"peak reported height", "height"}, // Greater fraction comes before vote count.
		{"height and length", "length"},    // Same fraction, different score.
		{"distance or length", "distance"}, // Equal score, first in query wins.
		{"length or distance", "length"},
		{"unexpected", ""},
		{"", ""},
	} {
		got, ok := v.Lookup(tc.query)
		if ok != (tc.key != "") || got != v[tc.key] {
			t.Errorf("lookup %q produced %+v, %t, wanted key %q", tc.query, got, ok, tc.key)
		}
	}
}
