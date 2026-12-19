package neighborhood

import (
	"errors"

	"github.com/WillBeebe/memoria/neighborhood/internal/policy"
)

type Mode uint8

const (
	Selective Mode = iota
	AlwaysAsk
	NoContext
)

// Lookup must attest only to this subject's schedule for this window.
// A missing or stale reply cannot explain a surprise.
type Lookup func(tick uint64, subject Address) (scheduled, current bool)

type Event struct {
	Tick                                   uint64
	Subject, Observer                      Address
	Corroborated                           bool `json:",omitempty"`
	AskedPeer                              bool `json:",omitempty"`
	PeerGroup                              int  `json:",omitempty"`
	Bounds                                 Bounds
	Count                                  int
	Asked, Confirmed, Explained, Forwarded bool
}

// Assess compares one complete observation with an address-specific forecast.
// Scheduled activity can only explain a reading inside its calibrated range.
func (b Bounds) Assess(tick uint64, a Address, value int, mode Mode, ask Lookup) (Event, error) {
	cap := capacity(a.Level)
	if !a.Valid() || mode > NoContext || tick == 0 || value < 0 || value > cap || b.Routine < 0 || b.Routine > cap || b.Scheduled < 0 || b.Scheduled > cap {
		return Event{}, errors.New("neighborhood: invalid observation or prediction")
	}
	action, err := policy.Decide(a.Level == 0, uint64(value), uint64(b.Routine), uint64(b.Scheduled))
	if err != nil {
		return Event{}, err
	}
	e := Event{Tick: tick, Subject: a, Observer: a.Observer(), Bounds: b, Count: value}
	if mode == AlwaysAsk || mode == Selective && action == policy.RequestInspect {
		if ask != nil {
			on, ok := ask(tick, a)
			e.Asked = true
			e.Confirmed = ok && on
		}
	}
	e.Forwarded, err = policy.Escalate(action, e.Confirmed)
	e.Explained = action == policy.RequestInspect && !e.Forwarded
	return e, err
}

type Activity struct{ Checks, Questions, Explained, Sent int }
type Result struct {
	PeerQuestions, Promotions int
	ByLevel                   [Levels]Activity
	forwarded                 [Subjects]bool
}

func (r *Result) Sent(a Address) bool              { return a.Valid() && r.forwarded[a.id()] }
func (r *Result) Root() bool                       { return r.ByLevel[Levels-1].Sent > 0 }
func (r *Result) SameDecisions(other *Result) bool { return r.forwarded == other.forwarded }

// Engine belongs to a single event loop. Each input frame represents one
// complete tick. A subject has exactly one slot, preventing duplicate votes.
type Engine struct {
	consult bool
	peers   [Leaves / Branch]uint8
	model   *Model
	mode    Mode
	last    uint64
}

func New(m *Model, mode Mode) (*Engine, error) {
	if m == nil || !m.ready || mode > NoContext {
		return nil, errors.New("neighborhood: missing model or invalid mode")
	}
	return &Engine{model: m, mode: mode}, nil
}

// Step wakes a parent only on the first unresolved child report. Count
// distinct children before invoking that parent once. Empty sibling groups
// need no checks. AlwaysAsk visits every group for the equivalence control.
func (s *Engine) Step(tick uint64, late []uint8, ask Lookup, trace func(Event)) (Result, error) {
	if s.model == nil || tick <= s.last || len(late) != Leaves {
		return Result{}, errors.New("neighborhood: stale or incomplete window")
	}
	for _, v := range late {
		if v > Nodes {
			return Result{}, errors.New("neighborhood: invalid late count")
		}
	}
	s.last = tick
	peers, consult := s.peers, s.consult
	var out Result
	var values [Subjects]uint8
	var queue [Subjects - Leaves]int
	head, tail := 0, 0
	for level := range Levels {
		n := Size(level)
		sparse := level > 0 && s.mode != AlwaysAsk
		if sparse {
			n = tail - head
		}
		stat := &out.ByLevel[level]
		for idx := range n {
			i := idx
			if sparse {
				i = queue[head]
				head++
			}
			a := Address{level, i}
			value := values[a.id()]
			if level == 0 {
				value = late[i]
			}
			e, err := s.model.limits[a.id()].Assess(tick, a, int(value), s.mode, ask)
			if err != nil {
				return Result{}, err
			}
			if level == 1 && value == 1 && consult {
				out.PeerQuestions++
				peer := int(peers[i])
				e.AskedPeer = true
				e.PeerGroup = peer
				e.Corroborated, err = policy.Corroborate(uint64(value), uint64(values[start[1]+peer]))
				if err != nil {
					return Result{}, err
				}
				if e.Corroborated {
					e.Forwarded = true
					out.Promotions++
				}
			}
			stat.Checks++
			if e.Asked {
				stat.Questions++
			}
			if e.Explained {
				stat.Explained++
			}
			if trace != nil && (e.Forwarded || e.Explained || e.Asked || e.AskedPeer) {
				trace(e)
			}
			if !e.Forwarded {
				continue
			}
			out.forwarded[a.id()] = true
			stat.Sent++
			if level+1 < Levels {
				parent := i / Branch
				id := start[level+1] + parent
				if values[id] == 0 && s.mode != AlwaysAsk {
					queue[tail] = parent
					tail++
				}
				values[id]++
			}
		}
	}
	return out, nil
}

// Pairing chooses a fixed peer in another district. The two observations
// come from disjoint subtrees in the same window. A positive reply allows
// one local report. A peer's evidence is never copied into the local count.
type Pairing uint8

const (
	Isolated    Pairing = 0
	WithinZone  Pairing = 32
	AcrossZones Pairing = 64
	Spread      Pairing = 1
)

func NewWithPeers(m *Model, mode Mode, p Pairing) (*Engine, error) {
	if p != Isolated && p != WithinZone && p != AcrossZones && p != Spread {
		return nil, errors.New("neighborhood: invalid peer topology")
	}
	s, err := New(m, mode)
	if err != nil {
		return nil, err
	}
	s.consult = p != Isolated
	for i := range s.peers {
		mask := uint64(p)
		if p == Spread {
			mask, err = policy.DistrictMask(uint64(i & 3))
			if err != nil {
				return nil, err
			}
		}
		s.peers[i] = uint8(i) ^ uint8(mask)
	}
	return s, nil
}

// Routes is a directed peer choice for every group. A group can ask only
// outside its own district. Different groups may choose the same peer.
type Routes [Leaves / Branch]uint8

// SetRoutes copies a complete plan before processing a window. A malformed
// update leaves all previous choices intact. Use on the owning event loop.
func (s *Engine) SetRoutes(routes Routes) error {
	for i, j := range routes {
		if int(j) >= len(routes) || i/Branch == int(j)/Branch {
			return errors.New("neighborhood: peer must be in a different district")
		}
	}
	s.peers = routes
	s.consult = true
	return nil
}

// Routes returns a copy of the current choices and reports whether enabled.
func (s *Engine) Routes() (Routes, bool) { return s.peers, s.consult }
