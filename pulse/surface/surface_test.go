package surface

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestPolicyStripRenderAndContract(t *testing.T) {
	sum := sha256.Sum256([]byte(PlanJSON()))
	if got := hex.EncodeToString(sum[:]); got != FariContractSHA256 {
		t.Fatalf("contract digest mismatch: got %s want %s", got, FariContractSHA256)
	}

	c1, err := NewPolicyCard("adaptive", "Adaptive sleep: 10 ticks, 0.34 tasks/tick", ToneOptimal, true)
	if err != nil {
		t.Fatalf("NewPolicyCard adaptive: %v", err)
	}
	c2, err := NewPolicyCard("barrier", "Wait for all: 16 ticks, 1.00 tasks/tick", ToneHeavy, false)
	if err != nil {
		t.Fatalf("NewPolicyCard barrier: %v", err)
	}
	board, err := NewPolicyBoard(42, []PolicyCard{c1, c2})
	if err != nil {
		t.Fatalf("NewPolicyBoard: %v", err)
	}
	frame, err := Render(board)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(frame.HTML, `class="fari-surface-strip"`) {
		t.Fatalf("expected fari-surface-strip in HTML: %s", frame.HTML)
	}
	if !strings.Contains(frame.HTML, `tone-optimal is-selected`) {
		t.Fatalf("expected tone-optimal is-selected class in HTML: %s", frame.HTML)
	}
	if len(frame.Bindings) != 2 {
		t.Fatalf("expected 2 bindings, got %d", len(frame.Bindings))
	}
	if frame.Bindings[0].Intent.Tag() != IntentTagSelectPolicy {
		t.Fatalf("unexpected intent tag: %v", frame.Bindings[0].Intent.Tag())
	}
}
