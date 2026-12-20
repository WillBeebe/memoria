package flash

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"

	"github.com/WillBeebe/memoria/flash/internal/policy"
)

func TestPolicySourceHashSync(t *testing.T) {
	raw, err := os.ReadFile("policy.fari")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != policy.SourceSHA256 {
		t.Fatalf("policy_gen.go out of sync with policy.fari: got %s want %s", got, policy.SourceSHA256)
	}
}

func TestFlashPolicies(t *testing.T) {
	if dec, err := policy.EvaluateRetry(classifyHTTPStatus(429), false); err != nil || dec != policy.RetryDecisionRetryWait {
		t.Fatalf("expected RetryWait on 429")
	}
	if dec, err := policy.EvaluateRetry(classifyHTTPStatus(429), true); err != nil || dec != policy.RetryDecisionRetryAbort {
		t.Fatalf("expected RetryAbort on last attempt")
	}
	if dec, err := policy.EvaluateRetry(classifyHTTPStatus(400), false); err != nil || dec != policy.RetryDecisionRetryAbort {
		t.Fatalf("expected RetryAbort on 400")
	}
	if v, err := policy.EvaluateAdaResponse(true, true); err != nil || v != policy.AdaResponseVerdictAdaAccept {
		t.Fatalf("expected AdaAccept")
	}
	if po, err := policy.ClassifyPaired(true, false); err != nil || po != policy.PairedOutcomePairQwenOnly {
		t.Fatalf("expected PairQwenOnly")
	}
	if ro, err := policy.ClassifyRecovery(true, false); err != nil || ro != policy.RecoveryOutcomeRecRecovered {
		t.Fatalf("expected RecRecovered")
	}
	if no, err := policy.ClassifyNoise(false, false, true, false); err != nil || no != policy.NoiseOutcomeNoiseMissOneBad {
		t.Fatalf("expected NoiseMissOneBad")
	}
}
