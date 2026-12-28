// Command report builds a self-contained view of the recorded trials.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

//go:embed report.html
var template []byte

func get[T any](x T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return x
}

func main() {
	cs := get(referee.Read())
	var ev []referee.Evidence
	if err := trial.Load("support.json", &ev); err != nil {
		log.Fatal(err)
	}
	_, rows, err := referee.Replay()
	if err != nil {
		log.Fatal(err)
	}
	var cases []any
	for _, c := range cs {
		var parts []any
		var values []int
		for _, p := range c.Parts {
			values = append(values, p.Value)
			parts = append(parts, map[string]any{"clue": p.Clue, "book": p.Book, "value": p.Value, "quote": p.Quote, "title": ev[0].Title})
			ev = ev[1:]
		}
		cases = append(cases, map[string]any{"id": c.ID, "ask": c.Ask, "win": string(rune('A' + referee.Winner(values, c.Rule))), "parts": parts})
	}
	_, bridges, err := referee.LinkScores(true)
	if err != nil {
		log.Fatal(err)
	}
	cardStats, cardRows, err := referee.ReplayCards()
	if err != nil {
		log.Fatal(err)
	}
	data := get(json.Marshal(map[string]any{
		"trials": rows, "cases": cases, "bridges": bridges,
		"follow": get(referee.ReplayFollow()), "control": get(referee.ReplayControls()),
		"room": get(referee.Publish(true)), "cards": cardRows, "cardStats": cardStats,
	}))
	get(os.Stdout.Write(bytes.Replace(template, []byte("__DATA__"), data, 1)))
}
