// Command support runs separately from the planner and retrieval process.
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

func check(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func main() {
	library := flag.String("library", "", "pinned library")
	flag.Parse()
	l, err := books.Open(*library, shelf.Pin)
	check(err)
	defer l.Close()
	var cs []referee.Case
	check(trial.Load("learn/test.json", &cs))
	var ev []referee.Evidence
	for _, c := range cs {
		for _, p := range c.Parts {
			v, err := referee.EvidenceFor(l, p)
			check(err)
			ev = append(ev, v)
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	check(enc.Encode(ev))
}
