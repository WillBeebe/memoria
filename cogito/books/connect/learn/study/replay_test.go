package study

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/learn"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
	"github.com/WillBeebe/memoria/engine"
)

func recorded(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile("learn/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func compareJSON(t *testing.T, file string, value any) {
	t.Helper()
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(b, '\n'), recorded(t, file)) {
		t.Fatalf("did not reproduce %s", file)
	}
}

func TestPracticeAndHandoff(t *testing.T) {
	t.Chdir("../..")
	practice, err := Prepare()
	if err != nil {
		t.Fatal(err)
	}
	routes, err := learn.ReadRoutes(bytes.NewReader(recorded(t, "practice-routes.json")), practice.Queries)
	if err != nil {
		t.Fatal(err)
	}
	h, c, err := practice.Fit(routes)
	if err != nil {
		t.Fatal(err)
	}
	compareJSON(t, "training.json", h)
	var full, reader bytes.Buffer
	if err := c.Save(&full); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(full.Bytes(), recorded(t, "books.memoria")) {
		t.Fatal("changed frozen memory")
	}
	view, err := c.View(learn.Vocabulary, learn.Trust)
	if err != nil {
		t.Fatal(err)
	}
	if err := view.Save(&reader); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(reader.Bytes(), recorded(t, "reader.memoria")) {
		t.Fatal("changed reader handoff")
	}
	fresh, err := engine.Load(&reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := learn.Compare(fresh); !errors.Is(err, engine.ErrMissing) {
		t.Fatal("reader retained control state", err)
	}
	limited, err := fresh.View(learn.Vocabulary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := learn.Open(limited); !errors.Is(err, engine.ErrDenied) {
		t.Fatal("reader accepted incomplete grant", err)
	}

	_, testBooks, err := ReadTest(practice)
	if err != nil {
		t.Fatal(err)
	}
	for id := range testBooks {
		if practice.Allowed(id) {
			t.Fatalf("book %d entered calibration", id)
		}
		routes["injected"] = shelf.Pair{Rival: shelf.Hit{Book: id}}
		if _, _, err := practice.Fit(routes); err == nil {
			t.Fatalf("accepted a held-out rival from %d", id)
		}
	}
}

func TestQuestionOnlyReplay(t *testing.T) {
	t.Chdir("../..")
	r, err := Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Rows) != 30*len(learn.Modes) {
		t.Fatal("missing outcomes")
	}
	state, err := engine.Load(bytes.NewReader(recorded(t, "reader.memoria")))
	if err != nil {
		t.Fatal(err)
	}
	v, err := state.View(learn.Vocabulary, learn.Trust)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := learn.Open(v)
	if err != nil {
		t.Fatal(err)
	}
	plans, err := ask.Read(bytes.NewReader(recorded(t, "plans.jsonl")))
	if err != nil {
		t.Fatal(err)
	}
	var routes learn.Routes
	if err := json.Unmarshal(recorded(t, "routes.json"), &routes); err != nil {
		t.Fatal(err)
	}
	unfiltered := map[string]Row{}
	for _, row := range r.Rows {
		switch row.Mode {
		case "learned":
			unfiltered[row.ID] = row
		case "trusted":
			before := unfiltered[row.ID]
			if row.Proposed != before.Proposed || !reflect.DeepEqual(row.Evidence, before.Evidence) || !row.Withheld && before.Withheld {
				t.Fatalf("%s: confidence rule changed a candidate", row.ID)
			}
			// Recompute with only the question's two search variants.
			plan := plans[trial.Hash(row.Question)]
			result, err := reader.Ask(plan.Reply, func(batch learn.Batch) (learn.Routes, error) {
				subset := learn.Routes{}
				for q := range batch {
					subset[q] = routes[q]
				}
				return subset, nil
			})
			if err != nil || result.Withheld != row.Withheld || result.Signals != row.Signals {
				t.Fatalf("%s: fresh reader disagrees (%v)", row.ID, err)
			}
			if result.Withheld {
				if result.Text != "" || result.Subject != "" || result.Evidence != nil {
					t.Fatalf("%s: leaked a withheld candidate", row.ID)
				}
			} else if result.Text != row.Answer || len(result.Evidence) != len(row.Queries) {
				t.Fatalf("%s: answer or evidence mismatch", row.ID)
			}
			missing, err := reader.Decide(plan, nil)
			if err != nil || !missing.Withheld {
				t.Fatalf("%s: empty evidence must withhold (%v)", row.ID, err)
			}
		}
	}
	r.Rows, r.Mappings = nil, nil
	compareJSON(t, "results.json", r)
}

// This is a post-study control. The original counts comparison disabled
// writer suggestions for retrieval. Here we also refit trust without them.
func TestPassageOnlyCalibration(t *testing.T) {
	t.Chdir("../..")
	p, err := PrepareCounts()
	if err != nil {
		t.Fatal(err)
	}
	var practice, extra learn.Routes
	if err := trial.Load("learn/practice-routes.json", &practice); err != nil {
		t.Fatal(err)
	}
	if err := trial.Load("learn/extra-routes.json", &extra); err != nil {
		t.Fatal(err)
	}
	for q, pair := range extra {
		if _, cached := practice[q]; cached || !p.Queries[q] {
			t.Fatalf("unexpected extra search %q", q)
		}
		practice[q] = pair
	}
	h, _, err := p.Fit(practice)
	if err != nil {
		t.Fatal(err)
	}
	if h.Verified != 0 {
		t.Fatal("writer advice leaked into calibration")
	}
	t.Logf("Without writer suggestions, %s at %d accepted %d/%d in practice, %d correct", h.Model.Feature, h.Model.Threshold, h.Model.Accepted, h.Model.Samples, h.Model.Correct)
	r, err := Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if h.Model.Feature != r.Model.Feature || h.Model.Threshold != r.Model.Threshold {
		t.Fatal("different trust rules")
	}
	var test learn.Routes
	if err := trial.Load("learn/routes.json", &test); err != nil {
		t.Fatal(err)
	}
	reader := learn.Reader{Terms: h.Terms, Model: h.Model}
	for _, row := range r.Rows {
		if row.Mode != "trusted" {
			continue
		}
		decision, err := reader.Decide(trial.Receipt{Hash: trial.Hash(row.Question), Reply: row.Reply}, test)
		if err != nil || decision.Withheld != row.Withheld || !row.Withheld && decision.Proposal.Decision.String() != row.Answer {
			t.Errorf("%s: removing writer advice changed a released answer (%v)", row.ID, err)
		}
	}
}
