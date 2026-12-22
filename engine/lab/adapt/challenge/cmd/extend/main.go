// Command extend enrolls new notes without access to their questions.
package main

import (
	"bytes"
	"context"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/adapt/internal/study"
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
	live := flag.Bool("live", false, "collect local writer and coordinator responses")
	flag.Parse()
	check(os.Mkdir(*out, 0700))
	var notes []catalog.Note
	check(study.Read("data/notes.json", &notes))
	if len(notes) != 48 {
		log.Fatal("incomplete collection")
	}
	path := "extended/calls.json"
	if *live {
		path = ""
	}
	s, err := receipt.New(path)
	check(err)
	team := organize.Team{Coordinator: s.Call("new-coordinator").Coordinator()}
	for _, id := range []string{"a", "b", "c", "d"} {
		team.Writers = append(team.Writers, s.Call("new-writer-"+id).Writer())
	}
	rev, err := team.Ingest(context.Background(), engine.New(), "local", 0, notes)
	check(err)
	records, err := s.Finish()
	check(err)
	check(study.Write(filepath.Join(*out, "calls.json"), records))
	check(study.Write(filepath.Join(*out, "intake.json"), rev))
	rooms := make(map[string][]catalog.Group)
	for _, mode := range []string{"flat", "fixed", "step4"} {
		name := mode + ".memoria"
		b, err := os.ReadFile(filepath.Join("../paraphrase/trained", name))
		check(err)
		c, err := engine.Load(bytes.NewReader(b))
		check(err)
		v, err := c.View(study.Scope)
		check(err)
		_, version, err := v.Read(study.Scope)
		check(err)
		_, err = adaptive.Extend(c, study.Scope, version, notes, rev.Rooms)
		check(err)
		v, err = c.View(study.Scope)
		check(err)
		r, err := adaptive.Open(v, study.Scope)
		check(err)
		rooms[mode], _ = r.Inventory()
		var buf bytes.Buffer
		check(v.Save(&buf))
		check(os.WriteFile(filepath.Join(*out, name), buf.Bytes(), 0600))
		log.Printf("%s: %d rooms, %d links", mode, len(rooms[mode]), len(r.Graph().Links))
	}
	check(study.Write(filepath.Join(*out, "rooms.json"), rooms))
}
