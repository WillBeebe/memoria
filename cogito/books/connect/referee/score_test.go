package referee

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func TestOfflineReplay(t *testing.T) {
	t.Chdir("..")
	check := func(name string, got any) {
		t.Helper()
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(append(data, '\n'), want) {
			t.Errorf("replaying recorded prompts changed %s", name)
		}
	}
	main, rows, err := Replay()
	if err != nil {
		t.Fatal(err)
	}
	// Three controls and fifteen budgets per question, plus one omission per book.
	if main.Cases != 24 || main.Parts != 56 || len(rows) != 24*(3+15)+56 {
		t.Fatalf("got %d questions, %d sources and %d trials", main.Cases, main.Parts, len(rows))
	}
	check("results.json", main)
	cases, err := FollowCases()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if c.ID == "" || seen[c.ID] {
			t.Fatalf("missing or repeated question ID %q", c.ID)
		}
		seen[c.ID] = true
	}
	if len(cases) != main.Cases+12 || len(Queries(cases)) != main.Parts+24 {
		t.Fatal("expected 12 additional questions on 24 distinct new books")
	}
	follow, err := ReplayFollow()
	if err != nil {
		t.Fatal(err)
	}
	check("follow.json", follow)
	controls, err := ReplayControls()
	if err != nil {
		t.Fatal(err)
	}
	if controls.Omit.N != main.Parts || controls.Omit.Grounded != 0 {
		t.Errorf("expected a missing source for each intervention, got %+v", controls.Omit)
	}
	check("controls.json", controls)
}

func TestScoreRequiresEveryValueAndTheWinner(t *testing.T) {
	j := Job{Prompt: "Which came first?", Expected: []int{12, 10, 11}, Winner: "B", Locations: 3}
	for _, tc := range []struct {
		reply               string
		win, joint, abstain bool
	}{
		{`{"winner":"B","A":12,"B":10,"C":11}`, true, true, false},
		{`{"winner":"A","A":12,"B":10,"C":11}`, false, false, false},
		{`{"winner":"B","A":12,"B":10,"C":12}`, true, false, false},
		{`{"winner":"B","A":12,"B":10}`, true, false, false},
		{`{"winner":"?","A":12,"B":10,"C":0}`, false, false, true},
		{`{"winner":`, false, false, false},
	} {
		r := trial.Receipt{Hash: trial.Hash(j.Prompt), Reply: tc.reply}
		got, err := Score(j, r)
		if err != nil {
			t.Fatal(err)
		}
		if got.Win != tc.win || got.Joint != tc.joint || got.Grounded != tc.joint || got.Abstain != tc.abstain {
			t.Errorf("unexpected score for %s: %+v", tc.reply, got)
		}
		r.Hash = trial.Hash("Which came last?")
		if _, err := Score(j, r); err == nil {
			t.Fatal("accepted a receipt from a different question")
		}
	}
}

func TestSameNumberFromWrongLocation(t *testing.T) {
	c := Case{ID: "private-id", Ask: "Which was later, oak or pine?", Rule: "max", Parts: []Part{
		{Book: 501, Clue: "unseen oak clue", Value: 1837, Quote: "oak 1837"},
		{Book: 502, Clue: "unseen pine clue", Value: 1741, Quote: "pine 1741"},
	}}
	a := shelf.Hit{Book: 501, Word: 10, Text: "1837"}
	b := shelf.Hit{Book: 502, Word: 20, Text: "1741"}
	ev := []Evidence{{Oracle: a}, {Oracle: b}}
	routes := []shelf.Result{{Named: a, Global: a}, {Named: b, Global: b}}
	routes[0].Named.Word++
	routes[1].Global.Book++
	jobs, err := Jobs([]Case{c}, ev, routes)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		for _, private := range []string{c.ID, "501", "502", "503", "unseen", c.Rule} {
			if strings.Contains(j.Prompt, private) {
				t.Fatalf("private field %q in prompt %q", private, j.Prompt)
			}
		}
		switch j.Mode {
		case "prior":
			if strings.Contains(j.Prompt, "1837") || strings.Contains(j.Prompt, "1741") || j.Words != 0 {
				t.Errorf("prior included evidence: %+v", j)
			}
		case "swap":
			if j.Winner != "B" || !slices.Equal(j.Expected, []int{1741, 1837}) || !slices.Equal(j.Texts, []string{"1741", "1837"}) {
				t.Errorf("swap did not change both evidence and answer: %+v", j)
			}
		case "named", "global", "oracle":
			got, err := Score(j, trial.Receipt{Hash: trial.Hash(j.Prompt), Reply: `{"winner":"A","A":1837,"B":1741}`})
			if err != nil {
				t.Fatal(err)
			}
			if !got.Joint || got.Grounded != (j.Mode == "oracle") {
				t.Errorf("unexpected location credit: %+v", got)
			}
		}
	}
	// A single writer cannot supply both sides of a comparison.
	c.Parts[1].Book = c.Parts[0].Book + shelf.Writers
	ev[1].Oracle.Book = c.Parts[1].Book
	if _, err := Jobs([]Case{c}, ev, routes); err == nil {
		t.Fatal("accepted two books from the same writer")
	}
}
