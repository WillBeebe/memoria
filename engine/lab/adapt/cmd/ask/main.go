// Command ask sees only questions and two retrieved notes. It has no grader
// and no access path to practice reviews. Each model call starts empty.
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
	Panel    int            `json:"panel"`
	Question string         `json:"question"`
	Hits     []catalog.Note `json:"hits"`
	Raw      model.Proof    `json:"raw"`
	Input    int            `json:"input"`
	Failed   bool           `json:"failed"`
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	bin := flag.String("bin", "", "directory with local host and peer")
	out := flag.String("out", "", "new output directory")
	trained := flag.String("trained", "trained", "frozen snapshots")
	replay := flag.String("replay", "observed/calls.json", "recorded calls for verification")
	live := flag.Bool("live", false, "use local Qwen3 instead of replay")
	flag.Parse()
	if *bin == "" {
		log.Fatal("missing -bin")
	}
	var panels [][]string
	check(json.NewDecoder(os.Stdin).Decode(&panels))
	if len(panels) != 5 {
		log.Fatal("wrong number of panels")
	}
	check(os.Mkdir(*out, 0700))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if *live {
		*replay = ""
	}
	s, err := receipt.New(*replay)
	check(err)
	var rows []observation
	var ids []string
	for i, qs := range panels {
		if i < 4 && len(qs) != 13 || i == 4 && len(qs) != 20 {
			log.Fatal("invalid panel")
		}
		for _, mode := range study.Modes {
			hits, err := study.Lookup(ctx, *bin, filepath.Join(*trained, mode+".memoria"), qs)
			check(err)
			for j, q := range qs {
				id := fmt.Sprintf("%s-%d-answer-%02d", mode, i+1, j)
				ids = append(ids, id)
				p, err := s.Call(id).Prove(ctx, q, hits[j])
				check(err)
				rows = append(rows, observation{Mode: mode, Panel: i + 1, Question: q, Hits: hits[j], Raw: p})
			}
			if *live {
				done, err := s.Finish()
				check(err)
				check(study.Write(filepath.Join(*out, "calls.json"), done))
			}
		}
		fmt.Fprintln(os.Stderr, "finished panel", i+1)
	}
	records, err := s.Finish()
	check(err)
	for i := range rows {
		r := &rows[i]
		rec, ok := records[ids[i]]
		if !ok {
			log.Fatal("missing receipt")
		}
		r.Input = rec.Input
		r.Failed = rec.Failure != 0
	}
	check(study.Write(filepath.Join(*out, "calls.json"), records))
	check(study.Write(filepath.Join(*out, "reader.json"), rows))
}
