package speculate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/WillBeebe/memoria/speculate/rules"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func bank(t *testing.T) *Bank {
	t.Helper()
	b := NewBank()
	for i := range 128 {
		if err := b.Observe(Observation{Node: 0, Step: i % 3, Training: true, Resolved: true}); err != nil {
			t.Fatal(err)
		}
	}
	return b
}
func TestEvidenceBoundary(t *testing.T) {
	data, err := os.ReadFile("policy.fari")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != rules.SourceSHA256 {
		t.Fatal("regenerate Fari rules")
	}
	b := bank(t)
	for _, o := range []Observation{
		{Node: 1, Step: 2, Resolved: true, Proposed: true, Training: true},
		{Node: 2, Step: 1, Resolved: true}, {Training: true},
		{Node: Nodes, Training: true, Resolved: true}, {Step: 3, Training: true, Resolved: true},
	} {
		if b.Observe(o) == nil {
			t.Fatal("accepted unverified event", o)
		}
	}
	if b.Total != 128 {
		t.Fatal("contamination")
	}
	p := filepath.Join(t.TempDir(), "bank.json")
	if err = b.Save(p); err != nil {
		t.Fatal(err)
	}
	copy, id, err := LoadBank(p)
	if err != nil || *copy != *b || id == "" {
		t.Fatal(err)
	}
	g, err := b.Graph(Shared)
	if err != nil || g.levels[12] != 1 || g.levels[11] != 1 || g.levels[0] != 2048 {
		t.Fatal(g.levels, err)
	}
	if g.transitions[0] != g.transitions[1] {
		t.Fatal("missing prefix fallback")
	}
	if err = os.WriteFile(p, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err = LoadBank(p); err == nil {
		t.Fatal("empty snapshot accepted")
	}
}
func TestWalkAgainstEnumeratedTree(t *testing.T) {
	g := must(bank(t).Graph(Shared))
	origin := Nodes - 2
	var target [2*Horizon + 1]float64
	var visit func(int, int, float64)
	visit = func(tick, d int, p float64) {
		if tick == 8 {
			target[d] += p
			return
		}
		for j, v := range g.transitions[(origin+d)%Nodes] {
			visit(tick+1, d+j, p*v)
		}
	}
	visit(0, 0, 1)
	for _, width := range []int{Full, Adaptive, 1, 4, 12} {
		var got [2*Horizon + 1]float64
		var w Walk
		g.walk(origin, Horizon-8, width, &w, &got)
		lost := 0.0
		for i, v := range got {
			if v > target[i]+1e-13 {
				t.Fatal("created mass")
			}
			lost += target[i] - v
		}
		if math.Abs(lost-w.At[3].Removed) > 1e-12 {
			t.Fatal(lost, w.At[3])
		}
		if width == Full && (w.At[3].Edges != 3*8*8 || w.Plan.Targets != rank(target[:], origin)) {
			t.Fatal("reference mismatch")
		}
	}
}
func TestAdaptiveErrorAndConservativeBands(t *testing.T) {
	g := must(bank(t).Graph(Shared))
	w := must(g.Predict(7, 0, Adaptive))
	if w.At[3].Removed > perStep*Horizon {
		t.Fatal("lost mass above budget")
	}
	b := intervals([]float64{.96}, 10, 50, .04)
	if b[0] != (Band{10, 10}) || b[1] != (Band{0, 50}) {
		t.Fatal(b)
	}
	if _, err := g.Predict(0, 1000, 12); err == nil {
		t.Fatal("past horizon")
	}
}
func TestWakeRecheckAndStaleEvent(t *testing.T) {
	g := must(bank(t).Graph(Shared))
	p := Plan{Origin: Nodes - 2}
	for i := range p.Bands {
		p.Bands[i] = [4]Band{{13, 15}, {12, 16}, {10, 20}, {8, 25}}
	}
	m := must(Install(p, Selective))
	e, w, err := m.Check(25, 9)
	if !w || err != nil {
		t.Fatal(err)
	}
	if _, w, _ = m.Check(25, 0); w {
		t.Fatal("duplicate")
	}
	if yes, _, err := m.Resolve(g, e); err != nil || yes {
		t.Fatal("one mild alarm caused a walk")
	}
	if _, _, err = m.Resolve(g, e); err == nil {
		t.Fatal("duplicate decision")
	}
	a, _, _ := m.Check(50, 9)
	if yes, _, err := m.Resolve(g, a); err != nil || !yes || m.Prediction().At != 50 {
		t.Fatal("same-sided surprise did not act")
	}
	old := must(Install(p, Selective))
	severe, _, _ := old.Check(25, 0)
	if _, _, err = m.Resolve(g, severe); err == nil {
		t.Fatal("foreign")
	}
	old.Check(50, 12)
	if _, _, err = old.Resolve(g, severe); err == nil {
		t.Fatal("stale")
	}
	fresh := must(Install(p, Selective))
	severe, _, _ = fresh.Check(25, 0)
	if yes, _, err := fresh.Resolve(g, severe); err != nil || !yes {
		t.Fatal("severe alarm missed")
	}
}
func TestNearGapAndWrap(t *testing.T) {
	g := must(bank(t).Graph(Shared))
	n := g.Prepare("test")
	m := must(InstallNear(Plan{Origin: Nodes - 2}, n))
	if _, wake, err := m.Check(25, 23); wake || err != nil {
		t.Fatal("ring wrap")
	}
	if _, wake, err := m.Check(75, 890); wake || err != nil {
		t.Fatal("missing receipt treated as evidence")
	}
	if _, wake, err := m.Check(100, 890); !wake || err != nil {
		t.Fatal("unexpected hold missed")
	}
}
func TestCanceledForecast(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ids := make([]int, Roots)
	for i := range ids {
		ids[i] = i
	}
	_, err := Forecast(ctx, bank(t), "test", ids, func(int) { t.Fatal("canceled result") })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAllSearchModesSupplyMonitorBands(t *testing.T) {
	g := must(bank(t).Graph(Shared))
	for _, width := range []int{Full, Adaptive, 1, 12} {
		w := must(g.Predict(0, 0, width))
		m := must(Install(w.Plan, Selective))
		if _, wake, err := m.Check(Every, Every); err != nil || wake {
			t.Fatal("expected displacement triggered a wake", width, err)
		}
	}
}
