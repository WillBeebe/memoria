// Command score rescores sealed reader choices and writes build/flash/score.json.
package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/flash"
)

func main() {
	if err := flash.Score(".", os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "flash score: %v\n", err)
		os.Exit(1)
	}
}
