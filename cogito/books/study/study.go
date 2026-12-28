// Package study keeps the retrieval probes and scoring key in different
// objects. Only requests cross the fresh-reader boundary.
package study

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/WillBeebe/memoria/cogito/books"
)

type Address struct{ Book, Page int }
type Questions struct {
	Pages []Address
	Cues  [][]byte
}
type Goal struct {
	Book, Offset int
	Next         []byte
}
type Key struct {
	Pages [][32]byte
	Goals []Goal
}

// Probe samples one point per book without inspecting its learned routes.
func Probe(id int, text []byte) (Questions, Key, error) {
	return probe(id, text, 35831)
}

func probe(id int, text []byte, seed uint64) (Questions, Key, error) {
	if id < 1 || len(text) < books.Continuation+72 {
		return Questions{}, Key{}, errors.New("invalid probe input")
	}
	r := rand.New(rand.NewPCG(seed, uint64(id)))
	page := r.IntN((len(text)-1)/books.PageSize + 1)
	pos := page * books.PageSize
	q := Questions{Pages: []Address{{id, page}}}
	k := Key{Pages: [][32]byte{sha256.Sum256(text[pos:min(len(text), pos+books.PageSize)])}}
	// Choose a byte in the middle half, then take the next complete word.
	isSpace := func(b byte) bool { return b == ' ' || b >= '\t' && b <= '\r' }
	start := len(text)/4 + r.IntN(len(text)/2)
	for start < len(text) && !isSpace(text[start]) {
		start++
	}
	for start < len(text) && isSpace(text[start]) {
		start++
	}
	end := start
	for n := 1; n <= 36; n++ {
		for end < len(text) && isSpace(text[end]) {
			end++
		}
		for end < len(text) && !isSpace(text[end]) {
			end++
		}
		if end+books.Continuation > len(text) || end-start > books.MaxCue {
			return Questions{}, Key{}, errors.New("insufficient passage")
		}
		if n == 8 || n == 36 {
			q.Cues = append(q.Cues, bytes.Clone(text[start:end]))
			k.Goals = append(k.Goals, Goal{id, start, bytes.Clone(text[end : end+books.Continuation])})
		}
	}
	broken := bytes.Clone(q.Cues[1])
	if broken[len(broken)/2] == 0 {
		broken[len(broken)/2] = 1
	} else {
		broken[len(broken)/2] = 0
	}
	q.Cues = append(q.Cues, broken)
	k.Goals = append(k.Goals, Goal{})
	return q, k, nil
}

type Replies struct {
	Pages   [][32]byte
	Matches []books.Match
}

type Timing struct {
	PageNS   int64 `json:"median_page_ns"`
	PageP95  int64 `json:"p95_page_ns"`
	QuoteNS  int64 `json:"median_36_word_ns"`
	QuoteP95 int64 `json:"p95_36_word_ns"`
}
type Response struct {
	Replies   Replies
	Timing    Timing
	StartupMS float64
	IndexHeap int64
}

func Ask(l *books.Library, q Questions) (Response, error) {
	var out Response
	if len(q.Pages) == 0 || len(q.Cues) != 3*len(q.Pages) {
		return out, errors.New("invalid probe panel")
	}
	var pageTimes, quoteTimes []int64
	for _, p := range q.Pages {
		buf, err := l.Page(p.Book, p.Page)
		if err != nil {
			return Response{}, err
		}
		out.Replies.Pages = append(out.Replies.Pages, sha256.Sum256(buf))
	}
	for _, cue := range q.Cues {
		m, err := l.Find(cue)
		if err != nil {
			return Response{}, err
		}
		out.Replies.Matches = append(out.Replies.Matches, m)
	}
	// The untimed correctness pass touches the same addresses before timing.
	// Rotate in fixed random order. Each scale sees exactly 4096 timed queries.
	rng := rand.New(rand.NewPCG(151, 45))
	for range 4096 {
		i := rng.IntN(len(q.Pages))
		p := q.Pages[i]
		start := time.Now()
		_, err := l.Page(p.Book, p.Page)
		pageTimes = append(pageTimes, time.Since(start).Nanoseconds())
		if err != nil {
			return Response{}, err
		}
		start = time.Now()
		_, err = l.Find(q.Cues[3*i+1])
		quoteTimes = append(quoteTimes, time.Since(start).Nanoseconds())
		if err != nil {
			return Response{}, err
		}
	}
	slices.Sort(pageTimes)
	slices.Sort(quoteTimes)
	out.Timing = Timing{pageTimes[2048], pageTimes[4096*95/100], quoteTimes[2048], quoteTimes[4096*95/100]}
	return out, nil
}

type Counts struct {
	Correct    int `json:"correct_location_and_continuation"`
	Wrong      int `json:"wrong"`
	Abstain    int `json:"abstained"`
	Candidates int `json:"candidate_visits"`
	Pages      int `json:"pages_read"`
}

func (c *Counts) Add(m books.Match, g Goal) {
	c.Candidates += m.Candidates
	c.Pages += m.Pages
	switch {
	case m.Book == 0:
		c.Abstain++
	case g.Book == m.Book && g.Offset == m.Offset && bytes.Equal(m.Next, g.Next):
		c.Correct++
	default:
		c.Wrong++
	}
}

type Scores struct {
	Pages  int    `json:"pages_correct"`
	First  bool   `json:"first_page_probe_retained"`
	Short  Counts `json:"eight_words"`
	Long   Counts `json:"thirty_six_words"`
	Broken Counts `json:"damaged_cue"`
}

func Score(a Replies, k Key) (Scores, error) {
	var s Scores
	if len(k.Pages) == 0 || len(k.Goals) != 3*len(k.Pages) || len(a.Pages) != len(k.Pages) || len(a.Matches) != len(k.Goals) {
		return s, errors.New("missing replies")
	}
	for i, h := range k.Pages {
		if h == a.Pages[i] {
			s.Pages++
			s.First = s.First || i == 0
		}
	}
	counts := [3]*Counts{&s.Short, &s.Long, &s.Broken}
	for i, m := range a.Matches {
		counts[i%3].Add(m, k.Goals[i])
	}
	return s, nil
}
