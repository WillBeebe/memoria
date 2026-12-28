// Command questions exports only natural question strings for a separate planner.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func main() {
	fresh := flag.Bool("new", false, "emit only the new comparisons")
	validate := flag.Bool("validation", false, "use final validation cases")
	flag.Parse()
	files := []string{"cases/lives.json", "cases/world.json", "cases/history.json", "cases/hold-years.json", "cases/hold-units.json", "cases/bridges.json"}
	if *fresh {
		files = []string{"ask/holdout.json"}
	}
	if *validate {
		files = []string{"ask/validation.json"}
	}
	var qs []string
	for _, file := range files {
		var cases []struct{ Ask string }
		if err := trial.Load(file, &cases); err != nil {
			log.Fatal(err)
		}
		for _, c := range cases {
			qs = append(qs, c.Ask)
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(qs); err != nil {
		log.Fatal(err)
	}
}
