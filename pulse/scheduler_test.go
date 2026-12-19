package pulse

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/WillBeebe/memoria/pulse/rules"
	"os"
	"sync"
	"testing"
	"time"
)

func scheduler(t *testing.T, c Config, edges ...Edge) *Scheduler {
	t.Helper()
	s, err := New(c, edges)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func take(t *testing.T, s *Scheduler, now int64) Ticket {
	t.Helper()
	r, next, ok, err := s.Take(now)
	if !ok || err != nil {
		t.Fatalf("no ticket at %d (next %d): %v", now, next, err)
	}
	return r
}
func TestFariBoundaries(t *testing.T) {
	b, err := os.ReadFile("policy.fari")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != rules.SourceSHA256 {
		t.Fatal("regenerate policy", err)
	}
	for _, p := range []uint64{0, 9999, 10000, 29999, 30000, 109999, 110000, 243759} {
		for _, invited := range []bool{true, false} {
			want := uint64(10)
			if invited || p >= 10000 {
				want = 32
			}
			if p >= 30000 {
				want = 128
			}
			if checked(rules.RequestSize(p, invited)) != want || checked(rules.FlipVote(p)) != (p >= 110000) {
				t.Fatal(p)
			}
			for mode := range uint64(3) {
				nap := !invited && (mode == 1 || mode == 2 && p < 10000)
				if (checked(rules.RestTicks(mode, p, invited)) == 3) != nap {
					t.Fatal(p, mode)
				}
			}
			for _, old := range []uint64{29999, 30000} {
				if checked(rules.NotifyPeers(old, p, invited)) != (!invited && old < 30000 && p >= 30000) {
					t.Fatal(old, p)
				}
			}
		}
	}
	if _, err = rules.RequestSize(250001, false); err == nil {
		t.Fatal("out of range pressure")
	}
}
func TestTicketExpiryAndRetry(t *testing.T) {
	c := Config{Nodes: 1, Slots: 1, Timeout: 12}
	s := scheduler(t, c)
	old := take(t, s, 0)
	for _, bad := range []Ticket{take(t, scheduler(t, c), 0), {}, func() Ticket { r := old; r.Tasks++; return r }()} {
		if _, err := s.Reply(1, bad, 1); !errors.Is(err, ErrReply) {
			t.Fatal(err)
		}
	}
	if _, err := s.Reply(1, old, 11); !errors.Is(err, ErrCount) {
		t.Fatal(err)
	}
	if _, err := s.Reply(12, old, 5); !errors.Is(err, ErrReply) {
		t.Fatal(err)
	}
	r := take(t, s, 12)
	if _, err := s.Reply(13, old, 10); !errors.Is(err, ErrReply) {
		t.Fatal(err)
	}
	if _, err := s.Reply(14, r, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reply(15, r, 10); !errors.Is(err, ErrReply) {
		t.Fatal(err)
	}
	z, _, _ := s.Snapshot(15)
	if z.Expired != 1 || z.Replies != 1 || z.Tasks != 20 || s.nodes[0].pressure != 9550 {
		t.Fatal(z)
	}
	if _, _, _, err := s.Take(14); !errors.Is(err, ErrTime) {
		t.Fatal(err)
	}
}
func TestWakeCoalescing(t *testing.T) {
	s := scheduler(t, Config{Nodes: 1, Slots: 1, Start: 100, Timeout: 12, Mode: FixedRest})
	for range 2 {
		if err := s.Wake(7, 0); err != nil {
			t.Fatal(err)
		}
	}
	z, _, _ := s.Snapshot(7)
	if z.SleepTicks != 7 || z.Advanced != 1 {
		t.Fatal(z)
	}
	a := take(t, s, 7)
	if err := s.Wake(8, 0); err != nil {
		t.Fatal(err)
	}
	if _, next, ok, _ := s.Take(8); ok || next != 19 {
		t.Fatal("unexpected duplicate")
	}
	if _, err := s.Reply(9, a, 0); err != nil {
		t.Fatal(err)
	}
	b := take(t, s, 9)
	if _, err := s.Reply(9, b, 0); err != nil {
		t.Fatal(err)
	}
	z, _, _ = s.Snapshot(9)
	if z.SleepTicks != 7 {
		t.Fatal(z)
	}
	if err := s.Wake(9, 0); err != nil {
		t.Fatal(err)
	}
	if _, next, ok, _ := s.Take(9); ok || next != 10 {
		t.Fatal("same tick loop")
	}
}
func TestBoundedWorkersAndFairness(t *testing.T) {
	s := scheduler(t, Config{Nodes: 31, Slots: 2, Timeout: 3})
	var count [31]int
	for tick := range int64(60) {
		// Flood one due node with external hints. Missing replies still release capacity.
		if err := s.Wake(tick, 0); err != nil {
			t.Fatal(err)
		}
		for {
			r, _, ok, err := s.Take(tick)
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				break
			}
			count[r.Node]++
		}
	}
	for i, v := range count {
		if v < 1 {
			t.Fatal("starved", i)
		}
	}
	z, _, _ := s.Snapshot(60)
	if z.Peak != 2 || z.Expired != 40 || z.InFlight != 0 {
		t.Fatal(z)
	}
}
func TestConcurrentReplies(t *testing.T) {
	s := scheduler(t, Config{Nodes: 64, Slots: 64, Timeout: 12, Invite: true}, Edge{0, 1})
	for k := range int64(5) {
		var jobs []Ticket
		for range 64 {
			jobs = append(jobs, take(t, s, k))
		}
		var wg sync.WaitGroup
		for _, r := range jobs {
			wg.Go(func() {
				if _, err := s.Reply(k+1, r, r.Tasks); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	z, v, _ := s.Snapshot(5)
	if z.Replies != 320 || z.Peak != 64 {
		t.Fatal(z)
	}
	for _, linked := range v {
		if !linked {
			t.Fatal("never recovered")
		}
	}
}
func TestLiveSlowNeighborDoesNotBlock(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	replies := make(chan Response, 4)
	done := 0
	err := Run(ctx, Config{Nodes: 2, Slots: 2, Timeout: 10000}, nil, time.Millisecond, nil, replies,
		func(r Ticket, _ time.Time) {
			if r.Node == 1 {
				replies <- Response{r, 5}
			} // no reply at all from node zero
		}, func(r Ticket, _ bool) {
			if r.Node != 1 {
				t.Fatal("unexpected completion")
			}
			done++
			if done == 4 {
				cancel()
			}
		})
	if !errors.Is(err, context.Canceled) || done != 4 {
		t.Fatal(done, err)
	}
}
func TestInvalidTopology(t *testing.T) {
	c := Config{Nodes: 2, Slots: 1, Timeout: 12}
	for _, edges := range [][]Edge{{{0, 0}}, {{0, 2}}, {{0, 1}, {1, 0}}} {
		if _, err := New(c, edges); err == nil {
			t.Fatal(edges)
		}
	}
}
