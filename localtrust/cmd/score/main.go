package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/localtrust"
)

func main() {
	dir := flag.String("dir", "build/localtrust", "directory containing audit.json and receiving score.json")
	flag.Parse()
	if err := localtrust.ScoreDir(*dir, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
