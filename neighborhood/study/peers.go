package study

import (
	"fmt"
	"math/rand/v2"
	"sync"

	n "github.com/WillBeebe/memoria/neighborhood"
)

var scenarios = [...]string{"single", "group", "district", "zone", "scattered", "half", "random128", "random64", "scheduled zone", "ordinary"}
var pairings = [...]n.Pairing{n.Isolated, n.WithinZone, n.AcrossZones}

type Tally struct {
	Windows, RootWakes, RootMessages, NewWakes, LostWakes, Checks, Questions, PeerQuestions, Promotions, Reports int
}

func (x *Tally) add(y Tally) {
	x.Windows += y.Windows
	x.RootWakes += y.RootWakes
	x.RootMessages += y.RootMessages
	x.NewWakes += y.NewWakes
	x.LostWakes += y.LostWakes
	x.Checks += y.Checks
	x.Questions += y.Questions
	x.PeerQuestions += y.PeerQuestions
	x.Promotions += y.Promotions
	x.Reports += y.Reports
}

func count(after *n.Result, before bool) Tally {
	t := Tally{Windows: 1, PeerQuestions: after.PeerQuestions, Promotions: after.Promotions, RootMessages: after.ByLevel[3].Sent}
	if after.Root() {
		t.RootWakes = 1
		if !before {
			t.NewWakes = 1
		}
	} else if before {
		t.LostWakes = 1
	}
	for l, x := range after.ByLevel {
		if l > 0 {
			t.Checks += x.Checks
		}
		t.Reports += x.Sent
		t.Questions += x.Questions
	}
	return t
}

type Trial struct {
	Overlap           *Paired `json:",omitempty"`
	Reader            string
	Ordinary, Planned Tally
	Cases             [10]Tally
}
type Paired struct{ Both, WithinOnly, SpreadOnly, Neither int }
type Followup struct {
	Names [10]string
	Run   []Trial
}

func change(r *rand.Rand, f *frame, k, zone int) [n.Leaves]uint8 {
	counts := f.normal
	switch k {
	case 0, 1, 2, 3, 8:
		level := min(k, 3)
		unit := zone
		if k < 4 {
			unit = r.IntN(n.Size(level))
		}
		span := 1 << (level * 3)
		base := unit * span
		copy(counts[base:base+span], f.slow[base:base+span])
	case 4, 5:
		groups, base := 128, 0
		if k == 5 {
			groups = 64
			base = r.IntN(2) * groups
		}
		for j := range groups {
			i := (base+j)*n.Branch + r.IntN(n.Branch)
			counts[i] = f.slow[i]
		}
	case 6, 7:
		for _, i := range r.Perm(n.Leaves)[:128>>(k-6)] {
			counts[i] = f.slow[i]
		}
	}
	return counts
}

func trial(m *n.Model, seed int, pairings []n.Pairing) []Trial {
	out := make([]Trial, len(pairings))
	control, experiment := make([]*n.Engine, len(pairings)), make([]*n.Engine, len(pairings))
	for j, p := range pairings {
		control[j] = must(n.NewWithPeers(m, n.Selective, p))
		experiment[j] = must(n.NewWithPeers(m, n.Selective, p))
	}
	r := rng(seed)
	var f frame
	for t := 1; t <= ticks; t++ {
		k := (t - 1) % 10
		zone := -1
		if k == 8 {
			zone = r.IntN(2)
		}
		f.draw(r, t, n.Levels, false, zone)
		counts := change(r, &f, k, zone)
		var within bool
		for j := range pairings {
			a := must(control[j].Step(f.tick, f.normal[:], f.lookup, nil))
			b := must(experiment[j].Step(f.tick, counts[:], f.lookup, nil))
			if pairings[j] == n.WithinZone {
				within = a.Root()
			}
			if pairings[j] == n.Spread && k != 8 {
				if out[j].Overlap == nil {
					out[j].Overlap = new(Paired)
				}
				p := out[j].Overlap
				switch {
				case within && a.Root():
					p.Both++
				case within:
					p.WithinOnly++
				case a.Root():
					p.SpreadOnly++
				default:
					p.Neither++
				}
			}
			if k == 9 && !b.SameDecisions(&a) {
				panic("untouched control changed")
			}
			v := &out[j]
			base := &v.Ordinary
			if k == 8 {
				base = &v.Planned
			}
			base.add(count(&a, a.Root()))
			v.Cases[k].add(count(&b, a.Root()))
		}
	}
	return out
}

func Peers(m *n.Model, spread bool) Followup {
	seed := 60000
	selected := pairings[:]
	if spread {
		seed = 70000
		selected = append(selected, n.Spread)
	}
	var data [panels][]Trial
	var wg sync.WaitGroup
	for i := range panels {
		wg.Go(func() { data[i] = trial(m, seed+i, selected) })
	}
	wg.Wait()
	out := Followup{Names: scenarios, Run: make([]Trial, len(selected))}
	for i, name := range []string{"isolated", "within", "across", "spread"}[:len(selected)] {
		v := &out.Run[i]
		v.Reader = name
		for _, panel := range data {
			a := panel[i]
			if x := a.Overlap; x != nil {
				if v.Overlap == nil {
					v.Overlap = new(Paired)
				}
				v.Overlap.Both += x.Both
				v.Overlap.WithinOnly += x.WithinOnly
				v.Overlap.SpreadOnly += x.SpreadOnly
				v.Overlap.Neither += x.Neither
			}
			v.Ordinary.add(a.Ordinary)
			v.Planned.add(a.Planned)
			for j, x := range a.Cases {
				v.Cases[j].add(x)
			}
		}
		fmt.Printf("%s ordinary %+v planned %+v\n", name, v.Ordinary, v.Planned)
		for j, x := range v.Cases {
			fmt.Printf("%s %d/%d (%d new, %d lost)\n", scenarios[j], x.RootWakes, x.Windows, x.NewWakes, x.LostWakes)
		}
	}
	return out
}
