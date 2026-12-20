package trust

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/trust/internal/rules"
)

func TestFariTrustRulesGoAndCJSParity(t *testing.T) {
	cases := []struct {
		same       bool
		wins, dlos uint64
		want       bool
	}{
		{true, 10, 0, false},
		{false, 2, 0, false},
		{false, 3, 2, true},
		{false, 3, 4, false},
		{false, 6, 0, true},
	}
	for _, tc := range cases {
		got, err := rules.PreferPeer(tc.same, tc.wins, tc.dlos)
		if err != nil || got != tc.want {
			t.Fatalf("PreferPeer(%v,%d,%d)=%v,%v want %v", tc.same, tc.wins, tc.dlos, got, err, tc.want)
		}
	}
	if lvl, err := rules.RelianceLevel(3, 5, 5, 4, true, true); err != nil || lvl != 1 {
		t.Fatalf("RelianceLevel(3,5,5,4)=%d,%v want 1", lvl, err)
	}
	if lvl, err := rules.RelianceLevel(89, 146, 181, 172, true, true); err != nil || lvl != 2 {
		t.Fatalf("RelianceLevel(89,146,181,172)=%d,%v want 2", lvl, err)
	}
	if lvl, err := rules.RelianceLevel(256, 255, 240, 219, true, true); err != nil || lvl != 0 {
		t.Fatalf("RelianceLevel(256,255,240,219)=%d,%v want 0", lvl, err)
	}
	if ok, err := rules.ConsultPeer(rules.ConsultModeHalf, true, true); err != nil || !ok {
		t.Fatalf("ConsultPeer(Half,true,true)=%v,%v want true", ok, err)
	}
	if ok, err := rules.ConsultPeer(rules.ConsultModeHalf, true, false); err != nil || ok {
		t.Fatalf("ConsultPeer(Half,true,false)=%v,%v want false", ok, err)
	}
	if ok, err := rules.ConsultPeer(rules.ConsultModeUnconditional, false, false); err != nil || !ok {
		t.Fatalf("ConsultPeer(Unconditional,false,false)=%v,%v want true", ok, err)
	}

	if node, err := exec.LookPath("node"); err == nil {
		script := `const p = require('./policy_gen.cjs');
const assert = require('node:assert/strict');
assert.equal(p.SOURCE_SHA256, ` + "`" + rules.SourceSHA256 + "`" + `);
assert.equal(p.preferPeer(true, 10, 0), false);
assert.equal(p.preferPeer(false, 2, 0), false);
assert.equal(p.preferPeer(false, 3, 2), true);
assert.equal(p.preferPeer(false, 3, 4), false);
assert.equal(p.consultPeer(p.Unconditional, false, false), true);
assert.equal(p.consultPeer(p.Shared, true, false), true);
assert.equal(p.consultPeer(p.Shared, false, true), false);
assert.equal(p.consultPeer(p.Half, true, true), true);
assert.equal(p.consultPeer(p.Half, true, false), false);
assert.equal(p.consultPeer(p.Alone, true, true), false);
assert.equal(p.relianceLevel(3, 5, 5, 4, true, true), 1);
assert.equal(p.relianceLevel(89, 146, 181, 172, true, true), 2);
assert.equal(p.groupCapacity(false), 1);
assert.equal(p.groupCapacity(true), 3);
assert.equal(p.validLane(7), true);
assert.equal(p.validLane(8), false);`
		cmd := exec.Command(node, "-e", script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CJS parity check failed: %v\n%s", err, out)
		}
	}
}

func TestScoreMatchesArchivedResult(t *testing.T) {
	root := ".."
	if _, err := os.Stat(filepath.Join(root, "build", "trust", "paths.json")); os.IsNotExist(err) {
		t.Skip("build/trust artifacts not generated; run bash trust/verify.sh to exercise full replay")
	}
	got, err := Score(root, nil)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	want, err := os.ReadFile(filepath.Join("results", "score.json"))
	if err != nil {
		t.Fatalf("read archived score.json: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("score.json mismatch (got %d bytes, want %d bytes)", len(got), len(want))
	}
}
