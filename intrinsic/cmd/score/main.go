package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/intrinsic/study"
)

func main() {
	longer := false
	for _, arg := range os.Args[1:] {
		if arg == "--longer" {
			longer = true
		}
	}
	root := "build/intrinsic"
	if longer {
		root = "build/intrinsic-long"
	}
	if _, err := study.RunScore(root, longer); err != nil {
		fmt.Fprintf(os.Stderr, "intrinsic/score: %v\n", err)
		os.Exit(1)
	}
}
