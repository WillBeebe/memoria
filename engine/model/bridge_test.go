package model

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/WillBeebe/memoria/engine/catalog"
)

func TestBridgeSupport(t *testing.T) {
	notes := []catalog.Note{{ID: "a", Text: "Tim chose East Hill."}, {ID: "b", Text: "East Hill opens Friday."}}
	g := Generate(func(_ context.Context, r Request) (string, error) {
		if !json.Valid(r.Schema) {
			t.Fatal("invalid schema")
		}
		return `{"link":"East Hill","answer":"Friday","sources":["b","a"]}`, nil
	})
	b, err := g.Connect(context.Background(), "When does Tim's choice open?", notes)
	if err != nil {
		t.Fatal(err)
	}
	if a := b.Supported(notes); a.Text != "Friday" || !slices.Equal(a.Sources, []string{"b", "a"}) {
		t.Fatal(a)
	}
	for _, p := range []Bridge{
		{"Tim", "Friday", []string{"a", "b"}},
		{"East Hill", "Monday", []string{"a", "b"}},
		{"East Hill", "Friday", []string{"a", "a"}},
		{"East Hill", "Friday", []string{"b", ""}},
		{"East Hill", "Friday", []string{"b"}},
		{"", "Friday", []string{"a", "b"}},
		{"", "Friday", nil},
	} {
		if a := p.Supported(notes); a.Text != "" {
			t.Fatal(p, a)
		}
	}
	if a := (Bridge{"", "Friday", []string{"b"}}).Supported(notes); a.Text != "Friday" {
		t.Fatal(a)
	}
}
