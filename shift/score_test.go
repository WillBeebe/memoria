package shift

import (
	"testing"

	"github.com/WillBeebe/memoria/shift/internal/policy"
)

func TestFariPolicy(t *testing.T) {
	if role, err := policy.ExpectedTarget(policy.PhaseFail); err != nil || role != policy.TargetRoleGeneralist {
		t.Fatalf("ExpectedTarget(Fail) = (%v, %v), want Generalist", role, err)
	}
	if role, err := policy.ExpectedTarget(policy.PhaseRotate); err != nil || role != policy.TargetRoleNew {
		t.Fatalf("ExpectedTarget(Rotate) = (%v, %v), want New", role, err)
	}
	if role, err := policy.ExpectedTarget(policy.PhaseStable); err != nil || role != policy.TargetRoleOld {
		t.Fatalf("ExpectedTarget(Stable) = (%v, %v), want Old", role, err)
	}
	if n, err := policy.PhaseLength(policy.PhaseBefore); err != nil || n != 8 {
		t.Fatalf("PhaseLength(Before) = (%d, %v), want 8", n, err)
	}
	if n, err := policy.PhaseLength(policy.PhaseRecover); err != nil || n != 24 {
		t.Fatalf("PhaseLength(Recover) = (%d, %v), want 24", n, err)
	}
	if off, err := policy.PhaseOffset(policy.PhaseRecover); err != nil || off != 32 {
		t.Fatalf("PhaseOffset(Recover) = (%d, %v), want 32", off, err)
	}
	if sw, err := policy.GuardSwitch(true, 2); err != nil || !sw {
		t.Fatalf("GuardSwitch(true, 2) = (%v, %v), want true", sw, err)
	}
	if sw, err := policy.GuardSwitch(true, 1); err != nil || sw {
		t.Fatalf("GuardSwitch(true, 1) = (%v, %v), want false", sw, err)
	}
	if ok, err := policy.ReachedStreak(3); err != nil || !ok {
		t.Fatalf("ReachedStreak(3) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.ReachedStreak(2); err != nil || ok {
		t.Fatalf("ReachedStreak(2) = (%v, %v), want false", ok, err)
	}
}

func TestStreakAndSurvival(t *testing.T) {
	got := streak([]bool{false, true, true, false, true, true, true, false})
	if got == nil || *got != 6 {
		t.Fatalf("streak = %v, want 6", got)
	}
	if streak([]bool{true, true, false, true, true}) != nil {
		t.Fatalf("expected nil streak")
	}
	a, b, c := 5, 10, 20
	s := survival([]*int{&a, &b, &c, nil})
	if s.N != 4 || s.Reached != 3 || s.Censored != 1 || s.Median == nil || *s.Median != 10 {
		t.Fatalf("unexpected survival: %+v", s)
	}
	if s.By.K8 != 1 || s.By.K12 != 2 || s.By.K16 != 2 || s.By.K23 != 3 {
		t.Fatalf("unexpected survival.By: %+v", s.By)
	}
}
