package predict

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/WillBeebe/memoria/bank"
)

// Twelve disjoint triples on each side. Changing the suffix swaps just
// the answers. Total byte count, context pairs and marginal counts stay fixed.
func book(reverse bool) []byte {
	const row = "a a a planet planet planet"
	test := row
	if reverse {
		test = "a a planet planet planet a"
	}
	return []byte(strings.Repeat(fmt.Sprintf("%-96s", row), 6) +
		strings.Repeat(fmt.Sprintf("%-32s", test), 6))
}

func roundTrip[T comparable](t *testing.T, v T) T {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var got T
	if err := json.Unmarshal(raw, &got); err != nil || got != v {
		t.Fatalf("bad round trip %s (%v)", raw, err)
	}
	return got
}

// Expose exactly one pinned file, with no current pointer or writer registry.
func transfer(t *testing.T, dir string, q Request) Forecast {
	t.Helper()
	name := Room + "/" + q.Pin + ".json"
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Read(fstest.MapFS{name: {Data: data}}, roundTrip(t, q))
	if err != nil {
		t.Fatal(err)
	}
	return roundTrip(t, f)
}

func TestAnswerIsolation(t *testing.T) {
	var published Request
	var forecast Forecast
	for _, reversed := range []bool{false, true} {
		var s Study
		dir := t.TempDir()
		if err := s.Add(1, book(reversed)); err != nil {
			t.Fatal(err)
		}
		q, err := s.Publish(dir)
		if err != nil {
			t.Fatal(err)
		}
		f := transfer(t, dir, q)
		if reversed && (published != q || forecast != f) {
			t.Fatal("private answers changed snapshot, request or forecast")
		}
		published, forecast = q, f
		result, err := s.Score(f)
		if err != nil {
			t.Fatal(err)
		}
		r := roundTrip(t, result)
		prob := 7. / 9
		if reversed {
			prob = 1. / 9
		}
		if math.Abs(r.ContextBits+math.Log2(prob)) > 1e-12 ||
			math.Abs(r.GlobalBits+math.Log2(7./15)) > 1e-12 || r.BlindBits != math.Log2(3) {
			t.Fatalf("incorrect result %+v", r)
		}
	}
}

func TestIncremental(t *testing.T) {
	dir, input := t.TempDir(), book(false)
	var s Study
	var first Forecast
	id := 0
	for _, checkpoint := range []int{1, 1000, 10000} {
		for id < checkpoint {
			id++
			if err := s.Add(id, input); err != nil {
				t.Fatal(err)
			}
		}
		q, err := s.Publish(dir)
		if err != nil {
			t.Fatal(err)
		}
		f := transfer(t, dir, q)
		if id == 1 {
			first = f
		}
		r, err := s.Score(f)
		if err != nil || r.Books != id || r.Probes != 12*id || r.Training != 12*id ||
			f.Context[0][0] != float64(6*id+1)/float64(6*id+3) {
			t.Fatalf("checkpoint %d produced %+v, error %v", id, r, err)
		}
	}
	if first != transfer(t, dir, first.Request) {
		t.Fatal("older snapshot changed")
	}
	if _, err := s.Score(first); err == nil {
		t.Fatal("scored stale forecast")
	}
}

func TestRejections(t *testing.T) {
	var s Study
	if err := s.Add(1, []byte("too short")); !errors.Is(err, ErrTooShort) {
		t.Fatal("missing ErrTooShort")
	}
	if err := s.Add(2, book(false)); err == nil {
		t.Fatal("allowed skipped ID")
	}
	if err := s.Add(1, book(false)); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	q, err := s.Publish(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := transfer(t, dir, q)
	f.Context[0][0] = math.NaN()
	if _, err := s.Score(f); err == nil {
		t.Fatal("scored invalid probability")
	}
	q.Contexts[0]--
	if _, err := Read(os.DirFS(dir), q); err == nil {
		t.Fatal("accepted missing probes")
	}
	q.Contexts[0]++
	q.Books++
	if _, err := Read(os.DirFS(dir), q); err == nil {
		t.Fatal("accepted incorrect book count")
	}
}

func TestUnicodeAndReservoir(t *testing.T) {
	text := bytes.Repeat([]byte("été. café … résumé-"), 512)
	a, err := sample(text, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range a {
		if e != (bank.Event{A: 0, B: 1, Outcome: 2}) {
			t.Fatalf("got %+v", e)
		}
	}
}

func BenchmarkAdd(b *testing.B) {
	data := bytes.Repeat([]byte("The wide river winds past the trees. "), 14000)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		var s Study
		if err := s.Add(1, data); err != nil {
			b.Fatal(err)
		}
	}
}
