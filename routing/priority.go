package routing

import (
	"math/bits"

	"github.com/WillBeebe/memoria/routing/internal/rules"
)

// Count the lower bounds reached. All training table axes are ordinal.
func bin(value int, bounds ...int) int {
	for i, b := range bounds {
		if value < b {
			return i
		}
	}
	return len(bounds)
}

// One probe per round for 96 rounds, reserving every fourth for the
// longest waiting topic. Remaining ties favor the lowest topic index.
func (r *Reader) riskProbe(leaders [8]int) int {
	pick, high := -1, -1
	for d, j := range leaders {
		t := &r.topics[d]
		lead, ch := &t.sources[j], &t.sources[t.alternative(j)]
		wins := lead.wins()
		gap := wins - ch.wins()
		trend := 2*bits.OnesCount32(lead.history&15) - wins
		cell := 18*bin(wins, 5, 6, 7) + 6*bin(gap, 2, 4) + 3*bin(r.turn-ch.stamp, 24) + bin(trend, 0, 1)
		value := r.bank.risk[cell]
		if r.turn%4 == 0 {
			value = 0
		}
		if value > high || value == high && t.lastProbe < r.topics[pick].lastProbe {
			pick, high = d, value
		}
	}
	return pick
}

func (r *Reader) startTrial(q Round) {
	var best int64
	oldest := 0
	for d, j := range q.Sources {
		t := &r.topics[d]
		if r.turn < t.ready {
			continue
		}
		for i := range t.sources {
			age := r.turn - t.sources[i].stamp
			if i == j || age < 32 {
				continue
			}
			value := r.priority(t, j, i, age, q.Weight)
			if value > 0 && (value > best || value == best && age > oldest) {
				r.trial, r.remaining = d*4+i, 8
				oldest, best = age, value
			}
		}
	}
}

func (t *topic) rival(i int) bool {
	for j := range t.sources {
		if j != i && t.sources[j].stage > 0 {
			return true
		}
	}
	return false
}

func (r *Reader) priority(t *topic, j, i, age, weight int) int64 {
	a, b := &t.sources[j], &t.sources[i]
	if weight >= 0 {
		// The two frozen return estimates see the same cell. Only their blend
		// depends on the evidence signal, never on the hidden schedule.
		level := bin(100*(b.hits+2), 46*(b.seen+4), 66*(b.seen+4))
		if b.stage > 0 {
			level = 3
		} else if level < 2 && t.rival(i) {
			level = 4
		}
		cell := 24*level + 8*bin(bits.OnesCount32(a.history), 22, 28) + 4*bin(b.wins(), 4) + bin(age, 64, 128, 256)
		w := int64(weight)
		return r.bank.recurring[cell]*w + r.bank.unpredictable[cell]*(2000-w) - 500000*2000
	}
	if r.mode == Targeted && r.signal >= 4 {
		n := min(b.seen, 64)
		level := bin(100*b.early, 42*n, 50*n, 63*n)
		if b.stage > 0 {
			level = 4
		} else if t.rival(i) {
			level = 5
		}
		cell := 18*level + 6*bin(b.wins(), 3, 5) + bin(age, 64, 96, 128, 192, 384)
		if r.bank.rank[cell] < 60000 {
			return 0
		}
		return r.bank.rank[cell]
	}
	// Lifetime control, also used by targeting before the first strong vote.
	n, m := a.seen+4, b.seen+4
	x := bin(100*(a.hits+2), 62*n, 71*n, 82*n)
	y := bin(100*(b.hits+2), 46*m, 65*m, 75*m)
	cell := 48*x + 12*y + 6*bin(b.seen, 64) + 3*bin(a.wins(), 6) + bin(age, 128, 512)
	return r.bank.life[cell]
}

// Distinct non-overlapping 128-consultation blocks. Each topic votes once.
func (r *Reader) observeRank(t *topic, i int, hit bool) {
	s := &t.sources[i]
	if hit {
		if s.seen <= 64 {
			s.early++
		}
		s.partial++
	}
	if s.seen%128 != 0 {
		return
	}
	if s.partial >= 116 {
		s.stage = 1
	}
	if s.partial >= 118 && !t.voted {
		best := 0
		for j := range t.sources {
			if j != i {
				best = max(best, bits.OnesCount32(t.sources[j].history))
			}
		}
		r.signal += min(4, max(-4, best-22))
		t.voted = true
	}
	s.partial = 0
}

// A sustained streak casts only one vote. The Fari transition re-arms
// the source only after a weak block. No other source receives this grade.
func (r *Reader) observeSignal(t *topic, i int, hit bool) {
	s := &t.sources[i]
	if hit {
		if s.seen <= 16 {
			s.early++
		}
		s.partial++
	}
	if s.seen%64 != 0 {
		return
	}
	phase, _ := rules.NextStage(uint64(s.stage), uint64(s.partial))
	if phase == 2 && s.stage != 2 {
		cell := 4*bin(s.early, 8, 11) + s.stage
		if t.rival(i) {
			cell += 2
		}
		r.signal = min(4000, max(-4000, r.signal+r.bank.evidence[cell]))
	}
	s.stage = int(phase)
	s.partial = 0
}
