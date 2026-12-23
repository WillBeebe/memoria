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
	"github.com/WillBeebe/memoria/site/internal/precisionoptions"
	"github.com/WillBeebe/memoria/site/internal/precisiontable"
)

func TestPolicySourceHashSync(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want string
	}{
		{"policy.fari", policy.SourceSHA256},
		{"precision_table.fari", precisiontable.SourceSHA256},
		{"precision_options.fari", precisionoptions.SourceSHA256},
	} {
		raw, err := os.ReadFile(tc.src)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		if got := hex.EncodeToString(sum[:]); got != tc.want {
			t.Fatalf("%s generated Go code out of sync: got %s want %s", tc.src, got, tc.want)
		}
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
	mustWrite("build/extended-root", "snapshot")
	mustWrite("assets/memoria.svg", "<svg/>")
	mustWrite("build/Memory.html", "<html/>")
	// Exercise the production template: a reduced fixture can hide missing placeholders.
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	mustWrite("site/index.html", read("index.html"))
	assets := []string{
		"engineering.html", "fonts.css", "tokens.css", "shell.css", "blueprint.css",
		"style.css", "ecosystem.js", "site.js",
		"identity.css", "identity.js", "favicon.svg", "favicon.png", "favicon.ico",
		"device-dark.svg", "device-light.svg",
	}
	for _, name := range assets {
		mustWrite("site/"+name, read(name))
	}
	fontAssets := []string{
		"fonts/newsreader-italic.woff2",
		"fonts/instrument-sans.woff2",
		"fonts/ibm-plex-mono-400.woff2",
		"fonts/ibm-plex-mono-500.woff2",
		"fonts/ibm-plex-mono-600.woff2",
		"fonts/newsreader-OFL.txt",
		"fonts/instrument-sans-OFL.txt",
		"fonts/ibm-plex-mono-OFL.txt",
	}
	for _, name := range fontAssets {
		mustWrite("site/"+name, read(name))
	}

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
	outDir := filepath.Join(dir, "build", "site")
	rendered := read(filepath.Join(outDir, "index.html"))
	for _, fragment := range []string{`name="places"`, `<label for="p`, `class="rates d`, `<th scope="row">`} {
		if n := strings.Count(rendered, fragment); n != 6 {
			t.Errorf("got %d occurrences of %q, want 6", n, fragment)
		}
	}
	styleCSS := read(filepath.Join(outDir, "style.css"))
	if n := strings.Count(styleCSS, `:checked~.readings`); n != 6 {
		t.Errorf("got %d occurrences of :checked~.readings in style.css, want 6", n)
	}
	for _, want := range []string{
		`4,155`,
		`id="p2" name="places" type="radio" checked`,
		`id="loop"`,
		`data-cid-mount="memoria"`,
		`./replay.html`,
		`./engineering.html`,
		`./fonts.css`,
		`https://eventum.fyi/`,
		`https://catena.fyi/`,
		`https://nectere.fyi/`,
		`https://cogitamus.fyi/`,
		`https://fari.fyi/`,
		`https://comlink.fyi/`,
		`https://nexum.fyi/`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
	eng := read(filepath.Join(outDir, "engineering.html"))
	for _, want := range []string{
		"CAT-MEM-001", "CAT-MEM-002", "CAT-MEM-003", "CAT-MEM-004",
		`data-bp-id="cat-mem-001"`, `data-bp-id="cat-mem-002"`, `data-bp-id="cat-mem-003"`, `data-bp-id="cat-mem-004"`,
		`id="loop"`, `./blueprint.css`, `./fonts.css`,
	} {
		if !strings.Contains(eng, want) {
			t.Errorf("engineering.html missing %q", want)
		}
	}
	for _, forbidden := range []string{"memoria.fyi", "topnav-preview", "Mock Hub", "Catena 1.0 Mock", "../shared/", "<style", ` style="`} {
		if strings.Contains(rendered, forbidden) {
			t.Errorf("rendered index.html contains forbidden string %q", forbidden)
		}
		if strings.Contains(eng, forbidden) {
			t.Errorf("published engineering.html contains forbidden string %q", forbidden)
		}
	}
	for _, name := range assets {
		if name != "blueprint.css" && name != "device-dark.svg" && name != "device-light.svg" {
			if !strings.Contains(rendered, `./`+name) {
				t.Errorf("rendered page missing reference to %s", name)
			}
		}
		if got := read(filepath.Join(outDir, name)); got == "" || got != read(name) {
			t.Errorf("published %s is empty or differs from the source", name)
		}
	}
	for _, name := range fontAssets {
		if got := read(filepath.Join(outDir, name)); got == "" || got != read(name) {
			t.Errorf("published %s is empty or differs from the source", name)
		}
	}
}
