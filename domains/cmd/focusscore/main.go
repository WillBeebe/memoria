package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/domains"
)

func main() {
	root := flag.String("root", ".", "memoria repository root")
	confirm := flag.Bool("confirm", false, "score the confirmation panel (build/domains-new)")
	flag.Parse()
	if _, err := domains.FocusScore(*root, *confirm, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
