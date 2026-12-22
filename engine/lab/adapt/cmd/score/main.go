// Command score is the isolated evaluator for the adaptation experiment.
package main

import (
	"encoding/json"
	"flag"
	"io/fs"
	"log"
	"os"

	"github.com/WillBeebe/memoria/engine/lab/adapt/internal/grade"
)

// Both conditions share the sealed note text. Each has its own
// question wording, training snapshots and set of model receipts.
type paraphrase struct{ fs.FS }

func (p paraphrase) Open(path string) (fs.File, error) {
	switch path {
	case "data/probes.json":
		path = "paraphrase/probes.json"
	case "trained/snapshots.json", "observed/reader.json":
		path = "paraphrase/" + path
	}
	return p.FS.Open(path)
}

func main() {
	details := flag.Bool("details", false, "include the input notes, snapshots and released answers")
	second := flag.Bool("paraphrase", false, "score the matched paraphrases")
	challenge := flag.Bool("challenge", false, "compare both readers on new notes")
	flag.Parse()
	if flag.NArg() != 0 || *second && *challenge {
		log.Fatal("usage: score [-details] [-paraphrase|-challenge]")
	}
	root := os.DirFS(".")
	if *second {
		root = paraphrase{root}
	}
	var report any
	var err error
	if *challenge {
		report, err = grade.Challenge(root, *details)
	} else {
		report, err = grade.Evaluate(root, *details)
	}
	if err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		log.Fatal(err)
	}
}
