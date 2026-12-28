// Command support verifies the new references against the pinned archive.
// Run independently from the planner and router.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	lib := flag.String("library", "", "verified library")
	validate := flag.Bool("validation", false, "use final validation cases")
	flag.Parse()
	var fresh []referee.Case
	file := "ask/holdout.json"
	if *validate {
		file = "ask/validation.json"
	}
	check(trial.Load(file, &fresh))
	l, err := books.Open(*lib, shelf.Pin)
	check(err)
	defer l.Close()
	var out []referee.Evidence
	for _, c := range fresh {
		for _, p := range c.Parts {
			v, err := referee.EvidenceFor(l, p)
			check(err)
			out = append(out, v)
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	check(enc.Encode(out))
}
