package pulse

import (
	"errors"
	"testing"
)

func TestWatchersOnlyWakeOnEvents(t *testing.T) {
	s, err := NewWatchers(3, 1, 5, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, next, ok, _ := s.Take(50); ok || next != 100 {
		t.Fatal("unrequested job")
	}
	for _, id := range []int{1, 1, 2} {
		if err = s.Wake(50, id); err != nil {
			t.Fatal(err)
		}
	}
	a := take(t, s, 50)
	if a.Node != 1 || a.Tasks != 0 {
		t.Fatal(a)
	}
	if _, err = s.Reply(51, a, 0); !errors.Is(err, ErrReply) {
		t.Fatal("watch cast a vote")
	}
	if err = s.Wake(51, 1); err != nil {
		t.Fatal(err)
	}
	if err = s.Park(51, a); err != nil {
		t.Fatal(err)
	}
	if err = s.Park(51, a); !errors.Is(err, ErrReply) {
		t.Fatal("accepted duplicate")
	}
	b := take(t, s, 51)
	if b.Node != 2 {
		t.Fatal("lost FIFO fairness")
	}
	if err = s.Park(56, b); !errors.Is(err, ErrReply) {
		t.Fatal("accepted expired work")
	}
	c := take(t, s, 56)
	if c.Node != 1 {
		t.Fatal("lost in-flight wake")
	}
	if err = s.Park(57, c); err != nil {
		t.Fatal(err)
	}
	d := take(t, s, 57)
	if d.Node != 2 || d.Ordinal != 2 {
		t.Fatal("timeout lost event")
	}
	if err = s.Park(58, d); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := s.Take(100); ok {
		t.Fatal("session deadline woke graph")
	}
	if err = s.Wake(100, 0); !errors.Is(err, ErrTime) {
		t.Fatal("late wake")
	}
	z, _, _ := s.Snapshot(100)
	if z.Tasks != 0 || z.Replies != 3 || z.Expired != 1 || z.SleepTicks != 285 {
		t.Fatal(z)
	}
	regular := scheduler(t, Config{Nodes: 1, Slots: 1, Timeout: 5})
	if err = regular.Park(1, take(t, regular, 0)); !errors.Is(err, ErrReply) {
		t.Fatal("measurement ticket was parked")
	}
}
