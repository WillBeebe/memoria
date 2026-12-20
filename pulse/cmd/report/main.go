// Command report builds a self-contained, script-free report from scored evidence.
package main

import (
	"encoding/json"
	"fmt"
	"github.com/WillBeebe/memoria/pulse/study"
	"github.com/WillBeebe/memoria/pulse/surface"
	"html/template"
	"math"
	"os"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func renderPolicyStrip(live []study.Summary, names map[string]string) template.HTML {
	cards := make([]surface.PolicyCard, 0, len(live))
	var activePct uint64
	for _, arm := range live {
		tone := surface.ToneBalanced
		if arm.Name == "adaptive" || arm.Name == "adaptive-16" {
			tone = surface.ToneOptimal
		} else if arm.TasksPerTick >= 0.85 {
			tone = surface.ToneHeavy
		}
		selected := arm.Name == "adaptive"
		if selected {
			busy := 100 - arm.SleepPct - arm.BlockedPct
			if busy < 0 {
				busy = 0
			} else if busy > 100 {
				busy = 100
			}
			activePct = uint64(math.Round(busy))
		}
		label := fmt.Sprintf("%s: %g ticks, %.2f tasks/tick", names[arm.Name], arm.Isolated.Median, arm.TasksPerTick)
		cards = append(cards, must(surface.NewPolicyCard(arm.Name, label, tone, selected)))
	}
	board := must(surface.NewPolicyBoard(activePct, cards))
	frame := must(surface.Render(board))
	return template.HTML(frame.HTML)
}

func main() {
	var r study.Report
	if err := json.Unmarshal(must(os.ReadFile("pulse/results/score.json")), &r); err != nil {
		panic(err)
	}
	names := map[string]string{"barrier": "Wait for all", "independent": "Always active", "adaptive": "Adaptive sleep", "adaptive-solo": "Sleep alone", "fixed-rest": "Fixed rest", "adaptive-16": "16 slots"}
	note := map[string]string{
		"barrier":       "Wait for the slowest of 64 requests before releasing the next wave.",
		"independent":   "Each neighborhood asks again as soon as its own answer arrives.",
		"adaptive":      "Take three extra ticks of rest while evidence is stable. A nearby alert can end the rest early.",
		"adaptive-solo": "Keep the same adaptive sleep rule but ignore nearby alerts.",
		"fixed-rest":    "After each response or timeout, rest for three ticks regardless of uncertainty.",
		"adaptive-16":   "Give 64 neighborhoods just 16 concurrent slots. Serve the oldest due timer first.",
	}
	t := must(template.New("page.html").Funcs(template.FuncMap{
		"title": func(id string) string { return names[id] },
		"note":  func(id string) string { return note[id] },
		"busy":  func(x study.Summary) float64 { return 100 - x.SleepPct - x.BlockedPct },
	}).ParseFiles("pulse/cmd/report/page.html"))
	live := r.Arms[2:]
	err := t.Execute(os.Stdout, struct {
		CSS         template.CSS
		SurfaceHTML template.HTML
		R           study.Report
		Live        []study.Summary
	}{template.CSS(must(os.ReadFile("build/pulse.css"))), renderPolicyStrip(live, names), r, live})
	if err != nil {
		panic(err)
	}
}
