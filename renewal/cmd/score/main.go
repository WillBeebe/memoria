package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/renewal"
)

func main() {
	if _, err := renewal.RunScore("build/renewal"); err != nil {
		fmt.Fprintf(os.Stderr, "renewal/score: %v\n", err)
		os.Exit(1)
	}
}
