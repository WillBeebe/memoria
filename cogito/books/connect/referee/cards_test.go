package referee

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func TestCardWriterPartitions(t *testing.T) {
	t.Chdir("..")
	cs, groups, err := excerpts()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for i, g := range groups {
		for _, e := range g {
			if e.Book%shelf.Writers != i || seen[e.Book] {
				t.Fatalf("misplaced or duplicate book %d for writer %d", e.Book, i)
			}
			seen[e.Book] = true
		}
		for _, hint := range []bool{false, true} {
			requests, err := WriterRequests(i, hint)
			if err != nil || len(requests) != len(g) {
				t.Fatalf("writer %d received %d requests for %d books: %v", i, len(requests), len(g), err)
			}
			for k, req := range requests {
				if !strings.Contains(req.Prompt, g[k].Text) {
					t.Fatalf("writer %d missing assigned book %d", i, g[k].Book)
				}
				for _, c := range cs {
					if strings.Contains(req.Prompt, c.Ask) {
						t.Fatalf("writer %d received question %s", i, c.ID)
					}
				}
				for _, other := range groups {
					for _, e := range other {
						if e.Book != g[k].Book && strings.Contains(req.Prompt, e.Text) {
							t.Fatalf("book %d leaked into writer input for book %d", e.Book, g[k].Book)
						}
					}
				}
			}
		}
	}
	if len(seen) != 32 {
		t.Errorf("found %d distinct source books, want 32", len(seen))
	}
	for _, i := range []int{-1, shelf.Writers} {
		if _, err := WriterRequests(i, true); err == nil {
			t.Errorf("accepted invalid writer %d", i)
		}
	}
}

func TestCardReplay(t *testing.T) {
	t.Chdir("..")
	stats, rows, err := ReplayCards()
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(stats, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("cards/results.json")
	if err != nil {
		t.Fatal(err)
	}
	if trial.Hash(string(got)+"\n") != trial.Hash(string(want)) {
		t.Fatal("replay SHA-256 differs from cards/results.json")
	}
	requests, err := CardRequests()
	if err != nil {
		t.Fatal(err)
	}
	replies, err := receipts("cards/reader.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range requests {
		key := trial.Hash(req.Prompt)
		if _, ok := replies[key]; !ok {
			t.Fatalf("unknown or repeated reader request %s", key)
		}
		delete(replies, key)
	}
	if len(replies) != 0 {
		t.Fatal("reader skipped a recorded request")
	}

	cs, _, err := excerpts()
	if err != nil {
		t.Fatal(err)
	}
	type control struct{ id, mode string }
	expected := map[control]int{}
	for _, c := range cs {
		expected[control{c.ID, "omit_link"}] = c.Source.Book % shelf.Writers
		expected[control{c.ID, "omit_target"}] = c.Options[c.Correct[0]-'A'].Book % shelf.Writers
	}
	if len(expected) != 16 {
		t.Fatalf("expected 16 distinct writer omissions, got %d", len(expected))
	}
	for _, r := range rows {
		if r.Mode != "omit_link" && r.Mode != "omit_target" {
			continue
		}
		key := control{r.ID, r.Mode}
		owner, ok := expected[key]
		if !ok || r.Excluded != owner {
			t.Fatalf("unexpected exclusion %+v for writer %d", key, r.Excluded)
		}
		delete(expected, key)
		if !r.Abstained || r.Joint || r.Grounded || r.Stored || len(r.Books) != 0 || r.Prompt != "" || r.Reply != "" || r.Tokens != 0 {
			t.Errorf("missing writer should stop before reader inference: %+v", r)
		}
	}
	if len(expected) != 0 {
		t.Errorf("missing writer exclusions: %v", expected)
	}
}
