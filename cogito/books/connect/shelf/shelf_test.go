package shelf

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (*books.Library, Index, string, Manifest) {
	t.Helper()
	w, err := books.Create(filepath.Join(t.TempDir(), "archive"))
	check(t, err)
	t.Cleanup(func() { check(t, w.Close()) })
	for _, text := range []string{
		"Harbor 18 opened in 1888.",
		"Tower 4 granite steps above the road 731 feet.",
		"Mercury 76 mercury 77 mercury",
		"No numbers here",
		"Mercury 88",
		"Harbor 9",
	} {
		check(t, w.Add("", "", []byte(text)))
	}
	dir := t.TempDir()
	m := Manifest{Archive: Pin}
	for owner := range Writers {
		var src, dst bytes.Buffer
		check(t, Stream(&src, w.Library, owner))
		if _, err := Collect(bytes.NewReader(src.Bytes()), &dst, (owner+1)%Writers); err == nil {
			t.Fatal("accepted another writer's stream")
		}
		s, err := Collect(&src, &dst, owner)
		check(t, err)
		if s.ID != owner || s.Pin != fmt.Sprintf("%x", sha256.Sum256(dst.Bytes())) {
			t.Fatalf("wrong receipt %+v", s)
		}
		check(t, os.WriteFile(filepath.Join(dir, Name(owner)), dst.Bytes(), 0600))
		m.Shards[owner] = s
	}
	idx, err := Load(dir, m, len(w.Books))
	check(t, err)
	return w.Library, idx, dir, m
}

func TestDisjointTransfer(t *testing.T) {
	l, idx, dir, m := fixture(t)
	want := Index{nil, {1, 4}, {1, 7}, {1, 3}, {}, {1}, {1}}
	for id := 1; id <= len(l.Books); id++ {
		if !slices.Equal(idx[id], want[id]) {
			t.Fatalf("book %d addresses %v, want %v", id, idx[id], want[id])
		}
	}
	if m.Shards[1].Books != 2 || m.Shards[1].Locations != 3 || m.Shards[4].Locations != 0 {
		t.Fatalf("wrong writer partition %+v", m.Shards)
	}
	reject := func(bad Manifest) {
		t.Helper()
		if index, err := Load(dir, bad, len(l.Books)); err == nil || index != nil {
			t.Fatal("changed transfer returned a usable index")
		}
	}
	bad := m
	bad.Archive = ""
	reject(bad)
	bad = m
	bad.Shards[2], bad.Shards[3] = bad.Shards[3], bad.Shards[2]
	reject(bad)
	path := filepath.Join(dir, Name(3))
	data, err := os.ReadFile(path)
	check(t, err)
	data[12] = 2 // Still ordered, wrong digest.
	check(t, os.WriteFile(path, data, 0600))
	reject(m)
	data[12] = 1 // Duplicate position, even with a matching digest.
	check(t, os.WriteFile(path, data, 0600))
	m.Shards[3].Pin = fmt.Sprintf("%x", sha256.Sum256(data))
	reject(m)
}

func TestRoute(t *testing.T) {
	l, idx, _, _ := fixture(t)
	queries := []Query{
		{1, "In what year was the harbor opened?"},
		{6, "In what year was the harbor opened?"},
		{2, "How many feet above the tower?"},
		{5, "MERCURY mercury"},
		{4, "albatross"},
	}
	got, err := Route(l, idx, queries, true)
	check(t, err)
	a, b := got[0], got[1]
	if a.Named.Book != 1 || b.Named.Book != 6 || a.Global != b.Global || a.Typed == nil || b.Typed == nil || *a.Typed != *b.Typed {
		t.Fatalf("named ID changed unrestricted answers: %+v %+v", a, b)
	}
	if a.Global.Window(1) != "18" || a.Typed.Window(1) != "1888." {
		t.Fatalf("calendar weighting failed: %+v", a)
	}
	if h := got[2]; h.Typed == nil || h.Global.Window(1) != "4" || h.Typed.Window(1) != "731" {
		t.Fatalf("unit weighting failed: %+v", h)
	}
	// Writer zero sees book 5 before writer three reports book 3.
	// Repeated terms count only once and ties retain the first position.
	h := got[3]
	if h.Global.Book != 3 || h.Global.Word != 1 || h.Global.Score != 7*31 || h.Named.Book != 5 {
		t.Fatalf("wrong tie or repetition score: %+v", h)
	}
	if got[4] != (Result{}) {
		t.Fatal("unmatched clue returned evidence")
	}
	plain, err := Route(l, idx, queries, false)
	check(t, err)
	for i := range plain {
		got[i].Typed = nil
		if got[i] != plain[i] {
			t.Fatal("typed route changed lexical controls")
		}
	}
	if _, err := Route(l, idx, []Query{{1, "in what year?"}}, true); err == nil {
		t.Fatal("accepted a clue with no terms")
	}
}

func TestWeights(t *testing.T) {
	words := bytes.Fields([]byte("12 feet 13 nautical miles 14"))
	m := request("How many miles?")
	for i, want := range map[int]int{0: 10, 2: 13, 5: 10} {
		if got := m.weight(words, i, 12); got != want {
			t.Errorf("weight at %d = %d, want %d", i, got, want)
		}
	}
	if request("Feet?").weight(words, 0, 12) != 16 {
		t.Fatal("missing adjacent unit bonus")
	}
	for n, want := range map[int]int{999: 0, 1000: 10, 2099: 10, 2100: 0} {
		if request("When did it open?").weight(nil, 0, n) != want {
			t.Errorf("wrong year weight for %d", n)
		}
	}
}

func TestInteger(t *testing.T) {
	for word, want := range map[string]int{"0": 0, "(1841).": 1841, "3,425,100": 3425100, "22nd": 22, "999999999": 999999999} {
		if got, ok := Integer(word); !ok || got != want {
			t.Errorf("Integer(%q) = %d, %t", word, got, ok)
		}
	}
	for _, word := range []string{"", "none", "3.5", "2/3", "1882-83", "2nd3", "1000000000"} {
		if _, ok := Integer(word); ok {
			t.Errorf("accepted %q", word)
		}
	}
}
