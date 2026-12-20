package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/WillBeebe/memoria/precision"
)

func main() {
	defaultOut := os.Getenv("HF_HOME")
	if defaultOut == "" {
		defaultOut = "/tmp/hfcache"
	}
	outDir := flag.String("out", filepath.Join(defaultOut, "hub"), "target directory for downloaded model snapshots")
	baseURL := flag.String("base-url", "https://huggingface.co", "HuggingFace hub base URL")
	flag.Parse()
	if err := precision.Fetch(context.Background(), nil, *baseURL, *outDir, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
