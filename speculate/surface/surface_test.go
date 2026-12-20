package surface

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestIncidentStripRenderAndContract(t *testing.T) {
	sum := sha256.Sum256([]byte(PlanJSON()))
	if got := hex.EncodeToString(sum[:]); got != FariContractSHA256 {
		t.Fatalf("contract digest mismatch: got %s want %s", got, FariContractSHA256)
	}

	g1, err := NewGateRow("outside99", "99% band: 36.5% top-12", TierHighlight, true)
	if err != nil {
		t.Fatalf("NewGateRow outside99: %v", err)
	}
	g2, err := NewGateRow("frozen", "Never revise: 0.3% top-12", TierFrozen, false)
	if err != nil {
		t.Fatalf("NewGateRow frozen: %v", err)
	}
	board, err := NewIncidentBoard(53, []GateRow{g1, g2})
	if err != nil {
		t.Fatalf("NewIncidentBoard: %v", err)
	}
	frame, err := Render(board)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(frame.HTML, `class="fari-surface-strip"`) {
		t.Fatalf("expected fari-surface-strip in HTML: %s", frame.HTML)
	}
	if !strings.Contains(frame.HTML, `tier-highlight is-selected`) {
		t.Fatalf("expected tier-highlight is-selected class in HTML: %s", frame.HTML)
	}
	if len(frame.Bindings) != 2 {
		t.Fatalf("expected 2 bindings, got %d", len(frame.Bindings))
	}
	if frame.Bindings[0].Intent.Tag() != IntentTagInspectGate {
		t.Fatalf("unexpected intent tag: %v", frame.Bindings[0].Intent.Tag())
	}
}
