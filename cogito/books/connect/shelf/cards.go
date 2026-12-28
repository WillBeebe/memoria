package shelf

import (
	"slices"
	"strings"
	"unicode"
)

// Card keeps the original address and text beside the model's extraction.
type Card struct {
	Book   int    `json:"book"`
	Text   string `json:"text"`
	Person string `json:"person"`
	Kind   string `json:"kind"`
	Value  string `json:"value"`
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func Surname(person string) string {
	w := words(person)
	if len(w) > 1 && (w[len(w)-1] == "jr" || w[len(w)-1] == "sr") {
		w = w[:len(w)-1]
	}
	if len(w) == 0 {
		return ""
	}
	return w[len(w)-1]
}

// Supported checks lexical provenance only. The excerpt may still have
// multiple people, a subtitle, or a wrong attribution.
func (c Card) Supported() bool {
	body := " " + strings.Join(words(c.Text), " ") + " "
	for _, s := range []string{c.Person, c.Value} {
		key := strings.Join(words(s), " ")
		if key == "" || !strings.Contains(body, " "+key+" ") {
			return false
		}
	}
	return c.Kind == "birth" || c.Kind == "work"
}

// Lookup starts with the best lexical match among all stored passages.
// When the starting record fails verification, keep it in the competition
// and abstain instead of silently substituting an unrelated book.
func Lookup(ask string, cards []Card, compact bool, exclude int) []Card {
	var start Card
	best, tied := 0, false
	keys := words(ask)
	for _, c := range cards {
		if c.Book%Writers == exclude {
			continue
		}
		seen := map[string]bool{}
		score := 0
		for _, s := range words(c.Text) {
			if len(s) < 3 || stop[s] || seen[s] || !slices.Contains(keys, s) {
				continue
			}
			seen[s] = true
			score += len(s)
		}
		if score > best {
			start, best, tied = c, score, false
		} else if score == best {
			tied = true
		}
	}
	if best == 0 || tied || !start.Supported() {
		return nil
	}
	out := []Card{start}
	for _, c := range cards {
		if c.Book%Writers == exclude || !c.Supported() || c.Kind == start.Kind {
			continue
		}
		if compact && Surname(c.Person) != Surname(start.Person) {
			continue
		}
		out = append(out, c)
	}
	if len(out) < 2 || compact && len(out) != 2 {
		return nil
	}
	return out
}
