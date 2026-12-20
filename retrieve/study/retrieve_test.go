package study

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"

	"github.com/WillBeebe/memoria/retrieve/internal/policy"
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

func TestTraceOptionsAndPolicyDecisions(t *testing.T) {
	tr := Trace([]int{1, 2, 1}, 0)
	if !intSlicesEqual(tr, []int{1, 0, 1}) {
		t.Fatalf("unexpected trace: %v", tr)
	}
	if got := Options([]string{"one", "two"}); got != "A. one\nB. two" {
		t.Fatalf("unexpected options: %q", got)
	}
	if ok, err := policy.EvaluateDirectionMatch(policy.DirectionKindDirUpstream, true); err != nil || !ok {
		t.Fatalf("expected upstream+inbound match")
	}
	if ok, err := policy.EvaluateDirectionMatch(policy.DirectionKindDirDownstream, true); err != nil || ok {
		t.Fatalf("expected downstream+inbound mismatch")
	}
	if out, err := policy.ClassifyStepOutcome(false, false, true); err != nil || out != policy.StepOutcomeOutcomeLuckyEndpoint {
		t.Fatalf("expected OutcomeLuckyEndpoint, got %v err=%v", out, err)
	}
	if v, err := policy.EvaluateLogAudit(true, true, true, false, true); err != nil || v.Tag() != policy.AuditVerdictTagAuditFail {
		t.Fatalf("expected AuditFail on unused rows")
	}
}
