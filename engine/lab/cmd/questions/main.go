// Command questions strips every field except the question before the trial.
package main

import (
	"encoding/json"
	"log"
	"os"
)

func main() {
	var input []struct {
		Question string `json:"question"`
	}
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		log.Fatal(err)
	}
	var qs []string
	for _, q := range input {
		if q.Question == "" {
			log.Fatal("empty question")
		}
		qs = append(qs, q.Question)
	}
	if err := json.NewEncoder(os.Stdout).Encode(qs); err != nil {
		log.Fatal(err)
	}
}
