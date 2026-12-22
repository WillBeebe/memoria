package reach

import (
	"crypto/sha256"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/WillBeebe/memoria/reach/internal/policy"
)

type source map[uint64][]Record

func (s source) Candidate(key uint64, rank int) (Record, bool) {
	if rank >= len(s[key]) {
		return Record{}, false
	}
	return s[key][rank], true
}

func TestReadBoundary(t *testing.T) {
	// Keys 2, 10 and 18 share an owner. The correct key is last.
	s := source{
		1: {{1, 2, 7}},
		2: {{10, 1, 4}, {18, 1, 5}, {2, 1, 4}},
	}
	for _, tc := range []struct {
		mode   Mode
		budget int
		want   Decision
		keys   []uint64
	}{
		{Pooled, 4, Decision{11, 4, 1, true}, []uint64{1, 2}},
		{Fixed, 4, Decision{7, 3, 1, false}, []uint64{1}},
		{Pooled, 3, Decision{7, 3, 1, false}, []uint64{1}},
		{First, 4, Decision{11, 2, 1, true}, []uint64{1, 10}},
		{Home, 4, Decision{7, 1, 0, false}, []uint64{1}},
		{Pooled, 1, Decision{}, nil},
		{"unknown", 4, Decision{}, nil},
	} {
		var keys []uint64
		got := Sum(s, 1, 2, tc.budget, tc.mode, func(k uint64) { keys = append(keys, k) })
		if got != tc.want || !reflect.DeepEqual(keys, tc.keys) {
			t.Errorf("%s B=%d got %+v %v", tc.mode, tc.budget, got, keys)
		}
	}
	if d := Sum(s, 2, 2, 3, Pooled, nil); d.Complete || d.Reads != 2 {
		t.Fatal("failed to reserve a read for the next hop", d)
	}
	if d := Sum(s, 99, 1, 4, Pooled, nil); d != (Decision{}) {
		t.Fatal("absent key", d)
	}
}

func TestPolicy(t *testing.T) {
	b, err := os.ReadFile("policy.fari")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != policy.SourceSHA256 {
		t.Fatal("regenerate policy", err)
	}
	for i := range 32 {
		got, err := policy.MayRead(i&1 != 0, i&2 != 0, i&4 != 0, i&8 != 0, i&16 != 0)
		want := i&1 != 0 && i&6 != 0 && i&24 != 8
		if err != nil || got != want {
			t.Fatal(i, got, want, err)
		}
	}
}
