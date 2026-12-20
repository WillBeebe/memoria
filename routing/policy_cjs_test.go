package routing

import (
	"os/exec"
	"testing"

	"github.com/WillBeebe/memoria/routing/internal/rules"
)

func TestRoutingPolicyGoAndCJSParity(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script := `const r = require('./policy_gen.cjs');
const assert = require('node:assert/strict');
assert.equal(r.SOURCE_SHA256, ` + "`" + rules.SourceSHA256 + "`" + `);
assert.equal(r.consult(false, 3, 2), true);
assert.equal(r.consult(true, 10, 0), false);
assert.equal(r.consult(false, 2, 0), false);
assert.equal(r.switchSource(true, 4, 4), true);
assert.equal(r.switchSource(true, 3, 4), false);
assert.equal(r.switchSource(false, 5, 1), false);
assert.equal(r.nextStage(0, 59), 2);
assert.equal(r.nextStage(2, 52), 1);
assert.equal(r.nextStage(1, 55), 1);
assert.equal(r.restart(18), true);
assert.equal(r.restart(17), false);
assert.equal(r.continueTrial(true, false, 1), true);
assert.equal(r.continueTrial(true, true, 5), false);
assert.equal(r.continueTrial(false, false, 5), false);
assert.equal(r.continueTrial(true, false, 0), false);`
	cmd := exec.Command(node, "-e", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("routing CJS parity failed: %v\n%s", err, out)
	}
}
