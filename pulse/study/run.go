// Package study runs a reproducible, virtual-time evidence service.
// Its oracle is private to the benchmark and absent from pulse's API.
package study

import (
	"fmt"
	"math"
	"math/bits"

	"github.com/WillBeebe/memoria/pulse"
)

const (
	Nodes = 64
	Ticks = 10000
	Jobs  = 512
	Seeds = 128
	First = 321000
	ttl   = 12
)

type Arm struct {
	Name                  string
	barrier, tail, invite bool
	mode                  pulse.Mode
	slots                 int
}

var arms = []Arm{
	{"uniform-barrier", true, false, true, pulse.Eager, 64},
	{"uniform-independent", false, false, true, pulse.Eager, 64},
	{"barrier", true, true, true, pulse.Eager, 64},
	{"independent", false, true, true, pulse.Eager, 64},
	{"fixed-rest", false, true, false, pulse.FixedRest, 64},
	{"adaptive-solo", false, true, false, pulse.Adaptive, 64},
	{"adaptive", false, true, true, pulse.Adaptive, 64},
	{"adaptive-16", false, true, true, pulse.Adaptive, 16},
}

func mix(x uint64) uint64 {
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

type world struct {
	key, cluster, solo uint64
	dates              [6]int
}

func makeWorld(seed int) world {
	key := mix(uint64(seed))
	w := world{key: key, cluster: bits.RotateLeft64(255, int(key%Nodes)), solo: bits.RotateLeft64(1, int(key%Nodes)+32)}
	for j := range w.dates {
		w.dates[j] = 500 + 1500*j + int(mix(key+uint64(j)+1)%301)
	}
	return w
}

func (w world) duration(ticket pulse.Ticket, tail bool) int {
	if !tail {
		return 1
	}
	// Service draws do not depend on the evidence stream or request width.
	x := mix(w.key^0x4000000000000000^uint64(ticket.Node)<<40^ticket.Ordinal) % 1000
	switch {
	case x < 970:
		return 1
	case x < 990:
		return 2
	case x < 999:
		return 8
	default:
		return ttl
	}
}

// Three independent binomial increments couple the 10, 32 and 128 prefixes.
// Cache the integer CDF so dispatch needs only a few comparisons.
var cdf [2][3][]uint64

func init() {
	for kind, p := range []float64{.5, .545} {
		for part, n := range []int{10, 22, 96} {
			v := math.Pow(1-p, float64(n))
			total := 0.0
			for i := 0; i < n; i++ {
				total += v
				cdf[kind][part] = append(cdf[kind][part], uint64(total*(1<<48)))
				v *= float64(n-i) * p / (float64(i+1) * (1 - p))
			}
		}
	}
}

func (w world) agreements(ticket pulse.Ticket, truth uint64) int {
	kind := truth >> ticket.Node & 1
	k := w.key ^ 0x8000000000000000 ^ uint64(ticket.Node)<<40 ^ uint64(ticket.Sent)<<4
	sum := 0
	for part, limit := range [3]int{10, 32, 128} {
		x := mix(k^uint64(part)) >> 16
		tab := cdf[kind][part]
		lo, hi := 0, len(tab)
		for lo < hi {
			mid := (lo + hi) / 2
			if x < tab[mid] {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		sum += lo
		if ticket.Tasks == limit {
			return sum
		}
	}
	panic("unknown width")
}

type result struct {
	Stats                               pulse.Stats
	Cluster, Isolated, Withdrawal       []int
	WrongTicks, FalsePairs, FalseStarts int
	ServiceTicks, Blocked               int64
}
type event struct {
	ticket pulse.Ticket
	agree  int
}
type fixed struct {
	Tasks, Independent, Barrier, Timeouts int64
}
type track struct {
	rounds                [Jobs]int64
	worker                [Nodes]int64
	total, count, expired int64
}

func (f *track) add(r pulse.Ticket, d int) {
	if r.Ordinal > Jobs {
		return
	}
	idx := r.Ordinal - 1
	f.rounds[idx] = max(f.rounds[idx], int64(d))
	f.worker[r.Node] += int64(d)
	f.count++
	f.total += int64(r.Tasks)
	if d == ttl {
		f.expired++
	}
}
func (f *track) summary() fixed {
	if f.count != Nodes*Jobs {
		panic("incomplete matched job set")
	}
	z := fixed{Tasks: f.total, Timeouts: f.expired}
	for _, t := range f.rounds {
		z.Barrier += t
	}
	for _, t := range f.worker {
		z.Independent = max(z.Independent, t)
	}
	return z
}

func ring() []pulse.Edge {
	edges := make([]pulse.Edge, Nodes)
	for i := range edges {
		edges[i] = pulse.Edge{A: i, B: (i + 1) % Nodes}
	}
	return edges
}

func simulate(w world, arm Arm, f *track) (result, [Ticks]uint64) {
	s, err := pulse.New(pulse.Config{Nodes: Nodes, Slots: arm.slots, Timeout: ttl, Mode: arm.mode, Invite: arm.invite}, ring())
	if err != nil {
		panic(err)
	}
	var r result
	var past [Ticks]uint64
	var calendar [ttl][]event
	for i := range calendar {
		calendar[i] = make([]event, 0, Nodes)
	}
	var truth, vote, visible uint64
	nextDate, release := 0, 0
	for t := 0; t < Ticks; t++ {
		if nextDate < len(w.dates) && t == w.dates[nextDate] {
			nextDate++
			truth ^= w.cluster | w.solo
		}
		// Arrivals at t were sampled at dispatch, even across a regime switch.
		// Deliver every completed request before issuing new ones. In the barrier
		// arm hold the public vote and next launch until the entire wave finishes.
		batch := calendar[t%ttl]
		for _, e := range batch {
			linked, err := s.Reply(int64(t), e.ticket, e.agree)
			if err != nil {
				panic(err)
			}
			bit := uint64(1) << e.ticket.Node
			if linked {
				vote |= bit
			} else {
				vote &^= bit
			}
		}
		calendar[t%ttl] = batch[:0]
		if !arm.barrier || t >= release {
			visible = vote
			for {
				a, _, ok, err := s.Take(int64(t))
				if err != nil {
					panic(err)
				}
				if !ok {
					break
				}
				d := w.duration(a, arm.tail)
				if f != nil {
					f.add(a, d)
				}
				if d < ttl {
					slot := (t + d) % ttl
					calendar[slot] = append(calendar[slot], event{a, w.agreements(a, truth)})
				}
				r.ServiceTicks += int64(min(d, Ticks-t))
				release = max(release, t+d)
			}
		}
		past[t] = visible
	}
	stats, _, err := s.Snapshot(Ticks)
	if err != nil {
		panic(err)
	}
	r.Stats = stats
	r.Blocked = Nodes*Ticks - stats.SleepTicks - r.ServiceTicks
	if r.Blocked < 0 || stats.Replies+stats.Expired+int64(stats.InFlight) != stats.Requests || stats.Peak > arm.slots {
		panic("invalid service accounting")
	}
	for t, v := range past {
		wrong := v &^ (w.cluster | w.solo)
		r.WrongTicks += bits.OnesCount64(wrong)
		if t > 0 {
			r.FalseStarts += bits.OnesCount64(wrong &^ past[t-1])
		}
	}
	var ever uint64
	for _, v := range past {
		ever |= v
	}
	r.FalsePairs = bits.OnesCount64(ever &^ (w.cluster | w.solo))
	for j, t := range w.dates {
		for mask := w.cluster | w.solo; mask != 0; mask &= mask - 1 {
			bit := mask & -mask
			d := onset(&past, t, bit, j%2 == 0)
			switch {
			case j%2 != 0:
				r.Withdrawal = append(r.Withdrawal, d)
			case bit == w.solo:
				r.Isolated = append(r.Isolated, d)
			default:
				r.Cluster = append(r.Cluster, d)
			}
		}
	}
	return r, past
}

func onset(p *[Ticks]uint64, t int, bit uint64, linked bool) int {
	for i := t - 64; i < t; i++ {
		if (p[i]&bit != 0) == linked {
			return 1000
		}
	}
	streak := 0
	for d := 1; d <= 1000; d++ {
		if (p[t+d-1]&bit != 0) == linked {
			streak++
		} else {
			streak = 0
		}
		if streak == 64 {
			return d - 63
		}
	}
	return 1000
}

type row struct {
	Runs           []result
	Equal, Uniform fixed
}

func network(seed int) row {
	w := makeWorld(seed)
	var reference [Ticks]uint64
	var x row
	for i, a := range arms {
		var f *track
		if !a.barrier && a.mode == pulse.Eager {
			f = &track{}
		}
		r, p := simulate(w, a, f)
		if i == 0 {
			reference = p
		}
		if i == 1 && (p != reference || r.Stats != x.Runs[0].Stats) {
			panic(fmt.Sprintf("uniform control diverged at seed %d", seed))
		}
		if f != nil {
			if a.tail {
				x.Equal = f.summary()
			} else {
				x.Uniform = f.summary()
			}
		}
		x.Runs = append(x.Runs, r)
	}
	return x
}
