// Command build renders the Memoria static site into build/site.
package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/site"
)

func main() {
	if err := site.Build(".", nil, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
