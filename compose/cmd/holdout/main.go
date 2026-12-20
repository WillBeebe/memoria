// Command holdout scores unseen three-stage holdout or merge combinations.
package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/compose"
)

func main() {
	if err := compose.VerifyHoldout(".", os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "compose holdout: %v\n", err)
		os.Exit(1)
	}
}
