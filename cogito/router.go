// Package cogito plans Memoria contributions from a typed routing graph.
// A plan is advisory. The caller owns the graph, evidence and publication.
package cogito

import (
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"

	"github.com/WillBeebe/memoria/bank"
	"github.com/WillBeebe/memoria/cogito/internal/policy"
)

// Lookup is implemented by Nectere's graph.Snapshot[string,string]. Bind one
// immutable graph version per router. Only routing labels reach the graph.
type Lookup interface {
	Lookup(start string, relations []string) (string, bool, error)
}

type Kind uint8

const (
	Observed Kind = iota + 1
	Forecast
	HeldOut
)

// Observation carries a caller-verified level from 0 to 7. Kind describes
// provenance, not permission. No level is inferred from a predicted event.
type Observation struct {
	Source string
	Slot   int
	Field  string
	Level  int
	Kind   Kind
}

// Target is an allowed graph endpoint. All four fields of a source and slot
// share a room. Index selects a distinct pair of addresses within that room.
type Target struct {
	Source string
	Slot   int
	Field  string
	Room   string
	Index  int
}

type Router struct {
	graph   Lookup
	targets map[string]Target
}

var name = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,62}$")
var ErrAbstain = errors.New("cogito: no verified route")
var ErrIncomplete = errors.New("cogito: expected four distinct fields per room")

// New validates the allowed destinations independently of graph lookup.
// Reject conflicting field routes and any accidental mixing of populations.
func New(graph Lookup, targets map[string]Target) (*Router, error) {
	type group struct {
		source string
		slot   int
	}
	type field struct {
		group
		key string
	}
	rooms := make(map[group]string)
	owners := make(map[string]group)
	seen := make(map[field]bool)
	masks := make(map[string]int)
	if graph == nil || len(targets) == 0 {
		return nil, ErrAbstain
	}
	for node, t := range targets {
		if node == "" || !name.MatchString(t.Room) || !name.MatchString(t.Source) || !name.MatchString(t.Field) || t.Slot < 0 || uint(t.Index) > 3 {
			return nil, ErrAbstain
		}
		g := group{t.Source, t.Slot}
		f := field{g, t.Field}
		if seen[f] || masks[t.Room]&(1<<t.Index) != 0 {
			return nil, ErrIncomplete
		}
		if room, ok := rooms[g]; ok && room != t.Room {
			return nil, ErrAbstain
		}
		if owner, ok := owners[t.Room]; ok && owner != g {
			return nil, ErrAbstain
		}
		rooms[g], owners[t.Room], seen[f] = t.Room, g, true
		masks[t.Room] |= 1 << t.Index
	}
	for _, m := range masks {
		if m != 15 {
			return nil, ErrIncomplete
		}
	}
	return &Router{graph, maps.Clone(targets)}, nil
}

// Route follows source → slot → field. A missing edge, crossed destination
// or non-observation cannot yield a usable target.
func (r *Router) Route(o Observation) (Target, error) {
	if r == nil || r.graph == nil || o.Kind != Observed || uint(o.Level) > 7 || o.Slot < 0 || !name.MatchString(o.Source) || !name.MatchString(o.Field) {
		return Target{}, ErrAbstain
	}
	node, found, err := r.graph.Lookup(o.Source, []string{strconv.Itoa(o.Slot), o.Field})
	if err != nil {
		return Target{}, errors.Join(ErrAbstain, err)
	}
	t, known := r.targets[node]
	matches := known && t.Source == o.Source && t.Slot == o.Slot && t.Field == o.Field
	ok, err := policy.Admit(uint64(o.Kind), found, matches)
	if err != nil || !ok {
		return Target{}, ErrAbstain
	}
	return t, nil
}

// Plan makes one twelve-event contribution per complete room, in lexical
// room order. A failure anywhere discards the whole proposed batch. It never
// opens a pool or changes an earlier contribution.
func (r *Router) Plan(writer string, observations []Observation) ([]bank.Contribution, error) {
	if r == nil || len(observations) == 0 || len(observations)%4 != 0 || len(observations) > len(r.targets) {
		return nil, ErrIncomplete
	}
	if !name.MatchString(writer) {
		return nil, ErrAbstain
	}
	type packet struct {
		mask   int
		events [12]bank.Event
	}
	packets := map[string]*packet{}
	for _, o := range observations {
		t, err := r.Route(o)
		if err != nil {
			return nil, err
		}
		p := packets[t.Room]
		if p == nil {
			p = new(packet)
			packets[t.Room] = p
		}
		if p.mask&(1<<t.Index) != 0 {
			return nil, ErrIncomplete
		}
		p.mask |= 1 << t.Index
		address, err := policy.Address(uint64(t.Index), uint64(o.Level))
		if err != nil {
			return nil, ErrAbstain
		}
		for k := range 3 {
			e := bank.Event{A: int(address / 3), B: int(address % 3)}
			if o.Level%4 > k {
				e.Outcome = 1
			}
			p.events[t.Index*3+k] = e
		}
	}
	out := make([]bank.Contribution, 0, len(packets))
	for _, room := range slices.Sorted(maps.Keys(packets)) {
		p := packets[room]
		if p.mask != 15 {
			return nil, ErrIncomplete
		}
		c, err := bank.Learn(room, writer, p.events[:])
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
