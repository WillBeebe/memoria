package adaptive

import (
	"cmp"
	"maps"
	"slices"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
)

// Extend adds new sources to the original partition and recomputes the
// graph from the same resolved corrections. The new groups must partition
// just these notes. Matching base room names merge. A generated room name
// carries no authority to reassign existing notes.
func Extend(c *engine.Coordinator, scope string, expected uint64, notes []catalog.Note, groups []catalog.Group) (uint64, error) {
	if c == nil {
		return 0, ErrState
	}
	v, err := c.View(scope)
	if err != nil {
		return 0, err
	}
	r, err := Open(v, scope)
	if err != nil {
		return 0, err
	}
	if r.version != expected {
		return 0, engine.ErrStale
	}
	if len(notes) > catalog.MaxNotes-len(r.notes) {
		return 0, catalog.ErrPlan
	}
	if _, err := catalog.Publish(engine.New(), "batch", 0, notes, groups); err != nil {
		return 0, err
	}
	for _, n := range notes {
		if _, exists := r.notes[n.ID]; exists {
			return 0, catalog.ErrPlan
		}
	}

	d := r.doc
	d.Notes = append(d.Notes, notes...)
	slices.SortFunc(d.Notes, func(a, b catalog.Note) int { return cmp.Compare(a.ID, b.ID) })
	rooms := map[string][]string{}
	for _, g := range d.Base {
		rooms[g.Name] = g.IDs
	}
	for _, g := range groups {
		rooms[g.Name] = append(rooms[g.Name], g.IDs...)
	}
	d.Base = make([]catalog.Group, 0, len(rooms))
	for _, name := range slices.Sorted(maps.Keys(rooms)) {
		ids := rooms[name]
		slices.Sort(ids)
		d.Base = append(d.Base, catalog.Group{Name: name, IDs: ids})
	}
	data, err := serialize(d)
	if err != nil {
		return 0, err
	}
	return c.Publish(scope, expected, data)
}
