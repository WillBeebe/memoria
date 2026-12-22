// Package catalog publishes a proposed partition of trusted notes in one
// versioned engine scope. All rooms in that scope share the same grant.
package catalog

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/WillBeebe/memoria/engine"
)

const (
	MaxRooms        = 4096
	MaxNotes        = 65536
	MaxNoteBytes    = 64 << 10
	MaxCatalogBytes = 16 << 20

	schema = "memoria-catalog-v1"
)

var (
	ErrPlan      = errors.New("catalog: invalid partition")
	ErrCatalog   = errors.New("catalog: invalid catalog")
	ErrSelection = errors.New("catalog: invalid room selection")

	roomName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	noteID   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
)

// ValidName checks a single learned room label. It is never a scope path.
func ValidName(name string) bool { return roomName.MatchString(name) }

// Note carries the host's original text and stable source ID.
type Note struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Group is a worker proposal. Workers can assign IDs, never supply text.
type Group struct {
	Name string   `json:"name"`
	IDs  []string `json:"ids"`
}

type Room struct {
	Name  string `json:"name"`
	Notes []Note `json:"notes"`
}

type document struct {
	Schema string `json:"schema"`
	Rooms  []Room `json:"rooms"`
}

// Validate checks a nonempty batch before a worker receives any notes.
// Its size must fit in one minimally named room. Publish checks the final
// plan as well, including the space consumed by all room names.
func Validate(notes []Note) error {
	if len(notes) == 0 || len(notes) > MaxNotes {
		return ErrPlan
	}
	_, err := encode([]Room{{Name: "a", Notes: slices.Clone(notes)}})
	if err != nil {
		return ErrPlan
	}
	return nil
}

// Publish atomically replaces one scope with a complete partition of notes.
// A missing, repeated or foreign source rejects the entire plan. Supply zero
// for the first publication and the current scope version for a replacement.
func Publish(c *engine.Coordinator, scope string, expected uint64, notes []Note, plan []Group) (uint64, error) {
	if c == nil || len(notes) == 0 || len(notes) > MaxNotes || len(plan) == 0 || len(plan) > MaxRooms {
		return 0, ErrPlan
	}
	remaining := make(map[string]Note, len(notes))
	for _, n := range notes {
		if !noteID.MatchString(n.ID) {
			return 0, ErrPlan
		}
		remaining[n.ID] = n
	}
	if len(remaining) != len(notes) {
		return 0, ErrPlan
	}

	rooms := make([]Room, 0, len(plan))
	for _, g := range plan {
		if !roomName.MatchString(g.Name) || len(g.IDs) == 0 || len(g.IDs) > len(remaining) {
			return 0, ErrPlan
		}
		r := Room{Name: g.Name, Notes: make([]Note, 0, len(g.IDs))}
		for _, id := range g.IDs {
			if len(id) > 128 {
				return 0, ErrPlan
			}
			n, ok := remaining[id]
			if !ok {
				return 0, ErrPlan
			}
			r.Notes = append(r.Notes, n)
			delete(remaining, id)
		}
		rooms = append(rooms, r)
	}
	if len(remaining) != 0 {
		return 0, ErrPlan
	}
	raw, err := encode(rooms)
	if err != nil {
		return 0, ErrPlan
	}
	return c.Publish(scope, expected, raw)
}

// encode validates and sorts its private input. The order is part of the
// format and each source ID occurs exactly once.
func encode(rooms []Room) ([]byte, error) {
	if len(rooms) == 0 || len(rooms) > MaxRooms {
		return nil, ErrCatalog
	}
	seen := make(map[string]bool)
	names := make(map[string]bool)
	size := 0
	for _, r := range rooms {
		if !roomName.MatchString(r.Name) || names[r.Name] ||
			len(r.Notes) == 0 || len(r.Notes) > MaxNotes-len(seen) {
			return nil, ErrCatalog
		}
		names[r.Name] = true
		for _, n := range r.Notes {
			if !noteID.MatchString(n.ID) || seen[n.ID] ||
				len(n.Text) > MaxNoteBytes || !utf8.ValidString(n.Text) || strings.TrimSpace(n.Text) == "" {
				return nil, ErrCatalog
			}
			seen[n.ID] = true
			size += len(n.ID) + len(n.Text)
			if size > MaxCatalogBytes {
				return nil, ErrCatalog
			}
		}
		slices.SortFunc(r.Notes, func(a, b Note) int { return cmp.Compare(a.ID, b.ID) })
	}
	slices.SortFunc(rooms, func(a, b Room) int { return cmp.Compare(a.Name, b.Name) })
	data, err := json.Marshal(document{Schema: schema, Rooms: rooms})
	if err != nil || len(data) > MaxCatalogBytes {
		return nil, ErrCatalog
	}
	return data, nil
}

// Open returns a private copy of the pinned catalog and its scope version.
// A canonical byte comparison also rejects unknown and duplicate JSON keys.
func Open(v engine.View, scope string) ([]Room, uint64, error) {
	raw, version, err := v.Read(scope)
	if err != nil {
		return nil, 0, err
	}
	var doc document
	if len(raw) > MaxCatalogBytes || json.Unmarshal(raw, &doc) != nil || doc.Schema != schema {
		return nil, 0, ErrCatalog
	}
	canonical, err := encode(doc.Rooms)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, 0, ErrCatalog
	}
	return doc.Rooms, version, nil
}

// Export creates an independent coordinator containing only the selected
// rooms under the original scope name. The new publication starts at version
// one. Selection must be nonempty, exact and free of duplicates.
func Export(v engine.View, scope string, names ...string) (*engine.Coordinator, error) {
	rooms, _, err := Open(v, scope)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 || len(names) > len(rooms) {
		return nil, ErrSelection
	}
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		if !roomName.MatchString(name) || selected[name] {
			return nil, ErrSelection
		}
		selected[name] = true
	}
	subset := make([]Room, 0, len(names))
	for _, room := range rooms {
		if selected[room.Name] {
			subset = append(subset, room)
		}
	}
	if len(subset) != len(names) {
		return nil, ErrSelection
	}
	raw, err := encode(subset)
	if err != nil {
		return nil, err
	}
	dst := engine.New()
	if _, err := dst.Publish(scope, 0, raw); err != nil {
		return nil, err
	}
	return dst, nil
}
