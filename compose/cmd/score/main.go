// Command score scores the sealed compose student outputs and writes trace.json and score.json.
package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/compose"
)

func main() {
	if err := compose.Score(".", os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "compose score: %v\n", err)
		os.Exit(1)
	}
}
