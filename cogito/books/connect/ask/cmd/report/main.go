// Command report emits a self-contained, offline question replay.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask/study"
)

//go:embed report.html
var page []byte

func main() {
	var all []study.Row
	for _, run := range study.Runs {
		_, rows, err := run.Replay()
		if err != nil {
			log.Fatal(err)
		}
		all = append(all, rows...)
	}
	data, err := json.Marshal(all)
	if err != nil {
		log.Fatal(err)
	}
	if _, err = os.Stdout.Write(bytes.Replace(page, []byte("__DATA__"), data, 1)); err != nil {
		log.Fatal(err)
	}
}
