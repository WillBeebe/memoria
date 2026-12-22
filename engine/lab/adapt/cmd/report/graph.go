package main

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/WillBeebe/memoria/engine/catalog"
)

type link struct {
	A         string `json:"a"`
	B         string `json:"b"`
	Term      string `json:"term"`
	Kind      string `json:"kind"`
	DF        int    `json:"df"`
	Confirmed bool   `json:"confirmed"`
	Boost     bool   `json:"boost"`
}

type counts struct {
	Mode        string `json:"mode"`
	Rooms       int    `json:"rooms"`
	Edges       int    `json:"edges"`
	Cross       int    `json:"cross_edges"`
	Moved       int    `json:"moved"`
	Misses      int    `json:"misses"`
	Corrections int    `json:"added"`
}

type snapshot struct {
	counts
	Groups []catalog.Group `json:"groups"`
	Links  []link          `json:"links"`
}

type node struct {
	Room     string `json:"room"`
	Previous string `json:"previous,omitempty"`
	Links    []int  `json:"links"`
}

type connection struct {
	link
	Added        bool `json:"added,omitempty"`
	ConfirmedNow bool `json:"confirmed_now,omitempty"`
	BoostedNow   bool `json:"boosted_now,omitempty"`
}

type graph struct {
	counts
	Nodes   map[string]*node `json:"nodes"`
	Links   []connection     `json:"links"`
	Focus   string           `json:"focus"`
	Direct  int              `json:"direct"`
	Boosted int              `json:"boosted"`
	Added   int              `json:"new_links"`
}

func (e link) key() [2]string {
	return [2]string{min(e.A, e.B), max(e.A, e.B)}
}

// Prioritize the newest direct corrections when opening a neighborhood.
// The original evidence and the coordinator's ranking remain untouched.
func (e connection) priority() int {
	switch {
	case e.ConfirmedNow:
		return 0
	case e.Added:
		return 1
	case e.BoostedNow:
		return 2
	case e.Confirmed:
		return 3
	case e.Boost:
		return 4
	default:
		return 5
	}
}

func graphs(input []snapshot, notes map[string]string) (map[string]*graph, error) {
	states := map[string]snapshot{}
	for _, s := range input {
		states[s.Mode] = s
	}
	out := map[string]*graph{}
	for _, mode := range modes {
		// The trained graph starts from flat search. Fixed links are an
		// independent comparison and never seed a feedback round.
		var prev *graph
		switch mode {
		case "step1":
			prev = out["flat"]
		case "step2":
			prev = out["step1"]
		case "step3":
			prev = out["step2"]
		case "step4":
			prev = out["step3"]
		}
		s, ok := states[mode]
		if !ok {
			return nil, fmt.Errorf("missing %s graph", mode)
		}
		g := &graph{counts: s.counts, Nodes: map[string]*node{}}
		for _, group := range s.Groups {
			for _, id := range group.IDs {
				if notes[id] == "" || g.Nodes[id] != nil {
					return nil, errors.New("invalid room membership")
				}
				n := &node{Room: group.Name}
				if prev != nil {
					n.Previous = prev.Nodes[id].Room
				}
				g.Nodes[id] = n
				if g.Focus == "" || id < g.Focus {
					g.Focus = id
				}
			}
		}
		if len(g.Nodes) != len(notes) {
			return nil, fmt.Errorf("incomplete %s graph", mode)
		}
		before := map[[2]string]connection{}
		if prev != nil {
			for _, edge := range prev.Links {
				before[edge.key()] = edge
			}
		}
		for _, e := range s.Links {
			if g.Nodes[e.A] == nil || g.Nodes[e.B] == nil {
				return nil, errors.New("unknown link endpoint")
			}
			last, exists := before[e.key()]
			c := connection{link: e, Added: prev != nil && !exists, ConfirmedNow: e.Confirmed && !last.Confirmed, BoostedNow: e.Boost && !last.Boost}
			if c.Added {
				g.Added++
			}
			if c.Confirmed {
				g.Direct++
			}
			if c.Boost {
				g.Boosted++
			}
			g.Links = append(g.Links, c)
		}
		slices.SortFunc(g.Links, func(a, b connection) int {
			return cmp.Or(cmp.Compare(a.priority(), b.priority()), cmp.Compare(a.A, b.A), cmp.Compare(a.B, b.B))
		})
		for i, e := range g.Links {
			for _, id := range []string{e.A, e.B} {
				n := g.Nodes[id]
				n.Links = append(n.Links, i)
			}
		}
		if len(g.Links) > 0 {
			g.Focus = g.Links[0].A
		}
		out[mode] = g
	}
	return out, nil
}
