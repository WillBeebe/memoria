package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/budget"
)

func main() {
	if _, err := budget.RunScore("build/budget", "build/curiosity", "curiosity/results/policy.jsonl"); err != nil {
		fmt.Fprintf(os.Stderr, "budget/score: %v\n", err)
		os.Exit(1)
	}
}
