// Package links finds possible bridges between notes in an authorized catalog.
// The host decides which candidates to activate and who can follow them.
package links

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/WillBeebe/memoria/engine/catalog"
)

const (
	MaxDF    = 16
	MaxTerms = 1 << 20
	MaxPairs = 1 << 18
)

var (
	ErrTooManyTerms = errors.New("links: distinct term limit exceeded")
	ErrTooManyPairs = errors.New("links: candidate pair limit exceeded")
)

// Edge identifies the best shared expression for A < B in ASCII ID order.
// DF counts distinct input notes containing Term, independent of case.
type Edge struct {
	A    string `json:"a"`
	B    string `json:"b"`
	Term string `json:"term"`
	Kind string `json:"kind"`
	DF   int    `json:"df"`
}

type Index struct{ edges []Edge }

// Edges returns a private copy ordered by (A, B).
func (x *Index) Edges() []Edge { return slices.Clone(x.edges) }

type posting struct {
	source      int
	capitalized bool
}

type postings map[string][]posting

// add sees one note at a time. Only the last posting can be a repeat.
// A present nil list permanently drops over-common terms.
func (p postings) add(term string, source int, capitalized bool) error {
	list, found := p[term]
	switch {
	case !found && len(p) >= MaxTerms:
		return ErrTooManyTerms
	case found && list == nil:
		return nil
	case len(list) > 0 && list[len(list)-1].source == source:
		last := &list[len(list)-1]
		last.capitalized = last.capitalized || capitalized
	case len(list) == MaxDF:
		p[term] = nil
	default:
		p[term] = append(list, posting{source, capitalized})
	}
	return nil
}

type pair struct{ a, b int }
type candidate struct {
	term, kind        string
	df, words, weight int
}

// Compare specificity divided by document frequency using integer products.
// Break ties independently of the order of the postings map.
func (c candidate) better(d candidate) bool {
	if c.weight*d.df != d.weight*c.df {
		return c.weight*d.df > d.weight*c.df
	}
	if c.words != d.words {
		return c.words > d.words
	}
	if c.df != d.df {
		return c.df < d.df
	}
	if len(c.term) != len(d.term) {
		return len(c.term) > len(d.term)
	}
	return c.term < d.term
}

// Build examines only co-occurrences within a posting list. It fails before
// considering more than MaxPairs posting pairs, including overlapping terms.
// An error never returns a partial index.
func Build(notes []catalog.Note) (*Index, error) {
	if err := catalog.Validate(notes); err != nil {
		return nil, err
	}
	p := postings{}
	for i, n := range notes {
		if err := p.index(i, n.Text); err != nil {
			return nil, err
		}
	}
	best := map[pair]candidate{}
	budget := MaxPairs
	for term, list := range p {
		df := len(list)
		if df < 2 {
			continue
		}
		budget -= df * (df - 1) / 2
		if budget < 0 {
			return nil, ErrTooManyPairs
		}
		words := 1 + strings.Count(term, " ")
		for i, u := range list {
			for _, v := range list[i+1:] {
				pos := pair{u.source, v.source}
				c := candidate{term, "term", df, words, 1}
				proper := u.capitalized && v.capitalized
				if words > 1 {
					c.kind, c.weight = "phrase", 2
					if proper {
						c.weight = 4
					}
				} else if proper {
					c.kind, c.weight = "name", 2
				}
				if prev, ok := best[pos]; !ok || c.better(prev) {
					best[pos] = c
				}
			}
		}
	}
	x := &Index{edges: make([]Edge, 0, len(best))}
	for key, c := range best {
		a, b := notes[key.a].ID, notes[key.b].ID
		if b < a {
			a, b = b, a
		}
		x.edges = append(x.edges, Edge{a, b, c.term, c.kind, c.df})
	}
	slices.SortFunc(x.edges, func(a, b Edge) int {
		if a.A != b.A {
			return cmp.Compare(a.A, b.A)
		}
		return cmp.Compare(a.B, b.B)
	})
	return x, nil
}

var stop = func() map[string]bool {
	terms := map[string]bool{}
	for _, s := range strings.Fields(`
        a an and are as at be been being but by can could did do does for from had has have he
        her hers him his how if in into is it its me my of on or our ours she should so that the
        their theirs them then there these they this those to us was we were what when where
        which who whom whose why will with would you your yours
    `) {
		terms[s] = true
	}
	return terms
}()

type word struct {
	text                string
	anchor, capitalized bool
}

// Keep adjacent tokens, including interior function words. A word without
// two letters is never an anchor. A sentence break clears the window.
func (p postings) index(source int, text string) error {
	text = strings.ReplaceAll(text, "’", "'")
	for _, span := range strings.FieldsFunc(text, func(r rune) bool {
		return strings.ContainsRune(".?!;:\r\n。！？", r)
	}) {
		var window []word
		for _, raw := range strings.FieldsFunc(span, func(r rune) bool {
			return r != '\'' && !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r)
		}) {
			raw = strings.Trim(raw, "'")
			if raw == "" {
				continue
			}
			first, _ := utf8.DecodeRuneInString(raw)
			term := strings.TrimSuffix(strings.ToLower(raw), "'s")
			letters := 0
			for _, r := range term {
				if unicode.IsLetter(r) {
					letters++
				}
			}
			w := word{term, letters >= 2 && !stop[term], unicode.IsUpper(first) || unicode.IsTitle(first)}
			if len(window) == 4 {
				window = window[1:]
			}
			window = append(window, w)
			if !w.anchor {
				continue
			}
			proper := true
			phrase := ""
			for i := len(window) - 1; i >= 0; i-- {
				t := window[i]
				if phrase == "" {
					phrase = t.text
				} else {
					phrase = t.text + " " + phrase
				}
				if !t.anchor {
					continue
				}
				proper = proper && t.capitalized
				if err := p.add(phrase, source, proper); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
