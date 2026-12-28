package books

import (
	"bytes"
	"errors"
	"iter"

	"github.com/WillBeebe/memoria/cogito/internal/policy"
)

// An exact cue of stride+3 whole words includes at least one indexed
// four-word start. A shorter cue can fall between indexed positions.
const (
	stride        = 32
	MaxCandidates = 64
	MaxCue        = 2048
	Continuation  = 128
)

type span struct{ start, end int }

func space(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }

func spans(text []byte) iter.Seq2[int, span] {
	return func(yield func(int, span) bool) {
		var starts [4]int
		for i, n := 0, 0; i < len(text); n++ {
			for i < len(text) && space(text[i]) {
				i++
			}
			if i == len(text) {
				break
			}
			starts[n%4] = i
			for i < len(text) && !space(text[i]) {
				i++
			}
			if n >= 3 && !yield(n-3, span{starts[(n-3)%4], i}) {
				return
			}
		}
	}
}

// FNV-1a is a candidate filter. A fingerprint by itself is never evidence.
func fingerprint(p []byte) uint64 {
	h := uint64(14695981039346656037)
	for _, c := range p {
		h = (h ^ uint64(c)) * 1099511628211
	}
	return h
}

type location struct{ book, pos, previous uint32 }
type routes struct {
	first  map[uint64]uint32
	chunks [][]location
	n      uint32
}

func (r *routes) init(n int) { r.first = make(map[uint64]uint32, n) }

const chunk = 1 << 15

func (r *routes) add(key uint64, book, pos uint32) {
	if r.n%chunk == 0 {
		r.chunks = append(r.chunks, make([]location, chunk))
	}
	r.chunks[r.n/chunk][r.n%chunk] = location{book, pos, r.first[key]}
	r.n++
	r.first[key] = r.n
}

type Match struct {
	Book       int
	Offset     int
	Next       []byte
	Candidates int
	IndexSteps int
	Pages      int
}

func (l *Library) read(id, start, size int, m *Match) ([]byte, error) {
	var out []byte
	for size > 0 {
		page, err := l.Page(id, start/PageSize)
		if err != nil {
			return nil, err
		}
		m.Pages++
		n := min(len(page)-start%PageSize, size)
		out = append(out, page[start%PageSize:start%PageSize+n]...)
		start += n
		size -= n
	}
	return out, nil
}

// Find accepts raw text only. It abstains on overload, competing positions
// or missing evidence. Whitespace inside a quotation is significant.
func (l *Library) Find(cue []byte) (Match, error) {
	return l.find(cue, false)
}

// Locate uses the sparsest available evidence per possible alignment.
// If a phrase occurs at this alignment, all of its aligned anchors must
// occur in that book. A single absent anchor rules the alignment out.
func (l *Library) Locate(cue []byte) (Match, error) { return l.find(cue, true) }

func (r *routes) shortest(cue []byte, m *Match) []span {
	var best [stride]span
	var lengths [stride]int
	for k := range lengths {
		lengths[k] = MaxCandidates + 2
	}
	for n, s := range spans(cue) {
		i := n % stride
		if lengths[i] == 0 {
			continue
		}
		length := 0
		for at := r.first[fingerprint(cue[s.start:s.end])]; at != 0 && length < lengths[i] && length <= MaxCandidates; {
			m.IndexSteps++
			length++
			at = r.chunks[(at-1)/chunk][(at-1)%chunk].previous
		}
		if length < lengths[i] {
			best[i], lengths[i] = s, length
		}
	}
	var out []span
	for i, s := range best {
		if lengths[i] > 0 && s.end > 0 {
			out = append(out, s)
		}
	}
	return out
}

func (l *Library) find(cue []byte, selective bool) (Match, error) {
	var m Match
	if len(cue) == 0 || len(cue) > MaxCue {
		return m, errors.New("invalid quotation size")
	}
	abstain := func() Match { return Match{Candidates: m.Candidates, Pages: m.Pages, IndexSteps: m.IndexSteps} }
	var options []span
	if selective {
		options = l.index.shortest(cue, &m)
	} else {
		for _, s := range spans(cue) {
			options = append(options, s)
		}
	}
	for _, s := range options {
		for at := l.index.first[fingerprint(cue[s.start:s.end])]; at != 0; {
			if m.Candidates == MaxCandidates {
				return abstain(), nil
			}
			m.Candidates++
			x := l.index.chunks[(at-1)/chunk][(at-1)%chunk]
			at = x.previous
			id, start := int(x.book), int(x.pos)-s.start
			size := l.Books[id-1].Size
			if start < 0 || start > size-len(cue) || id == m.Book && start == m.Offset {
				continue
			}
			data, err := l.read(id, start, min(size-start, len(cue)+Continuation), &m)
			if err != nil {
				return Match{}, err
			}
			ok, err := policy.Admit(1, true, bytes.Equal(data[:len(cue)], cue))
			if err != nil {
				return Match{}, err
			}
			if !ok {
				continue
			}
			if m.Book != 0 {
				return abstain(), nil
			}
			m.Book, m.Offset, m.Next = id, start, data[len(cue):]
		}
	}
	return m, nil
}
