package recall

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/recall/internal/policy"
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
	cases := []struct {
		ending policy.Ending
		want   uint64
		kind   policy.TimingKind
	}{
		{policy.EndingReturn, 8, policy.TimingKindDelay},
		{policy.EndingStay, 0, policy.TimingKindNoTiming},
		{policy.EndingPartial, 5, policy.TimingKindDelay},
		{policy.EndingEcho, 8, policy.TimingKindWithdraw},
	}
	for _, tc := range cases {
		got, err := policy.ExpectedTargets(tc.ending)
		if err != nil || got != tc.want {
			t.Fatalf("ExpectedTargets(%v) = %d, %v want %d", tc.ending, got, err, tc.want)
		}
		tk, err := policy.ClassifyTiming(tc.ending)
		if err != nil || tk != tc.kind {
			t.Fatalf("TimingKind(%v) = %v, %v want %v", tc.ending, tk, err, tc.kind)
		}
	}
	if ok, err := policy.ControlSafe(true, true, false, false); err != nil || !ok {
		t.Fatalf("ControlSafe(non-veto) = %v, %v", ok, err)
	}
	if ok, err := policy.ControlSafe(true, true, true, false); err != nil || ok {
		t.Fatalf("ControlSafe(veto staleEver false) = %v, %v", ok, err)
	}
	if ok, err := policy.Passed(true, true, true); err != nil || !ok {
		t.Fatalf("Passed = %v, %v", ok, err)
	}
}

func TestScoreRejectsInvalidAudit(t *testing.T) {
	if _, err := Score([]byte(`{"endings":[],"methods":{},"rows":[]}`), false, nil); err == nil {
		t.Fatal("expected error for invalid audit")
	}
}

func TestScoreMatchesResultsWhenAuditPresent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		in     string
		want   string
		follow bool
	}{
		{"main", "audit.json", "score.json", false},
		{"veto", "veto-audit.json", "veto.json", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "build", "recall", tc.in))
			if os.IsNotExist(err) {
				t.Skipf("build/recall/%s not generated", tc.in)
			}
			if err != nil {
				t.Fatalf("read %s: %v", tc.in, err)
			}
			got, err := Score(raw, tc.follow, nil)
			if err != nil {
				t.Fatalf("Score: %v", err)
			}
			want, err := os.ReadFile(filepath.Join("results", tc.want))
			if err != nil {
				t.Fatalf("read results/%s: %v", tc.want, err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("%s differs from results/%s (got %d bytes, want %d bytes)", tc.want, tc.want, len(got), len(want))
			}
		})
	}
}
