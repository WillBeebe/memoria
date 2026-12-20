package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/budget"
)

func main() {
	if _, err := budget.RunFollow("build/budget"); err != nil {
		fmt.Fprintf(os.Stderr, "budget/follow: %v\n", err)
		os.Exit(1)
	}
}
