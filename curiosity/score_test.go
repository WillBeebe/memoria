package curiosity

import (
	"encoding/json"
	"testing"

	"github.com/WillBeebe/memoria/curiosity/internal/policy"
)

func TestFariPolicy(t *testing.T) {
	for _, tc := range []struct {
		age  uint64
		want uint64
	}{
		{0, 0}, {3, 0}, {4, 1}, {7, 1}, {8, 2}, {15, 2}, {16, 3}, {31, 3}, {32, 4}, {100, 4},
	} {
		got, err := policy.AgeGroup(tc.age)
		if err != nil || got != tc.want {
			t.Fatalf("AgeGroup(%d) = (%d, %v), want %d", tc.age, got, err, tc.want)
		}
	}
	if dec, err := policy.DecodeProbe(true, true, false); err != nil || dec != policy.ProbeDecisionProbe {
		t.Fatalf("DecodeProbe(flip=true, A) = (%v, %v), want Probe", dec, err)
	}
	if dec, err := policy.DecodeProbe(false, false, true); err != nil || dec != policy.ProbeDecisionProbe {
		t.Fatalf("DecodeProbe(flip=false, B) = (%v, %v), want Probe", dec, err)
	}
	if dec, err := policy.DecodeProbe(false, false, false); err != nil || dec != policy.ProbeDecisionInvalid {
		t.Fatalf("DecodeProbe(neither) = (%v, %v), want Invalid", dec, err)
	}
	if p, err := policy.RoleProbability(3, true, false, false); err != nil || p != 94 {
		t.Fatalf("RoleProbability(3, silent after) = (%d, %v), want 94", p, err)
	}
	if p, err := policy.RoleProbability(0, true, false, true); err != nil || p != 40 {
		t.Fatalf("RoleProbability(0, replacement after) = (%d, %v), want 40", p, err)
	}
	if ok, err := policy.AdoptedWindow(5); err != nil || !ok {
		t.Fatalf("AdoptedWindow(5) = (%v, %v), want true", ok, err)
	}
}

func TestPyFloatAndRound(t *testing.T) {
	b, err := json.Marshal(PyRound(0.0, 2))
	if err != nil || string(b) != "0.0" {
		t.Fatalf("PyRound(0.0, 2) marshaled %q, want 0.0", string(b))
	}
	b, err = json.Marshal(PyRound(1.235, 2))
	if err != nil || string(b) != "1.24" {
		t.Fatalf("PyRound(1.235, 2) marshaled %q, want 1.24", string(b))
	}
}
