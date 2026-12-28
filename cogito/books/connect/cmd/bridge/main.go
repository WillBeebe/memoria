// Command bridge checks the marked passages and sends only the public texts.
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

func main() {
	src := flag.String("library", "", "pinned book directory")
	explicit := flag.Bool("explicit", false, "clarify the text and letter fields")
	flag.Parse()
	l, err := books.Open(*src, shelf.Pin)
	if err != nil {
		log.Fatal(err)
	}
	defer l.Close()
	jobs, err := referee.LinkPanel(l, *explicit)
	if err != nil {
		log.Fatal(err)
	}
	var requests []trial.Input
	for _, j := range jobs {
		requests = append(requests, trial.Input{Prompt: j.Prompt})
	}
	if err := json.NewEncoder(os.Stdout).Encode(requests); err != nil {
		log.Fatal(err)
	}
}
