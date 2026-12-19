// Command balance renders a static report from the second paired study.
package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"strings"

	"github.com/WillBeebe/memoria/neighborhood/study"
)

func read(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return data
}

type chart struct {
	ID, Label   string
	Lines       [2]string
	AtSwap, End [2]string
}

func series(id, label string, m study.BalanceMethod) chart {
	c := chart{ID: id, Label: label}
	for z := range 2 {
		var points []string
		for k, b := range m.Trace {
			percent := 100 * float64(b.Revisits[z]) / float64(b.Searches[z])
			points = append(points, fmt.Sprintf("%d,%.2f", 86+k*63, 254-6*percent))
			if k == 4 {
				c.AtSwap[z] = fmt.Sprintf("%.1f%%", percent)
			}
			if k == 9 {
				c.End[z] = fmt.Sprintf("%.1f%%", percent)
			}
		}
		c.Lines[z] = strings.Join(points, " ")
	}
	return c
}
func main() {
	var results study.BalanceStudy
	if err := json.Unmarshal(read("neighborhood/partners/results/challenge.json"), &results); err != nil {
		panic(err)
	}
	names := map[string]string{"medium": "Fixed 8", "adaptive": "Original solo", "consilium": "Original pair", "fixed-council": "Fixed 8 + pair", "responsive": "Responsive solo", "responsive-council": "Responsive pair"}
	if len(results) != 6 || results[4].Name != "responsive" || results[5].Name != "responsive-council" {
		panic("unexpected follow-up")
	}
	t := template.Must(template.New("page.html").Funcs(template.FuncMap{
		"title": func(id string) string { return names[id] },
		"rate": func(m study.BalanceMethod) string {
			return fmt.Sprintf("%.2f%%", 100*float64(m.All.New)/float64(m.All.Trials))
		},
	}).ParseFiles("neighborhood/partners/cmd/balance/page.html"))
	data := struct {
		CSS     template.CSS
		Charts  []chart
		Results study.BalanceStudy
	}{
		template.CSS(read("build/partners/balance.css")),
		[]chart{series("solo", "Responsive solo", results[4]), series("duo", "Two specialists", results[5])}, results,
	}
	if err := t.Execute(os.Stdout, data); err != nil {
		panic(err)
	}
}
