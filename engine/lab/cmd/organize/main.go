// Command organize builds two sealed catalog revisions. No evaluator or
// question data is loaded here.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/internal/receipt"
	"github.com/WillBeebe/memoria/engine/model"
	"github.com/WillBeebe/memoria/engine/organize"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

const scope = "lab/shared"

func main() {
	out := flag.String("out", "", "new output directory")
	live := flag.Bool("live", false, "collect new local model calls")
	parents := flag.Bool("parents", false, "collect just the follow-up directory calls")
	individual := flag.Bool("individual", false, "collect only the individual assignment follow-up")
	flag.Parse()
	check(os.Mkdir(*out, 0700))
	save := func(name string, v any) {
		b, err := json.MarshalIndent(v, "", "  ")
		check(err)
		check(os.WriteFile(filepath.Join(*out, name), append(b, '\n'), 0600))
	}
	snapshot := func(name string, c *engine.Coordinator) {
		v, err := c.View(scope)
		check(err)
		var b bytes.Buffer
		check(v.Save(&b))
		check(os.WriteFile(filepath.Join(*out, name), b.Bytes(), 0600))
	}
	b, err := os.ReadFile("data/notes.json")
	check(err)
	var notes []catalog.Note
	check(json.Unmarshal(b, &notes))
	if len(notes) != 54 {
		log.Fatal("wrong panel size")
	}
	replay := "frozen/organization.json"
	if *live {
		replay = ""
	}
	s, err := receipt.New(replay)
	check(err)
	c := engine.New()
	// An unrelated scope must be absent from both the prompts and handoff.
	_, err = c.Publish("lab/unrelated", 0, []byte("unrelated-fixture"))
	check(err)
	var history []organize.Revision
	for i, batch := range [][]catalog.Note{notes[:28], notes[28:]} {
		t := organize.Team{Coordinator: s.Call(fmt.Sprintf("round%d-coordinator", i+1)).Coordinator()}
		for j := range 4 {
			t.Writers = append(t.Writers, s.Call(fmt.Sprintf("round%d-writer%d", i+1, j+1)).Writer())
		}
		r, err := t.Ingest(context.Background(), c, scope, uint64(i), batch)
		check(err)
		history = append(history, r)
		fmt.Fprintln(os.Stderr, "revision", r.Version, "rooms", len(r.Rooms))
	}
	rec, err := s.Finish()
	check(err)
	save("organization.json", rec)
	save("history.json", history)
	snapshot("shared.memoria", c)

	replay = "frozen/directory.json"
	if *parents || *live {
		replay = ""
	}
	p, err := receipt.New(replay)
	check(err)
	turn := 0
	g := model.Generate(func(ctx context.Context, r model.Request) (string, error) {
		turn++
		return p.Call(fmt.Sprintf("parent-%d", turn))(ctx, r)
	})
	broader, err := g.Parents(context.Background(), history[1].Rooms, 8)
	check(err)
	calls, err := p.Finish()
	check(err)
	save("directory.json", calls)
	save("parents.json", broader)
	_, err = catalog.Publish(c, scope, 2, notes, broader)
	check(err)
	snapshot("grouped.memoria", c)

	replay = "frozen/placements.json"
	if *individual || *live {
		replay = ""
	}
	fresh, err := receipt.New(replay)
	check(err)
	leaves := map[string]string{}
	for _, g := range history[1].Rooms {
		for _, id := range g.IDs {
			leaves[id] = g.Name
		}
	}
	var items []organize.Item
	for _, n := range notes {
		items = append(items, organize.Item{Note: n, Existing: leaves[n.ID]})
	}
	categories, err := fresh.Call("directory").Directory(context.Background(), items, 8)
	check(err)
	save("categories.json", categories)
	var individualPlan []catalog.Group
	byName := map[string][]string{}
	for _, item := range items {
		label, err := fresh.Call("place-"+item.ID).Place(context.Background(), item, categories)
		check(err)
		byName[label] = append(byName[label], item.ID)
	}
	for _, category := range categories {
		if ids := byName[category.Name]; len(ids) > 0 {
			individualPlan = append(individualPlan, catalog.Group{Name: category.Name, IDs: ids})
		}
	}
	records, err := fresh.Finish()
	check(err)
	save("placements.json", records)
	save("individual.json", individualPlan)
	_, err = catalog.Publish(c, scope, 3, notes, individualPlan)
	check(err)
	snapshot("individual.memoria", c)

	// Preserve all room sizes and labels but randomly redistribute source IDs.
	for _, layout := range []struct {
		name  string
		rooms []catalog.Group
	}{{"shuffled", history[1].Rooms}, {"shuffled-groups", broader}, {"shuffled-individual", individualPlan}} {
		ids := make([]string, len(notes))
		for i, n := range notes {
			ids[i] = n.ID
		}
		rng := rand.New(rand.NewPCG(17, 71))
		rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		groups := slices.Clone(layout.rooms)
		for i, g := range groups {
			groups[i].IDs = ids[:len(g.IDs)]
			ids = ids[len(g.IDs):]
		}
		random := engine.New()
		_, err = catalog.Publish(random, scope, 0, notes, groups)
		check(err)
		snapshot(layout.name+".memoria", random)
	}
}
