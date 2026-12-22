package links_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/links"
)

func build(t *testing.T, notes []catalog.Note) *links.Index {
	t.Helper()
	x, err := links.Build(notes)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func TestCanonicalPairs(t *testing.T) {
	notes := []catalog.Note{
		{ID: "c", Text: "Zürich’s clock. Zürich."},
		{ID: "a", Text: "A prism from Zürich."},
		{ID: "b", Text: "Prism. ZÜRICH and lavender."},
		{ID: "d", Text: "Two lavender stalks."},
	}
	expected := []links.Edge{
		{A: "a", B: "b", Term: "zürich", Kind: "name", DF: 3},
		{A: "a", B: "c", Term: "zürich", Kind: "name", DF: 3},
		{A: "b", B: "c", Term: "zürich", Kind: "name", DF: 3},
		{A: "b", B: "d", Term: "lavender", Kind: "term", DF: 2},
	}
	for range 3 {
		before := slices.Clone(notes)
		x := build(t, notes)
		if !slices.Equal(notes, before) {
			t.Fatal("mutated input")
		}
		got := x.Edges()
		if !slices.Equal(got, expected) {
			t.Fatal(got)
		}
		got[0].Term = "corrupted"
		if !slices.Equal(x.Edges(), expected) {
			t.Fatal("exposed internal edges")
		}
		notes[0], notes[1], notes[2] = notes[1], notes[2], notes[0]
	}
}

func TestMostInformativeExpression(t *testing.T) {
	for _, test := range []struct{ a, b, term, kind string }{
		{"At the Bank of Silver Bay.", "Bank of Silver Bay spends.", "bank of silver bay", "phrase"},
		{"Read Ada Lovelace stories.", "Ada Lovelace stories arrived.", "ada lovelace", "phrase"},
		{"pear peel and tea", "PEAR-PEEL in soup", "pear peel", "phrase"},
		{"the blue bird was", "the blue bird was", "blue bird", "phrase"},
		{"amber. slate.", "slate, amber", "amber", "term"},
		{"opals. zesty", "zesty. opals", "opals", "term"},
		{"O’Brien’s notes", "O'Brien is here", "o'brien", "name"},
		{"opal. Opal.", "Opal", "opal", "name"},
		{"one two three four five", "one two three four five", "two three four five", "phrase"},
	} {
		t.Run(test.term, func(t *testing.T) {
			got := build(t, []catalog.Note{{ID: "2", Text: test.a}, {ID: "1", Text: test.b}}).Edges()
			want := []links.Edge{{A: "1", B: "2", Term: test.term, Kind: test.kind, DF: 2}}
			if !slices.Equal(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestDropCommonWordsRetainUncommonPhrases(t *testing.T) {
	var notes []catalog.Note
	for i := range links.MaxDF + 1 {
		text := "the tower. river and tower."
		if i < 2 {
			text = "the tower. tower river."
		}
		notes = append(notes, catalog.Note{ID: fmt.Sprintf("n%02d", i), Text: text})
	}
	// 'river and tower' occurs in 15 notes and is still eligible.
	got := build(t, notes).Edges()
	if len(got) != 1+15*14/2 || got[0] != (links.Edge{A: "n00", B: "n01", Term: "tower river", Kind: "phrase", DF: 2}) {
		t.Fatal(got)
	}
	for _, e := range got[1:] {
		if e.Term != "river and tower" || e.DF != 15 || e.A >= e.B {
			t.Fatal(e)
		}
	}
}

func TestNoBridges(t *testing.T) {
	notes := []catalog.Note{
		{ID: "A", Text: "A is in the 17; note note note."},
		{ID: "B", Text: "A is in the 17; solo."},
	}
	for _, n := range []int{1, 2} {
		if got := build(t, notes[:n]).Edges(); len(got) != 0 {
			t.Fatal(got)
		}
	}
}

func TestRejectInvalidNotes(t *testing.T) {
	for _, notes := range [][]catalog.Note{
		nil, {{ID: "A", Text: "a"}, {ID: "A", Text: "b"}}, {{ID: "A", Text: "\xff"}}, {{ID: "../a", Text: "b"}},
	} {
		if x, err := links.Build(notes); x != nil || !errors.Is(err, catalog.ErrPlan) {
			t.Fatal("expected validation failure", err)
		}
	}
}

func TestPairLimitCountsOverlaps(t *testing.T) {
	var text strings.Builder
	perPosting := links.MaxDF * (links.MaxDF - 1) / 2
	for i := range links.MaxPairs/perPosting + 1 {
		fmt.Fprintf(&text, "key%d.", i)
	}
	var notes []catalog.Note
	for i := range links.MaxDF {
		notes = append(notes, catalog.Note{ID: fmt.Sprintf("n%d", i), Text: text.String()})
	}
	if x, err := links.Build(notes); x != nil || !errors.Is(err, links.ErrTooManyPairs) {
		t.Fatal("expected pair limit failure", err)
	}
	// As soon as DF exceeds the cap, these same terms contribute zero work.
	notes = append(notes, catalog.Note{ID: "extra", Text: text.String()})
	if got := build(t, notes).Edges(); len(got) != 0 {
		t.Fatal("included over-common term")
	}
}
