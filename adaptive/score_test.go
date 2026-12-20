package adaptive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/adaptive/internal/policy"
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
	if ok, err := policy.PrimaryPassed(true, true, true, true); err != nil || !ok {
		t.Fatalf("PrimaryPassed(all true) = %v, %v", ok, err)
	}
	if ok, err := policy.PrimaryPassed(true, false, true, true); err != nil || ok {
		t.Fatalf("PrimaryPassed(targeted false) = %v, %v", ok, err)
	}
	if ok, err := policy.BeatsAllFixed(true, true, true); err != nil || !ok {
		t.Fatalf("BeatsAllFixed(all true) = %v, %v", ok, err)
	}
	if ok, err := policy.BeatsAllFixed(true, true, false); err != nil || ok {
		t.Fatalf("BeatsAllFixed(half false) = %v, %v", ok, err)
	}
	if dir, err := policy.MovementDirection(true); err != nil || dir != policy.DirectionTowardR {
		t.Fatalf("MovementDirection(true) = %v, %v", dir, err)
	}
	if dir, err := policy.MovementDirection(false); err != nil || dir != policy.DirectionTowardU {
		t.Fatalf("MovementDirection(false) = %v, %v", dir, err)
	}
	if inc, err := policy.IncludeRegime(false, false); err != nil || !inc {
		t.Fatalf("IncludeRegime(false, false) = %v, %v", inc, err)
	}
	if inc, err := policy.IncludeRegime(true, false); err != nil || inc {
		t.Fatalf("IncludeRegime(true, false) = %v, %v", inc, err)
	}
	if v, err := policy.ClassifyVerdict(true, true); err != nil || v != policy.VerdictFullPass {
		t.Fatalf("ClassifyVerdict(true, true) = %v, %v", v, err)
	}
	if v, err := policy.ClassifyVerdict(true, false); err != nil || v != policy.VerdictPrimaryOnly {
		t.Fatalf("ClassifyVerdict(true, false) = %v, %v", v, err)
	}
	if v, err := policy.ClassifyVerdict(false, true); err != nil || v != policy.VerdictFail {
		t.Fatalf("ClassifyVerdict(false, true) = %v, %v", v, err)
	}
}

func TestPyFloatAndRound(t *testing.T) {
	b, err := pyRound(0.0, 6).MarshalJSON()
	if err != nil || string(b) != "0.0" {
		t.Fatalf("pyRound(0.0) = %q, %v", b, err)
	}
	b, err = pyRound(2.5, 0).MarshalJSON()
	if err != nil || string(b) != "2.0" {
		t.Fatalf("banker round 2.5 = %q, %v", b, err)
	}
	b, err = pyRound(3.5, 0).MarshalJSON()
	if err != nil || string(b) != "4.0" {
		t.Fatalf("banker round 3.5 = %q, %v", b, err)
	}
}

func TestMT19937GoldenVectors(t *testing.T) {
	want := []byte{184, 76, 138, 14, 110, 89, 242, 138, 30, 152, 177, 19, 242, 144, 137, 245, 254, 197, 103, 77}
	rng := newPyRandomString("memoria-adaptive-interval-v1")
	for i, w := range want {
		got := byte(int(rng.random() * 256.0))
		if got != w {
			t.Fatalf("draw[%d] = %d, want %d", i, got, w)
		}
	}
}

func TestScoreRejectsInvalidAudit(t *testing.T) {
	if _, _, err := Score([]byte(`{"networks":[]}`), nil); err == nil {
		t.Fatal("expected error for empty networks")
	}
}

func TestScoreMatchesResultsWhenAuditPresent(t *testing.T) {
	auditPath := filepath.Join("..", "build", "adaptive", "audit.json")
	raw, err := os.ReadFile(auditPath)
	if os.IsNotExist(err) {
		t.Skip("build/adaptive/audit.json not generated")
	}
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	_, got, err := Score(raw, nil)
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
