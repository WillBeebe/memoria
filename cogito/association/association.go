// Package association learns a small lookup vocabulary from independent
// sources. It knows nothing about books, model inference, or a transport.
package association

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"unicode"
)

// Observation has a single stable source identity. A nomination is advice,
// never a fact. It counts only if the proposed word occurs in the text.
type Observation struct {
	Source     string
	Property   string
	Text       string
	Nomination string
}

// Record preserves sufficient evidence for pooling without the whole passage.
type Record struct {
	Source     string   `json:"source"`
	Writer     string   `json:"writer"`
	Property   string   `json:"property"`
	Terms      []string `json:"terms"`
	Nomination string   `json:"nomination,omitempty"`
}

type Match struct {
	Term    string `json:"term"`
	Sources int    `json:"sources"`
	Total   int    `json:"total"`
	Writers int    `json:"writers"`
	Votes   int    `json:"votes"`
}
type Vocabulary map[string]Match

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
}

func key(s string) string { return strings.Join(words(s), " ") }

// Ignore only function words and the redaction marker. No semantic pairs
// are supplied. Non-repeating names cannot pass the distinct-source test.
func usable(w string) bool {
	switch w {
	case "the", "and", "for", "was", "are", "had", "his", "her", "its", "has", "who", "from", "that", "which", "with", "but", "this", "were", "into", "not", "one", "than", "number", "about", "over", "some", "been", "each", "also":
		return false
	}
	return len(w) >= 3
}

func Observe(writer string, o Observation) (Record, error) {
	r := Record{Writer: writer, Source: o.Source, Property: key(o.Property)}
	if writer == "" || r.Source == "" || r.Property == "" {
		return Record{}, errors.New("missing writer, source or property")
	}
	for _, w := range words(o.Text) {
		if usable(w) {
			r.Terms = append(r.Terms, w)
		}
	}
	slices.Sort(r.Terms)
	r.Terms = slices.Compact(r.Terms)
	if n := key(o.Nomination); slices.Contains(r.Terms, n) {
		r.Nomination = n
	}
	return r, nil
}

type stats struct {
	n, votes int
	writers  map[string]bool
}

// Fit counts a source once per property. Ambiguous, singleton and minority
// associations abstain. An advisory vote adds two to the ranking score.
func Fit(records []Record, useAdvice bool) (Vocabulary, error) {
	seen := map[[2]string]bool{}
	groups := map[string]map[string]*stats{}
	totals := map[string]int{}
	for _, r := range records {
		if r.Writer == "" || r.Source == "" || r.Property == "" || key(r.Property) != r.Property ||
			(r.Nomination != "" && !slices.Contains(r.Terms, r.Nomination)) {
			return nil, errors.New("invalid or repeated observation")
		}
		properties := []string{r.Property}
		for _, w := range words(r.Property) {
			if usable(w) && !slices.Contains(properties, w) {
				properties = append(properties, w)
			}
		}
		for _, property := range properties {
			id := [2]string{r.Source, property}
			if seen[id] {
				return nil, errors.New("source repeated for property")
			}
			seen[id] = true
			totals[property]++
			if groups[property] == nil {
				groups[property] = map[string]*stats{}
			}
			group := groups[property]
			for i, w := range r.Terms {
				if !usable(w) || key(w) != w || strings.Contains(w, " ") || i > 0 && w <= r.Terms[i-1] {
					return nil, errors.New("unordered or invalid terms")
				}
				if group[w] == nil {
					group[w] = &stats{writers: map[string]bool{}}
				}
				a := group[w]
				a.n++
				a.writers[r.Writer] = true
				if useAdvice && w == r.Nomination {
					a.votes++
				}
			}
		}
	}
	out := Vocabulary{}
	for prop, group := range groups {
		best, tie := 0, false
		var m Match
		for w, a := range group {
			if a.n < 2 || 2*a.n <= totals[prop] {
				continue
			}
			score := a.n + 2*a.votes
			if score > best {
				best, tie = score, false
				m = Match{w, a.n, totals[prop], len(a.writers), a.votes}
			} else if score == best {
				tie = true
			}
		}
		if best > 0 && !tie {
			out[prop] = m
		}
	}
	return out, nil
}

// Lookup prefers the full property. Back off to its best supported token.
// Terms with the same weight and support are resolved in property order.
func (v Vocabulary) Lookup(property string) (Match, bool) {
	if m, ok := v[key(property)]; ok {
		return m, true
	}
	var best Match
	for _, w := range words(property) {
		m, ok := v[w]
		if !ok {
			continue
		}
		if best.Sources == 0 || better(m, best) {
			best = m
		}
	}
	return best, best.Sources > 0
}

func better(a, b Match) bool {
	if c := cmp.Compare(a.Sources*b.Total, b.Sources*a.Total); c != 0 {
		return c > 0
	}
	return a.Sources+2*a.Votes > b.Sources+2*b.Votes
}
