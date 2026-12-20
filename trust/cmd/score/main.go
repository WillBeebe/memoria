package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/trust"
)

func main() {
	root := flag.String("root", ".", "memoria repository root")
	flag.Parse()
	if _, err := trust.Score(*root, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
