// Command score replays recorded replies without a corpus, GPU or network.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
)

func main() {
	follow := flag.Bool("follow", false, "score the unit and arithmetic study")
	flag.Parse()
	var report any
	var err error
	if *follow {
		report, err = referee.ReplayFollow()
	} else {
		report, _, err = referee.Replay()
	}
	if err != nil {
		log.Fatal(err)
	}
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	if err = e.Encode(report); err != nil {
		log.Fatal(err)
	}
}
