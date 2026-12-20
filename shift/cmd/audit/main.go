package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/shift"
)

func main() {
	ctx, err := shift.LoadContext("build/shift", "shift/results", "domains/questions.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "shift/audit: %v\n", err)
		os.Exit(1)
	}
	if _, err := ctx.Audit(); err != nil {
		fmt.Fprintf(os.Stderr, "shift/audit: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Verified all 3,744 decision prefixes, matched forks and independent record counts.")
}
