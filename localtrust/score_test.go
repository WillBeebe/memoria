package localtrust

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/localtrust/internal/policy"
)

func TestPolicySourceSHA256(t *testing.T) {
	raw, err := os.ReadFile("policy.fari")
	if err != nil {
		t.Fatalf("read policy.fari: %v", err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != policy.SourceSHA256 {
		t.Fatalf("policy_gen.go out of sync: policy.fari=%s SourceSHA256=%s", got, policy.SourceSHA256)
	}
}

func TestPolicyRules(t *testing.T) {
	if out, err := policy.CompareHits(true, false); err != nil || out != policy.OutcomeWin {
		t.Fatalf("CompareHits(win) = %v, %v", out, err)
	}
	if out, err := policy.CompareHits(false, false); err != nil || out != policy.OutcomeTie {
		t.Fatalf("CompareHits(tie) = %v, %v", out, err)
	}
	if out, err := policy.CompareHits(false, true); err != nil || out != policy.OutcomeLoss {
		t.Fatalf("CompareHits(loss) = %v, %v", out, err)
	}
	if ok, err := policy.IsPriorReversed(true, true); err != nil || !ok {
		t.Fatalf("IsPriorReversed = %v, %v", ok, err)
	}
	if ok, err := policy.IncludeDomainAnalysis(true); err != nil || ok {
		t.Fatalf("IncludeDomainAnalysis(shared) = %v, %v", ok, err)
	}
	if ok, err := policy.SeparationPassed(true, true, true, true, true, true); err != nil || !ok {
		t.Fatalf("SeparationPassed(all true) = %v, %v", ok, err)
	}
	if ok, err := policy.SeparationPassed(true, true, false, true, true, true); err != nil || ok {
		t.Fatalf("SeparationPassed(anchor false) = %v, %v", ok, err)
	}
	if ok, err := policy.AccuracyPassed(true); err != nil || !ok {
		t.Fatalf("AccuracyPassed = %v, %v", ok, err)
	}
}

func TestMT19937GoldenVectors(t *testing.T) {
	want := []byte{181, 21, 157, 178, 112, 52, 157, 216, 199, 39, 99, 246, 221, 118, 47, 217, 116, 168, 46, 251}
	rng := newPyRandomString("memoria-domain-switches-v1")
	for i, w := range want {
		got := byte(int(rng.random() * 256.0))
		if got != w {
			t.Fatalf("draw[%d] = %d, want %d", i, got, w)
		}
	}
}

func TestScoreRejectsInvalidAudit(t *testing.T) {
	if _, err := Score([]byte(`{"networks":[]}`), nil); err == nil {
		t.Fatal("expected error for empty networks")
	}
}

func TestScoreMatchesResultsWhenAuditPresent(t *testing.T) {
	auditPath := filepath.Join("..", "build", "localtrust", "audit.json")
	raw, err := os.ReadFile(auditPath)
	if os.IsNotExist(err) {
		t.Skip("build/localtrust/audit.json not generated")
	}
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	got, err := Score(raw, nil)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	want, err := os.ReadFile(filepath.Join("results", "score.json"))
	if err != nil {
		t.Fatalf("read results/score.json: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("score.json differs from results/score.json (got %d bytes, want %d bytes)", len(got), len(want))
	}
}
