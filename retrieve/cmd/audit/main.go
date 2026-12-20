// Command audit independently reconstructs directory choices, directed paths, and arrow traces.
package main

import (
	"fmt"
	"os"

	retrieve "github.com/WillBeebe/memoria/retrieve/study"
)

func main() {
	if err := retrieve.Audit(".", os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "retrieve audit: %v\n", err)
		os.Exit(1)
	}
}
