// Package organize gathers independent proposals and asks one coordinator
// to partition a whole authorized catalog. Only the host can commit a plan.
package organize

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
)

// An Item is a copy. The only output accepted from an agent is a room
// name per input position. Existing and Proposed are mutually exclusive.
type Item struct {
	catalog.Note
	Existing string `json:"existing,omitempty"`
	Proposed string `json:"proposed,omitempty"`
}
type Agent func(context.Context, []Item) ([]string, error)

type Team struct {
	Writers     []Agent
	Coordinator Agent
}

type Revision struct {
	Version   uint64            `json:"version"`
	Proposals [][]catalog.Group `json:"proposals"`
	Rooms     []catalog.Group   `json:"rooms"`
}

func group(items []Item, names []string) ([]catalog.Group, error) {
	if len(names) != len(items) {
		return nil, catalog.ErrPlan
	}
	byName := map[string][]string{}
	for i, item := range items {
		name := names[i]
		if !catalog.ValidName(name) {
			return nil, catalog.ErrPlan
		}
		byName[name] = append(byName[name], item.ID)
	}
	var groups []catalog.Group
	for name, ids := range byName {
		slices.Sort(ids)
		groups = append(groups, catalog.Group{Name: name, IDs: ids})
	}
	slices.SortFunc(groups, func(a, b catalog.Group) int { return strings.Compare(a.Name, b.Name) })
	return groups, nil
}

// Ingest proposes a revision without holding publication locks while
// agents work. An error, cancellation before commit, or stale version
// leaves the publisher unchanged. Caller authorizes scope and input.
func (t Team) Ingest(ctx context.Context, c *engine.Coordinator, scope string, expected uint64, notes []catalog.Note) (Revision, error) {
	var empty Revision
	if c == nil || t.Coordinator == nil || len(t.Writers) == 0 {
		return empty, errors.New("organize: incomplete team")
	}
	for _, w := range t.Writers {
		if w == nil {
			return empty, errors.New("organize: nil writer")
		}
	}
	view, err := c.View(scope)
	if err != nil {
		return empty, err
	}
	prior, version, err := catalog.Open(view, scope)
	if err != nil && !errors.Is(err, engine.ErrMissing) {
		return empty, err
	}
	if version != expected {
		return empty, engine.ErrStale
	}
	var items []Item
	var all []catalog.Note
	for _, room := range prior {
		for _, n := range room.Notes {
			all = append(all, n)
			items = append(items, Item{Note: n, Existing: room.Name})
		}
	}
	if len(notes) == 0 {
		return empty, catalog.ErrPlan
	}
	all = append(all, notes...)
	if err := catalog.Validate(all); err != nil {
		return empty, err
	}

	// A writer receives just its new observations. No writer has a handle
	// to the other inboxes or to the coordinator's stored catalog.
	bins := make([][]Item, min(len(notes), len(t.Writers)))
	for i, n := range notes {
		bins[i%len(bins)] = append(bins[i%len(bins)], Item{Note: n})
	}
	inboxes := engine.New()
	tasks := make([]engine.Task, len(bins))
	for i, bin := range bins {
		key := fmt.Sprintf("writer/%d", i)
		data, err := json.Marshal(bin)
		if err != nil {
			return empty, err
		}
		if _, err := inboxes.Publish(key, 0, data); err != nil {
			return empty, err
		}
		v, err := inboxes.View(key)
		if err != nil {
			return empty, err
		}
		writer := t.Writers[i]
		tasks[i] = engine.Task{ID: key, View: v, Work: func(ctx context.Context, v engine.View) ([]byte, error) {
			data, _, err := v.Read(key)
			if err != nil {
				return nil, err
			}
			var batch []Item
			if err := json.Unmarshal(data, &batch); err != nil {
				return nil, err
			}
			labels, err := writer(ctx, batch)
			if err != nil {
				return nil, err
			}
			groups, err := group(bin, labels)
			if err != nil {
				return nil, err
			}
			return json.Marshal(groups)
		}}
	}
	answers, err := engine.Run(ctx, tasks)
	if err != nil {
		return empty, err
	}
	rev := Revision{Proposals: make([][]catalog.Group, len(answers))}
	proposed := map[string]string{}
	for i, data := range answers {
		if err := json.Unmarshal(data, &rev.Proposals[i]); err != nil {
			return empty, err
		}
		for _, g := range rev.Proposals[i] {
			for _, id := range g.IDs {
				proposed[id] = g.Name
			}
		}
	}
	for _, n := range notes {
		items = append(items, Item{Note: n, Proposed: proposed[n.ID]})
	}
	labels, err := t.Coordinator(ctx, slices.Clone(items))
	if err != nil {
		return empty, err
	}
	rev.Rooms, err = group(items, labels)
	if err != nil {
		return empty, err
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	rev.Version, err = catalog.Publish(c, scope, expected, all, rev.Rooms)
	if err != nil {
		return empty, err
	}
	return rev, nil
}
