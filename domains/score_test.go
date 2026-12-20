package domains

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/domains/internal/rules"
)

func TestFariDomainRulesGoAndCJSParity(t *testing.T) {
	if ok, err := rules.ValidResponse(224, 20); err != nil || !ok {
		t.Fatalf("ValidResponse(224,20)=%v,%v want true", ok, err)
	}
	if ok, err := rules.ValidResponse(0, 1); err != nil || ok {
		t.Fatalf("ValidResponse(0,1)=%v,%v want false", ok, err)
	}
	if ok, err := rules.ValidResponse(225, 1); err != nil || ok {
		t.Fatalf("ValidResponse(225,1)=%v,%v want false", ok, err)
	}
	if ok, err := rules.ValidResponse(10, 21); err != nil || ok {
		t.Fatalf("ValidResponse(10,21)=%v,%v want false", ok, err)
	}
	if ok, err := rules.MajorityOutcome(2); err != nil || ok {
		t.Fatalf("MajorityOutcome(2)=%v,%v want false", ok, err)
	}
	if ok, err := rules.MajorityOutcome(3); err != nil || !ok {
		t.Fatalf("MajorityOutcome(3)=%v,%v want true", ok, err)
	}
	if b, err := rules.EvidenceBasis(true, true); err != nil || b != rules.BasisKindDomain {
		t.Fatalf("EvidenceBasis(true,true)=%v,%v want Domain", b, err)
	}
	if b, err := rules.EvidenceBasis(false, true); err != nil || b != rules.BasisKindPooled {
		t.Fatalf("EvidenceBasis(false,true)=%v,%v want Pooled", b, err)
	}
	if b, err := rules.EvidenceBasis(false, false); err != nil || b != rules.BasisKindAbsent {
		t.Fatalf("EvidenceBasis(false,false)=%v,%v want Absent", b, err)
	}
	if w, err := rules.FocusWindow(false); err != nil || w != 4 {
		t.Fatalf("FocusWindow(false)=%d,%v want 4", w, err)
	}
	if w, err := rules.FocusWindow(true); err != nil || w != 16 {
		t.Fatalf("FocusWindow(true)=%d,%v want 16", w, err)
	}
	for pos := uint64(0); pos < 4; pos++ {
		idx, err := rules.RotatedOptionIndex(true, pos)
		if err != nil || idx != (pos+1)%4 {
			t.Fatalf("RotatedOptionIndex(true,%d)=%d,%v want %d", pos, idx, err, (pos+1)%4)
		}
	}

	if node, err := exec.LookPath("node"); err == nil {
		script := `const p = require('./policy_gen.cjs');
const assert = require('node:assert/strict');
assert.equal(p.SOURCE_SHA256, ` + "`" + rules.SourceSHA256 + "`" + `);
assert.equal(p.validResponse(224, 20), true);
assert.equal(p.validResponse(0, 1), false);
assert.equal(p.validResponse(225, 1), false);
assert.equal(p.validResponse(10, 21), false);
assert.equal(p.majorityOutcome(2), false);
assert.equal(p.majorityOutcome(3), true);
assert.deepEqual(p.evidenceBasis(true, false), p.Domain);
assert.deepEqual(p.evidenceBasis(false, true), p.Pooled);
assert.deepEqual(p.evidenceBasis(false, false), p.Absent);
assert.equal(p.focusWindow(false), 4);
assert.equal(p.focusWindow(true), 16);
for (let i = 0; i < 4; i++) assert.equal(p.rotatedOptionIndex(true, i), (i + 1) % 4);`
		cmd := exec.Command(node, "-e", script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CJS parity check failed: %v\n%s", err, out)
		}
	}
}

func TestScoresMatchArchivedResults(t *testing.T) {
	root := ".."
	for _, tc := range []struct {
		name    string
		confirm bool
		build   string
		archive string
	}{
		{"primary", false, "domains", "results"},
		{"confirm", true, "domains-new", filepath.Join("results", "new")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := os.Stat(filepath.Join(root, "build", tc.build, "choices.json")); os.IsNotExist(err) {
				t.Skipf("build/%s artifacts not generated; run bash domains/verify.sh", tc.build)
			}
			gotScore, err := Score(root, tc.confirm, nil)
			if err != nil {
				t.Fatalf("Score(%v): %v", tc.confirm, err)
			}
			wantScore, err := os.ReadFile(filepath.Join(tc.archive, "score.json"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(gotScore, wantScore) {
				t.Fatalf("score.json mismatch for %s (got %d bytes, want %d bytes)", tc.name, len(gotScore), len(wantScore))
			}

			gotFocus, err := FocusScore(root, tc.confirm, nil)
			if err != nil {
				t.Fatalf("FocusScore(%v): %v", tc.confirm, err)
			}
			wantFocus, err := os.ReadFile(filepath.Join(tc.archive, "focus-score.json"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(gotFocus, wantFocus) {
				t.Fatalf("focus-score.json mismatch for %s (got %d bytes, want %d bytes)", tc.name, len(gotFocus), len(wantFocus))
			}
		})
	}
}
