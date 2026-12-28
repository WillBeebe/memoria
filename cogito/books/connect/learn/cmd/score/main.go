package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/learn/study"
)

func main() {
	details := flag.Bool("details", false, "include all individual answers")
	flag.Parse()
	s, err := study.Evaluate()
	if err != nil {
		log.Fatal(err)
	}
	if !*details {
		s.Rows = nil
		s.Mappings = nil
	}
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	if err = e.Encode(s); err != nil {
		log.Fatal(err)
	}
}
