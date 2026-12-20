package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/budget"
)

func main() {
	if _, err := budget.RunHorizon("build/horizon", "budget/results"); err != nil {
		fmt.Fprintf(os.Stderr, "budget/horizon: %v\n", err)
		os.Exit(1)
	}
}
