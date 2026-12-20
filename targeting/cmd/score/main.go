package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/targeting"
)

func main() {
	if _, err := targeting.RunScore("build/targeting"); err != nil {
		fmt.Fprintf(os.Stderr, "targeting/score: %v\n", err)
		os.Exit(1)
	}
}
