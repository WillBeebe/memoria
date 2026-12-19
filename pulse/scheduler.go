// Package pulse collects pair evidence on independent clocks. Callers provide
// the clock and transport. The scheduler never polls the graph for work.
package pulse

//go:generate sh -c "faric go -package rules policy.fari >rules/policy_gen.go"
//go:generate sh -c "faric go -package receipts receipts.fari >receipts/rules_gen.go"
//go:generate sh -c "faric table receipts.fari >receipts/table.json"

import (
	"container/heap"
	"errors"
	"math"
	"sync"

	"github.com/WillBeebe/memoria/pulse/receipts"
	"github.com/WillBeebe/memoria/pulse/rules"
)

type Mode uint8

const (
	Eager Mode = iota
	FixedRest
	Adaptive
)

type Config struct {
	Nodes, Slots int
	Timeout      int64
	Start        int64 // initial wake tick
	Mode         Mode
	Invite       bool
}

type Edge struct{ A, B int }

// Ticket identifies a single request. Use its value unchanged when replying.
type Ticket struct {
	Node, Tasks    int
	Sent, Deadline int64
	Ordinal        uint64
	Invited        bool
	owner          *Scheduler
}

type Stats struct {
	Requests, Tasks, Replies, Expired, Alerts, Invitations, Advanced int64
	SleepTicks, MaxGap                                               int64
	InFlight, Peak                                                   int
}

type node struct {
	id, index, pressure              int
	at, last, restAt                 int64
	order, ordinal                   uint64
	linked, pending, urgent, invited bool
	ticket                           Ticket
}

// The same node occupies one slot in exactly one heap.
type queue []*node

func (q queue) Len() int { return len(q) }
func (q queue) Less(i, j int) bool {
	a, b := q[i], q[j]
	return a.at < b.at || a.at == b.at && a.order < b.order
}
func (q queue) Swap(i, j int) { q[i], q[j] = q[j], q[i]; q[i].index = i; q[j].index = j }
func (q *queue) Push(x any)   { n := x.(*node); n.index = len(*q); *q = append(*q, n) }
func (q *queue) Pop() any {
	a := *q
	i := len(a) - 1
	n := a[i]
	a[i] = nil
	*q = a[:i]
	return n
}

// Scheduler is safe for concurrent callers. Use nondecreasing ticks from
// one monotonic clock. Keep network operations outside scheduler calls.
type Scheduler struct {
	mu          sync.Mutex
	cfg         Config
	nodes       []node
	adj         [][]int
	ready, live queue
	now         int64
	order       uint64
	stats       Stats
	watchUntil  int64
}

var (
	ErrTime  = errors.New("invalid or decreasing tick")
	ErrReply = errors.New("expired, foreign, modified or already resolved ticket")
	ErrCount = errors.New("agreement count outside requested prefix")
)

func New(c Config, edges []Edge) (*Scheduler, error) {
	if c.Nodes < 1 || c.Slots < 1 || c.Slots > c.Nodes || c.Timeout < 1 || c.Timeout > math.MaxInt32 ||
		c.Mode > Adaptive || c.Start < 0 || c.Start > math.MaxInt64/int64(c.Nodes) {
		return nil, errors.New("invalid scheduler configuration")
	}
	s := &Scheduler{cfg: c, nodes: make([]node, c.Nodes), adj: make([][]int, c.Nodes), ready: make(queue, c.Nodes), live: make(queue, 0, c.Slots)}
	seen := make(map[Edge]bool, len(edges))
	for _, e := range edges {
		if e.A > e.B {
			e.A, e.B = e.B, e.A
		}
		if e.A < 0 || e.B >= c.Nodes || e.A == e.B || seen[e] {
			return nil, errors.New("invalid or repeated edge")
		}
		seen[e] = true
		s.adj[e.A] = append(s.adj[e.A], e.B)
		s.adj[e.B] = append(s.adj[e.B], e.A)
	}
	for i := range s.nodes {
		n := &s.nodes[i]
		n.id = i
		n.index = i
		n.at = c.Start
		n.order = uint64(i)
		s.ready[i] = n
	}
	s.order = uint64(c.Nodes)
	s.stats.SleepTicks = c.Start * int64(c.Nodes)
	return s, nil
}

// Every argument to the generated rules is bounded by construction.
// A generator contract violation is an implementation error.
func checked[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func (s *Scheduler) enqueue(n *node, t int64) {
	n.pending = false
	n.ticket = Ticket{}
	gap := int64(checked(rules.RestTicks(uint64(s.cfg.Mode), uint64(n.pressure), n.urgent || n.invited)))
	n.urgent = false
	s.stats.SleepTicks += gap
	n.restAt = t
	n.at = t + gap
	n.order = s.order
	s.order++
	heap.Push(&s.ready, n)
}

func (s *Scheduler) advance(t int64) error {
	if t < s.now || t > math.MaxInt64-s.cfg.Timeout-3 {
		return ErrTime
	}
	s.now = t
	for len(s.live) > 0 && s.live[0].at <= t {
		n := heap.Pop(&s.live).(*node)
		s.stats.Expired++
		s.enqueue(n, n.at)
	}
	return nil
}

// Take returns one due job or the next time a timer can change eligibility.
// A successful call occupies one slot until response or expiry. Drain all
// due replies before taking the next wave when using a simulated clock.
func (s *Scheduler) Take(t int64) (Ticket, int64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.advance(t); err != nil {
		return Ticket{}, 0, false, err
	}
	if s.watchUntil != 0 && t >= s.watchUntil {
		return Ticket{}, s.watchUntil, false, nil
	}
	if len(s.live) == s.cfg.Slots || s.ready[0].at > t {
		next := int64(math.MaxInt64)
		if len(s.live) > 0 {
			next = s.live[0].at
		}
		if len(s.live) < s.cfg.Slots {
			next = min(next, s.ready[0].at)
		}
		return Ticket{}, next, false, nil
	}
	n := heap.Pop(&s.ready).(*node)
	var q uint64
	if s.watchUntil == 0 {
		q = checked(rules.RequestSize(uint64(n.pressure), n.invited))
	}
	n.ordinal++
	n.ticket = Ticket{n.id, int(q), t, t + s.cfg.Timeout, n.ordinal, n.invited, s}
	n.invited = false
	n.pending = true
	n.at = n.ticket.Deadline
	n.order = s.order
	s.order++
	heap.Push(&s.live, n)
	s.stats.Requests++
	s.stats.Tasks += int64(q)
	s.stats.Peak = max(s.stats.Peak, len(s.live))
	s.stats.MaxGap = max(s.stats.MaxGap, t-n.last)
	n.last = t
	return n.ticket, 0, true, nil
}

func (s *Scheduler) wake(n *node, invitation bool) {
	if invitation {
		n.invited = true
		s.stats.Invitations++
	}
	earliest := max(s.now, n.restAt)
	switch checked(receipts.WakeAction(n.pending, n.at > earliest)) {
	case receipts.WakeLatch:
		n.urgent = true
	case receipts.WakeAdvance:
		s.stats.SleepTicks -= n.at - earliest
		s.stats.Advanced++
		n.at = earliest
		n.order = s.order
		s.order++
		heap.Fix(&s.ready, n.index)
	}
}

// Wake moves an external local observation forward. It cannot change a
// vote or create a second outstanding ticket.
func (s *Scheduler) Wake(t int64, id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watchUntil != 0 && t >= s.watchUntil {
		return ErrTime
	}
	if id < 0 || id >= len(s.nodes) {
		return errors.New("unknown neighborhood")
	}
	if err := s.advance(t); err != nil {
		return err
	}
	s.wake(&s.nodes[id], false)
	return nil
}

// Reply returns the new vote. Agreement refers to the task at dispatch.
// A reply at its deadline is late. No votes are inferred from missing data.
func (s *Scheduler) Reply(t int64, r Ticket, agree int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watchUntil != 0 || r.owner != s || r.Node < 0 || r.Node >= len(s.nodes) {
		return false, ErrReply
	}
	n := &s.nodes[r.Node]
	if !n.pending || n.ticket != r {
		return false, ErrReply
	}
	if err := s.advance(t); err != nil {
		return false, err
	}
	ok := checked(receipts.AcceptReply(n.pending && n.ticket == r, t < r.Deadline, agree >= 0 && agree <= r.Tasks))
	if !ok {
		if t >= r.Deadline {
			return false, ErrReply
		}
		return false, ErrCount
	}
	heap.Remove(&s.live, n.index)
	s.stats.Replies++
	delta := 2000*agree - 1045*r.Tasks
	if n.linked {
		delta = -delta
	}
	old := uint64(n.pressure)
	n.pressure = max(0, n.pressure+delta)
	after := uint64(n.pressure)
	if checked(rules.NotifyPeers(old, after, r.Invited)) {
		s.stats.Alerts++
		if s.cfg.Invite {
			for _, j := range s.adj[n.id] {
				s.wake(&s.nodes[j], true)
			}
		}
	}
	if checked(rules.FlipVote(after)) {
		n.linked = !n.linked
		n.pressure = 0
	}
	s.enqueue(n, max(t, r.Sent+1))
	return n.linked, nil
}

// Snapshot is an explicit O(N) diagnostic. Ordinary Take, Wake and Reply
// do not traverse sleeping nodes. Include the horizon in max-gap statistics.
func (s *Scheduler) Snapshot(t int64) (Stats, []bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.advance(t); err != nil {
		return Stats{}, nil, err
	}
	z := s.stats
	z.InFlight = len(s.live)
	votes := make([]bool, len(s.nodes))
	for i := range s.nodes {
		n := &s.nodes[i]
		votes[i] = n.linked
		z.MaxGap = max(z.MaxGap, t-n.last)
		if !n.pending && n.at > t {
			z.SleepTicks -= n.at - max(t, n.restAt)
		}
	}
	return z, votes, nil
}
