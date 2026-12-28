// Command score replays the sealed plans and recorded search results.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask/study"
)

func main() {
	large := flag.Bool("large", false, "replay Qwen3 30B-A3B")
	rows := flag.Bool("rows", false, "include individual questions in place of totals")
	fields := flag.Bool("fields", false, "replay shared property plans")
	aliases := flag.Bool("aliases", false, "normalize shared properties")
	validation := flag.Bool("validation", false, "use final panel")
	flag.Parse()
	s, r, err := (study.Run{Large: *large, Fields: *fields || *aliases || *validation, Aliases: *aliases, Validation: *validation}).Replay()
	if err != nil {
		log.Fatal(err)
	}
	var output any = s
	if *rows {
		output = r
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err = enc.Encode(output); err != nil {
		log.Fatal(err)
	}
}
