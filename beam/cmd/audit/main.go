// Command audit replays the beam search and writes build/beam/summary.json.
package main

import (
	"fmt"
	"os"

	beam "github.com/WillBeebe/memoria/beam/study"
)

func main() {
	if err := beam.Audit(".", os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "beam audit: %v\n", err)
		os.Exit(1)
	}
}
