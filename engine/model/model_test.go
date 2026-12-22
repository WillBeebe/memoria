package model

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model/internal/policy"
	"github.com/WillBeebe/memoria/engine/organize"
)

func TestRelease(t *testing.T) {
	b, err := os.ReadFile("release.fari")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != policy.SourceSHA256 {
		t.Fatal("Fari source mismatch")
	}
	notes := []catalog.Note{{ID: "a", Text: "Jo chose Earth"}, {ID: "b", Text: "Earth in 1919"}}
	for _, a := range []Answer{{"1919", []string{"a"}}, {"1919", nil}, {"1919", []string{"b", "c"}}, {"1920", []string{"b"}}, {"1919", []string{"b", "b"}}, {"", []string{"a"}}} {
		if got := a.Supported(notes); got.Text != "" || len(got.Sources) != 0 {
			t.Fatal(got)
		}
	}
	a := Answer{"1919", []string{"a", "b"}}
	if got := a.Supported(notes); got.Text != a.Text || !slices.Equal(got.Sources, a.Sources) {
		t.Fatal(got)
	}
}

func TestReaderInputs(t *testing.T) {
	ctx := t.Context()
	names := []string{"one", "two"}
	question := "What did Jo choose?"
	next := func(text string) Generate {
		return func(ctx context.Context, r Request) (string, error) {
			if !strings.Contains(r.Prompt, question) || strings.Contains(r.Prompt, "Earth") {
				t.Fatal("unexpected prompt")
			}
			return text, nil
		}
	}
	if _, err := next(`["foreign"]`).Select(ctx, question, names); err == nil {
		t.Fatal("unknown name")
	}
	rooms, err := next(`["one","one"]`).Select(ctx, question, names)
	if err != nil || len(rooms) != 1 || rooms[0] != "one" {
		t.Fatal(rooms, err)
	}
	a, err := next(`{"answer":""}`).Read(ctx, question, []catalog.Note{{ID: "key", Text: "Earth"}}, true)
	if err != nil || a.Text != "" {
		t.Fatal(a, err)
	}
	bad := Generate(func(context.Context, Request) (string, error) { return `"outside"`, nil })
	if _, err := bad.Place(ctx, organize.Item{}, []Category{{Name: "allowed"}}); err == nil {
		t.Fatal("unrecognized category accepted")
	}
}
