package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/engine/lab/resilience/eval"
)

func main() {
	adaptDir := flag.String("adapt", "engine/lab/adapt", "path to engine/lab/adapt directory")
	outDir := flag.String("out", "engine/lab/resilience/eval/results", "path to output results directory")
	flag.Parse()

	out, err := eval.RunAll(context.Background(), *adaptDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "evalgen: %v\n", err)
		os.Exit(1)
	}
	if err := eval.WriteResults(*outDir, out); err != nil {
		fmt.Fprintf(os.Stderr, "evalgen write: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("evalgen: wrote deterministic Pkg 10 Wave B artifacts + SHA256SUMS to %s\n", *outDir)
}
