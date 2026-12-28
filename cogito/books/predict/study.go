// Package predict measures transfer of a small next-word length predictor.
// Only the host handles text and held answers. The reader needs a pinned
// bank and an aggregate histogram of the public two-word contexts.
package predict

import (
	"errors"
	"math/rand/v2"
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/WillBeebe/memoria/bank"
)

const Room = "books-word-length-v1"

// ErrTooShort leaves the study unchanged. Retry the same ID with another text.
var ErrTooShort = errors.New("predict: need 36 words on each side of the split")

// Study accumulates observed prefixes and holds the test counts separately.
// Use the zero value and publish successive checkpoints to the same directory.
type Study struct {
	request Request
	pending *bank.Collection
	held    [9][3]int
}

// Add accepts consecutive one-based IDs. The final quarter by byte offset,
// including any word straddling the cut, is reserved before sampling.
func (s *Study) Add(id int, text []byte) error {
	if id != s.request.Books+1 || id > 1_000_000 {
		return errors.New("predict: expected consecutive book ID in 1..1000000")
	}
	cut := len(text) - len(text)/4
	for cut < len(text) && !utf8.RuneStart(text[cut]) {
		cut++
	}
	for cut > 0 {
		r, n := utf8.DecodeLastRune(text[:cut])
		if !unicode.IsLetter(r) {
			break
		}
		cut -= n
	}
	probes, err := sample(text[cut:], id, 1)
	if err != nil {
		return err
	}
	train, err := sample(text[:cut], id, 0)
	if err != nil {
		return err
	}
	packet, err := bank.Learn(Room, "book-"+strconv.Itoa(id), train[:])
	if err != nil {
		return err
	}
	if s.pending == nil {
		s.pending = bank.NewCollection(Room)
	}
	if err := s.pending.Add(packet); err != nil {
		return err
	}
	s.request.Books++
	for _, e := range probes {
		i := 3*e.A + e.B
		s.request.Contexts[i]++
		s.held[i][e.Outcome]++
	}
	return nil
}

// sample uses a fixed-size reservoir over non-overlapping triples. Thus
// no hidden answer is ever the first or second word of another probe.
func sample(text []byte, id int, side uint64) ([12]bank.Event, error) {
	rng := rand.New(rand.NewPCG(uint64(id), side))
	var selected [12]bank.Event
	var triple [3]int
	var words, seen int
	for len(text) > 0 {
		letters := 0
		for len(text) > 0 {
			r, n := utf8.DecodeRune(text)
			text = text[n:]
			if !unicode.IsLetter(r) {
				break
			}
			letters++
		}
		if letters == 0 {
			continue
		}
		// Short (1–3 letters), medium (4–5) or long (6+).
		switch {
		case letters <= 3:
			triple[words] = 0
		case letters <= 5:
			triple[words] = 1
		default:
			triple[words] = 2
		}
		words++
		if words == 3 {
			words = 0
			slot := seen
			seen++
			if slot >= len(selected) {
				slot = rng.IntN(seen)
			}
			if slot < len(selected) {
				selected[slot] = bank.Event{A: triple[0], B: triple[1], Outcome: triple[2]}
			}
		}
	}
	if seen < len(selected) {
		return selected, ErrTooShort
	}
	return selected, nil
}

// Publish advances only from the last successful pin. It never touches
// held outcomes. The request covers all books through this checkpoint.
func (s *Study) Publish(dir string) (Request, error) {
	if s.pending == nil {
		return Request{}, errors.New("predict: no new books")
	}
	pin, err := s.pending.Publish(dir, s.request.Pin)
	if err != nil {
		return Request{}, err
	}
	s.pending = nil
	s.request.Pin = pin
	return s.request, nil
}
