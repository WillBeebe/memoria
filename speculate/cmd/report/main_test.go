package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/speculate/study"
)

func TestRenderIncidentStripFromScoreJSON(t *testing.T) {
	raw, err := os.ReadFile("../../results/score.json")
	if err != nil {
		t.Fatalf("read score.json: %v", err)
	}
	var r study.Report
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatalf("unmarshal score.json: %v", err)
	}
	html := string(renderIncidentStrip(r.Incident))
	if !strings.Contains(html, `class="fari-surface-strip"`) {
		t.Fatalf("missing fari-surface-strip in rendered HTML: %s", html)
	}
	if !strings.Contains(html, `99% band:`) {
		t.Fatalf("missing 99%% band label in rendered HTML: %s", html)
	}
}
