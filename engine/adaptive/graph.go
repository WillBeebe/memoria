// Package adaptive reorganizes a pinned Memoria catalog after resolved
// retrieval misses. A relationship is a search hint, never an access grant.
package adaptive

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/engine/adaptive/internal/policy"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/links"
)

type Edge struct {
	links.Edge
	Confirmed bool `json:"confirmed"`
	Boost     bool `json:"boost"`
}
type Graph struct {
	Groups []catalog.Group `json:"groups"`
	Links  []Edge          `json:"links"`
}
type pair struct {
	Anchor string `json:"anchor"`
	Target string `json:"target"`
}
type key [2]string

func unordered(a, b string) key { return key{min(a, b), max(a, b)} }

// A cue must recur on one side of at least two distinct failed lookups.
// Count a repeated source only once, even if it appears in many misses.
func cues(text string) map[string]bool {
	out := map[string]bool{}
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return r < 'a' || r > 'z' }) {
		if len(word) < 4 || len(word) > 40 {
			continue
		}
		switch word {
		case "with", "from", "that", "this", "they", "their", "have", "will", "were", "into", "which", "there", "when", "been", "what", "than", "would", "them", "about", "some", "also", "after":
			continue
		}
		out[word] = true
	}
	return out
}

func regroup(d document) ([]catalog.Group, map[string]string) {
	assigned := make(map[string]string, len(d.Notes))
	reserved := map[string]bool{}
	for _, g := range d.Base {
		reserved[g.Name] = true
		for _, id := range g.IDs {
			assigned[id] = g.Name
		}
	}
	sides := map[string]uint8{}
	for _, p := range d.Corrections {
		sides[p.Anchor] |= 1
		sides[p.Target] |= 2
	}
	type counts struct{ left, right, df int }
	freq := map[string]counts{}
	tokens := map[string]map[string]bool{}
	for _, n := range d.Notes {
		tokens[n.ID] = cues(n.Text)
		for w := range tokens[n.ID] {
			f := freq[w]
			f.df++
			if sides[n.ID]&1 != 0 {
				f.left++
			}
			if sides[n.ID]&2 != 0 {
				f.right++
			}
			freq[w] = f
		}
	}
	rooms := map[string][]string{}
	for _, n := range d.Notes {
		best, score := "", 0
		for w := range tokens[n.ID] {
			f := freq[w]
			if f.df*2 > len(d.Notes) || max(f.left, f.right) < 2 || f.left == f.right {
				continue
			}
			name := "entry-" + w
			if f.right > f.left {
				name = "reference-" + w
			}
			s := 1000 * (max(f.left, f.right) - min(f.left, f.right)) / f.df
			if s > score || s == score && name < best {
				best, score = name, s
			}
		}
		if best != "" {
			// Do not merge an unrelated original room merely because
			// its name happens to match a generated label.
			label := best
			for i := 1; reserved[label]; i++ {
				label = best + "-" + strconv.Itoa(i)
			}
			assigned[n.ID] = label
		}
		name := assigned[n.ID]
		rooms[name] = append(rooms[name], n.ID)
	}
	var out []catalog.Group
	for _, name := range slices.Sorted(maps.Keys(rooms)) {
		ids := rooms[name]
		slices.Sort(ids)
		out = append(out, catalog.Group{Name: name, IDs: ids})
	}
	return out, assigned
}

// Every activated link is either an explicit correction or a shared
// expression. Class support extends from a learned frequency towards rarer
// terms. No question or answer text is needed to reconstruct the graph.
func derive(d document) (Graph, error) {
	ix, err := links.Build(d.Notes)
	if err != nil {
		return Graph{}, err
	}
	groups, room := regroup(d)
	candidates := map[key]links.Edge{}
	for _, e := range ix.Edges() {
		candidates[key{e.A, e.B}] = e
	}
	support := map[string][links.MaxDF + 1]int{}
	confirmed := map[key]bool{}
	routes := map[key]int{}
	for _, p := range d.Corrections {
		k := unordered(p.Anchor, p.Target)
		if confirmed[k] || p.Anchor == p.Target || room[p.Anchor] == "" || room[p.Target] == "" {
			return Graph{}, ErrState
		}
		confirmed[k] = true
		routes[unordered(room[p.Anchor], room[p.Target])]++
		if e, ok := candidates[k]; ok {
			votes := support[e.Kind]
			for j := 2; j <= e.DF; j++ {
				votes[j]++
			}
			support[e.Kind] = votes
		} else {
			candidates[k] = links.Edge{A: k[0], B: k[1], Kind: "direct", DF: 2}
		}
	}
	graph := Graph{Groups: groups, Links: []Edge{}}
	for k, e := range candidates {
		active, err := policy.Activate(d.Fixed, e.Kind == "phrase" || e.Kind == "name", uint64(e.DF), confirmed[k], uint64(min(2, support[e.Kind][e.DF])))
		if err != nil {
			return Graph{}, err
		}
		if !active {
			continue
		}
		boost := room[e.A] != room[e.B] && routes[unordered(room[e.A], room[e.B])] >= 2
		graph.Links = append(graph.Links, Edge{e, confirmed[k], boost})
	}
	slices.SortFunc(graph.Links, func(a, b Edge) int {
		if a.A != b.A {
			return cmp.Compare(a.A, b.A)
		}
		return cmp.Compare(a.B, b.B)
	})
	return graph, nil
}
