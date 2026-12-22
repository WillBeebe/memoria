// Command setup receives the mixed notes alone. Four writers propose room
// labels independently. A fifth call reconciles each batch of 42 notes.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/internal/receipt"
	"github.com/WillBeebe/memoria/engine/organize"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	out := flag.String("out", "", "new directory")
	live := flag.Bool("live", false, "collect local model responses")
	flag.Parse()
	check(os.Mkdir(*out, 0700))
	path := "initial/calls.json"
	if *live {
		path = ""
	}
	s, err := receipt.New(path)
	check(err)
	data, err := os.ReadFile("data/notes.json")
	check(err)
	var notes []catalog.Note
	check(json.Unmarshal(data, &notes))
	check(catalog.Validate(notes))
	if len(notes) != 168 {
		log.Fatal("unexpected note count")
	}
	var history []organize.Revision
	for wave := range 4 {
		team := organize.Team{Coordinator: s.Call(fmt.Sprintf("intake%d-coordinator", wave)).Coordinator()}
		for j := range 4 {
			team.Writers = append(team.Writers, s.Call(fmt.Sprintf("intake%d-writer%d", wave, j)).Writer())
		}
		r, err := team.Ingest(context.Background(), engine.New(), "local", 0, notes[42*wave:42*(wave+1)])
		check(err)
		history = append(history, r)
	}
	records, err := s.Finish()
	check(err)
	for name, v := range map[string]any{"calls.json": records, "rooms.json": history} {
		data, err := json.MarshalIndent(v, "", "  ")
		check(err)
		check(os.WriteFile(filepath.Join(*out, name), append(data, '\n'), 0600))
	}
}
