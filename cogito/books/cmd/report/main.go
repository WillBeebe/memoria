// Command report renders the two frozen studies as a standalone offline page.
package main

import (
	_ "embed"
	"encoding/json"
	"html/template"
	"log"
	"os"
)

//go:embed report.html
var page string

func read(name string) any {
	raw, err := os.ReadFile("cogito/books/" + name + ".json")
	if err != nil {
		log.Fatal(err)
	}
	var data any
	if err = json.Unmarshal(raw, &data); err != nil {
		log.Fatal(err)
	}
	return data
}
func main() {
	t := template.Must(template.New("library").Parse(page))
	if err := t.Execute(os.Stdout, map[string]any{"study": read("results"), "follow": read("extension")}); err != nil {
		log.Fatal(err)
	}
}
