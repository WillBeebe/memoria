package routing

import (
	"errors"
	"math"
	"math/bits"

	"github.com/WillBeebe/memoria/routing/internal/rules"
)

// Mode identifies a policy in the frozen adaptive comparison.
type Mode string

const (
	Alarm          Mode = "alarm"
	Lifelong       Mode = "lifelong"
	Targeted       Mode = "targeted"
	FixedRecurring Mode = "fixedR"
	FixedRandom    Mode = "fixedU"
	FixedHalf      Mode = "fixedHalf"
	Adaptive       Mode = "adaptive"
)

// Round commits all eight selections before any grade is visible.
// Sources are stable, zero-based slots within a topic. Probe is the
// one topic receiving a nonleader trial or -1. During warmup each
// topic samples its four slots in order. Weight is expressed in units
// of 1/2000, or -1 for policies without a mixture.
type Round struct {
	Turn          int
	Sources       [8]int
	Probe, Weight int
	owner         *Reader
}

type slot struct {
	seen, hits, stamp     int
	history               uint32
	early, partial, stage int
}

type topic struct {
	sources                    [4]slot
	lastProbe                  int
	debt, budget, start, ready int
	voted                      bool
}

// Reader holds a bounded private history over eight topics of four
// contributors each. Use a single owner per reader, and share the tables.
type Reader struct {
	bank             *Tables
	mode             Mode
	topics           [8]topic
	turn             int
	trial, remaining int
	signal           int
	pending          Round
}

// NewReader starts an empty history for one independent population.
func (m *Tables) NewReader(method Mode) (*Reader, error) {
	if m == nil || !m.ready {
		return nil, errors.New("routing: missing training tables")
	}
	switch method {
	case Alarm, Lifelong, Targeted, FixedRecurring, FixedRandom, FixedHalf, Adaptive:
	default:
		return nil, errors.New("routing: unsupported policy")
	}
	r := &Reader{bank: m, mode: method, trial: -1}
	for i := range r.topics {
		r.topics[i].lastProbe = -1
	}
	return r, nil
}

// Fork copies only a settled state. Future grades stay private to each reader.
func (r *Reader) Fork() (*Reader, error) {
	if r.bank == nil || r.pending.owner != nil {
		return nil, errors.New("routing: need a settled reader")
	}
	fresh := *r
	return &fresh, nil
}

func (s *slot) wins() int { return bits.OnesCount8(uint8(s.history)) }
func (t *topic) leader() int {
	best := 0
	for i := 1; i < 4; i++ {
		if t.sources[i].wins() > t.sources[best].wins() {
			best = i
		}
	}
	return best
}

func (t *topic) alternative(lead int) int {
	best := (lead + 1) % 4
	for i := range t.sources {
		if i != lead && t.sources[i].stamp < t.sources[best].stamp {
			best = i
		}
	}
	return best
}

func (r *Reader) weight() int {
	switch r.mode {
	case FixedRecurring:
		return 2000
	case FixedRandom:
		return 0
	case FixedHalf:
		return 1000
	case Adaptive:
		return min(2000, max(0, 1000+r.signal))
	default:
		return -1
	}
}

// Open seals the next eight choices. A second call before Resolve fails.
func (r *Reader) Open() (Round, error) {
	if r.bank == nil || r.pending.owner != nil || r.turn >= 1_000_000_000 {
		return Round{}, errors.New("routing: unavailable or unresolved reader")
	}
	q := Round{Turn: r.turn, Probe: -1, Weight: r.weight(), owner: r}
	if r.turn < 64 {
		for i := range q.Sources {
			q.Sources[i] = r.turn % 4
		}
	} else {
		for d := range r.topics {
			q.Sources[d] = r.topics[d].leader()
		}
		if r.turn < 160 {
			q.Probe = r.riskProbe(q.Sources)
		} else {
			// Error-triggered bursts preempt voluntary trials, oldest first.
			for d := range r.topics {
				t := &r.topics[d]
				if t.budget > 0 && (q.Probe < 0 || t.start < r.topics[q.Probe].start) {
					q.Probe = d
				}
			}
			if q.Probe >= 0 {
				r.trial, r.remaining = -1, 0
			} else if r.mode != Alarm {
				if r.remaining == 0 && (r.turn-160)%8 == 0 {
					r.startTrial(q)
				}
				if r.trial >= 0 {
					q.Probe = r.trial / 4
				}
			}
		}
		if d := q.Probe; d >= 0 {
			if r.trial >= 0 {
				q.Sources[d] = r.trial % 4
			} else {
				q.Sources[d] = r.topics[d].alternative(q.Sources[d])
			}
		}
	}
	r.pending = q
	return q, nil
}

// Resolve commits exactly one verified binary grade per selected source.
// An invalid ticket leaves the pending batch and every count unchanged.
func (r *Reader) Resolve(q Round, hits [8]bool) error {
	if q.owner != r || q != r.pending {
		return errors.New("routing: stale, altered or foreign round")
	}
	for d, j := range q.Sources {
		t := &r.topics[d]
		s := &t.sources[j]
		s.seen++
		s.stamp = r.turn
		s.history <<= 1
		if hits[d] {
			s.hits++
			s.history++
		}
		switch r.mode {
		case Targeted:
			r.observeRank(t, j, hits[d])
		case Adaptive, FixedRecurring, FixedRandom, FixedHalf:
			r.observeSignal(t, j, hits[d])
		}
		if d*4+j == r.trial {
			r.remaining--
			keep, _ := rules.ContinueTrial(hits[d], t.leader() == j, uint64(r.remaining))
			if !keep {
				r.trial, r.remaining = -1, 0
			}
		}
		if d == q.Probe {
			t.lastProbe = r.turn
		}
		if r.turn >= 160 {
			t.grade(r.turn, d == q.Probe, hits[d])
		}
	}
	r.turn++
	if r.turn%64 == 0 && q.Weight >= 0 {
		// Round halves up even for negative evidence.
		r.signal = int(math.Floor(float64(r.signal*850)/1000 + .5))
	}
	r.pending = Round{}
	return nil
}

func (t *topic) grade(turn int, probe, hit bool) {
	if t.budget > 0 {
		if probe {
			t.budget--
			if t.budget == 0 {
				t.ready = turn + 65
				t.start = 0
			}
		}
		return
	}
	if turn < t.ready || probe {
		return
	}
	if hit {
		t.debt = max(0, t.debt-2)
	} else {
		t.debt += 3
	}
	if restart, _ := rules.Restart(uint64(t.debt)); restart {
		t.debt = 0
		t.budget = 12
		t.start = turn + 1
	}
}
