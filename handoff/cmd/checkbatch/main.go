// Command checkbatch holds each lane fixed and replaces all of its batch companions.
package main

import (
	"fmt"
	"os"
	"strings"

	handoff "github.com/WillBeebe/memoria/handoff/study"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: checkbatch <input-file>")
		os.Exit(2)
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "checkbatch: %v\n", err)
		os.Exit(1)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	out, err := handoff.BuildCheckBatch(lines)
	if err != nil {
		fmt.Fprintf(os.Stderr, "checkbatch: %v\n", err)
		os.Exit(1)
	}
	for _, line := range out {
		fmt.Println(line)
	}
}
