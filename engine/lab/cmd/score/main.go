package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/engine/lab/internal/grade"
)

func main() {
	details := flag.Bool("details", false, "include each graded trial")
	flag.Parse()
	r, err := grade.Evaluate()
	if err != nil {
		log.Fatal(err)
	}
	if !*details {
		r.Rows = nil
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		log.Fatal(err)
	}
}
