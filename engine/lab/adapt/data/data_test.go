package data_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

type note struct{ ID, Text string }
type query struct {
	Question, Answer string
	Sources          []string
}

func read[T any](t *testing.T, path, digest string) T {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != digest {
		t.Errorf("%s changed since the panel was frozen", path)
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func norm(s string) string {
	return " " + strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ") + " "
}

// A word sequence present in both supporting records but absent from the
// question is a necessary check for the intended entity joins. The assignment
// of a given fact to that entity was checked separately by hand.
func sharesBridge(a, b, q string, index map[string]string) bool {
	tokens := strings.Fields(norm(a))
	for i := range len(tokens) - 1 {
		pair := " " + tokens[i] + " " + tokens[i+1] + " "
		if strings.Contains(norm(b), pair) && !strings.Contains(norm(q), pair) {
			return true
		}
	}
	for _, s := range tokens {
		word := " " + s + " "
		if len(s) < 5 || !strings.Contains(norm(b), word) || strings.Contains(norm(q), word) {
			continue
		}
		occurrences := 0
		for _, text := range index {
			if strings.Contains(norm(text), word) {
				occurrences++
			}
		}
		if occurrences == 2 {
			return true
		}
	}
	return false
}

func TestFrozenPanels(t *testing.T) {
	notes := read[[]note](t, "notes.json", "0a90bbd44e7491b5476ea05c94f58a46fc117321882602086213c5760d31e519")
	practice := read[[][]query](t, "practice.json", "2022e7752eedaaf22288bd2ec1f7c78ab0eee5ed70529099992325060587d92e")
	probes := read[[][]query](t, "probes.json", "ae06b5bc3f04739835fd91892606dd769e8964bd06e6091fba8881559a083c8d")
	if len(notes) != 168 || len(practice) != 4 || len(probes) != 5 {
		t.Fatal("unexpected sizes")
	}
	pattern := regexp.MustCompile("^n[0-9]{3}$")
	seenTexts, seenQuestions, seenAnswers := map[string]bool{}, map[string]bool{}, map[string]bool{}
	index := map[string]string{}
	for _, n := range notes {
		if !pattern.MatchString(n.ID) || index[n.ID] != "" || seenTexts[n.Text] || strings.TrimSpace(n.Text) == "" {
			t.Fatalf("invalid note %q", n.ID)
		}
		index[n.ID] = n.Text
		seenTexts[n.Text] = true
	}
	owner := map[string]int{}
	usedAnchors := map[string]bool{}
	for p, batch := range append(practice, probes...) {
		var counts [3]int
		for j, q := range batch {
			if q.Sources == nil || len(q.Sources) > 2 || (len(q.Sources) == 0) != (q.Answer == "") || !strings.HasSuffix(q.Question, "?") || seenQuestions[norm(q.Question)] {
				t.Fatalf("bad or repeated query %d/%d", p, j)
			}
			counts[len(q.Sources)]++
			seenQuestions[norm(q.Question)] = true
			if len(q.Sources) == 0 {
				continue
			}
			if seenAnswers[norm(q.Answer)] || strings.Contains(norm(q.Question), norm(q.Answer)) {
				t.Errorf("repeated or exposed answer %d/%d: %q", p, j, q.Answer)
			}
			seenAnswers[norm(q.Answer)] = true
			for _, id := range q.Sources {
				if index[id] == "" {
					t.Fatalf("unknown ID %q", id)
				}
				if old, seen := owner[id]; seen && old != p {
					t.Errorf("record %q reused between batches %d and %d", id, old, p)
				}
				owner[id] = p
			}
			target := q.Sources[len(q.Sources)-1]
			if !strings.Contains(index[target], q.Answer) {
				t.Errorf("missing target literal %d/%d: %q", p, j, q.Answer)
			}
			if len(q.Sources) == 2 {
				anchor := q.Sources[0]
				if usedAnchors[anchor] || target == anchor || strings.Contains(norm(index[anchor]), norm(q.Answer)) {
					t.Errorf("ambiguous source pair %d/%d", p, j)
				}
				usedAnchors[anchor] = true
				if !sharesBridge(index[anchor], index[target], q.Question, index) {
					t.Errorf("no independent bridge %d/%d: %s, %s", p, j, index[anchor], index[target])
				}
			}
		}
		want := [3]int{0, 2, 12}
		if p >= 4 {
			want = [3]int{2, 3, 8}
		}
		if p == 8 {
			want = [3]int{4, 4, 12}
		}
		if counts != want {
			t.Errorf("batch %d counts %v", p, counts)
		}
	}
	if len(owner) != 168 || len(seenQuestions) != 128 || len(seenAnswers) != 116 {
		t.Fatal("incomplete coverage", len(owner), len(seenQuestions), len(seenAnswers))
	}
}
