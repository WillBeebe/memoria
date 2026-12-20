package links

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/links/internal/policy"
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
	if inc, err := policy.IncludeTail(policy.PanelRapid); err != nil || inc {
		t.Fatalf("IncludeTail(Rapid) = %v, %v", inc, err)
	}
	if inc, err := policy.IncludeTail(policy.PanelReunion); err != nil || !inc {
		t.Fatalf("IncludeTail(Reunion) = %v, %v", inc, err)
	}
	if inc, err := policy.IncludeChanges(policy.PanelReunion); err != nil || !inc {
		t.Fatalf("IncludeChanges(Reunion) = %v, %v", inc, err)
	}
	if inc, err := policy.IncludeChanges(policy.PanelCommon); err != nil || inc {
		t.Fatalf("IncludeChanges(Common) = %v, %v", inc, err)
	}
	if ok, err := policy.ValidDelay(true, 0); err != nil || !ok {
		t.Fatalf("ValidDelay(missed) = %v, %v", ok, err)
	}
	if ok, err := policy.ValidDelay(false, 63); err != nil || ok {
		t.Fatalf("ValidDelay(63) = %v, %v", ok, err)
	}
	if ok, err := policy.ValidDelay(false, 64); err != nil || !ok {
		t.Fatalf("ValidDelay(64) = %v, %v", ok, err)
	}
	if c, err := policy.CappedDelay(true, 0); err != nil || c != 1000 {
		t.Fatalf("CappedDelay(missed) = %d, %v", c, err)
	}
	if c, err := policy.CappedDelay(false, 326); err != nil || c != 326 {
		t.Fatalf("CappedDelay(326) = %d, %v", c, err)
	}
	if ok, err := policy.ValidGraphCounts(true, true, true); err != nil || !ok {
		t.Fatalf("ValidGraphCounts = %v, %v", ok, err)
	}
}

func TestPyMedianIntVsFloat(t *testing.T) {
	odd := pyMedianInts([]int{10, 30, 20})
	if odd.IsFloat || odd.Int != 20 {
		t.Fatalf("odd median = %+v", odd)
	}
	evenInt := pyMedianInts([]int{10, 20, 30, 40})
	if !evenInt.IsFloat || evenInt.Float != 25.0 {
		t.Fatalf("even median = %+v", evenInt)
	}
	b, _ := evenInt.MarshalJSON()
	if string(b) != "25.0" {
		t.Fatalf("even median JSON = %q, want 25.0", b)
	}
}

func TestScoreRejectsInvalidAudit(t *testing.T) {
	if _, _, err := Score([]byte(`{"networks":[]}`), nil); err == nil {
		t.Fatal("expected error for empty networks")
	}
}

func TestScoreMatchesResultsWhenAuditPresent(t *testing.T) {
	auditPath := filepath.Join("..", "build", "links", "audit.json")
	raw, err := os.ReadFile(auditPath)
	if os.IsNotExist(err) {
		t.Skip("build/links/audit.json not generated")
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
