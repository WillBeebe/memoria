package site

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/site/internal/policy"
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

func TestBuildSyntheticSite(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	rowsJSON := `[{"meanTokens":10,"correct":1,"padding":{"correct":1}},{"meanTokens":11,"correct":2,"padding":{"correct":2}},{"meanTokens":12,"correct":3,"padding":{"correct":3}},{"meanTokens":13,"correct":4,"padding":{"correct":4}},{"meanTokens":14,"correct":5,"padding":{"correct":5}},{"meanTokens":15,"correct":6,"padding":{"correct":6}}]`
	mustWrite("build/precision/summary.json", `{"8b-bf16":{"rows":`+rowsJSON+`},"14b-bf16":{"rows":`+rowsJSON+`}}`)
	mustWrite("build/scale/build/score.json", `{"fari4096":{"natural":191},"qwen4096":{"natural":155}}`)
	mustWrite("build/extended-root", "/tmp/snap")
	mustWrite("assets/memoria.svg", "<svg/>")
	mustWrite("build/Memory.html", "<html/>")
	mustWrite("site/index.html", `<base href="/memoria/"><style>@rules@</style>@inputs@@labels@@cards@<table>@rows@</table><img src="./memoria.svg"><a href="./replay.html">r</a>`)

	mockPredict := func(root, snap string, d int) (predictSample, error) {
		return predictSample{
			Counts:     []int{4155, 667, 648},
			Prediction: "A",
			Prompt:     "A: 76.0%, B: 12.2%, C: 11.8%",
			Evidence:   5470,
		}, nil
	}

	var out bytes.Buffer
	if err := Build(dir, mockPredict, &out); err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	rendered, err := os.ReadFile(filepath.Join(dir, "build", "site", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), "4,155") || !strings.Contains(string(rendered), `id="p2" name="places" type="radio" checked`) {
		t.Fatalf("rendered index.html missing expected content:\n%s", string(rendered))
	}
}
