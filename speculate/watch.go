package speculate

import (
	"errors"
	"github.com/WillBeebe/memoria/speculate/rules"
)

// Policy is fixed when installing a prediction. The first three policies
// are controls. Alert levels compare both tails of the stored distribution.
type Policy int

const (
	Frozen Policy = iota
	Periodic
	Continuous
	Sensitive
	Selective
	Strict
)

// Monitor belongs to a single local event loop. It never receives a future
// trajectory. A newer receipt supersedes any outstanding older event.
type Monitor struct {
	plan                      Plan
	policy                    Policy
	last, previous, processed int
}

func Install(plan Plan, p Policy) (*Monitor, error) {
	if p < Frozen || p > Strict || plan.Origin < 0 || plan.Origin >= Nodes || plan.At < 0 || plan.At > Last || plan.At%Every != 0 {
		return nil, errors.New("invalid monitor")
	}
	return &Monitor{plan: plan, policy: p, last: plan.At}, nil
}
func (m *Monitor) Targets() [K]int { return m.plan.Targets }

// Event is a request for attention, never an observation for the training bank.
type Event struct {
	owner          *Monitor
	tick, position int
	repeat         bool
}

func side(p Plan, t, position, level int) int {
	d := (position + Nodes - p.Origin) % Nodes
	b := p.Bands[t/Every-1][level]
	if d < b.Low {
		return -1
	}
	if d > b.High {
		return 1
	}
	return 0
}

// Check reads only the stored band and the arriving neighbor receipt. It
// cannot run another walk. An absent receipt never supplies a second vote.
func (m *Monitor) Check(t, position int) (Event, bool, error) {
	if t < Every || t > Last || t%Every != 0 || position < 0 || position >= Nodes {
		return Event{}, false, errors.New("invalid receipt")
	}
	if t <= m.last {
		return Event{}, false, nil
	}
	e := Event{m, t, position, false}
	wake := m.policy == Continuous || m.policy == Periodic && t%250 == 0
	if m.policy >= Sensitive {
		direction := side(m.plan, t, position, int(m.policy-Sensitive))
		wake = must(rules.Wake(t > m.last, direction != 0))
		e.repeat = t-m.last == Every && direction != 0 && m.previous == direction
		m.previous = direction
	}
	m.last = t
	if !wake {
		return Event{}, false, nil
	}
	return e, true, nil
}

// Resolve rechecks the stored forecast before spending a graph walk.
// Return values distinguish a revised forecast from changed recommendations.
func (m *Monitor) Resolve(g *Graph, e Event) (revised, changed bool, err error) {
	if e.owner != m || e.tick != m.last || e.tick <= m.plan.At || e.tick <= m.processed {
		return false, false, errors.New("stale or foreign wake")
	}
	if m.policy >= Sensitive {
		level := int(m.policy - Sensitive)
		outside := side(m.plan, e.tick, e.position, level) != 0
		severe := side(m.plan, e.tick, e.position, level+1) != 0
		if !must(rules.Revise(e.tick == m.last, outside, severe, e.repeat)) {
			m.processed = e.tick
			return false, false, nil
		}
	}
	w, err := g.Predict(e.position, e.tick, Adaptive)
	if err != nil {
		return false, false, err
	}
	changed = m.plan.Targets != w.Plan.Targets
	m.plan = w.Plan
	m.previous = 0
	m.processed = e.tick
	return true, changed, nil
}

// Prediction returns a copy of the current forecast for inspection.
func (m *Monitor) Prediction() Plan { return m.plan }
