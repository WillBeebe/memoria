package adaptive

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/recall"
)

const schema = "memoria-adaptive-v1"

var ErrState = errors.New("adaptive: invalid graph state")
var ErrFeedback = errors.New("adaptive: invalid correction or retrieval mismatch")

type document struct {
	Format      string          `json:"format"`
	Fixed       bool            `json:"fixed"`
	Notes       []catalog.Note  `json:"notes"`
	Base        []catalog.Group `json:"base"`
	Corrections []pair          `json:"corrections"`
	Graph       Graph           `json:"graph"`
}

type Reader struct {
	doc      document
	version  uint64
	lexical  *recall.Reader
	ids      []string
	notes    map[string]catalog.Note
	adjacent map[string][]Edge
}

func serialize(d document) ([]byte, error) {
	if d.Format != schema || d.Fixed && len(d.Corrections) != 0 || len(d.Corrections) > catalog.MaxNotes {
		return nil, ErrState
	}
	if _, err := catalog.Publish(engine.New(), "base", 0, d.Notes, d.Base); err != nil {
		return nil, err
	}
	g, err := derive(d)
	if err != nil {
		return nil, err
	}
	if _, err := catalog.Publish(engine.New(), "revised", 0, d.Notes, g.Groups); err != nil {
		return nil, err
	}
	d.Graph = g
	raw, err := json.Marshal(d)
	if err != nil || len(raw) > catalog.MaxCatalogBytes {
		return nil, ErrState
	}
	return raw, nil
}

// Start creates a new memory. A fixed graph is a non-learning comparison
// using the same lexical base and pair ranking.
func Start(c *engine.Coordinator, scope string, notes []catalog.Note, base []catalog.Group, fixed bool) (uint64, error) {
	if c == nil {
		return 0, ErrState
	}
	data, err := serialize(document{Format: schema, Fixed: fixed, Notes: notes, Base: base})
	if err != nil {
		return 0, err
	}
	return c.Publish(scope, 0, data)
}

// Open verifies that the stored topology follows from the recorded history.
// A pinned view can finish reads after a later publication.
func Open(v engine.View, scope string) (*Reader, error) {
	raw, version, err := v.Read(scope)
	if err != nil {
		return nil, err
	}
	var d document
	if len(raw) > catalog.MaxCatalogBytes || json.Unmarshal(raw, &d) != nil {
		return nil, ErrState
	}
	canonical, err := serialize(d)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, ErrState
	}
	c := engine.New()
	if _, err := catalog.Publish(c, scope, 0, d.Notes, d.Graph.Groups); err != nil {
		return nil, err
	}
	snapshot, err := c.View(scope)
	if err != nil {
		return nil, err
	}
	ranker, err := recall.Open(snapshot, scope)
	if err != nil {
		return nil, err
	}
	r := &Reader{doc: d, version: version, lexical: ranker, notes: map[string]catalog.Note{}, adjacent: map[string][]Edge{}}
	for _, n := range d.Notes {
		r.ids = append(r.ids, n.ID)
		r.notes[n.ID] = n
	}
	for _, e := range d.Graph.Links {
		r.adjacent[e.A] = append(r.adjacent[e.A], e)
		r.adjacent[e.B] = append(r.adjacent[e.B], e)
	}
	return r, nil
}

func (r *Reader) Inventory() ([]catalog.Group, uint64) {
	groups, _ := r.lexical.Inventory()
	return groups, r.version
}
func (r *Reader) Graph() Graph {
	groups, _ := r.Inventory()
	return Graph{Groups: groups, Links: slices.Clone(r.doc.Graph.Links)}
}

// Search preserves the lexical winner. An active relationship can improve
// the second slot only when both endpoints were explicitly authorized.
// The model never gets an extra passage or an implicit grant to a neighbor.
func (r *Reader) Search(question string, ids []string, limit int) ([]catalog.Note, error) {
	if r == nil || limit < 1 || limit > 16 {
		return nil, recall.ErrQuery
	}
	ranked, err := r.lexical.Rank(question, ids)
	if err != nil {
		return nil, err
	}
	out := []catalog.Note{}
	if len(ranked) == 0 {
		return out, nil
	}
	anchor := ranked[0]
	out = append(out, r.notes[anchor.ID])
	if limit == 1 {
		return out, nil
	}
	eligible := map[string]int{}
	for _, id := range ids {
		eligible[id] = 0
	}
	best, score := "", int64(0)
	for _, m := range ranked[1:] {
		eligible[m.ID] = m.Score
		if best == "" {
			best, score = m.ID, 100*int64(m.Score)
		}
	}
	for _, e := range r.adjacent[anchor.ID] {
		other := e.A
		if other == anchor.ID {
			other = e.B
		}
		lex, allowed := eligible[other]
		if !allowed {
			continue
		}
		weight := map[string]int{"phrase": 90, "name": 65, "term": 35, "direct": 100}[e.Kind]
		if e.Confirmed {
			weight += 50
		}
		if e.Boost {
			weight += 25
		}
		scaled := 100*int64(lex) + int64(weight)*int64(anchor.Score)/int64(e.DF-1)
		if scaled > score || scaled == score && other < best {
			best, score = other, scaled
		}
	}
	if best != "" {
		out = append(out, r.notes[best])
	}
	for _, m := range ranked[1:] {
		if len(out) >= limit {
			break
		}
		if m.ID != best {
			out = append(out, r.notes[m.ID])
		}
	}
	return out, nil
}
