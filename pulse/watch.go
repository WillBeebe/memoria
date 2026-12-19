package pulse

import (
	"container/heap"
	"errors"
	"math"
)

// NewWatchers parks every observer until Wake or the exclusive end of the
// session. Watch tickets carry no pair evidence. A timeout requeues the
// unresolved event instead of counting it as evidence.
func NewWatchers(nodes, slots int, timeout, until int64) (*Scheduler, error) {
	if until <= 0 || until > math.MaxInt64-timeout-3 || timeout < 1 {
		return nil, errors.New("invalid watch horizon")
	}
	s, err := New(Config{Nodes: nodes, Slots: slots, Timeout: timeout, Start: until}, nil)
	if err != nil {
		return nil, err
	}
	s.watchUntil = until
	return s, nil
}

// Park acknowledges one event and returns a watcher to sleep. If an event
// arrived during processing, one follow-up remains queued.
func (s *Scheduler) Park(t int64, r Ticket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watchUntil == 0 || r.owner != s || r.Node < 0 || r.Node >= len(s.nodes) {
		return ErrReply
	}
	n := &s.nodes[r.Node]
	if !n.pending || n.ticket != r {
		return ErrReply
	}
	if err := s.advance(t); err != nil {
		return err
	}
	if !n.pending || t >= r.Deadline {
		return ErrReply
	}
	heap.Remove(&s.live, n.index)
	n.ticket = Ticket{}
	n.pending = false
	s.stats.Replies++
	n.restAt = t
	n.at = max(t, s.watchUntil)
	if n.urgent {
		n.at = t
		n.urgent = false
	}
	s.stats.SleepTicks += n.at - t
	n.order = s.order
	s.order++
	heap.Push(&s.ready, n)
	return nil
}
