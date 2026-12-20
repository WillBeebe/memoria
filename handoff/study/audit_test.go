package study

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"testing"

	"github.com/WillBeebe/memoria/handoff/internal/policy"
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

func TestBuildCheckBatch(t *testing.T) {
	rows := make([]string, 16)
	for i := range rows {
		rows[i] = fmt.Sprintf("row-%d", i)
	}
	out, err := BuildCheckBatch(rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 64 {
		t.Fatalf("expected 64 lines, got %d", len(out))
	}
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			want := rows[8+j]
			if i == j {
				want = rows[j]
			}
			if got := out[i*8+j]; got != want {
				t.Fatalf("at (%d,%d) got %q want %q", i, j, got, want)
			}
		}
	}
}

func TestTop3AndPolicyDecisions(t *testing.T) {
	if got := top3([3]float64{1.0, 2.5, 2.5}); got != 1 {
		t.Fatalf("expected first max index 1, got %d", got)
	}
	if v, err := policy.EvaluatePanelIntegrity(true, true, true, true, true, true); err != nil || v.Tag() != policy.AuditVerdictTagAuditPass {
		t.Fatalf("expected AuditPass, got %+v err=%v", v, err)
	}
	if v, err := policy.EvaluatePanelIntegrity(true, false, true, true, true, true); err != nil || v.Tag() != policy.AuditVerdictTagAuditFail {
		t.Fatalf("expected AuditFail on overlapping histories")
	}
	if v, err := policy.EvaluateIsolation(true, true, false); err != nil || v.Tag() != policy.IsolationVerdictTagIsolationFail {
		t.Fatalf("expected IsolationFail on score mismatch")
	}
}
