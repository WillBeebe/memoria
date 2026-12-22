// Command ask runs an independent two-reader comparison with no answer key.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/adapt/internal/study"
	"github.com/WillBeebe/memoria/engine/lab/internal/receipt"
	"github.com/WillBeebe/memoria/engine/model"
)

type observation struct {
	Mode     string         `json:"mode"`
	Reader   string         `json:"reader"`
	Question string         `json:"question"`
	Hits     []catalog.Note `json:"hits"`
	Raw      *model.Proof   `json:"raw,omitempty"`
	Proposal *model.Bridge  `json:"proposal,omitempty"`
	Input    int            `json:"input"`
	Failed   bool           `json:"failed"`
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	out := flag.String("out", "", "new directory")
	bin := flag.String("bin", "", "local host and peer directory")
	extended := flag.String("extended", "extended", "snapshots after the last intake")
	live := flag.Bool("live", false, "collect local model responses")
	flag.Parse()
	var questions []string
	check(json.NewDecoder(os.Stdin).Decode(&questions))
	if len(questions) != 32 || *bin == "" {
		log.Fatal("expected 32 questions and -bin")
	}
	check(os.Mkdir(*out, 0700))
	path := "observed/calls.json"
	if *live {
		path = ""
	}
	s, err := receipt.New(path)
	check(err)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	var rows []observation
	var ids []string
	for _, mode := range []string{"flat", "fixed", "step4"} {
		hits, err := study.LookupCatalog(ctx, *bin, filepath.Join(*extended, mode+".memoria"), questions, 216)
		check(err)
		for i, q := range questions {
			for _, reader := range []string{"original", "bridge"} {
				id := fmt.Sprintf("%s-%s-answer-%02d", mode, reader, i)
				ids = append(ids, id)
				row := observation{Mode: mode, Reader: reader, Question: q, Hits: hits[i]}
				if reader == "original" {
					p, err := s.Call(id).Prove(ctx, q, hits[i])
					check(err)
					row.Raw = &p
				} else {
					p, err := s.Call(id).Connect(ctx, q, hits[i])
					check(err)
					row.Proposal = &p
				}
				rows = append(rows, row)
			}
		}
	}
	records, err := s.Finish()
	check(err)
	for i, id := range ids {
		rec, ok := records[id]
		if !ok {
			log.Fatal("missing receipt")
		}
		rows[i].Input = rec.Input
		rows[i].Failed = rec.Failure != 0
	}
	check(study.Write(filepath.Join(*out, "calls.json"), records))
	check(study.Write(filepath.Join(*out, "reader.json"), rows))
}
