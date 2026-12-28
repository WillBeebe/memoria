package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
)

func main() {
	score := flag.Bool("score", false, "replay the control replies")
	flag.Parse()
	var v any
	var err error
	if *score {
		v, err = referee.ReplayControls()
	} else {
		v, err = referee.ControlRequests()
	}
	if err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err = enc.Encode(v); err != nil {
		log.Fatal(err)
	}
}
