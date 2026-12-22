package organize

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
)

func constant(name string) Agent {
	return func(ctx context.Context, b []Item) ([]string, error) {
		return slices.Repeat([]string{name}, len(b)), nil
	}
}

func TestScopedIncrementalReorganization(t *testing.T) {
	ctx := t.Context()
	c := engine.New()
	if _, err := c.Publish("private", 0, []byte("outside grant")); err != nil {
		t.Fatal(err)
	}
	notes := []catalog.Note{{ID: "n1", Text: "First"}, {ID: "n2", Text: "Second"}, {ID: "n3", Text: "Third"}}
	writer := func(ids ...string) Agent {
		return func(ctx context.Context, b []Item) ([]string, error) {
			if len(b) != len(ids) {
				return nil, errors.New("wrong writer batch")
			}
			for i, id := range ids {
				if b[i].ID != id || b[i].Existing != "" || b[i].Proposed != "" {
					return nil, errors.New("wrong observation")
				}
				b[i].ID = "fake"
			}
			return constant("proposed")(ctx, b)
		}
	}
	team := Team{Writers: []Agent{writer("n1", "n3"), writer("n2")}, Coordinator: func(ctx context.Context, b []Item) ([]string, error) {
		if len(b) != 3 || b[0].Proposed != "proposed" || b[0].ID != "n1" {
			t.Fatal("wrong proposals")
		}
		b[0].Text = "fabricated"
		return []string{"room-a", "room-b", "room-b"}, nil
	}}
	r, err := team.Ingest(ctx, c, "shared", 0, notes)
	if err != nil || r.Version != 1 || len(r.Proposals) != 2 {
		t.Fatal(r, err)
	}
	pinned, _ := c.View("shared")
	team.Writers = []Agent{writer("n4")}
	team.Coordinator = func(ctx context.Context, b []Item) ([]string, error) {
		if len(b) != 4 || b[0].Existing != "room-a" || b[0].Text != "First" || b[3].Proposed != "proposed" {
			t.Fatal("missing prior")
		}
		return constant("combined")(ctx, b)
	}
	r, err = team.Ingest(ctx, c, "shared", 1, []catalog.Note{{ID: "n4", Text: "Fourth"}})
	if err != nil || r.Version != 2 || len(r.Rooms) != 1 || len(r.Rooms[0].IDs) != 4 {
		t.Fatal(r, err)
	}
	rooms, v, err := catalog.Open(pinned, "shared")
	if err != nil || v != 1 || len(rooms) != 2 || rooms[0].Notes[0] != notes[0] {
		t.Fatal(rooms, err)
	}
	if _, _, err := pinned.Read("private"); !errors.Is(err, engine.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := team.Ingest(ctx, c, "shared", 1, notes); !errors.Is(err, engine.ErrStale) {
		t.Fatal(err)
	}
	if _, err := team.Ingest(ctx, c, "shared", 2, notes); !errors.Is(err, catalog.ErrPlan) {
		t.Fatal(err)
	}
}

func TestRejectInvalidOrStaleBatch(t *testing.T) {
	notes := []catalog.Note{{ID: "one", Text: "Text"}}
	failed := func(context.Context, []Item) ([]string, error) { return nil, errors.New("failed") }
	short := func(context.Context, []Item) ([]string, error) { return nil, nil }
	for _, agent := range []Agent{nil, failed, short, constant("wrong/scope")} {
		for _, team := range []Team{{[]Agent{agent}, constant("good")}, {[]Agent{constant("good")}, agent}} {
			c := engine.New()
			if _, err := team.Ingest(t.Context(), c, "team", 0, notes); err == nil {
				t.Fatal("bad batch accepted")
			}
			v, _ := c.View("team")
			if _, _, err := v.Read("team"); !errors.Is(err, engine.ErrMissing) {
				t.Fatal("bad batch published")
			}
		}
	}
	c := engine.New()
	team := Team{[]Agent{constant("draft")}, func(ctx context.Context, b []Item) ([]string, error) {
		_, err := c.Publish("team", 0, []byte("concurrent publication"))
		return []string{"good"}, err
	}}
	if _, err := team.Ingest(t.Context(), c, "team", 0, notes); !errors.Is(err, engine.ErrStale) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	team.Coordinator = func(ctx context.Context, b []Item) ([]string, error) { cancel(); return []string{"approved"}, nil }
	if _, err := team.Ingest(ctx, engine.New(), "team", 0, notes); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
