package predict

import (
	"errors"
	"io/fs"
	"math"

	"github.com/WillBeebe/memoria/bank"
)

// Request contains the number of probes for each pair of length classes.
type Request struct {
	Pin      string `json:"pin"`
	Books    int    `json:"books"`
	Contexts [9]int `json:"contexts"`
}

// Forecast binds the distributions to the exact checkpoint and probe counts.
type Forecast struct {
	Request Request       `json:"request"`
	Context [9][3]float64 `json:"context"`
	Global  [3]float64    `json:"global"`
}

// Read computes the contextual prediction and a control that forgets both
// context words. Both use the same observed counts and unit prior per class.
func Read(root fs.FS, q Request) (Forecast, error) {
	reader, err := bank.Open(root, Room, q.Pin)
	if err != nil {
		return Forecast{}, err
	}
	if reader.Writers() != q.Books {
		return Forecast{}, errors.New("predict: pin has different book count")
	}
	f := Forecast{Request: q}
	var pooled [3]int
	var total int
	for i, probes := range q.Contexts {
		if probes < 0 || probes > 12*q.Books {
			return Forecast{}, errors.New("predict: invalid probe count")
		}
		total += probes
		row, err := reader.Query(i/3, i%3)
		if err != nil {
			return Forecast{}, err
		}
		if probes > 0 {
			f.Context[i] = row.Probabilities
		}
		for k, n := range row.Counts {
			pooled[k] += n
		}
	}
	if total != 12*q.Books {
		return Forecast{}, errors.New("predict: expected twelve probes per book")
	}
	for k, n := range pooled {
		f.Global[k] = float64(n+1) / float64(12*q.Books+3)
	}
	return f, nil
}

// Result reports mean log loss in bits per held-out word class. Lower wins.
type Result struct {
	Books       int     `json:"books"`
	Training    int     `json:"training"`
	Probes      int     `json:"probes"`
	Pin         string  `json:"pin"`
	ContextBits float64 `json:"context_bits"`
	GlobalBits  float64 `json:"global_bits"`
	BlindBits   float64 `json:"blind_bits"`
}

func valid(p [3]float64) bool {
	return p[0] > 0 && p[1] > 0 && p[2] > 0 && math.Abs(p[0]+p[1]+p[2]-1) < 1e-12
}

// Score belongs on the host. It reads the held counts without updating the bank.
func (s *Study) Score(f Forecast) (Result, error) {
	if s.pending != nil || s.request.Pin == "" || f.Request != s.request || !valid(f.Global) {
		return Result{}, errors.New("predict: invalid or stale forecast")
	}
	books := s.request.Books
	r := Result{Books: books, Training: 12 * books, Probes: 12 * books, Pin: s.request.Pin, BlindBits: math.Log2(3)}
	for i, row := range s.held {
		if s.request.Contexts[i] == 0 {
			continue
		}
		if !valid(f.Context[i]) {
			return Result{}, errors.New("predict: invalid forecast distribution")
		}
		for k, n := range row {
			r.ContextBits -= float64(n) * math.Log2(f.Context[i][k])
			r.GlobalBits -= float64(n) * math.Log2(f.Global[k])
		}
	}
	r.ContextBits /= float64(r.Probes)
	r.GlobalBits /= float64(r.Probes)
	return r, nil
}
