// Command report renders paired probe outcomes and measured route alignment.
package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"strings"

	"github.com/WillBeebe/memoria/neighborhood/study"
)

func read(file string) []byte {
	data, err := os.ReadFile(file)
	if err != nil {
		panic(err)
	}
	return data
}
func decode(name string, x any) {
	if err := json.Unmarshal(read("neighborhood/partners/results/"+name+".json"), x); err != nil {
		panic(err)
	}
}

type panel struct {
	ID, Title, Text, Recall, Frozen, NoRetry, Cold string
}

func points(a study.PhaseResult) string {
	var out strings.Builder
	for i, v := range a.Aligned {
		fmt.Fprintf(&out, "%d,%.2f ", 62+12*i, 264-244*float64(v[0]+v[1])/1024)
	}
	return out.String()
}
func main() {
	var a study.RelStudy
	var b study.RetryStudy
	decode("score", &a)
	decode("retry", &b)
	panels := []panel{
		{ID: "start", Title: "Fresh start", Text: "A new process loaded the room and chose a useful peer on 1,013 of 1,024 first choices. With no saved relationships it got 41. Each group had 120 possible peers."},
		{ID: "local", Title: "One zone", Text: "Only one zone changed. The adaptive reader recovered 80% useful choices there after 1,050 practice windows. The unaffected zone stayed above 80% at every sampled checkpoint."},
		{ID: "new", Title: "Both zones", Text: "With new partners in both zones, the frozen directory stopped helping. Retrying old peers took 1,100 windows to reach 80%. Searching without retries took 900."},
		{ID: "return", Title: "Old partners return", Text: "When the original groups returned, the reader that retried old contacts reached 80% in 300 windows. The reader without retries needed 1,000. The frozen directory fits again because it never changed."},
	}
	for i := range panels {
		p := &panels[i]
		p.Frozen = points(a.Methods[1].Phases[i])
		p.Cold = points(a.Methods[2].Phases[i])
		p.NoRetry = points(a.Methods[3].Phases[i])
		p.Recall = points(a.Methods[4].Phases[i])
	}
	names := map[string]string{"spread": "Fixed spread", "frozen": "Frozen directory", "cold": "Empty start", "no-retry": "No retries", "recall": "Regular retries", "periodic": "Regular retries", "bounded": "Bounded retries"}
	t := template.Must(template.New("page.html").Funcs(template.FuncMap{
		"name": func(key string) string { return names[key] },
		"total": func(m study.Method) int {
			sum := 0
			for _, x := range m.Phases {
				sum += x.All.New
			}
			return sum
		},
		"recovery": func(x study.PhaseResult) int {
			for i, c := range x.Aligned {
				if 5*(c[0]+c[1]) >= 4*1024 {
					return 50 * i
				}
			}
			return -1
		},
	}).ParseFiles("neighborhood/partners/cmd/report/page.html"))
	if err := t.Execute(os.Stdout, struct {
		CSS    template.CSS
		Panels []panel
		Study  study.RelStudy
		Second study.RetryStudy
	}{template.CSS(read("build/partners/style.css")), panels, a, b}); err != nil {
		panic(err)
	}
}
