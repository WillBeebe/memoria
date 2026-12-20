package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/budget"
)

func main() {
	trained, err := budget.AuditTraining("build/budget")
	if err != nil {
		fmt.Fprintf(os.Stderr, "budget/audit: %v\n", err)
		os.Exit(1)
	}
	if _, _, _, err := budget.AuditTest("build/budget", "build/curiosity", "curiosity/results/policy.jsonl", trained); err != nil {
		fmt.Fprintf(os.Stderr, "budget/audit: %v\n", err)
		os.Exit(1)
	}
}
