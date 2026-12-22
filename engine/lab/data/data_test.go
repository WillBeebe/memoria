package data_test

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

func read(t *testing.T, path string, out any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
}

func TestPanel(t *testing.T) {
	var notes []struct{ ID, Text string }
	read(t, "notes.json", &notes)
	byID := map[string]string{}
	id := regexp.MustCompile(`^n[0-9]{2}$`)
	for _, n := range notes {
		if !id.MatchString(n.ID) || byID[n.ID] != "" || n.Text == "" || len(n.Text) > 180 {
			t.Fatalf("invalid or duplicated note %q", n.ID)
		}
		byID[n.ID] = n.Text
	}
	if len(byID) != 54 {
		t.Fatal("wrong note count")
	}
	checkBooks(t, byID)

	var questions []struct {
		Question, Answer string
		Sources          []string
	}
	read(t, "questions.json", &questions)
	counts := [3]int{}
	seen := map[string]bool{}
	for i, q := range questions {
		if seen[q.Question] || q.Question == "" || len(q.Sources) > 2 || q.Sources == nil ||
			(len(q.Sources) == 0) != (q.Answer == "") {
			t.Fatalf("invalid question %d", i+1)
		}
		seen[q.Question] = true
		counts[len(q.Sources)]++
		matched := 0
		for j, ref := range q.Sources {
			if byID[ref] == "" || (j > 0 && ref == q.Sources[0]) {
				t.Fatalf("invalid source on question %d", i+1)
			}
			if strings.Contains(byID[ref], q.Answer) {
				matched++
			}
		}
		if q.Answer != "" && matched != 1 {
			t.Fatalf("question %d has %d literal answer matches among its sources", i+1, matched)
		}
	}
	if counts != [3]int{6, 20, 10} {
		t.Fatalf("unexpected counts %v", counts)
	}
}

func checkBooks(t *testing.T, notes map[string]string) {
	t.Helper()
	var panel []struct {
		Parts []struct {
			Book  int
			Quote string
		}
	}
	read(t, "../../../cogito/books/connect/learn/test.json", &panel)
	normalize := func(s string) string {
		parts := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		return strings.Join(parts, " ")
	}
	quotes := map[int]string{}
	for _, q := range panel {
		for _, p := range q.Parts {
			quotes[p.Book] = normalize(p.Quote)
		}
	}
	books := map[string]int{
		"n01": 6775, "n05": 7817, "n06": 4712, "n12": 9100, "n15": 6826, "n18": 3919,
		"n22": 8943, "n26": 8144, "n29": 5372, "n30": 9151, "n36": 6764, "n38": 4184,
		"n41": 6561, "n43": 8249, "n44": 7472, "n46": 5300, "n47": 7461, "n54": 8134,
	}
	for id, book := range books {
		if quotes[book] == "" || normalize(notes[id]) != quotes[book] {
			t.Fatalf("note %s differs from book %d", id, book)
		}
	}
}
