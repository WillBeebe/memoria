package paraphrase_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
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
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != digest {
		t.Fatal("panel changed", path)
	}
	var data T
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&data); err != nil {
		t.Fatal(err)
	}
	return data
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func norm(s string) string { return " " + strings.Join(words(s), " ") + " " }

// The two supporting texts must share a phrase missing from the rewritten
// question. Four entities have single-word names unique to their two notes.
func bridged(src, dst, query string, frequency map[string]int) bool {
	w := words(src)
	for i, t := range w {
		if i > 0 {
			pair := " " + w[i-1] + " " + t + " "
			if strings.Contains(norm(dst), pair) && !strings.Contains(norm(query), pair) {
				return true
			}
		}
		if len(t) >= 5 && frequency[t] == 2 && slices.Contains(words(dst), t) && !slices.Contains(words(query), t) {
			return true
		}
	}
	return false
}

// Describe the surface change without using model outputs. Count distinct
// long words found only in the second source among a question's two notes.
// Restrict to Unicode tokens of at least four letters or digits.
func overlap(src, dst, q string) int {
	seen := map[string]bool{}
	for _, token := range words(q) {
		if len([]rune(token)) >= 4 && slices.Contains(words(dst), token) && !slices.Contains(words(src), token) {
			seen[token] = true
		}
	}
	return len(seen)
}

func TestAlternatePhrasing(t *testing.T) {
	notes := read[[]note](t, "../data/notes.json", "0a90bbd44e7491b5476ea05c94f58a46fc117321882602086213c5760d31e519")
	index := map[string]string{}
	frequency := map[string]int{}
	for _, n := range notes {
		index[n.ID] = n.Text
		unique := map[string]bool{}
		for _, word := range words(n.Text) {
			unique[word] = true
		}
		for word := range unique {
			frequency[word]++
		}
	}
	seen := map[string]bool{}
	originals := map[string]bool{}
	total := 0
	for _, p := range []struct{ name, oldHash, newHash string }{
		{"practice.json", "2022e7752eedaaf22288bd2ec1f7c78ab0eee5ed70529099992325060587d92e", "e97f0869ec89d68a29dda112ad3b5ee9daec16af8bb2c3c96dfad81736d7abcc"},
		{"probes.json", "ae06b5bc3f04739835fd91892606dd769e8964bd06e6091fba8881559a083c8d", "343a099cabef9cb20b6d14900f592332b9b811cc1cb61ed68b703fc490ae48a9"},
	} {
		old := read[[][]query](t, "../data/"+p.name, p.oldHash)
		next := read[[][]query](t, p.name, p.newHash)
		if len(old) != len(next) {
			t.Fatal("changed panel count")
		}
		var before, after, joins int
		for i, batch := range old {
			if len(batch) != len(next[i]) {
				t.Fatal("changed batch count")
			}
			for j, q := range batch {
				key := next[i][j]
				originals[norm(q.Question)] = true
				if !strings.HasSuffix(key.Question, "?") || key.Sources == nil || q.Answer != key.Answer || !slices.Equal(q.Sources, key.Sources) {
					t.Fatalf("%s %d/%d: misalignment", p.name, i, j)
				}
				if seen[norm(key.Question)] || key.Answer != "" && strings.Contains(norm(key.Question), norm(key.Answer)) {
					t.Fatalf("%s %d/%d: duplicate or exposed answer", p.name, i, j)
				}
				seen[norm(key.Question)] = true
				total++
				if len(q.Sources) != 2 {
					continue
				}
				src, dst := index[q.Sources[0]], index[q.Sources[1]]
				if !bridged(src, dst, key.Question, frequency) {
					t.Fatalf("%s %d/%d: exposed entity", p.name, i, j)
				}
				before += overlap(src, dst, q.Question)
				after += overlap(src, dst, key.Question)
				joins++
			}
		}
		t.Logf("%s, %d joins: target-only matches %d original, %d alternate", p.name, joins, before, after)
	}
	if total != 128 {
		t.Fatalf("wrong question count %d", total)
	}
	for q := range seen {
		if originals[q] {
			t.Fatal("question repeated from the original set")
		}
	}
}
