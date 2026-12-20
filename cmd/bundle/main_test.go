package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/cmd/bundle/internal/policy"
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

func TestBundlePolicyAndZipRoundTrip(t *testing.T) {
	if act, err := policy.ClassifyBundleEntry(true, true, false); err != nil || act != policy.BundleEntryActionBundleSkip {
		t.Fatalf("expected hidden root file skipped")
	}
	if act, err := policy.ClassifyBundleEntry(true, false, true); err != nil || act != policy.BundleEntryActionBundleSkip {
		t.Fatalf("expected __pycache__ entry skipped")
	}
	if act, err := policy.ClassifyBundleEntry(true, false, false); err != nil || act != policy.BundleEntryActionBundleInclude {
		t.Fatalf("expected normal file included")
	}

	repo := t.TempDir()
	snap := t.TempDir()
	mustWrite := func(base, rel, body string) {
		t.Helper()
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite(repo, "build/extended-root", snap)
	mustWrite(repo, "build/scale/build/tree.json", `{"second00":{"4096":"v1"}}`)
	mustWrite(snap, "second00/current", "v1")
	mustWrite(snap, "second00/v1.json", "{}")
	for _, h := range buildHTMLFiles {
		mustWrite(repo, "build/"+h, "<html/>")
	}
	for _, rt := range runtimeFiles {
		mustWrite(repo, rt, "// cjs")
	}
	mustWrite(repo, "README.md", "# Memoria")
	mustWrite(repo, ".hidden", "skip")
	mustWrite(repo, "docs/info.md", "doc")
	mustWrite(repo, "docs/__pycache__/skip.pyc", "skip")

	delivery := t.TempDir()
	count, err := buildBundle(repo, delivery)
	if err != nil {
		t.Fatalf("buildBundle failed: %v", err)
	}
	// 21 html + 18 runtime + START.md + README.md + docs/info.md + 2 memory files = 44 entries
	if count != 44 {
		t.Fatalf("expected 44 archive entries, got %d", count)
	}
}
