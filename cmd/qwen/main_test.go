package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/cmd/qwen/internal/policy"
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

func TestPromptAndLogitVerification(t *testing.T) {
	dir := t.TempDir()
	prompt := "Predict A, B, or C."
	sum := sha256.Sum256([]byte(prompt))
	key := hex.EncodeToString(sum[:])

	promptsPath := filepath.Join(dir, "prompts.json")
	rawPrompts, _ := json.Marshal([][2]string{{key, prompt}})
	if err := os.WriteFile(promptsPath, rawPrompts, 0o644); err != nil {
		t.Fatal(err)
	}
	logitsPath := filepath.Join(dir, "logits.jsonl")
	rawLogit, _ := json.Marshal([]any{key, 12, []float64{-0.1, -1.2, -2.3}})
	if err := os.WriteFile(logitsPath, append(rawLogit, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	n, err := verifyLogitsFile(promptsPath, logitsPath)
	if err != nil || n != 1 {
		t.Fatalf("expected 1 verified logit record, got %d err=%v", n, err)
	}

	if v, err := policy.EvaluateModelArtifacts(false, true); err != nil || v.Tag() != policy.QwenVerdictTagQwenFail {
		t.Fatalf("expected QwenFail on mismatched safetensors hash")
	}
}
