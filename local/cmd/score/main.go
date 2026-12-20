package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/local"
)

func main() {
	dir := flag.String("dir", "build/local", "directory containing audit.json and receiving score.json")
	flag.Parse()
	if err := local.ScoreDir(*dir, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
