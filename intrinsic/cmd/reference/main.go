package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/intrinsic/study"
)

func main() {
	if err := study.RunReference("build/independent"); err != nil {
		fmt.Fprintf(os.Stderr, "intrinsic/reference: %v\n", err)
		os.Exit(1)
	}
}
