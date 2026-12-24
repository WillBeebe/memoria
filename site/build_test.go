package site

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/site/internal/buildpolicy"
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
		{"build_policy.fari", buildpolicy.FariSourceDigest},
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

	// Verify build_policy.fari formatting boundaries including MinInt64/MaxInt64.
	for _, tc := range []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{999, "999"},
		{-999, "-999"},
		{1000, "1,000"},
		{-1000, "-1,000"},
		{5470, "5,470"},
		{1234567, "1,234,567"},
		{math.MaxInt64, "9,223,372,036,854,775,807"},
		{math.MinInt64, "-9,223,372,036,854,775,808"},
	} {
		if got := buildpolicy.FormatWithCommas(tc.in); got != tc.want {
			t.Fatalf("FormatWithCommas(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if !buildpolicy.BuildPolicyBoundariesOk() {
		t.Fatal("buildpolicy.BuildPolicyBoundariesOk() returned false")
	}

	// Verify embedded site_policy.fari SHA-256 sync in site.js and run GJS parity checks.
	fariRaw, err := os.ReadFile("site_policy.fari")
	if err != nil {
		t.Fatal(err)
	}
	fariSum := sha256.Sum256(fariRaw)
	wantHeader := "// Source SHA256: " + hex.EncodeToString(fariSum[:])
	siteJS, err := os.ReadFile("site.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(siteJS), "/* BEGIN faric app -experimental-app -profile js -global __memoriaSitePolicy site_policy.fari */") ||
		!strings.Contains(string(siteJS), wantHeader) ||
		!strings.Contains(string(siteJS), "/* END faric app */") {
		t.Fatalf("site.js embedded site_policy.fari block out of sync (want %s)", wantHeader)
	}
	if gjs, err := exec.LookPath("gjs"); err == nil {
		script := `
const listeners = {};
function mkEl() {
  const ev = {};
  return {
    checked: true, value: "120", textContent: "", innerHTML: "", className: "", hidden: false,
    attrs: {}, style: { setProperty() {} },
    setAttribute(k, v) { this.attrs[k] = String(v); },
    getAttribute(k) { return this.attrs[k] || null; },
    querySelectorAll() { return []; },
    addEventListener(k, fn) { (ev[k] = ev[k] || []).push(fn); },
    fire(k) { (ev[k] || []).forEach(fn => fn()); },
  };
}
const els = {
  "pin-lab": mkEl(), "pin-present": mkEl(), "pin-room": mkEl(), "pin-hex": mkEl(),
  "pin-trusted": mkEl(), "pin-clock": mkEl(), "pin-tied": Object.assign(mkEl(), { checked: false }),
  "age-sec": mkEl(), "age-sec-out": mkEl(),
  "pin-verdict": mkEl(), "pin-why": mkEl(), "pin-reason": mkEl(), "pin-moon": mkEl(),
};
globalThis.window = globalThis;
globalThis.document = {
  getElementById: (id) => els[id] || null,
  querySelector: () => null,
  querySelectorAll: () => [],
  readyState: "loading",
  addEventListener: (k, fn) => { (listeners[k] = listeners[k] || []).push(fn); },
};
` + string(siteJS) + `
const P = globalThis.__memoriaSitePolicy;
function assert(c, m) { if (!c) throw new Error("FAIL: " + m); }
assert(P.memoria_site_boundaries_ok() === true, "boundaries");
assert(Number(P.share_pct(BigInt(4155), BigInt(5470))) === 76, "share 76");
assert(Number(P.share_pct(BigInt(1), BigInt(0))) === 0, "share div0");
assert(P.check_pin_abstain(true, true, true, true, true, BigInt(300), BigInt(300), false).code === "ok", "cap ok");
assert(P.check_pin_abstain(true, true, true, true, true, BigInt(301), BigInt(300), false).code === "stale_authority", "cap+1 stale");
// Exercise DOMContentLoaded -> initPinLab + safeAge on NaN/Infinity/overflow
listeners["DOMContentLoaded"].forEach(fn => fn());
assert(els["pin-reason"].textContent === "ok", "initial pin ok");
for (const bad of ["NaN", "Infinity", "-Infinity", "1e30"]) {
  els["age-sec"].value = bad;
  els["age-sec"].fire("input");
  assert(els["pin-verdict"].textContent.length > 0, "bad age handled: " + bad);
}
`
		tmp := filepath.Join(t.TempDir(), "check.js")
		if err := os.WriteFile(tmp, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(gjs, tmp).CombinedOutput()
		if err != nil {
			t.Fatalf("gjs memoria site.js parity failed: %v\n%s", err, out)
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
