// Command train learns only from previously resolved cases. It has no test input.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/learn"
	"github.com/WillBeebe/memoria/cogito/books/connect/learn/study"
	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	library := flag.String("library", "", "verify the practice references and emit out-of-fold searches")
	index := flag.String("index", "", "five numeric partitions")
	snapshot := flag.Bool("snapshot", false, "export portable state instead of the history")
	reader := flag.Bool("reader", false, "export just the vocabulary and trust rule")
	extra := flag.Bool("extra", false, "with -library, emit additional searches for calibration without writer advice")
	flag.Parse()
	if *extra && *library == "" {
		log.Fatal("-extra requires -library")
	}
	if (*snapshot && *reader) || (*library != "" && (*reader || *snapshot)) {
		log.Fatal("choose one of -snapshot, -reader or -library")
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	prepare := study.Prepare
	if *extra {
		prepare = study.PrepareCounts
	}
	t, err := prepare()
	check(err)
	if *library != "" {
		l, err := books.Open(*library, shelf.Pin)
		check(err)
		defer l.Close()
		var m shelf.Manifest
		check(trial.Load("manifest.json", &m))
		idx, err := shelf.Load(*index, m, len(l.Books))
		check(err)
		t.Restrict(idx)
		for _, p := range t.Cases {
			for _, part := range p.Case.Parts {
				_, err := referee.EvidenceFor(l, part)
				check(err)
			}
		}
		if *extra {
			var cached learn.Routes
			check(trial.Load("learn/practice-routes.json", &cached))
			for q := range cached {
				delete(t.Queries, q)
			}
		}
		routes, err := t.Queries.Search(l, idx)
		check(err)
		check(enc.Encode(routes))
		return
	}
	f, err := os.Open("learn/practice-routes.json")
	check(err)
	defer f.Close()
	routes, err := learn.ReadRoutes(f, t.Queries)
	check(err)
	h, c, err := t.Fit(routes)
	check(err)
	if *reader {
		v, err := c.View(learn.Vocabulary, learn.Trust)
		check(err)
		check(v.Save(os.Stdout))
		return
	}
	if *snapshot {
		check(c.Save(os.Stdout))
		return
	}
	check(enc.Encode(h))
}
