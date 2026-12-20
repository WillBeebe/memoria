// Command fields reconstructs the single-field condition from saved raw model words.
package main

import (
	"fmt"
	"os"

	retrieve "github.com/WillBeebe/memoria/retrieve/study"
)

func main() {
	if err := retrieve.RunFields(".", os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "retrieve fields: %v\n", err)
		os.Exit(1)
	}
}
