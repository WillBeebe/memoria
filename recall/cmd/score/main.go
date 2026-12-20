package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/recall"
)

func main() {
	dir := flag.String("dir", "build/recall", "directory containing audit.json/veto-audit.json")
	veto := flag.Bool("veto", false, "score veto-audit.json into veto.json")
	flag.Parse()
	if err := recall.ScoreDir(*dir, *veto, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
