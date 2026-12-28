package shelf

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books"
)

func TestAlternatives(t *testing.T) {
	l, idx, _, _ := fixture(t)
	q := []Query{
		{Clue: "year Harbor opened"},
		{Clue: "tower above feet"},
		{Clue: "Mercury"},
		{Clue: "albatross"},
		{Clue: "Harbor"},
	}
	got, err := Alternatives(l, idx, q)
	check(t, err)
	control, err := Route(l, idx, q, true)
	check(t, err)
	if len(got) != len(q) {
		t.Fatalf("wrong pair count %d", len(got))
	}
	for i, result := range control {
		first := Hit{}
		if result.Typed != nil {
			first = *result.Typed
		}
		if got[i].First != first {
			t.Errorf("query %q first %+v, want %+v", q[i].Clue, got[i].First, first)
		}
	}
	if got[0].Rival != (Hit{}) || got[3] != (Pair{}) {
		t.Fatal("unsupported year or absent clue returned a hit")
	}
	if got[1].First.Window(1) != "731" || got[1].Rival.Window(1) != "4" {
		t.Fatal("unit ranking changed")
	}
	// Books 3 and 5 are on different writers. All three scores tie.
	if got[2].First.Word != 1 || got[2].Rival.Book != 3 || got[2].Rival.Word != 3 {
		t.Errorf("lost early same-book rival: %+v", got[2])
	}
	idx[3] = nil
	idx[1] = nil
	got, err = Alternatives(l, idx, q)
	check(t, err)
	if got[2].First.Book != 5 || got[2].Rival != (Hit{}) ||
		got[4].First.Book != 6 || got[4].Rival != (Hit{}) || got[0] != (Pair{}) {
		t.Fatalf("excluded books changed results: %+v", got)
	}
}

func TestRivalMatchesSecondPass(t *testing.T) {
	// Compare the single-pass rival against a full rescan after removing all
	// indexed occurrences of the first integer, including alternate spellings.
	writer, err := books.Create(filepath.Join(t.TempDir(), "library"))
	check(t, err)
	t.Cleanup(func() { check(t, writer.Close()) })
	index := Index{nil}
	for _, text := range []string{
		"Port founded 1,850. Lakeside 700 feet.",
		"1850 Port founded. Lakeside 700 feet.",
		"Port 1851. Lakeside 703 feet.",
		"Port 1852. Lakeside 704 feet.",
		"Port founded 1850. Lakeside 702 feet.",
		"Port founded 1853. Lakeside 700 feet.",
		"Port founded 1850. Lakeside 0 feet.",
	} {
		check(t, writer.Add("", "", []byte(text)))
		var positions []uint32
		for j, w := range bytes.Fields([]byte(text)) {
			if Number(w) {
				positions = append(positions, uint32(j))
			}
		}
		index = append(index, positions)
	}
	q := []Query{{Clue: "port founded year"}, {Clue: "Lakeside feet"}, {Clue: "Port"}, {Clue: "Lakeside"}}
	got, err := Alternatives(writer.Library, index, q)
	check(t, err)
	first, err := Route(writer.Library, index, q, true)
	check(t, err)
	for i, pair := range got {
		if first[i].Typed == nil || pair.First != *first[i].Typed {
			t.Fatalf("query %q changed winner", q[i].Clue)
		}
		value, ok := Integer(pair.First.Window(1))
		if !ok {
			t.Fatal("non-integer winner")
		}
		filtered := make(Index, len(index))
		for book := 1; book < len(index); book++ {
			raw, err := ReadText(writer.Library, book)
			check(t, err)
			words := bytes.Fields(raw)
			for _, j := range index[book] {
				n, valid := Integer(string(words[j]))
				if valid && n != value {
					filtered[book] = append(filtered[book], j)
				}
			}
		}
		second, err := Route(writer.Library, filtered, q[i:i+1], true)
		check(t, err)
		if second[0].Typed == nil || pair.Rival != *second[0].Typed {
			t.Fatalf("query %q rival %+v differs from second pass %+v", q[i].Clue, pair.Rival, second[0].Typed)
		}
	}
}

func TestBadAlternatives(t *testing.T) {
	l, index, _, _ := fixture(t)
	for _, q := range [][]Query{nil, {{Clue: "year"}}, {{Clue: "tower"}, {Book: 1, Clue: "Harbor"}}} {
		if _, err := Alternatives(l, index, q); err == nil {
			t.Errorf("accepted %+v", q)
		}
	}
	index[2] = []uint32{999}
	if pairs, err := Alternatives(l, index, []Query{{Clue: "tower"}}); err == nil || pairs != nil {
		t.Fatal("returned partial results for invalid address")
	}
}

// Optional integration check against frozen results from the 10,000 books.
func TestArchivedAlternatives(t *testing.T) {
	dir, indexDir := os.Getenv("BOOK_LIBRARY"), os.Getenv("BOOK_INDEX")
	if dir == "" || indexDir == "" {
		t.Skip("set BOOK_LIBRARY and BOOK_INDEX to compare the full archive")
	}
	read := func(path string, v any) {
		t.Helper()
		b, err := os.ReadFile(path)
		check(t, err)
		check(t, json.Unmarshal(b, v))
	}
	var manifest Manifest
	read("../manifest.json", &manifest)
	l, err := books.Open(dir, Pin)
	check(t, err)
	defer l.Close()
	idx, err := Load(indexDir, manifest, len(l.Books))
	check(t, err)
	var want map[string]Hit
	read("../ask/routes.json", &want)
	var q []Query
	for clue := range want {
		q = append(q, Query{Clue: clue})
	}
	got, err := Alternatives(l, idx, q)
	check(t, err)
	for i, pair := range got {
		if pair.First != want[q[i].Clue] {
			t.Errorf("first hit changed for %q", q[i].Clue)
		}
		if pair.Rival == (Hit{}) {
			continue
		}
		a, ok := Integer(pair.First.Window(1))
		b, valid := Integer(pair.Rival.Window(1))
		if !ok || !valid || a == b || better(pair.Rival, pair.First) {
			t.Errorf("invalid alternative for %q", q[i].Clue)
		}
	}
	t.Logf("checked %d searches", len(q))
}
