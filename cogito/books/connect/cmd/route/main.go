// Command route receives source requests on stdin. It has no evaluator or gold spans.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
)

func check(e error) {
	if e != nil {
		log.Fatal(e)
	}
}

func main() {
	src := flag.String("library", "", "pinned book directory")
	dir := flag.String("index", "", "shared numeric directory")
	typed := flag.Bool("typed", false, "also rank by requested unit")
	shards := flag.Bool("shards", false, "emit independent writer results before merge")
	flag.Parse()
	var m shelf.Manifest
	raw, err := os.ReadFile("manifest.json")
	check(err)
	check(json.Unmarshal(raw, &m))
	var q []shelf.Query
	check(json.NewDecoder(os.Stdin).Decode(&q))
	l, err := books.Open(*src, shelf.Pin)
	check(err)
	defer l.Close()
	index, err := shelf.Load(*dir, m, len(l.Books))
	check(err)

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if *shards {
		parts, err := shelf.Partitions(l, index, q, *typed)
		check(err)
		check(enc.Encode(parts))
		return
	}
	results, err := shelf.Route(l, index, q, *typed)
	check(err)
	check(enc.Encode(results))
}
