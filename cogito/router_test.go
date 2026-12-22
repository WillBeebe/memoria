package cogito

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/WillBeebe/memoria/cogito/internal/policy"
)

type testGraph map[string]string

func (g testGraph) Lookup(start string, path []string) (string, bool, error) {
	v, ok := g[start+"/"+path[0]+"/"+path[1]]
	return v, ok, nil
}
func example() (testGraph, map[string]Target, []Observation) {
	g := testGraph{}
	targets := map[string]Target{}
	var batch []Observation
	for i := range 2 {
		for k, f := range []string{"note", "harmony", "tone", "dynamics"} {
			dest := fmt.Sprintf("sink-%d-%d", i, k)
			g[fmt.Sprintf("song/%d/%s", i, f)] = dest
			targets[dest] = Target{"song", i, f, fmt.Sprintf("beat-%d", i), k}
			batch = append(batch, Observation{"song", i, f, 4*i + k, Observed})
		}
	}
	return g, targets, batch
}
func TestRoute(t *testing.T) {
	g, targets, batch := example()
	r, err := New(g, targets)
	if err != nil {
		t.Fatal(err)
	}
	clear(targets)
	a, err := r.Plan("teacher", batch)
	if err != nil || len(a) != 2 {
		t.Fatal(a, err)
	}
	for i, c := range a {
		var counts [27]int
		for k := range 4 {
			pos := (2*k + i) * 3
			counts[pos] = 3 - k
			counts[pos+1] = k
		}
		if c.Group != fmt.Sprintf("beat-%d", i) || c.ID != "teacher" || c.Counts != counts {
			t.Fatalf("misrouted %+v", c)
		}
	}
	slices.Reverse(batch)
	b, err := r.Plan("teacher", batch)
	if err != nil || !slices.Equal(a, b) {
		t.Fatal("delivery order changed plan")
	}
}
func TestRejectBatch(t *testing.T) {
	g, targets, batch := example()
	r, err := New(g, targets)
	if err != nil {
		t.Fatal(err)
	}
	reject := func(b []Observation) {
		t.Helper()
		if got, err := r.Plan("teacher", b); got != nil || err == nil {
			t.Fatal("partial plan", got, err)
		}
	}
	reject(batch[:7])
	reject(batch[1:5])
	for _, kind := range []Kind{0, Forecast, HeldOut, 255} {
		b := slices.Clone(batch)
		b[7].Kind = kind
		reject(b)
	}
	for _, level := range []int{-1, 8} {
		b := slices.Clone(batch)
		b[7].Level = level
		reject(b)
	}
	b := slices.Clone(batch)
	b[7] = batch[6]
	reject(b)
	b = slices.Clone(batch)
	b[7].Source = "other"
	reject(b)
	for _, bad := range []string{"sink-0-3", "sink-1-1", "missing"} {
		g["song/1/dynamics"] = bad
		reject(batch)
	}
	delete(g, "song/1/dynamics")
	reject(batch)
	if _, err = r.Route(batch[7]); !errors.Is(err, ErrAbstain) {
		t.Fatal(err)
	}
}
func TestRejectConfiguration(t *testing.T) {
	for _, tgt := range []Target{
		{"song", 1, "dynamics", "beat-0", 3},
		{"song", 1, "note", "beat-1", 3},
		{"song", 1, "dynamics", "beat-1", 1},
		{"song", 1, "dynamics", "../a", 3},
		{"other", 1, "dynamics", "beat-1", 3},
	} {
		g, targets, _ := example()
		targets["sink-1-3"] = tgt
		if _, err := New(g, targets); err == nil {
			t.Fatal(tgt)
		}
	}
}
func TestPolicy(t *testing.T) {
	src, err := os.ReadFile("policy.fari")
	if err != nil {
		t.Fatal(err)
	}
	gen, err := os.ReadFile("internal/policy/policy_gen.go")
	if err != nil || !bytes.Contains(gen, fmt.Appendf(nil, "Source SHA256: %x", sha256.Sum256(src))) {
		t.Fatal("regenerate Cogito policy")
	}
	for k := range 4 {
		for v := range 8 {
			address, err := policy.Address(uint64(k), uint64(v))
			if err != nil || int(address) != 2*k+v/4 {
				t.Fatal(k, v, address, err)
			}
		}
		for mask := range 4 {
			ok, err := policy.Admit(uint64(k), mask&1 != 0, mask&2 != 0)
			if err != nil || ok != (k == 1 && mask == 3) {
				t.Fatal("admission", k, mask, err)
			}
		}
	}
}
