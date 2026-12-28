package study_test

import (
	"bytes"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/study"
)

func passage() []byte {
	var b bytes.Buffer
	for i := range 2048 {
		fmt.Fprintf(&b, "line%04d\r\n", i)
	}
	return b.Bytes()
}

func TestProbesAndReload(t *testing.T) {
	text := passage()
	q, key, err := study.Probe(1, text)
	if err != nil {
		t.Fatal(err)
	}
	again, sameKey, err := study.Probe(1, bytes.Clone(text))
	if err != nil || !reflect.DeepEqual(again, q) || !reflect.DeepEqual(sameKey, key) {
		t.Fatal("probe generation is not reproducible")
	}
	if len(q.Cues) != 3 || len(key.Goals) != 3 || len(q.Pages) != 1 || len(key.Pages) != 1 {
		t.Fatal("incomplete probe set")
	}
	for i, words := range []int{8, 36} {
		cue, g := q.Cues[i], key.Goals[i]
		start := bytes.Index(text, cue)
		end := start + len(cue)
		if len(bytes.Fields(cue)) != words || start < 0 || g.Offset != start || g.Book != 1 ||
			!bytes.Equal(g.Next, text[end:end+books.Continuation]) {
			t.Fatalf("bad %d-word probe", words)
		}
	}
	if !bytes.HasPrefix(q.Cues[1], q.Cues[0]) || bytes.Equal(q.Cues[1], q.Cues[2]) ||
		key.Goals[2].Book != 0 || bytes.Contains(text, q.Cues[2]) {
		t.Fatal("damaged control is invalid")
	}

	dir := filepath.Join(t.TempDir(), "shelf")
	w, err := books.Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Add("one", "", text); err != nil {
		t.Fatal(err)
	}
	pin, err := w.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	clear(text)
	if !reflect.DeepEqual(again, q) || !reflect.DeepEqual(sameKey, key) {
		t.Fatal("questions or answers retained the source buffer")
	}
	l, err := books.Open(dir, pin)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := study.Ask(l, study.Questions{Pages: q.Pages, Cues: q.Cues[:2]}); err == nil {
		t.Fatal("missing negative control")
	}
	live, err := study.Ask(w.Library, q)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := study.Ask(l, q)
	if err != nil || !reflect.DeepEqual(live.Replies, fresh.Replies) {
		t.Fatalf("fresh replies differ, error %v", err)
	}
	s, err := study.Score(fresh.Replies, key)
	if err != nil || !s.First || s.Pages != 1 || s.Long.Correct != 1 ||
		s.Short.Wrong != 0 || s.Broken.Abstain != 1 {
		t.Fatalf("unexpected scores %+v, error %v", s, err)
	}
}

func TestProbeRejectsInvalidInputs(t *testing.T) {
	for _, text := range [][]byte{nil, {1}, bytes.Repeat([]byte("unbroken"), 1000),
		bytes.Repeat(append(bytes.Repeat([]byte{'a'}, 100), ' '), 1000)} {
		if _, _, err := study.Probe(1, text); err == nil {
			t.Fatal("accepted malformed or oversized passage")
		}
	}
	if _, _, err := study.Probe(0, passage()); err == nil {
		t.Fatal("accepted unknown ID")
	}
	withNUL := bytes.Repeat([]byte{0, 0, 0, ' '}, 2000)
	_, k, err := study.Probe(1, withNUL)
	if err != nil {
		t.Fatal(err)
	}
	// Move the midpoint off the word separator by merging two words.
	withNUL[k.Goals[1].Offset+15] = 0
	q, _, err := study.Probe(1, withNUL)
	if err != nil || q.Cues[1][len(q.Cues[1])/2] != 0 || bytes.Equal(q.Cues[1], q.Cues[2]) {
		t.Fatalf("corruption control must change even a NUL byte, error %v", err)
	}
}

func TestScoreKeepsFailuresSeparate(t *testing.T) {
	k := study.Key{
		Pages: [][32]byte{{1}, {2}},
		Goals: []study.Goal{
			{Book: 1, Offset: 20, Next: []byte("abc")}, {Book: 1, Offset: 20}, {},
			{Book: 2, Offset: 40, Next: []byte("xyz")}, {Book: 2, Offset: 40}, {},
		},
	}
	a := study.Replies{
		Pages: [][32]byte{{0}, {2}},
		Matches: []books.Match{
			{Book: 1, Offset: 20, Next: []byte("abd"), Pages: 2, Candidates: 4}, // wrong bytes
			{Book: 1, Offset: 21}, // wrong location
			{Book: 1},             // wrong return for damaged cue
			{Book: 2, Offset: 40, Next: []byte("xyz"), Pages: 1, Candidates: 1},
			{Book: 1, Offset: 40}, // wrong book
			{Candidates: 3},
		},
	}
	want := study.Scores{
		Pages:  1,
		Short:  study.Counts{Wrong: 1, Correct: 1, Pages: 3, Candidates: 5},
		Long:   study.Counts{Wrong: 2},
		Broken: study.Counts{Wrong: 1, Abstain: 1, Candidates: 3},
	}
	if got, err := study.Score(a, k); err != nil || got != want {
		t.Fatalf("scores %+v, error %v, want %+v", got, err, want)
	}
	a.Matches = a.Matches[:5]
	if _, err := study.Score(a, k); err == nil {
		t.Error("accepted missing reply")
	}
	k.Goals = k.Goals[:5]
	if _, err := study.Score(a, k); err == nil {
		t.Error("accepted incomplete probe group")
	}
	if _, err := study.Score(study.Replies{}, study.Key{}); err == nil {
		t.Error("accepted empty panel")
	}
}
