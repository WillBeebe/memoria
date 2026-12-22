// Command train alone receives practice feedback. It has no probe input.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/adapt/internal/study"
	"github.com/WillBeebe/memoria/engine/organize"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

type practice struct {
	Question string
	Sources  []string
}
type checkpoint struct {
	Mode       string `json:"mode"`
	Rooms      int    `json:"rooms"`
	Edges      int    `json:"edges"`
	CrossEdges int    `json:"cross_edges"`
	Moved      int    `json:"moved"`
	adaptive.Revision
	adaptive.Graph
}

func main() {
	bin := flag.String("bin", "", "local host and peer binaries")
	out := flag.String("out", "", "new directory")
	practicePath := flag.String("practice", "data/practice.json", "practice waves")
	flag.Parse()
	if *bin == "" {
		log.Fatal("missing -bin")
	}
	check(os.Mkdir(*out, 0700))
	var notes []catalog.Note
	var initial []organize.Revision
	var waves [][]practice
	check(study.Read("data/notes.json", &notes))
	check(study.Read("initial/rooms.json", &initial))
	check(study.Read(*practicePath, &waves))
	if len(notes) != 168 || len(initial) != 4 || len(waves) != 4 {
		log.Fatal("incomplete inputs")
	}
	byName := map[string][]string{}
	for _, rev := range initial {
		for _, g := range rev.Rooms {
			byName[g.Name] = append(byName[g.Name], g.IDs...)
		}
	}
	var groups []catalog.Group
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		groups = append(groups, catalog.Group{Name: name, IDs: byName[name]})
	}
	path := func(mode string) string { return filepath.Join(*out, mode+".memoria") }
	var snapshots []checkpoint
	var prior map[string]string
	publish := func(c *engine.Coordinator, mode string, rev adaptive.Revision) {
		v, err := c.View(study.Scope)
		check(err)
		r, err := adaptive.Open(v, study.Scope)
		check(err)
		g := r.Graph()
		x := checkpoint{Mode: mode, Rooms: len(g.Groups), Edges: len(g.Links), Revision: rev, Graph: g}
		assigned := map[string]string{}
		for _, room := range g.Groups {
			for _, id := range room.IDs {
				assigned[id] = room.Name
				if prior != nil && room.Name != prior[id] {
					x.Moved++
				}
			}
		}
		if mode != "fixed" {
			prior = assigned
		}
		for _, e := range g.Links {
			if assigned[e.A] != assigned[e.B] {
				x.CrossEdges++
			}
		}
		snapshots = append(snapshots, x)
		var buf bytes.Buffer
		check(v.Save(&buf))
		check(os.WriteFile(path(mode), buf.Bytes(), 0600))
		fmt.Fprintln(os.Stderr, mode, x.Rooms, "rooms,", x.Edges, "links,", x.Moved, "moves,", x.Misses, "misses,", x.Added, "new pairs")
	}
	state := engine.New()
	version, err := adaptive.Start(state, study.Scope, notes, groups, false)
	check(err)
	publish(state, "flat", adaptive.Revision{Version: version})
	fixed := engine.New()
	v, err := adaptive.Start(fixed, study.Scope, notes, groups, true)
	check(err)
	publish(fixed, "fixed", adaptive.Revision{Version: v})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	before := "flat"
	var reviews [][]adaptive.Review
	for i, wave := range waves {
		if len(wave) != 14 {
			log.Fatal("incomplete practice wave")
		}
		var questions []string
		for _, q := range wave {
			questions = append(questions, q.Question)
		}
		hits, err := study.Lookup(ctx, *bin, path(before), questions)
		check(err)
		var feedback []adaptive.Review
		for j, q := range wave {
			item := adaptive.Review{Question: q.Question, Required: q.Sources}
			for _, n := range hits[j] {
				item.Returned = append(item.Returned, n.ID)
			}
			feedback = append(feedback, item)
		}
		reviews = append(reviews, feedback)
		rev, err := adaptive.Learn(ctx, state, study.Scope, version, feedback)
		check(err)
		version = rev.Version
		before = fmt.Sprintf("step%d", i+1)
		publish(state, before, rev)
	}
	check(study.Write(filepath.Join(*out, "reviews.json"), reviews))
	check(study.Write(filepath.Join(*out, "snapshots.json"), snapshots))
}
