package precision

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/precision/internal/rules"
)

func TestFariRulesGoAndCJSParity(t *testing.T) {
	for c := uint64(0); c <= 16; c++ {
		got, err := rules.IsStudentCluster(c)
		if err != nil {
			t.Fatalf("IsStudentCluster(%d): %v", c, err)
		}
		want := c == 0 || c == 3 || c == 6
		if got != want {
			t.Fatalf("IsStudentCluster(%d)=%v want %v", c, got, want)
		}
	}
	if b, err := rules.BatchSize(true); err != nil || b != 8 {
		t.Fatalf("BatchSize(true)=%d,%v want 8", b, err)
	}
	if b, err := rules.BatchSize(false); err != nil || b != 32 {
		t.Fatalf("BatchSize(false)=%d,%v want 32", b, err)
	}
	for d := uint64(0); d <= 5; d++ {
		exp, err := rules.StressDeltaExp(d)
		if err != nil || exp != 5-d {
			t.Fatalf("StressDeltaExp(%d)=%d,%v want %d", d, exp, err, 5-d)
		}
	}

	if node, err := exec.LookPath("node"); err == nil {
		script := `const r = require('./scoring_gen.cjs');
const assert = require('node:assert/strict');
assert.equal(r.SOURCE_SHA256, ` + "`" + rules.SourceSHA256 + "`" + `);
for (let c = 0; c <= 16; c++) assert.equal(r.isStudentCluster(c), [0,3,6].includes(c));
assert.equal(r.batchSize(true), 8);
assert.equal(r.batchSize(false), 32);
assert.equal(r.isGamePanel(255), true);
assert.equal(r.isGamePanel(256), false);
for (let d = 0; d <= 5; d++) assert.equal(r.stressDeltaExp(d), 5 - d);`
		cmd := exec.Command(node, "-e", script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CJS parity check failed: %v\n%s", err, out)
		}
	}
}

func TestPadZeros(t *testing.T) {
	tmp := t.TempDir()
	rows := make([][]string, 544)
	for i := range rows {
		rows[i] = []string{"A: 50%, B: 30%, C: 20%"}
	}
	b, _ := json.Marshal(rows)
	jobsPath := filepath.Join(tmp, "jobs.json")
	if err := os.WriteFile(jobsPath, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	digest, err := PadZeros(jobsPath)
	if err != nil {
		t.Fatalf("PadZeros: %v", err)
	}
	if len(digest) != 64 {
		t.Fatalf("unexpected digest %q", digest)
	}
	raw, err := os.ReadFile(filepath.Join(tmp, "zeros.json"))
	if err != nil {
		t.Fatal(err)
	}
	var padded [][]string
	if err := json.Unmarshal(raw, &padded); err != nil {
		t.Fatal(err)
	}
	if len(padded) != 256 {
		t.Fatalf("len(padded)=%d want 256", len(padded))
	}
	if padded[0][0] != "A: 50%, B: 30%, C: 20%" {
		t.Fatalf("d=0 got %q", padded[0][0])
	}
	if padded[0][3] != "A: 50.000%, B: 30.000%, C: 20.000%" {
		t.Fatalf("d=3 got %q", padded[0][3])
	}
}

func TestFetchAndAllowPatterns(t *testing.T) {
	if !AllowedModelFile("model-00001-of-00004.safetensors") || !AllowedModelFile("config.json") || !AllowedModelFile("merges.txt") || !AllowedModelFile("chat_template.jinja") {
		t.Fatal("expected model files to be allowed")
	}
	if AllowedModelFile("README.md") || AllowedModelFile("weights.bin") {
		t.Fatal("expected non-matching files to be skipped")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/models/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"type":"file","path":"config.json"},{"type":"file","path":"README.md"}]`))
		case strings.HasSuffix(r.URL.Path, "/config.json"):
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	outDir := t.TempDir()
	var log bytes.Buffer
	if err := Fetch(context.Background(), srv.Client(), srv.URL, outDir, &log); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	for _, size := range []string{"8B", "14B"} {
		if _, err := os.Stat(filepath.Join(outDir, "Qwen3-"+size, "config.json")); err != nil {
			t.Fatalf("missing config.json for %s: %v", size, err)
		}
		if _, err := os.Stat(filepath.Join(outDir, "Qwen3-"+size, "README.md")); !os.IsNotExist(err) {
			t.Fatalf("unexpected README.md for %s", size)
		}
	}
}

func TestSelectedIndices(t *testing.T) {
	idx, batch, err := SelectedIndices("mlx8", 544)
	if err != nil {
		t.Fatal(err)
	}
	if batch != 8 || len(idx) != 96 {
		t.Fatalf("mlx8 got batch=%d len=%d want 8, 96", batch, len(idx))
	}
	idx8, batch8, err := SelectedIndices("8B", 544)
	if err != nil {
		t.Fatal(err)
	}
	if batch8 != 32 || len(idx8) != 544 {
		t.Fatalf("8B got batch=%d len=%d want 32, 544", batch8, len(idx8))
	}
}

func TestSummarizeMatchesArchivedResult(t *testing.T) {
	root := ".."
	if _, err := os.Stat(filepath.Join(root, "build", "precision", "labels.json")); os.IsNotExist(err) {
		t.Skip("build/precision artifacts not generated; run panel/zeros/transfer pipeline to exercise full replay")
	}
	got, err := Summarize(root, nil)
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	want, err := os.ReadFile(filepath.Join("results", "summary.json"))
	if err != nil {
		t.Fatalf("read archived summary.json: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("summary.json mismatch (got %d bytes, want %d bytes)", len(got), len(want))
	}
}
