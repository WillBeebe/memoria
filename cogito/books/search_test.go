package books_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books"
)

func abstain(t *testing.T, l *books.Library, cue []byte) books.Match {
	t.Helper()
	m, err := l.Find(cue)
	if err != nil || m.Book != 0 || m.Offset != 0 || len(m.Next) != 0 {
		t.Fatalf("expected abstention, got %+v, error %v", m, err)
	}
	return m
}

func TestQuotationAlignment(t *testing.T) {
	var src bytes.Buffer
	var start, end [120]int
	for i := range start {
		src.WriteString([]string{" ", "\n", "\t", "\r\n", "   "}[i%5])
		start[i] = src.Len()
		fmt.Fprintf(&src, "word%03d", i)
		end[i] = src.Len()
	}
	text := src.Bytes()
	dir, w := shelf(t)
	add(t, w, "mixed", text)
	l := reload(t, dir, freeze(t, w))
	// Cover every possible alignment relative to the 32-word stride.
	// Two indexed phrases identifying the same offset still give one match.
	for i := range 32 {
		stop := end[i+35]
		m, err := l.Find(text[start[i]:stop])
		if err != nil || m.Book != 1 || m.Offset != start[i] ||
			!bytes.Equal(m.Next, text[stop:stop+books.Continuation]) || m.Pages != 1 {
			t.Errorf("alignment %d gave %+v, error %v", i, m, err)
		}
	}
	if m := abstain(t, l, text[start[9]:end[16]]); m.Candidates != 0 {
		t.Error("eight words between anchors should not have a candidate")
	}
	bad := bytes.Clone(text[start[0]:end[7]])
	bad[end[5]-start[0]] = '\t'
	if m := abstain(t, l, bad); m.Candidates != 1 || m.Pages != 1 {
		t.Fatal("must verify whitespace even after a matching fingerprint")
	}
	for _, cue := range [][]byte{nil, make([]byte, books.MaxCue+1)} {
		if _, err := l.Find(cue); err == nil {
			t.Error("accepted invalid cue size")
		}
	}
}

func TestIndexedAmbiguity(t *testing.T) {
	const cue = "identical phrase occurs twice"
	for _, sameBook := range []bool{true, false} {
		dir, w := shelf(t)
		if sameBook {
			add(t, w, "one", []byte(cue+strings.Repeat(" extra", 28)+" "+cue))
		} else {
			add(t, w, "one", []byte(cue+" first continuation"))
			add(t, w, "two", []byte(cue+" second continuation"))
		}
		l := reload(t, dir, freeze(t, w))
		if m := abstain(t, l, []byte(cue)); m.Candidates != 2 || m.Pages != 2 {
			t.Fatalf("did not verify both competing occurrences %+v", m)
		}
	}
}

func TestCandidateBudget(t *testing.T) {
	const cue = "these four words recur here"
	dir, w := shelf(t)
	for i := 1; i < books.MaxCandidates; i++ {
		add(t, w, fmt.Sprint(i), []byte("these four words recur elsewhere"))
	}
	add(t, w, "exact", []byte(cue+" next"))
	pin := freeze(t, w)
	add(t, w, "overflow", []byte("these four words recur elsewhere"))
	l := reload(t, dir, pin)
	if m, err := l.Find([]byte(cue)); err != nil || m.Book != books.MaxCandidates ||
		m.Candidates != books.MaxCandidates || string(m.Next) != " next" {
		t.Fatalf("boundary search %+v, error %v", m, err)
	}
	// A match near the head of a longer list cannot establish uniqueness.
	over := reload(t, dir, freeze(t, w))
	m := abstain(t, over, []byte(cue))
	if m.Candidates != books.MaxCandidates || m.Pages != books.MaxCandidates {
		t.Fatalf("wrong search budget %+v", m)
	}
}

func TestSelectiveAlignment(t *testing.T) {
	// One very common opening can exhaust the baseline at all alignments.
	// The second and third indexed groups are unique to each book.
	_, w := shelf(t)
	var chosen []byte
	for i := 0; i < books.MaxCandidates+2; i++ {
		var v strings.Builder
		v.WriteString("a very common start ")
		for j := 4; j < 155; j++ {
			fmt.Fprintf(&v, "book%dword%d ", i, j)
		}
		if i == 0 {
			chosen = []byte(v.String())
		}
		add(t, w, fmt.Sprint(i), []byte(v.String()))
	}
	words := bytes.Fields(chosen)
	cue := bytes.Join(words[:100], []byte(" "))
	if m := abstain(t, w.Library, cue); m.Candidates != books.MaxCandidates {
		t.Fatal(m)
	}
	for i := 0; i < 32; i++ {
		raw := bytes.Join(words[i:i+100], []byte(" "))
		got, err := w.Locate(raw)
		if err != nil || got.Book != 1 || got.Offset != bytes.Index(chosen, raw) || got.Candidates != 1 || got.IndexSteps == 0 {
			t.Fatalf("bad route %d %+v %v", i, got, err)
		}
	}
	add(t, w, "duplicate", chosen)
	if m, err := w.Locate(cue); err != nil || m.Book != 0 {
		t.Fatal("duplicate passed", err)
	}
	if m, err := w.Locate([]byte("words absent from this shelf")); err != nil || m.Book != 0 {
		t.Fatal("missing cue passed", err)
	}
}
