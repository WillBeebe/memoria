package routing

import (
	"errors"
	"math/bits"
	"strings"

	"github.com/WillBeebe/memoria/routing/internal/rules"
)

// Counts holds independent, resolved successes and failures.
type Counts struct{ Hits, Misses int }

func (c Counts) valid() bool {
	return c.Hits >= 0 && c.Hits <= 1_000_000_000 && c.Misses >= 0 && c.Misses <= 1_000_000_000-c.Hits
}
func (c Counts) total() int { return c.Hits + c.Misses }

// Promote allows a peer to change the top choice only on a private shortlist.
// Count only disagreements where exactly one of reader and peer was correct.
// Hits are wins by the peer. A missing shortlist or empty first choice abstains.
func Promote(reader, peer string, shortlist []string, recommendation string, disagreements Counts) string {
	if len(shortlist) == 0 || shortlist[0] == "" {
		return ""
	}
	own := shortlist[0]
	if !name(reader) || !name(peer) || !disagreements.valid() || recommendation == "" {
		return own
	}
	ok, err := rules.Consult(reader == peer, uint64(disagreements.Hits), 2*uint64(disagreements.Misses))
	if err == nil && ok {
		for _, choice := range shortlist {
			if choice == recommendation {
				return choice
			}
		}
	}
	return own
}

// Reliance chooses among four report strengths (0, 1/4, 1/2, 1) measured on
// the same reader and calibration problems. Ties choose the weaker strength.
// Incomplete comparisons disable assistance.
func Reliance(trials [4]Counts) float64 {
	best := 0
	for i, c := range trials {
		if !c.valid() || c.total() == 0 || c.total() != trials[0].total() {
			return 0
		}
		if c.Hits > trials[best].Hits {
			best = i
		}
	}
	return [4]float64{0, .25, .5, 1}[best]
}

// LaneAccuracy assigns one prior observation to each of eight possible reports.
// A missing or invalid history receives chance accuracy.
func LaneAccuracy(c Counts) float64 {
	if !c.valid() {
		return 1.0 / 8
	}
	return float64(c.Hits+1) / float64(c.total()+8)
}

func name(s string) bool { return len(s) > 0 && len(s) <= 128 && strings.TrimSpace(s) == s }

type record struct {
	hits int
	tail uint32
}
type panel struct {
	total   int
	records map[string]record
}

// Ledger tracks up to 128 (topic,source) cells for one room and reader.
// Its zero value is usable. A single owner grades complete, matched rows.
// For settings with feedback only on chosen sources use a Reader instead.
type Ledger struct {
	cells  int
	panels map[string]*panel
}

// Observe accepts all source outcomes for the next independent problem
// atomically. A topic's first row fixes its sources. expected is the number
// of earlier rows for that topic. Sealed forecasts are never valid grades.
func (l *Ledger) Observe(topic string, expected int, grades map[string]bool) error {
	if !name(topic) || len(grades) == 0 || len(grades) > 128 || expected < 0 || expected >= 1_000_000_000 {
		return errors.New("routing: invalid observation")
	}
	p := l.panels[topic]
	if p == nil {
		if expected != 0 || l.cells+len(grades) > 128 {
			return errors.New("routing: stale or full ledger")
		}
		p = &panel{records: make(map[string]record, len(grades))}
	} else if p.total != expected || len(grades) != len(p.records) {
		return errors.New("routing: unmatched or stale row")
	}
	for source := range grades {
		if _, exists := p.records[source]; !name(source) || expected > 0 && !exists {
			return errors.New("routing: invalid or changed source")
		}
	}
	if expected == 0 {
		if l.panels == nil {
			l.panels = make(map[string]*panel)
		}
		l.panels[topic] = p
		l.cells += len(grades)
	}
	for source, hit := range grades {
		c := p.records[source]
		c.tail <<= 1
		if hit {
			c.tail++
			c.hits++
		}
		p.records[source] = c
	}
	p.total++
	return nil
}

// Choice reports the evidence behind a smoothed binary forecast. An empty
// Source is an abstention. Pooled counts cover the same source in other topics.
type Choice struct {
	Source      string
	Hits, Total int64
	Pooled      bool
}

func (c Choice) Rate() float64 {
	if c.Total == 0 {
		return 0
	}
	return float64(c.Hits+1) / float64(c.Total+2)
}

func (l *Ledger) profile(topic, source string, width int) Choice {
	c := Choice{Source: source}
	if p := l.panels[topic]; p != nil {
		if v, ok := p.records[source]; ok {
			c.Hits, c.Total = int64(v.hits), int64(p.total)
			if width > 0 {
				c.Total = int64(min(width, p.total))
				c.Hits = int64(bits.OnesCount32(v.tail & ((1 << width) - 1)))
			}
			return c
		}
	}
	for _, p := range l.panels {
		if v, ok := p.records[source]; ok {
			c.Hits += int64(v.hits)
			c.Total += int64(p.total)
		}
	}
	c.Pooled = c.Total > 0
	return c
}

// Choose uses local evidence first for each candidate, falling back to that
// source's pooled history. Width 0 means lifetime, 1..32 selects a recent
// window. With an incumbent, require two complete local windows and a
// positive margin in wins before changing source. Exact ties favor the
// lexically first name unless the incumbent is protected.
func (l *Ledger) Choose(topic string, sources []string, width int, incumbent string, margin int) (Choice, error) {
	if !name(topic) || len(sources) > 128 || width < 0 || width > 32 || (incumbent == "" && margin != 0) || (incumbent != "" && (margin < 1 || margin > width)) {
		return Choice{}, errors.New("routing: invalid window or switch margin")
	}
	var best, prior Choice
	seen := make(map[string]bool, len(sources))
	for _, source := range sources {
		if !name(source) || seen[source] {
			return Choice{}, errors.New("routing: invalid or duplicate source")
		}
		seen[source] = true
		c := l.profile(topic, source, width)
		if source == incumbent {
			prior = c
		}
		if c.Total == 0 {
			continue
		}
		if incumbent != "" && (c.Pooled || c.Total < int64(width)) {
			continue
		}
		if best.Source == "" || c.Rate() > best.Rate() || c.Rate() == best.Rate() && source < best.Source {
			best = c
		}
	}
	if incumbent != "" {
		if prior.Total == 0 || prior.Pooled {
			return Choice{}, errors.New("routing: incumbent requires local history")
		}
		ok, err := rules.SwitchSource(prior.Total == int64(width) && best.Total == prior.Total, uint64(max(0, best.Hits-prior.Hits)), uint64(margin))
		if err != nil {
			return Choice{}, err
		}
		if !ok {
			return prior, nil
		}
	}
	return best, nil
}
