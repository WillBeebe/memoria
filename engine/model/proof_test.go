package model

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model/internal/proof"
)

func proofNotes() []catalog.Note {
	return []catalog.Note{
		{ID: "x", Text: "The garden club elected Ada."},
		{ID: "y", Text: "Ada planted lavender."},
	}
}

func TestProofPolicy(t *testing.T) {
	b, err := os.ReadFile("proof.fari")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != proof.SourceSHA256 {
		t.Fatal("regenerate proof policy")
	}
	for n := range 32 {
		first, hasSecond, second, distinct, literal := n&1 != 0, n&2 != 0, n&4 != 0, n&8 != 0, n&16 != 0
		got, err := proof.Release(first, hasSecond, second, distinct, literal)
		want := first && literal && (!hasSecond || second && distinct)
		if err != nil || got != want {
			t.Fatalf("decision %d gave %v, %v", n, got, err)
		}
	}
}

func TestSupportedProof(t *testing.T) {
	notes := proofNotes()
	for _, p := range []Proof{
		{}, {"x", "", " "}, {"x", "", "lavender"}, {"x", "y", "Lavender"},
		{"", "", "Ada"}, {"", "y", "lavender"}, {"x", "x", "Ada"},
		{"foreign", "", "Ada"}, {"foreign", "y", "lavender"}, {"x", "foreign", "Ada"},
	} {
		if a := p.Supported(notes); a.Text != "" || a.Sources != nil {
			t.Errorf("released invalid evidence %+v", p)
		}
	}
	for _, tt := range []struct {
		p   Proof
		ids []string
	}{
		{Proof{"y", "", "lavender"}, []string{"y"}},
		{Proof{"x", "y", "lavender"}, []string{"x", "y"}},
		{Proof{"y", "x", "lavender"}, []string{"y", "x"}},
	} {
		a := tt.p.Supported(notes)
		if a.Text != tt.p.Text || !slices.Equal(a.Sources, tt.ids) {
			t.Errorf("unexpected answer %+v", a)
		}
	}
	for _, bad := range [][]catalog.Note{
		nil, {notes[0], notes[0]}, {{Text: "Ada"}}, {notes[0], notes[1], {ID: "z", Text: "Ada"}},
	} {
		if a := (Proof{"x", "", "Ada"}).Supported(bad); a.Text != "" || len(a.Sources) > 0 {
			t.Fatal("invalid input accepted")
		}
	}
}

func TestProveUsesOneOrderedCall(t *testing.T) {
	question := "What did the elected person plant?"
	notes := proofNotes()
	for count := 0; count <= 2; count++ {
		calls := 0
		gen := Generate(func(_ context.Context, req Request) (string, error) {
			calls++
			prompt, body, ok := strings.Cut(req.Prompt, "\n")
			if !ok || prompt != proofPrompt {
				t.Fatal("unexpected instruction")
			}
			want, _ := json.Marshal(object{"question": question, "notes": notes[:count]})
			if body != string(want) {
				t.Fatal("unexpected context", body)
			}
			var schema struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
				Required   []string `json:"required"`
				Additional *bool    `json:"additionalProperties"`
			}
			if err := json.Unmarshal(req.Schema, &schema); err != nil {
				t.Fatal(err)
			}
			order := []string{"first", "second", "answer"}
			if len(schema.Properties) != 3 || !slices.Equal(schema.Required, order) || schema.Additional == nil || *schema.Additional {
				t.Fatal("wrong proof shape")
			}
			prev := -1
			for _, name := range order {
				pos := strings.Index(string(req.Schema), `"`+name+`":`)
				if pos <= prev {
					t.Fatal("citation slots must come first")
				}
				prev = pos
			}
			expected := []string{}
			for _, n := range notes[:count] {
				expected = append(expected, n.ID)
			}
			expected = append(expected, "")
			for _, name := range order[:2] {
				if !slices.Equal(schema.Properties[name].Enum, expected) {
					t.Fatal("unexpected citation choices")
				}
			}
			if count < 2 {
				return `{"first":"","second":"","answer":""}`, nil
			}
			return `{"first":"x","second":"y","answer":"lavender"}`, nil
		})
		p, err := gen.Prove(t.Context(), question, notes[:count])
		if err != nil || calls != 1 {
			t.Fatal(err, calls)
		}
		if count == 2 && p != (Proof{"x", "y", "lavender"}) || count < 2 && p != (Proof{}) {
			t.Fatal(p)
		}
	}
}

func TestProofCollectorErrors(t *testing.T) {
	gen := Generate(func(context.Context, Request) (string, error) { return "bad JSON", nil })
	if p, err := gen.Prove(t.Context(), "?", nil); err == nil || p != (Proof{}) {
		t.Fatal("invalid JSON accepted")
	}
	gen = func(context.Context, Request) (string, error) {
		t.Fatal("invalid evidence reached a model")
		return "", nil
	}
	bad := append(proofNotes(), catalog.Note{ID: "z", Text: "extra"})
	if _, err := gen.Prove(t.Context(), "?", bad); err == nil {
		t.Fatal("accepted three notes")
	}
}
