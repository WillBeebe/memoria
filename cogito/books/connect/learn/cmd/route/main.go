// Command route opens only the frozen coordinator, plans and shared
// library. It never loads an evaluator or its answer keys.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/learn"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
	"github.com/WillBeebe/memoria/engine"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	library := flag.String("library", "", "pinned library")
	index := flag.String("index", "", "pinned index")
	snapshot := flag.String("snapshot", "learn/books.memoria", "coordinator file")
	live := flag.Bool("answer", false, "return a single trusted answer without the controls")
	flag.Parse()
	rs, err := ask.Read(os.Stdin)
	check(err)
	f, err := os.Open(*snapshot)
	check(err)
	coordinator, err := engine.Load(f)
	f.Close()
	check(err)
	l, err := books.Open(*library, shelf.Pin)
	check(err)
	defer l.Close()
	var m shelf.Manifest
	check(trial.Load("manifest.json", &m))
	idx, err := shelf.Load(*index, m, len(l.Books))
	check(err)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if *live {
		if len(rs) != 1 {
			log.Fatal("expected one question")
		}
		view, err := coordinator.View(learn.Vocabulary, learn.Trust)
		check(err)
		reader, err := learn.Open(view)
		check(err)
		for _, r := range rs {
			answer, err := reader.Ask(r.Reply, func(batch learn.Batch) (learn.Routes, error) {
				return batch.Search(l, idx)
			})
			check(err)
			check(enc.Encode(answer))
		}
		return
	}
	x, err := learn.Compare(coordinator)
	check(err)
	routes, err := x.Queries(rs).Search(l, idx)
	check(err)
	check(enc.Encode(routes))
}
