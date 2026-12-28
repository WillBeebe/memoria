// Command route consumes only plan receipts and the previously pinned library.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	library := flag.String("library", "", "pinned library")
	index := flag.String("index", "", "five writer partitions")
	aliases := flag.Bool("aliases", false, "normalize shared property terms")
	answer := flag.Bool("answer", false, "return the Fari decision and its sources for one plan")
	flag.Parse()
	rs, err := ask.Read(os.Stdin)
	check(err)
	if *aliases {
		rs = rs.WithAliases()
	}
	var m shelf.Manifest
	check(trial.Load("manifest.json", &m))
	l, err := books.Open(*library, shelf.Pin)
	check(err)
	defer l.Close()
	idx, err := shelf.Load(*index, m, len(l.Books))
	check(err)
	routes, err := ask.Search(l, idx, rs)
	check(err)
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	if *answer {
		if len(rs) != 1 {
			log.Fatal("expected a single plan")
		}
		var room []shelf.Card
		check(trial.Load("cards/room.json", &room))
		for _, r := range rs {
			d := ask.Execute(r.Reply, routes, room)
			check(e.Encode(map[string]any{"answer": d.String(), "selected_subject_from_plan": d.Subject, "input_tokens": r.Tokens, "plan_tokens": r.Generated, "sources": d.Sources, "compiled_plan": r.Reply}))
		}
		return
	}
	check(e.Encode(routes))
}
