package compose

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"

	"github.com/WillBeebe/memoria/compose/internal/policy"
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

func TestPromptSignatureAndPolicies(t *testing.T) {
	p1 := "Follow.\nStage 1: 1 -> P, 2 -> Q, 3 -> R\nStart at 2."
	p2 := "Follow.\nStage 1: 3 -> R, 1 -> P, 2 -> Q\nStart at 2."
	if promptSignature(p1) != promptSignature(p2) {
		t.Fatalf("expected order-invariant prompt signature")
	}

	if d, err := policy.EvaluateRolloutPrompt(true, false, true, true); err != nil || d != policy.PromptDecisionPromptThreeHop {
		t.Fatalf("expected PromptThreeHop, got %v err=%v", d, err)
	}
	if d, err := policy.EvaluateRolloutPrompt(true, true, true, true); err != nil || d != policy.PromptDecisionPromptSkip {
		t.Fatalf("expected PromptSkip for unknown prompt, got %v err=%v", d, err)
	}
	if v, err := policy.EvaluateHoldoutUniqueness(policy.HoldoutPanelKindPanelMerge, false, false); err != nil || v.Tag() != policy.AuditVerdictTagAuditFail {
		t.Fatalf("expected merge overlap failure")
	}
	if v, err := policy.EvaluateStageImageSize(true, true, true, false); err != nil || v.Tag() != policy.AuditVerdictTagAuditPass {
		t.Fatalf("expected merge stage 0 size 2 accepted")
	}
}
