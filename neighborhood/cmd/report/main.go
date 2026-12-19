// Command report renders the published evidence without a browser runtime.
package main

import (
	"encoding/json"
	"html/template"
	"os"

	"github.com/WillBeebe/memoria/neighborhood/study"
)

func read(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return b
}

type route struct {
	Title, Note string
	Targets     []int
	Study       study.Trial
}

func main() {
	var data study.Followup
	if err := json.Unmarshal(read("neighborhood/results/spread.json"), &data); err != nil {
		panic(err)
	}
	routes := []route{
		{"Local only", "A single unexplained report lacks a second local witness. Most scattered slowdowns disappear at this step.", nil, data.Run[0]},
		{"One district", "Each group asks a peer in the same other district. Two coincidental pairs can reinforce both districts.", []int{4}, data.Run[1]},
		{"Other zone", "A peer in the other zone can confirm a widespread slowdown. If that zone is quiet, most one-zone events go unnoticed.", []int{8}, data.Run[2]},
		{"Four districts", "Each group still asks just one peer. The eight groups in the highlighted district distribute their questions across four other districts in the same zone.", []int{4, 5, 6, 7}, data.Run[3]},
	}
	tmpl := template.Must(template.New("page.html").Funcs(template.FuncMap{
		"x":   func(i int) int { return 20 + i*36 + (i/8)*24 },
		"top": func(i int) int { return 66 - 12*i },
		"lit": func(i int, targets []int) bool {
			for _, v := range targets {
				if v == i {
					return true
				}
			}
			return false
		},
	}).ParseFiles("neighborhood/cmd/report/page.html"))
	err := tmpl.Execute(os.Stdout, struct {
		CSS    template.CSS
		Routes []route
		Dots   [16]int
	}{template.CSS(read("build/neighborhood/style.css")), routes, [16]int{}})
	if err != nil {
		panic(err)
	}
}
