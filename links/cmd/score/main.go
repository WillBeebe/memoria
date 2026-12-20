package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/links"
)

func main() {
	dir := flag.String("dir", "build/links", "directory containing audit.json and receiving score.json")
	flag.Parse()
	if err := links.ScoreDir(*dir, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
