// Command report builds the interactive offline comparison from saved results.
package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"strings"

	"github.com/WillBeebe/memoria/speculate/study"
	"github.com/WillBeebe/memoria/speculate/surface"
)

func renderIncidentStrip(incident []study.Trial) template.HTML {
	labels := map[string]string{
		"frozen":     "Never revise",
		"every250":   "Every 250",
		"every25":    "Every 25",
		"outside90":  "90% band",
		"outside99":  "99% band",
		"outside999": "99.9% band",
	}
	rows := make([]surface.GateRow, 0, len(incident))
	var bestPct uint64
	for _, p := range incident {
		tier := surface.TierBaseline
		if p.Name == "outside99" {
			tier = surface.TierHighlight
		} else if p.Name == "frozen" {
			tier = surface.TierFrozen
		}
		pct := uint64(p.Top12 / 10)
		if pct > 100 {
			pct = 100
		}
		if pct > bestPct {
			bestPct = pct
		}
		name := labels[p.Name]
		if name == "" {
			name = p.Name
		}
		label := fmt.Sprintf("%s: %.1f%% top-12", name, float64(p.Top12)/10)
		rows = append(rows, must(surface.NewGateRow(p.Name, label, tier, p.Name == "outside99")))
	}
	board := must(surface.NewIncidentBoard(bestPct, rows))
	frame := must(surface.Render(board))
	return template.HTML(frame.HTML)
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
func read(file string) []byte { return must(os.ReadFile(file)) }
func decode(path string, v any) {
	if err := json.Unmarshal(read(path), v); err != nil {
		panic(err)
	}
}
func x(t int) int    { return 16 + 4*t/5 }
func y(t, d int) int { return 34 + (t-d)*3/2 }
func points(data []study.Example) (string, string) {
	var line, band strings.Builder
	for _, v := range data {
		fmt.Fprintf(&line, "%d,%d ", x(v.Time), y(v.Time, v.Forward))
		fmt.Fprintf(&band, "%d,%d ", x(v.Time), y(v.Time, v.Low))
	}
	for i := len(data) - 1; i >= 0; i-- {
		v := data[i]
		fmt.Fprintf(&band, "%d,%d ", x(v.Time), y(v.Time, v.High))
	}
	return line.String(), band.String()
}
func main() {
	var r study.Report
	var next []study.Case
	var repeat []study.Rotation
	decode("speculate/results/replication.json", &repeat)
	decode("speculate/results/score.json", &r)
	decode("speculate/results/follow.json", &next)
	title := map[string]string{"long99": "Long · 99%", "long999": "Long · 99.9%", "short999": "Short · 99.9%", "full": "Unpruned", "adaptive": "Adaptive", "one": "1 state", "four": "4 states", "twelve": "12 states", "flat": "Leaf only", "rotated": "Wrong region", "pooled": "Pooled", "32": "32 states", "64": "64 states"}
	line, band := points(r.Example)
	t := must(template.New("page.html").Funcs(template.FuncMap{
		"x": x, "y": y, "title": func(s string) string { return title[s] },
		"pct":     func(n int) string { return fmt.Sprintf("%.1f%%", float64(n)/10) },
		"idle":    func(n int) int { return 1000 - n },
		"million": func(n int64) string { return fmt.Sprintf("%.1f", float64(n)/1e6) },
		"mass": func(x float64) string {
			if x < 0.000001 {
				return "<0.0001%"
			}
			return fmt.Sprintf("%.4f%%", 100*x)
		},
	}).ParseFiles("speculate/cmd/report/page.html"))
	err := t.Execute(os.Stdout, struct {
		CSS         template.CSS
		SurfaceHTML template.HTML
		Line, Band  string
		R           study.Report
		Events      []study.Example
		Trials      []study.Case
		Repeat      []study.Rotation
		Panels      []string
	}{template.CSS(read("build/speculate/theme.css")), renderIncidentStrip(r.Incident), line, band, r, r.Example[16:21], next, repeat, []string{"sparse", "widespread"}})
	if err != nil {
		panic(err)
	}
}
