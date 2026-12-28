// Command teach runs five independent streams of question-blind writer calls.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/WillBeebe/memoria/cogito/books/connect/internal/inference"
	"github.com/WillBeebe/memoria/cogito/books/connect/learn/study"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

const schema = `{"type":"object","properties":{"word":{"type":"string"}},"required":["word"],"additionalProperties":false}`

func main() {
	cases, err := study.Previous()
	if err != nil {
		log.Fatal(err)
	}
	var inputs [shelf.Writers][]string
	for _, c := range cases {
		for _, e := range c.Samples() {
			i := e.Book % shelf.Writers
			inputs[i] = append(inputs[i], e.Prompt())
		}
	}
	var out [shelf.Writers][]trial.Receipt
	var failures [shelf.Writers]error
	var group sync.WaitGroup
	for i, stream := range inputs {
		group.Go(func() {
			for _, p := range stream {
				r, err := inference.LocalPlan(p, trial.Model, schema)
				if err != nil {
					failures[i] = err
					return
				}
				out[i] = append(out[i], r)
			}
			fmt.Fprintf(os.Stderr, "Writer %d completed %d observations\n", i, len(out[i]))
		})
	}
	group.Wait()
	for _, err := range failures {
		if err != nil {
			log.Fatal(err)
		}
	}
	enc := json.NewEncoder(os.Stdout)
	for _, stream := range out {
		for _, r := range stream {
			if err := enc.Encode(r); err != nil {
				log.Fatal(err)
			}
		}
	}
}
