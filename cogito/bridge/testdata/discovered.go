// Command discovered follows the organizer's own links. Run with
// cogito/run.sh --learned in the temporary sibling module.
package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"reflect"
	"slices"

	song "github.com/WillBeebe/cogitamus/lab/vinyl/induction/graph"
	"github.com/WillBeebe/cogitamus/lab/vinyl/induction/sound"
	"github.com/WillBeebe/cogitamus/lab/vinyl/induction/store"
	"github.com/WillBeebe/nectere/v2/cogitamus/graph"
)

const pin = "98460e0a6c762a5e9b7bdddf7c4fb64e034a85067e9644807e76299806716f82"

// Only local values reside on a vertex. Child identities require Lookup.
type vertex struct {
	id, blocks int
	kind       song.Kind
	tone       sound.Tone
}

type edge = graph.Address[vertex, string]
type snapshot = graph.Snapshot[vertex, string]

func index(nodes []song.Node) (*snapshot, vertex, error) {
	vertices := make([]vertex, len(nodes)+1)
	edges := make(map[edge]vertex)
	for i, n := range nodes {
		v := vertex{id: i + 1, kind: n.Kind, tone: n.Tone}
		switch n.Kind {
		case song.Join, song.Mix:
			edges[edge{Source: v, Relation: "left"}] = vertices[n.A]
			edges[edge{Source: v, Relation: "right"}] = vertices[n.B]
		case song.Event:
			v.blocks = n.A
			// Silence has an explicit edge to vertex zero.
			edges[edge{Source: v, Relation: "voice"}] = vertices[n.B]
		}
		vertices[v.id] = v
	}
	g, err := graph.NewSnapshot(edges, 0)
	return g, vertices[len(nodes)], err
}

type phrase struct {
	ID       int   `json:"id"`
	Starts   []int `json:"starts"`
	Duration int   `json:"duration"`
}

type playback struct {
	path   []int
	events []sound.Event
	shared phrase
	last   vertex
}

var errMissing = errors.New("missing performance edge")

func read(g *snapshot, root vertex) (*playback, error) {
	var p playback
	joins := make(map[int]phrase)
	ms := 0
	var visit func(vertex) error
	visit = func(v vertex) error {
		start := ms
		relations := []string{"left", "right"}
		switch v.kind {
		case song.Atom:
			event := &p.events[len(p.events)-1]
			event.Tones = append(event.Tones, v.tone)
			return nil
		case song.Event:
			p.last = v
			p.path = append(p.path, v.id)
			p.events = append(p.events, sound.Event{Blocks: v.blocks})
			ms += v.blocks * sound.Block * 1000 / sound.Rate
			relations = []string{"voice"}
		}
		for _, rel := range relations {
			child, ok, err := g.Lookup(v, []string{rel})
			if err != nil {
				return err
			}
			if !ok {
				return errMissing
			}
			if child.id != 0 {
				if err := visit(child); err != nil {
					return err
				}
			}
		}
		if v.kind == song.Join {
			span := phrase{v.id, append(joins[v.id].Starts, start), ms - start}
			joins[v.id] = span
			if len(span.Starts) > 1 && span.Duration >= p.shared.Duration {
				p.shared = span
			}
		}
		return nil
	}
	if err := visit(root); err != nil {
		return nil, err
	}
	return &p, nil
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: discovered GRAPH_JSON")
	}
	raw, err := os.ReadFile(os.Args[1])
	check(err)
	words, err := store.Load(raw, pin)
	check(err)
	nodes, err := song.Decode(words)
	check(err)
	g, root, err := index(nodes)
	check(err)
	p, err := read(g, root)
	check(err)

	// Expand the trusted graph separately only after the Nectere traversal.
	events, ids, err := song.Expand(nodes)
	check(err)
	if !slices.Equal(ids, p.path) || !reflect.DeepEqual(events, p.events) {
		log.Fatal("event path or acoustic payload changed")
	}
	broken := g.Revise(map[edge]*vertex{{Source: p.last, Relation: "voice"}: nil})
	if partial, err := read(broken, root); partial != nil || !errors.Is(err, errMissing) || broken.Stats().Missing != 1 {
		log.Fatal("missing edge did not block the entire performance")
	}
	check(json.NewEncoder(os.Stdout).Encode(map[string]any{
		"nodes": len(nodes), "graphLookups": g.Stats().Requests, "playbackPath": p.path,
		"longestSharedPhraseMS": p.shared, "eventsMatched": len(events), "missingEdgeBlocked": true,
	}))
}
