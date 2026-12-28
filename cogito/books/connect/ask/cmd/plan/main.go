// Command plan consumes only strings. All queries run before the library opens.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask/planner"
	"github.com/WillBeebe/memoria/cogito/books/connect/internal/inference"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func main() {
	large := flag.Bool("large", false, "use the exploration model Qwen3 30B-A3B")
	fields := flag.Bool("fields", false, "plan with the shared property interface")
	budget := flag.String("budget", "", "select just one prompt by name")
	question := flag.String("question", "", "supply a single question rather than a JSON array")
	flag.Parse()
	budgets, schema := planner.Budgets, planner.Schema
	if *fields {
		budgets, schema = planner.FieldBudgets, planner.FieldSchema
	}
	model := trial.Model
	if *large {
		model = planner.Large
	}
	var questions []string
	if *question != "" {
		questions = []string{*question}
	} else if err := json.NewDecoder(os.Stdin).Decode(&questions); err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	matched := false
	for _, b := range budgets {
		if *budget != "" && b.Name != *budget {
			continue
		}
		matched = true
		for _, q := range questions {
			r, err := inference.LocalPlan(b.Prefix+q, model, schema)
			if err != nil {
				log.Fatal(err)
			}
			if err := enc.Encode(r); err != nil {
				log.Fatal(err)
			}
		}
		log.Printf("%s complete (%d questions)", b.Name, len(questions))
	}
	if !matched {
		log.Fatal("unknown budget for the selected interface")
	}
}
