package targeting

import (
	"encoding/json"
	"testing"

	"github.com/WillBeebe/memoria/targeting/internal/policy"
)

func TestFariPolicy(t *testing.T) {
	if ok, err := policy.IncludeCase(true, false); err != nil || ok {
		t.Fatalf("IncludeCase(true, false) = (%v, %v), want false", ok, err)
	}
	if ok, err := policy.IncludeCase(false, false); err != nil || !ok {
		t.Fatalf("IncludeCase(false, false) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.AdoptedWithin(31, 32); err != nil || !ok {
		t.Fatalf("AdoptedWithin(31, 32) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.IsRescued(128, 40); err != nil || !ok {
		t.Fatalf("IsRescued(128, 40) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.IsLost(40, 128); err != nil || !ok {
		t.Fatalf("IsLost(40, 128) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.StudyPassed(true, true, true, true); err != nil || !ok {
		t.Fatalf("StudyPassed(all true) = (%v, %v), want true", ok, err)
	}
	if ok, err := policy.StudyPassed(true, false, true, true); err != nil || ok {
		t.Fatalf("StudyPassed(one false) = (%v, %v), want false", ok, err)
	}
}

func TestDigestAndPyFloat(t *testing.T) {
	d := digestTraces([]string{"abc", "def"})
	if len(d) != 64 {
		t.Fatalf("digest len = %d, want 64", len(d))
	}
	b, err := json.Marshal(pyRound(18.74, 6))
	if err != nil || string(b) != "18.74" {
		t.Fatalf("pyRound(18.74, 6) = %q, want 18.74", string(b))
	}
	b, err = json.Marshal(pyRound(0.0, 6))
	if err != nil || string(b) != "0.0" {
		t.Fatalf("pyRound(0.0, 6) = %q, want 0.0", string(b))
	}
}

