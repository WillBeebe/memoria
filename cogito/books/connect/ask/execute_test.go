package ask

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func TestReadPlanReceipts(t *testing.T) {
	r := trial.Receipt{Hash: trial.Hash("question"), Tokens: 53, Generated: 17, Reply: "malformed plan"}
	var buf strings.Builder
	if err := json.NewEncoder(&buf).Encode(r); err != nil {
		t.Fatal(err)
	}
	line := buf.String()
	// Keep the original reply even if decoding the plan will fail.
	if got, err := Read(strings.NewReader(line)); err != nil || len(got) != 1 || got[r.Hash] != r {
		t.Fatalf("single receipt: %v, %v", got, err)
	}
	for _, input := range []string{"", line + line, line + "{", `{"hash":"missing"}`} {
		if _, err := Read(strings.NewReader(input)); err == nil {
			t.Errorf("accepted invalid or duplicate input %q", input)
		}
	}
}

func TestNumericQueries(t *testing.T) {
	rs := Receipts{
		"z": {Reply: `{"operation":"max","queries":["Walnut feet","Elm feet"]}`},
		"a": {Reply: `{"entities":["Elm","Maple"],"property":"feet","select":"smallest"}`},
		"b": {Reply: `{"operation":"title","queries":["Lakeside"]}`},
		"c": {Reply: `{"operation":"min","queries":["year","the"]}`},
		"d": {Reply: `{"operation":"max","queries":["discarded"]}`},
		"e": {Reply: `{"operation":"min","queries":["Cherry","1234"]}`},
		"f": {Reply: "malformed"},
	}
	// Only sorted, unique numeric search terms cross the boundary. Every
	// book field in the expected queries is zero, including for field plans.
	want := []shelf.Query{{Clue: "Elm feet"}, {Clue: "Maple feet"}, {Clue: "Walnut feet"}}
	if got := NumericQueries(rs); !slices.Equal(got, want) {
		t.Fatalf("numeric queries = %+v, want %+v", got, want)
	}
}

func TestNumericDecision(t *testing.T) {
	routes := Routes{
		"Oak feet": {Book: 22, Word: 16, Text: "8 trees 1,053 feet", Center: 2},
		"Elm feet": {Book: 6, Word: 32, Text: "height 149 feet", Center: 1},
		"Ash feet": {Book: 8, Word: 89, Text: "1,053 feet", Center: 0},
	}
	maximum := `{"entities":["Elm","Oak"],"property":"feet","select":"largest"}`
	got := Execute(maximum, routes, nil)
	if got.Slot != 1 || !slices.Equal(got.Values, []int{149, 1053}) || got.String() != "B · 1053 (A 149, B 1053)" {
		t.Fatalf("incorrect comparison %+v", got)
	}
	want := []Source{
		{Book: 6, Word: 32, Text: "height 149 feet", Value: "149"},
		{Book: 22, Word: 16, Text: "8 trees 1,053 feet", Value: "1,053"},
	}
	if !slices.Equal(got.Sources, want) {
		t.Fatalf("source order or raw values changed: %+v", got.Sources)
	}
	minimum := `{"operation":"min","queries":["Ash feet","Oak feet","Elm feet"]}`
	got = Execute(minimum, routes, nil)
	if got.Slot != 2 || !slices.Equal(got.Values, []int{1053, 1053, 149}) {
		t.Fatalf("incorrect three-way comparison %+v", got)
	}
	for _, reply := range []string{
		`{"operation":"max","queries":["Ash feet","Oak feet","Elm feet"]}`,
		`{"operation":"max","queries":["Oak feet","Missing feet"]}`,
		`{"operation":"min","queries":["Elm feet","Elm feet"]}`,
	} {
		if d := Execute(reply, routes, nil); d.Slot != -1 || d.String() != "Withheld" {
			t.Errorf("failed to withhold %s: %+v", reply, d)
		}
	}
	for _, invalid := range []shelf.Hit{{Text: "813"}, {Book: 45, Text: "4.25"}} {
		routes["Elm feet"] = invalid
		if d := Execute(maximum, routes, nil); d.Slot != -1 {
			t.Errorf("accepted invalid evidence %+v", invalid)
		}
	}
}

func TestAuthorshipDecision(t *testing.T) {
	work := shelf.Card{Book: 11, Kind: "work", Person: "Lila Shore", Value: "Amber Skies", Text: "Amber Skies by Lila Shore"}
	birth := shelf.Card{Book: 23, Kind: "birth", Person: "Lila Shore", Value: "Port Allen", Text: "Lila Shore was born in Port Allen."}
	other := shelf.Card{Book: 17, Kind: "birth", Person: "Amy Lake", Value: "Paris", Text: "Amy Lake was born in Paris."}
	room := []shelf.Card{other, work, birth}
	place := `{"operation":"birthplace","queries":["Amber Skies"]}`
	title := `{"entities":["Port Allen"],"property":"work","select":"title"}`
	for _, tc := range []struct {
		reply        string
		root, target shelf.Card
	}{{place, work, birth}, {title, birth, work}} {
		got := Execute(tc.reply, nil, room)
		if got.Slot != 1 || got.Surname != "shore" || got.Field != tc.target.Value ||
			len(got.Sources) != 2 || got.Sources[0].Book != tc.root.Book || got.Sources[1].Book != tc.target.Book {
			t.Fatalf("incorrect author join %+v", got)
		}
	}
	ambiguous := shelf.Card{Book: 4, Kind: "birth", Person: "Jill Shore", Value: "London", Text: "Jill Shore was born in London."}
	for _, candidates := range [][]shelf.Card{nil, {work, other}, {work, birth, ambiguous}} {
		if d := Execute(place, nil, candidates); d.Slot != -1 || d.Field != "" {
			t.Errorf("answered with an absent or ambiguous match %+v", d)
		}
	}
	if d := Execute(`{"operation":"title","queries":["Amber Skies"]}`, nil, room); d.Slot != -1 {
		t.Errorf("accepted a reversed join %+v", d)
	}
}
