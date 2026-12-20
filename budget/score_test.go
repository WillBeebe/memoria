package budget

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/WillBeebe/memoria/budget/internal/policy"
)

func TestFariPolicy(t *testing.T) {
	for _, tc := range []struct {
		w, want uint64
	}{
		{0, 0}, {4, 0}, {5, 1}, {6, 2}, {7, 3}, {8, 3},
	} {
		got, err := policy.StrengthBucket(tc.w)
		if err != nil || got != tc.want {
			t.Fatalf("StrengthBucket(%d) = (%d, %v), want %d", tc.w, got, err, tc.want)
		}
	}
	if tr, err := policy.TrendBucket(6, 4); err != nil || tr != 0 {
		t.Fatalf("TrendBucket(6, 4) = (%d, %v), want 0", tr, err)
	}
	if tr, err := policy.TrendBucket(6, 6); err != nil || tr != 1 {
		t.Fatalf("TrendBucket(6, 6) = (%d, %v), want 1", tr, err)
	}
	if tr, err := policy.TrendBucket(6, 8); err != nil || tr != 2 {
		t.Fatalf("TrendBucket(6, 8) = (%d, %v), want 2", tr, err)
	}
	if skip, err := policy.SkipOptionalProbe(false, true, false); err != nil || !skip {
		t.Fatalf("SkipOptionalProbe(false, true, false) = (%v, %v), want true", skip, err)
	}
	if mode, err := policy.HorizonBudget(false, true, false, false); err != nil || mode != policy.BudgetModeQuarter {
		t.Fatalf("HorizonBudget(sparse) = (%v, %v), want Quarter", mode, err)
	}
}

func TestPyCompatHelpers(t *testing.T) {
	mOdd := ComputePyMedian([]int{30, 10, 20})
	b, _ := json.Marshal(mOdd)
	if string(b) != "20" {
		t.Fatalf("odd median marshaled %q, want 20", string(b))
	}
	mEven := ComputePyMedian([]int{10, 20, 30, 40})
	b, _ = json.Marshal(mEven)
	if string(b) != "25.0" {
		t.Fatalf("even median marshaled %q, want 25.0", string(b))
	}
	mEmpty := ComputePyMedian(nil)
	b, _ = json.Marshal(mEmpty)
	if string(b) != "null" {
		t.Fatalf("empty median marshaled %q, want null", string(b))
	}
	got := FSum([]float64{1e100, 1.0, -1e100, 1e-100, 1e50, -1.0, -1e50})
	if math.Abs(got-1e-100) > 1e-115 {
		t.Fatalf("FSum cancellation failed: got %g want 1e-100", got)
	}
	env := Environment("learn", 0)
	if env.Onset < 80 || env.Onset >= 104 {
		t.Fatalf("unexpected onset %d", env.Onset)
	}
}
