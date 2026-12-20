package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/adaptive"
)

func main() {
	dir := flag.String("dir", "build/adaptive", "directory containing audit.json and receiving score.json")
	flag.Parse()
	if err := adaptive.ScoreDir(*dir, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
