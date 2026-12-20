// Command check verifies greedy written or guided searches without JS/Fari runtime.
package main

import (
	"fmt"
	"os"

	retrieve "github.com/WillBeebe/memoria/retrieve/study"
)

func main() {
	fresh := false
	for _, arg := range os.Args[1:] {
		if arg == "--fresh" {
			fresh = true
		}
	}
	if err := retrieve.Check(".", fresh, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "retrieve check: %v\n", err)
		os.Exit(1)
	}
}
