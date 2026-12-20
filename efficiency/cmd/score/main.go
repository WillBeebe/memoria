package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/efficiency"
)

func main() {
	dir := flag.String("dir", "build/efficiency", "directory containing audit.json and receiving score.json")
	flag.Parse()
	if err := efficiency.ScoreDir(*dir, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
