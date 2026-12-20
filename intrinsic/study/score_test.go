package study

import (
	"testing"

	"github.com/WillBeebe/memoria/intrinsic/internal/policy"
)

func TestFariPolicy(t *testing.T) {
	if ok, err := policy.PriorityEligible(64); err != nil || !ok {
		t.Fatalf("PriorityEligible(64) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.PriorityEligible(63); err != nil || ok {
		t.Fatalf("PriorityEligible(63) = (%v, %v), want false", ok, err)
	}
	if ok, err := policy.BothGoalsMet(true, true, true, true); err != nil || !ok {
		t.Fatalf("BothGoalsMet(all true) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.BothGoalsMet(true, false, true, true); err != nil || ok {
		t.Fatalf("BothGoalsMet(one false) = (%v, %v), want false", ok, err)
	}
	if off, err := policy.PanelSeedOffset(false); err != nil || off != 20000 {
		t.Fatalf("PanelSeedOffset(false) = (%d, %v), want 20000", off, err)
	}
	if off, err := policy.PanelSeedOffset(true); err != nil || off != 30000 {
		t.Fatalf("PanelSeedOffset(true) = (%d, %v), want 30000", off, err)
	}
}

func TestPriorityValue(t *testing.T) {
	v, err := priorityValue([3]int64{63, 100, 1000})
	if err != nil || v != 0 {
		t.Fatalf("priorityValue(n=63) = (%d, %v), want 0", v, err)
	}
	cfg, err := buildReferenceConfig("../../budget/results/model.json", "../results/model.json", "../results/longer.json")
	if err != nil {
		t.Fatalf("buildReferenceConfig: %v", err)
	}
	if len(cfg) != 354*4 {
		t.Fatalf("config len = %d, want %d", len(cfg), 354*4)
	}
}
