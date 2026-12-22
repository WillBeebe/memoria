// Command host replays the 24-beat score through Nectere's graph. Run it
// via cogito/run.sh. The temporary module keeps the core dependency-free.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"strconv"

	"github.com/WillBeebe/cogitamus/lab/vinyl/position/score"
	"github.com/WillBeebe/memoria/bank"
	"github.com/WillBeebe/memoria/cogito"
	"github.com/WillBeebe/nectere/v2/cogitamus/graph"
)

const writer = "cogitamus-board-v1-000000"

var fields = [...]string{"note", "harmony", "tone", "dynamics"}

type edge = graph.Address[string, string]

func room(slot int) string { return fmt.Sprintf("vinyl-score-v1-%02d", slot) }

// Only the trusted host supplies the graph and endpoint meanings. A
// measurement supplies a source, a beat and a field, never a room name.
func schema() (*graph.Snapshot[string, string], map[string]cogito.Target) {
	edges := make(map[edge]string)
	targets := make(map[string]cogito.Target)
	for slot := range score.Slots {
		node := fmt.Sprintf("beat-%d", slot)
		edges[edge{Source: "vinyl", Relation: strconv.Itoa(slot)}] = node
		for index, field := range fields {
			key := fmt.Sprintf("endpoint-%d", len(fields)*slot+index)
			edges[edge{Source: node, Relation: field}] = key
			targets[key] = cogito.Target{
				Source: "vinyl", Slot: slot, Field: field, Room: room(slot), Index: index,
			}
		}
	}
	g, err := graph.NewSnapshot(edges, 0)
	check(err)
	return g, targets
}

func observations() []cogito.Observation {
	var in []cogito.Observation
	for slot, beat := range score.Events() {
		for index, value := range beat {
			in = append(in, cogito.Observation{
				Source: "vinyl", Slot: slot, Field: fields[index], Level: value, Kind: cogito.Observed,
			})
		}
	}
	rand.New(rand.NewPCG(23, 89)).Shuffle(len(in), func(i, j int) { in[i], in[j] = in[j], in[i] })
	return in
}

// The reference is opened only after the router has emitted all packets.
// Check every counter, including empty contexts and unused outcomes.
func compare(pool string, packets []bank.Contribution) {
	root, err := os.OpenRoot(pool)
	check(err)
	defer root.Close()
	raw, err := root.ReadFile("pins.json")
	check(err)
	var pins []string
	check(json.Unmarshal(raw, &pins))
	if len(pins) != score.Slots || len(packets) != score.Slots {
		log.Fatalf("expected %d rooms, got %d pins and %d packets", score.Slots, len(pins), len(packets))
	}
	byRoom := make(map[string]bank.Contribution)
	for _, p := range packets {
		if _, exists := byRoom[p.Group]; exists || p.ID != writer || p.Schema != bank.Schema {
			log.Fatalf("duplicate or incompatible contribution for %q", p.Group)
		}
		byRoom[p.Group] = p
	}
	for slot, pin := range pins {
		name := room(slot)
		p, ok := byRoom[name]
		if !ok {
			log.Fatalf("missing contribution for %s", name)
		}
		r, err := bank.Open(root.FS(), name, pin)
		check(err)
		for k := range 9 {
			f, err := r.Query(k/3, k%3)
			check(err)
			if [3]int(p.Counts[3*k:]) != f.Counts {
				log.Fatalf("wrong counts for %s at context %d", name, k)
			}
		}
	}
}

func reject(r *cogito.Router, in []cogito.Observation, label string) {
	if packets, err := r.Plan(writer, in); !errors.Is(err, cogito.ErrAbstain) || len(packets) != 0 {
		log.Fatalf("%s: expected abstention with no packets, got %d packets and %v", label, len(packets), err)
	}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: host SCORE_POOL")
	}
	g, targets := schema()
	r, err := cogito.New(g, targets)
	check(err)
	in := observations()
	packets, err := r.Plan(writer, in)
	check(err)
	stats := g.Stats()
	if stats.Requests != uint64(len(in)) || stats.Traversals != 2*stats.Requests || stats.Missing != 0 {
		log.Fatal("incomplete graph traversal")
	}
	compare(os.Args[1], packets)

	// A single unverified observation invalidates the entire delivery.
	in[len(in)-1].Kind = cogito.Forecast
	reject(r, in, "forecast")
	in[len(in)-1].Kind = cogito.HeldOut
	reject(r, in, "held-out observation")
	in[len(in)-1].Kind = cogito.Observed
	broken := g.Revise(map[edge]*string{{Source: "beat-7", Relation: "tone"}: nil})
	next, err := cogito.New(broken, targets)
	check(err)
	reject(next, in, "missing edge")
	if broken.Stats().Missing == 0 {
		log.Fatal("missing edge control never reached the graph")
	}
	check(json.NewEncoder(os.Stdout).Encode(map[string]any{
		"shuffledFields": len(in), "graphLookups": stats.Requests, "edgesTraversed": stats.Traversals,
		"matchedRooms": len(packets), "matchedCounters": 27 * len(packets),
		"forecastBlocked": true, "heldOutBlocked": true, "missingEdgeBlocked": true,
	}))
}
