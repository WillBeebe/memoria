// Command questions emits a string array without IDs, clues or labels.
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func main() {
	var panel []struct{ Ask string }
	if err := trial.Load("learn/test.json", &panel); err != nil {
		log.Fatal(err)
	}
	var qs []string
	for _, q := range panel {
		qs = append(qs, q.Ask)
	}
	if err := json.NewEncoder(os.Stdout).Encode(qs); err != nil {
		log.Fatal(err)
	}
}
