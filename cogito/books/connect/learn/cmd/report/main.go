// Command report embeds the scored outcomes for offline inspection.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/learn/study"
	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

//go:embed report.html
var page []byte

func main() {
	s, err := study.Evaluate()
	if err != nil {
		log.Fatal(err)
	}
	// Keep reference passages separate from the saved decisions. They
	// let a reader inspect the answer key after scoring is complete.
	var sources []referee.Evidence
	if err := trial.Load("learn/support.json", &sources); err != nil {
		log.Fatal(err)
	}
	reference := make(map[int]referee.Evidence, len(sources))
	for _, e := range sources {
		reference[e.Oracle.Book] = e
	}
	data, err := json.Marshal(struct {
		study.Report
		Reference map[int]referee.Evidence `json:"reference"`
	}{s, reference})
	if err != nil {
		log.Fatal(err)
	}
	if _, err = os.Stdout.Write(bytes.Replace(page, []byte("__DATA__"), data, 1)); err != nil {
		log.Fatal(err)
	}
}
