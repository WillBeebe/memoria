package study

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask/planner"
)

func TestFrozenRuns(t *testing.T) {
	t.Chdir("../..")
	type key struct{ model, panel, id, budget string }
	originals := map[key]Row{}
	trials := 0
	for _, run := range Runs {
		s, rows, err := run.Replay()
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(run.Prefix() + "results.json")
		if err != nil || !bytes.Equal(want, append(got, '\n')) {
			t.Fatalf("changed summary for %s %v", run.Prefix(), err)
		}
		for _, g := range s.Panels {
			if g.CrossedCorrect != 0 || g.Removed != g.Blocked || g.Grounded > g.Correct || g.Correct > g.Plan {
				t.Fatalf("control failure %+v", g)
			}
		}
		for _, j := range rows {
			if j.Budget == "reference" {
				continue
			}
			if j.Budget == "bare" || j.Budget == "fields" || j.Budget == "alias_fields" {
				if j.Prompt != j.Question {
					t.Fatal("added content to question-only run")
				}
			}
			k := key{j.Model, j.Panel, j.ID, strings.TrimPrefix(j.Budget, "alias_")}
			if run.Aliases {
				r, ok := originals[k]
				if !ok || r.Prompt != j.Prompt || r.Reply != j.Reply || r.Generated != j.Generated || r.Tokens != j.Tokens {
					t.Fatal("different planner in alias arm", k)
				}
				continue
			}
			if _, exists := originals[k]; exists {
				t.Fatal("repeated case", k)
			}
			originals[k] = j
			trials++
		}
	}
	if trials != 2*56*7+12*3 {
		t.Fatalf("got %d planner calls", trials)
	}
}

func TestAllValuesAndAddressesRequired(t *testing.T) {
	p := planner.Plan{Operation: "max", Queries: []string{"oak", "elm"}}
	d := ask.Decision{Slot: 1, Values: []int{11, 15}, Sources: []ask.Source{{Book: 1, Word: 3}, {Book: 2, Word: 4}}}
	expected := target{operation: "max", want: ask.Decision{Slot: 1, Values: []int{11, 15}}, sources: []ask.Source{{Book: 1, Word: 3}, {Book: 2, Word: 5}}}
	if r := grade(expected, p, true, d); !r.Correct || r.Grounded {
		t.Fatal("wrong address received credit")
	}
	d.Values[0] = 10
	if grade(expected, p, true, d).Correct {
		t.Fatal("wrong value received credit")
	}
	d.Values[0] = 11
	p.Operation = "min"
	if grade(expected, p, true, d).Correct {
		t.Fatal("wrong operation received credit")
	}
}
