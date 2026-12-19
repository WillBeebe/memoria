package study

import (
	"fmt"
	"slices"

	"github.com/WillBeebe/memoria/pulse"
)

// Scale drives the public event API. No hidden assignment to detector state.
// Only the final diagnostic takes a graph-wide snapshot.
func Scale(n int) ([]int, error) {
	edges := make([]pulse.Edge, 0, 2*n)
	for j := 1; j < n; j++ {
		edges = append(edges, pulse.Edge{A: (j - 1) / 2, B: j})
	}
	for j := n / 2; j < n-1; j++ {
		edges = append(edges, pulse.Edge{A: j, B: j + 1})
	}
	edges = append(edges, pulse.Edge{A: n / 2, B: n - 1})
	s, err := pulse.New(pulse.Config{Nodes: n, Slots: 8, Timeout: 12, Start: 100, Mode: pulse.Adaptive, Invite: true}, edges)
	if err != nil {
		return nil, err
	}
	if err = s.Wake(0, 1); err != nil {
		return nil, err
	}
	for _, t := range []int64{0, 4, 5} {
		r, _, ok, err := s.Take(t)
		if !ok || err != nil || r.Node != 1 {
			return nil, fmt.Errorf("unexpected wake at %d", t)
		}
		if _, err = s.Reply(t+1, r, r.Tasks); err != nil {
			return nil, err
		}
	}
	var active []int
	var tickets []pulse.Ticket
	for {
		r, _, ok, err := s.Take(6)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		active = append(active, r.Node)
		tickets = append(tickets, r)
	}
	for _, r := range tickets {
		if _, err = s.Reply(7, r, r.Tasks); err != nil {
			return nil, err
		}
	}
	slices.Sort(active)
	z, _, err := s.Snapshot(7)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(active, []int{0, 1, 3, 4}) || z.Requests != 7 || z.Alerts != 1 || z.Invitations != 3 || z.Advanced != 4 || z.SleepTicks != int64(7*n-7) {
		return nil, fmt.Errorf("fanout error %v %+v", active, z)
	}
	return active, nil
}
