package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/pulse/study"
)

func TestRenderPolicyStripFromScoreJSON(t *testing.T) {
	raw, err := os.ReadFile("../../results/score.json")
	if err != nil {
		t.Fatalf("read score.json: %v", err)
	}
	var r study.Report
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatalf("unmarshal score.json: %v", err)
	}
	names := map[string]string{
		"barrier": "Wait for all", "independent": "Always active",
		"adaptive": "Adaptive sleep", "adaptive-solo": "Sleep alone",
		"fixed-rest": "Fixed rest", "adaptive-16": "16 slots",
	}
	html := string(renderPolicyStrip(r.Arms[2:], names))
	if !strings.Contains(html, `class="fari-surface-strip"`) {
		t.Fatalf("missing fari-surface-strip in rendered HTML: %s", html)
	}
	if !strings.Contains(html, `Adaptive sleep:`) {
		t.Fatalf("missing Adaptive sleep label in rendered HTML: %s", html)
	}
}
