package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/precision"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: zeros <jobs.json>")
		os.Exit(2)
	}
	digest, err := precision.PadZeros(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(digest)
}
