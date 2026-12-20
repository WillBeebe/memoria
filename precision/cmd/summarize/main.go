package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/precision"
)

func main() {
	root := flag.String("root", ".", "memoria repository root")
	flag.Parse()
	if _, err := precision.Summarize(*root, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
