package study

import (
	"github.com/WillBeebe/memoria/pulse"
	"testing"
)

func TestSparseWake(t *testing.T) {
	for _, n := range []int{1023, 16383, 262143} {
		if testing.Short() && n > 1023 {
			continue
		}
		ids, err := Scale(n)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(n, ids)
	}
}

func TestMatchedReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("full development network")
	}
	r := network(320000)
	if r.Uniform.Barrier != Jobs || r.Uniform.Independent != Jobs || r.Uniform.Timeouts != 0 {
		t.Fatal(r.Uniform)
	}
	if r.Equal.Independent >= r.Equal.Barrier || r.Equal.Timeouts == 0 {
		t.Fatal(r.Equal)
	}
	for i, a := range arms {
		x := r.Runs[i]
		if a.mode == pulse.Eager && x.Stats.SleepTicks != 0 {
			t.Fatal(a.Name, "false sleep")
		}
		if !a.invite && x.Stats.Invitations != 0 {
			t.Fatal(a.Name, "unexpected wake")
		}
		if x.Blocked != 0 && a.slots == Nodes && !a.barrier {
			t.Fatal(a.Name, "unexplained idle time")
		}
	}
}

func TestEvidenceAndCalendar(t *testing.T) {
	for seed := First; seed < First+Seeds; seed++ {
		w := makeWorld(seed)
		if w.solo&w.cluster != 0 || w.solo == 0 || w.cluster == 0 {
			t.Fatal(seed)
		}
		for i, d := range w.dates {
			if d+1000 > Ticks || i > 0 && d-w.dates[i-1] < 1000 {
				t.Fatal(w.dates)
			}
		}
		for _, truth := range []uint64{0, ^uint64(0)} {
			for i := range Nodes {
				total, n := 0, 0
				for _, width := range []int{10, 32, 128} {
					r := pulse.Ticket{Node: i, Tasks: width, Sent: 1234}
					got := w.agreements(r, truth)
					if got < total || got-total > width-n {
						t.Fatal(seed, got, total)
					}
					total, n = got, width
				}
			}
		}
	}
}
func TestSustainedOnset(t *testing.T) {
	var p [Ticks]uint64
	for i := 100; i < 163; i++ {
		p[i] = 1
	}
	if onset(&p, 100, 1, true) != 1000 {
		t.Fatal("accepted 63 ticks")
	}
	p[163] = 1
	if onset(&p, 100, 1, true) != 1 {
		t.Fatal("missed onset")
	}
	p[36] = 1
	if onset(&p, 100, 1, true) != 1000 {
		t.Fatal("prior state ignored")
	}
}
