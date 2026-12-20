package study

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"

	"github.com/WillBeebe/memoria/beam/internal/policy"
)

func TestPolicySourceHashSync(t *testing.T) {
	raw, err := os.ReadFile("../policy.fari")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != policy.SourceSHA256 {
		t.Fatalf("policy_gen.go out of sync with policy.fari: got %s want %s", got, policy.SourceSHA256)
	}
}

func TestBeamPolicies(t *testing.T) {
	if w, err := modeWidth(parseMode("greedy")); err != nil || w != 1 {
		t.Fatalf("expected greedy width 1, got %d err=%v", w, err)
	}
	if w, err := modeWidth(parseMode("twelve")); err != nil || w != 12 {
		t.Fatalf("expected twelve width 12, got %d err=%v", w, err)
	}
	if lim, err := modeLimit(parseMode("lateFixed")); err != nil || lim != 3 {
		t.Fatalf("expected lateFixed limit 3, got %d err=%v", lim, err)
	}
	if lim, err := modeLimit(parseMode("lateReopen")); err != nil || lim != 6 {
		t.Fatalf("expected lateReopen limit 6, got %d err=%v", lim, err)
	}
	if s, err := modeHintsShown(parseMode("lateReopen"), 2); err != nil || s != 0 {
		t.Fatalf("expected lateReopen step 2 hints=0, got %d err=%v", s, err)
	}
	if s, err := modeHintsShown(parseMode("twelve"), 2); err != nil || s != 1 {
		t.Fatalf("expected twelve step 2 hints=1, got %d err=%v", s, err)
	}
	if o, err := policy.ClassifyReopen(true, false); err != nil || o != policy.ReopenOutcomeReopenHelp {
		t.Fatalf("expected ReopenHelp")
	}
	if o, err := policy.ClassifyRescue(false, true); err != nil || o != policy.RescueOutcomeOutcomeHarmed {
		t.Fatalf("expected OutcomeHarmed")
	}
}
