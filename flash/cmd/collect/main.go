// Command collect sends the frozen synthetic questions to Ada and writes deepseek.jsonl.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/flash"
)

func main() {
	if err := flash.Collect(context.Background(), ".", "", "", os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "flash collect: %v\n", err)
		os.Exit(1)
	}
}
