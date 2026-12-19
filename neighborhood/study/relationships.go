package study

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"sync"

	n "github.com/WillBeebe/memoria/neighborhood"
	p "github.com/WillBeebe/memoria/neighborhood/partners"
)

const (
	networks   = 8
	duration   = 2500
	strategies = 5
)

type layout [16][8]int

func shuffle(r *rand.Rand) (a layout) {
	for zone := range 2 {
		for k, district := range r.Perm(8) {
			for pos, id := range r.Perm(8) {
				a[zone*8+(k/4)*4+pos/2][(k%4)*2+pos%2] = zone*64 + district*8 + id
			}
		}
	}
	return a
}
func worlds(seed int) [4]layout {
	r := rng(81000 + seed)
	a, b, c := shuffle(r), shuffle(r), shuffle(r)
	copy(b[8:], a[8:])
	return [4]layout{a, b, c, a}
}
func (a *layout) inject(r *rand.Rand, f *frame) (late [n.Leaves]uint8) {
	late = f.normal
	for _, group := range a[r.IntN(len(a))] {
		i := group*n.Branch + r.IntN(n.Branch)
		late[i] = f.slow[i]
	}
	return
}

// Match count is visible only to the evaluator. The learner has no access
// to this map, the injected groups or the schedule of changes.
func (a *layout) aligned(plan n.Routes) (zone [2]int) {
	var tag [p.Groups]int
	for t, set := range a {
		for _, i := range set {
			tag[i] = t
		}
	}
	for i, peer := range plan {
		if tag[i] == tag[peer] {
			zone[i/64]++
		}
	}
	return
}

type History struct {
	Digest                   string
	Questions, Confirmations int
	Aligned                  [2]int
}
type Histories [networks]History

func contactPath(dir string, i int) string { return filepath.Join(dir, fmt.Sprintf("seed%d.json", i)) }
func parallel(fn func(int)) {
	var wg sync.WaitGroup
	for i := range networks {
		wg.Go(func() { fn(i) })
	}
	wg.Wait()
}

func TrainContacts(m *n.Model, dir string) (hist Histories) {
	parallel(func(i int) {
		reader := must(p.New(m, uint64(91000+i), true))
		a := worlds(i)[0]
		draw := rng(82000 + i)
		var f frame
		h := &hist[i]
		for t := 1; t <= 10000; t++ {
			f.draw(draw, t, n.Levels, false, -1)
			late := a.inject(draw, &f)
			out := must(reader.Practice(f.tick, late[:], f.lookup))
			h.Questions += out.PeerQuestions
			h.Confirmations += out.Promotions
		}
		h.Aligned = a.aligned(reader.Routes())
		h.Digest = must(reader.Save(contactPath(dir, i)))
	})
	return
}

type PanelCount struct {
	Trials, Raw, New, Lost, Ordinary, Questions, Matches, QuietQuestions int
}

func (v *PanelCount) add(x PanelCount) {
	v.Trials += x.Trials
	v.Raw += x.Raw
	v.New += x.New
	v.Lost += x.Lost
	v.Ordinary += x.Ordinary
	v.Questions += x.Questions
	v.Matches += x.Matches
	v.QuietQuestions += x.QuietQuestions
}
func scoreContact(b, a *n.Result) PanelCount {
	v := PanelCount{Trials: 1, Questions: a.PeerQuestions, Matches: a.Promotions, QuietQuestions: b.PeerQuestions}
	if b.Root() {
		v.Ordinary++
	}
	if a.Root() {
		v.Raw++
	}
	if a.Root() && !b.Root() {
		v.New++
	}
	if b.Root() && !a.Root() {
		v.Lost++
	}
	return v
}

type PhaseResult struct {
	All, Early, Late PanelCount
	Aligned          [duration/50 + 1][2]int
}
type Method struct {
	Name                            string
	Phases                          [4]PhaseResult
	PracticeQuestions, Replacements int
}
type RelStudy struct {
	Worlds, PerZone int
	Methods         [strategies]Method
	ByWorld         [networks][strategies][4]PanelCount
}

var labels = [strategies]string{"spread", "frozen", "cold", "no-retry", "recall"}

type runner struct {
	control, probe *n.Engine
	learn          *p.Reader
	fixed          n.Routes
}

func (s *runner) routes() n.Routes {
	if s.learn == nil {
		return s.fixed
	}
	return s.learn.Routes()
}
func suite(m *n.Model, dir string, i int, h History) (tests [strategies]runner) {
	room := contactPath(dir, i)
	frozen := must(p.Load(m, room, h.Digest, true))
	tests[0].fixed, _ = must(n.NewWithPeers(m, n.Selective, n.Spread)).Routes()
	tests[1].fixed = frozen.Routes()
	tests[2].learn = must(p.New(m, uint64(91000+i), true))
	tests[3].learn = must(p.Load(m, room, h.Digest, false))
	tests[4].learn = frozen
	for j := range tests {
		tests[j].control = must(n.New(m, n.Selective))
		tests[j].probe = must(n.New(m, n.Selective))
	}
	return
}

func compareContacts(m *n.Model, dir string, i int, h History) (result [strategies]Method) {
	tests := suite(m, dir, i, h)
	training, probes := rng(83000+i), rng(84000+i)
	var obs frame
	probe := 0
	for k, a := range worlds(i) {
		for offset := 0; offset <= duration; offset++ {
			if offset%50 == 0 {
				for j := range tests {
					result[j].Phases[k].Aligned[offset/50] = a.aligned(tests[j].routes())
				}
			}
			if offset == duration {
				break
			}
			if offset%25 == 0 {
				for j := range tests {
					s := &tests[j]
					choice := s.routes()
					if s.control.SetRoutes(choice) != nil || s.probe.SetRoutes(choice) != nil {
						panic("invalid routes")
					}
				}
				for range 4 {
					probe++
					obs.draw(probes, probe, n.Levels, false, -1)
					slow := a.inject(probes, &obs)
					budget := -1
					for j := range tests {
						s := &tests[j]
						normal := must(s.control.Step(obs.tick, obs.normal[:], obs.lookup, nil))
						changed := must(s.probe.Step(obs.tick, slow[:], obs.lookup, nil))
						if budget >= 0 && budget != changed.PeerQuestions {
							panic("unmatched question budget")
						}
						budget = changed.PeerQuestions
						x := scoreContact(&normal, &changed)
						v := &result[j].Phases[k]
						v.All.add(x)
						if offset < 250 {
							v.Early.add(x)
						}
						if offset >= duration-500 {
							v.Late.add(x)
						}
					}
				}
			}
			t := 10001 + k*duration + offset
			obs.draw(training, t, n.Levels, false, -1)
			slow := a.inject(training, &obs)
			budget := -1
			for j := range tests {
				r := tests[j].learn
				if r == nil {
					continue
				}
				old := r.Routes()
				out := must(r.Practice(obs.tick, slow[:], obs.lookup))
				if budget >= 0 && budget != out.PeerQuestions {
					panic("different practice budgets")
				}
				budget = out.PeerQuestions
				result[j].PracticeQuestions += out.PeerQuestions
				for g, peer := range r.Routes() {
					if old[g] != peer {
						result[j].Replacements++
					}
				}
			}
		}
	}
	return
}

func ScoreContacts(m *n.Model, dir string, h Histories) RelStudy {
	var raw [networks][strategies]Method
	parallel(func(i int) { raw[i] = compareContacts(m, dir, i, h[i]) })
	z := RelStudy{Worlds: networks, PerZone: 64 * networks}
	for j, name := range labels {
		method := &z.Methods[j]
		method.Name = name
		for i := range networks {
			a := &raw[i][j]
			method.PracticeQuestions += a.PracticeQuestions
			method.Replacements += a.Replacements
			for k, x := range a.Phases {
				z.ByWorld[i][j][k] = x.All
				q := &method.Phases[k]
				q.All.add(x.All)
				q.Early.add(x.Early)
				q.Late.add(x.Late)
				for t, counts := range x.Aligned {
					for zone, total := range counts {
						q.Aligned[t][zone] += total
					}
				}
			}
		}
		fmt.Printf("%s changes %d questions %d\n", name, method.Replacements, method.PracticeQuestions)
		for k, q := range method.Phases {
			fmt.Printf("  %d new %d/%d early %d/320 late %d/640 ordinary %d align %v -> %v\n", k, q.All.New, q.All.Trials, q.Early.New, q.Late.New, q.All.Ordinary, q.Aligned[0], q.Aligned[50])
		}
	}
	return z
}
