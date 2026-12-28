package shelf

import (
	"slices"
	"testing"
)

func TestCardProvenance(t *testing.T) {
	c := Card{Book: 1, Text: "LEAVES OF GOLD by Jean March, Jr.", Person: "Jean March Jr", Kind: "work", Value: "Leaves of Gold"}
	if !c.Supported() || Surname(c.Person) != "march" {
		t.Fatalf("lost a punctuated byline: %+v", c)
	}
	for _, change := range []func(*Card){
		func(c *Card) { c.Person = "Jean Marc" }, // No substring matches.
		func(c *Card) { c.Value = "Leaves Gold" },
		func(c *Card) { c.Value = "..." },
		func(c *Card) { c.Person = "" },
		func(c *Card) { c.Kind = "place" },
	} {
		bad := c
		change(&bad)
		if bad.Supported() {
			t.Errorf("accepted an unsupported card: %+v", bad)
		}
	}
}

func TestCardLookup(t *testing.T) {
	start := Card{1, "Copper Lantern by Mel Hart, Jr.", "Mel Hart, Jr.", "work", "Copper Lantern"}
	target := Card{2, "Mel Hart was born in York.", "Mel Hart", "birth", "York"}
	decoy := Card{3, "Lou Gray was born in Durham.", "Lou Gray", "birth", "Durham"}
	room := []Card{decoy, target, start}
	const ask = "Who wrote Copper Lantern?"
	for _, tc := range []struct {
		ask     string
		compact bool
		exclude int
		want    []Card
	}{
		{ask, true, -1, []Card{start, target}},
		{ask, false, -1, []Card{start, decoy, target}},
		{ask, false, 3, []Card{start, target}},
		{ask, true, 1, nil},
		{ask, true, 2, nil},
		{"Which work by the writer born in York?", true, -1, []Card{target, start}},
		{"Unknown novel?", true, -1, nil},
	} {
		got := Lookup(tc.ask, room, tc.compact, tc.exclude)
		if !slices.Equal(got, tc.want) {
			t.Errorf("Lookup(%q, compact=%v, exclude=%d) = %+v, want %+v", tc.ask, tc.compact, tc.exclude, got, tc.want)
		}
	}

	ambiguous := Card{4, "Anna Hart was born in Bath.", "Anna Hart", "birth", "Bath"}
	tied := Card{5, "Copper Lantern by Lou Gray", "Lou Gray", "work", "Copper Lantern"}
	weaker := Card{6, "Lantern by Mel Hart", "Mel Hart", "work", "Lantern"}
	badStart, badTarget := start, target
	badStart.Value, badTarget.Value = "Bronze Lantern", "New York"
	for name, cards := range map[string][]Card{
		"missing source":      {target},
		"missing target":      {start},
		"wrong surname":       {start, decoy},
		"wrong relation":      {start, weaker},
		"ambiguous surname":   {start, target, ambiguous},
		"equal lexical score": {start, tied, target, decoy},
		"unverified target":   {start, badTarget},
		"unverified best hit": {badStart, weaker, target},
	} {
		if got := Lookup(ask, cards, true, -1); len(got) != 0 {
			t.Errorf("%s returned %+v", name, got)
		}
	}
}
