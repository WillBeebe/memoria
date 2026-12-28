package shelf

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/internal/policy"
)

type Query struct {
	Book int    `json:"book"`
	Clue string `json:"clue"`
}

type Hit struct {
	Book   int    `json:"book"`
	Word   int    `json:"word"`
	Score  int    `json:"score"`
	Center int    `json:"center"`
	Text   string `json:"text"`
}
type Result struct {
	Typed  *Hit `json:"typed,omitempty"`
	Named  Hit  `json:"named"`
	Global Hit  `json:"global"`
}

func (h Hit) Window(width int) string {
	words := strings.Fields(h.Text)
	if len(words) == 0 || width < 1 {
		return ""
	}
	return strings.Join(words[max(0, h.Center-width/2):min(len(words), h.Center+(width+1)/2)], " ")
}

// ReadText goes back to validated pages. The numeric directory contains
// neither questions nor excerpts and is insufficient to fabricate a quote.
func ReadText(l *books.Library, id int) ([]byte, error) {
	if id < 1 || id > len(l.Books) {
		return nil, errors.New("invalid book ID")
	}
	n := l.Books[id-1].Size
	buf := make([]byte, 0, n)
	for len(buf) < n {
		b, err := l.Page(id, len(buf)/books.PageSize)
		if err != nil {
			return nil, err
		}
		buf = append(buf, b...)
	}
	return buf, nil
}

var stop = func() map[string]bool {
	out := map[string]bool{}
	for _, s := range strings.Fields("a an and as at are by did do does how for from given has in into its is many of on or that the this to was were what when where which who with year years during according reported account") {
		out[s] = true
	}
	return out
}()

func term(b []byte) string {
	var v [48]byte
	n := 0
	for _, c := range b {
		if c >= 'A' && c <= 'Z' {
			c += 32
		}
		if c >= 'a' && c <= 'z' && n < len(v) {
			v[n] = c
			n++
		}
	}
	if n < 3 || stop[string(v[:n])] {
		return ""
	}
	if n > 4 && v[n-1] == 's' {
		n--
	}
	return string(v[:n])
}

type feature struct{ query, id, weight int }
type lexicon struct {
	measures []measure
	postings map[string][]feature
	n        int
}

func makeLexicon(q []Query) (lexicon, error) {
	x := lexicon{postings: make(map[string][]feature)}
	for i, clue := range q {
		seen := map[string]bool{}
		for w := range bytes.FieldsSeq([]byte(clue.Clue)) {
			key := term(w)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			x.postings[key] = append(x.postings[key], feature{i, x.n, min(10, len(key))})
			x.n++
		}
		if len(seen) == 0 {
			return x, errors.New("clue contains no indexable words")
		}
	}
	return x, nil
}

func better(a, b Hit) bool {
	yes, err := policy.Prefer(uint64(a.Score), uint64(b.Score))
	if err != nil {
		panic(err)
	}
	return yes || a.Score > 0 && a.Score == b.Score && a.Book < b.Book
}

// Each distinct clue term contributes once, at its closest occurrence.
// Scores use length and distance only. The global competition sees no IDs
// from the query. The named control additionally restricts eligible sources.
func (x lexicon) scan(id int, words [][]byte, loc []uint32, q []Query, out []Result, pairs []ranking) error {
	seen := make([]int, x.n)
	scores := make([]int, len(q))
	active := make([]int, 0, len(q))
	terms := make([][]feature, len(words))
	last := 0
	for j, p := range loc {
		mid := int(p)
		if mid >= len(words) || !Number(words[mid]) {
			return fmt.Errorf("bad address %d/%d", id, mid)
		}
		lo, hi := max(0, mid-15), min(len(words), mid+16)
		for k := max(lo, last); k < hi; k++ {
			terms[k] = x.postings[term(words[k])]
		}
		last = hi
		active = active[:0]
		add := func(k, d int) {
			if k < lo || k >= hi {
				return
			}
			for _, f := range terms[k] {
				if seen[f.id] == j+1 {
					continue
				}
				seen[f.id] = j + 1
				if scores[f.query] == 0 {
					active = append(active, f.query)
				}
				scores[f.query] += f.weight * (32 - d)
			}
		}
		for d := 1; d <= 15; d++ {
			add(mid-d, d)
			add(mid+d, d)
		}
		var num int
		var numeric bool
		if len(active) > 0 && len(x.measures) > 0 {
			num, numeric = Integer(string(words[mid]))
		}
		for _, i := range active {
			candidate := Hit{Book: id, Word: mid, Score: scores[i], Center: mid - lo}
			scores[i] = 0
			if numeric {
				typed := candidate
				typed.Score *= x.measures[i].weight(words, mid, num)
				if pairs != nil {
					if dst := pairs[i].offer(typed, num); dst != nil {
						dst.Text = string(bytes.Join(words[lo:hi], []byte(" ")))
					}
				} else if prev := out[i].Typed; typed.Score > 0 && (prev == nil || better(typed, *prev)) {
					typed.Text = string(bytes.Join(words[lo:hi], []byte(" ")))
					out[i].Typed = &typed
				}
			}
			if pairs != nil {
				continue
			}
			global := better(candidate, out[i].Global)
			named := q[i].Book == id && better(candidate, out[i].Named)
			if !global && !named {
				continue
			}
			candidate.Text = string(bytes.Join(words[lo:hi], []byte(" ")))
			if global {
				out[i].Global = candidate
			}
			if named {
				out[i].Named = candidate
			}
		}
	}
	return nil
}

// Partitions returns one ranked list per writer, before merging. Keeping
// these independent lists lets the referee actually exclude a writer.
func Partitions(l *books.Library, index Index, q []Query, typed bool) ([][]Result, error) {
	parts := make([][]Result, Writers)
	if err := scanWriters(l, index, q, typed, parts, nil); err != nil {
		return nil, err
	}
	return parts, nil
}

// Both search modes use the same writer streams, vocabulary and scoring.
// Allocate only the requested output (ordinary results or typed alternatives).
func scanWriters(l *books.Library, index Index, q []Query, typed bool, parts [][]Result, pairs [][]ranking) error {
	if len(index) != len(l.Books)+1 || len(q) == 0 {
		return errors.New("invalid corpus or query panel")
	}
	x, err := makeLexicon(q)
	if err != nil {
		return err
	}
	if typed {
		for _, item := range q {
			x.measures = append(x.measures, request(item.Clue))
		}
	}
	var failures [Writers]error
	var group sync.WaitGroup
	for i := range Writers {
		group.Go(func() {
			var results []Result
			var ranked []ranking
			if pairs != nil {
				ranked = make([]ranking, len(q))
				pairs[i] = ranked
			} else {
				results = make([]Result, len(q))
				parts[i] = results
			}
			for id := first(i); id < len(index); id += Writers {
				if len(index[id]) == 0 {
					continue
				}
				text, err := ReadText(l, id)
				if err == nil {
					err = x.scan(id, bytes.Fields(text), index[id], q, results, ranked)
				}
				if err != nil {
					failures[i] = err
					return
				}
			}
		})
	}
	group.Wait()
	for _, err := range failures {
		if err != nil {
			return err
		}
	}
	return nil
}

// Route scans each writer's entries once across the full batch. Merge
// winners in a fixed order so worker scheduling never breaks ties.
func Route(l *books.Library, index Index, q []Query, typed bool) ([]Result, error) {
	parts, err := Partitions(l, index, q, typed)
	if err != nil {
		return nil, err
	}
	return Merge(parts, -1)
}

func Merge(parts [][]Result, exclude int) ([]Result, error) {
	if len(parts) != Writers || exclude < -1 || exclude >= Writers {
		return nil, errors.New("invalid partition set")
	}
	out := make([]Result, len(parts[0]))
	for i, subset := range parts {
		if len(subset) != len(out) {
			return nil, errors.New("unequal panel lengths")
		}
		if i == exclude {
			continue
		}
		for j, r := range subset {
			if r.Typed != nil && (out[j].Typed == nil || better(*r.Typed, *out[j].Typed)) {
				out[j].Typed = r.Typed
			}
			if better(r.Named, out[j].Named) {
				out[j].Named = r.Named
			}
			if better(r.Global, out[j].Global) {
				out[j].Global = r.Global
			}
		}
	}
	return out, nil
}
