// Command cards prepares the independent writers and replays the shared graph.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
)

func main() {
	writer := flag.Int("writer", -1, "prepare one writer's input")
	initial := flag.Bool("initial", false, "reproduce the first writer prompts")
	publish := flag.Bool("publish", false, "rebuild a shared room from the writer files")
	score := flag.Bool("score", false, "score the stored room and the reader separately")
	flag.Parse()
	var out any
	var err error
	switch {
	case *writer >= 0:
		out, err = referee.WriterRequests(*writer, !*initial)
	case *score:
		out, _, err = referee.ReplayCards()
	case *publish:
		out, err = referee.Publish(!*initial)
	default:
		out, err = referee.CardRequests()
	}
	if err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		log.Fatal(err)
	}
}
