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
	late, _ = a.injectZone(r, f)
	return
}
func (a *layout) injectZone(r *rand.Rand, f *frame) (late [n.Leaves]uint8, zone int) {
	cohort := r.IntN(len(a))
	zone = cohort / 8
	late = f.normal
	for _, group := range a[cohort] {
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
		reader := must(p.New(m, uint64(91000+i), p.Periodic))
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
	Aligned          [][2]int
}
type Method struct {
	Name                            string
	Phases                          []PhaseResult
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
	scoreZone      func(int, int, PanelCount)
}

func (s *runner) routes() n.Routes {
	if s.learn == nil {
		return s.fixed
	}
	return s.learn.Routes()
}
func suite(m *n.Model, dir string, i int, h History) (tests [strategies]runner) {
	room := contactPath(dir, i)
	frozen := must(p.Load(m, room, h.Digest, p.Periodic))
	tests[0].fixed, _ = must(n.NewWithPeers(m, n.Selective, n.Spread)).Routes()
	tests[1].fixed = frozen.Routes()
	tests[2].learn = must(p.New(m, uint64(91000+i), p.Periodic))
	tests[3].learn = must(p.Load(m, room, h.Digest, p.Never))
	tests[4].learn = frozen
	for j := range tests {
		tests[j].control = must(n.New(m, n.Selective))
		tests[j].probe = must(n.New(m, n.Selective))
	}
	return
}

func allocate(lengths []int) Method {
	z := Method{Phases: make([]PhaseResult, len(lengths))}
	for k, l := range lengths {
		z.Phases[k].Aligned = make([][2]int, l/50+1)
	}
	return z
}
func (z *Method) add(a *Method) {
	z.PracticeQuestions += a.PracticeQuestions
	z.Replacements += a.Replacements
	for k, x := range a.Phases {
		q := &z.Phases[k]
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

// Probes see fixed route copies in separate engines. They cannot call Practice.
func measure(tests []runner, probes *rand.Rand, a *layout, counter *int, result []Method, k, offset, length int) {
	for j := range tests {
		s := &tests[j]
		choice := s.routes()
		if s.control.SetRoutes(choice) != nil || s.probe.SetRoutes(choice) != nil {
			panic("invalid routes")
		}
	}
	var obs frame
	for range 4 {
		*counter++
		obs.draw(probes, *counter, n.Levels, false, -1)
		slow, zone := a.injectZone(probes, &obs)
		budget, quiet := -1, -1
		for j := range tests {
			s := &tests[j]
			normal := must(s.control.Step(obs.tick, obs.normal[:], obs.lookup, nil))
			changed := must(s.probe.Step(obs.tick, slow[:], obs.lookup, nil))
			if budget >= 0 && (budget != changed.PeerQuestions || quiet != normal.PeerQuestions) {
				panic("unmatched question budget")
			}
			budget, quiet = changed.PeerQuestions, normal.PeerQuestions
			x := scoreContact(&normal, &changed)
			if s.scoreZone != nil {
				s.scoreZone(k, zone, x)
			}
			v := &result[j].Phases[k]
			v.All.add(x)
			if offset < 250 {
				v.Early.add(x)
			}
			if offset >= length-500 {
				v.Late.add(x)
			}
		}
	}
}

func runSeries(tests []runner, layouts []layout, lengths []int, trainSeed, probeSeed int, verify func(uint64, []uint8, n.Lookup, *runner)) []Method {
	result := make([]Method, len(tests))
	for j := range tests {
		result[j] = allocate(lengths)
	}
	training, probes := rng(trainSeed), rng(probeSeed)
	var obs frame
	probe, t := 0, 10000
	for k, a := range layouts {
		for offset := 0; offset <= lengths[k]; offset++ {
			if offset%50 == 0 {
				for j := range tests {
					result[j].Phases[k].Aligned[offset/50] = a.aligned(tests[j].routes())
				}
			}
			if offset == lengths[k] {
				break
			}
			if offset%25 == 0 {
				measure(tests, probes, &a, &probe, result, k, offset, lengths[k])
			}
			t++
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
			if verify != nil {
				verify(obs.tick, slow[:], obs.lookup, &tests[len(tests)-1])
			}
		}
	}
	return result
}

func ScoreContacts(m *n.Model, dir string, h Histories) RelStudy {
	var raw [networks][]Method
	times := []int{duration, duration, duration, duration}
	parallel(func(i int) {
		tests := suite(m, dir, i, h[i])
		sequence := worlds(i)
		raw[i] = runSeries(tests[:], sequence[:], times, 83000+i, 84000+i, nil)
	})
	z := RelStudy{Worlds: networks, PerZone: 64 * networks}
	for j, name := range labels {
		method := &z.Methods[j]
		*method = allocate(times)
		method.Name = name
		for i := range networks {
			a := &raw[i][j]
			method.add(a)
			for k, x := range a.Phases {
				z.ByWorld[i][j][k] = x.All
			}
		}
	}
	return z
}

type RetryStudy struct {
	Lengths []int
	Methods [3]Method
	Pins    [networks]string
	ByWorld [networks][3][5]PanelCount
}

func RetryContacts(m *n.Model, dir string, h Histories) RetryStudy {
	z := RetryStudy{Lengths: []int{1000, 2600, 1800, 2600, 2000}}
	var raw [networks][]Method
	parallel(func(i int) {
		room := contactPath(dir, i)
		tests := make([]runner, 3)
		for j, mode := range []p.Strategy{p.Never, p.Periodic, p.Bounded} {
			tests[j] = runner{learn: must(p.Load(m, room, h[i].Digest, mode)), control: must(n.New(m, n.Selective)), probe: must(n.New(m, n.Selective))}
		}
		stable := worlds(i)[0]
		r := rng(85000 + i)
		sequence := []layout{stable, shuffle(r), stable, shuffle(r), stable}
		var uninterrupted *p.Reader
		verify := func(t uint64, counts []uint8, ask n.Lookup, s *runner) {
			if t == 15000 {
				file := filepath.Join(dir, fmt.Sprintf("restart%d.json", i))
				uninterrupted = s.learn
				dig := must(s.learn.Save(file))
				s.learn = must(p.Load(m, file, dig, p.Bounded))
			} else if t > 15000 {
				must(uninterrupted.Practice(t, counts, ask))
			}
			if t >= 15000 && uninterrupted.Routes() != s.learn.Routes() {
				panic("restart changed routes")
			}
		}
		raw[i] = runSeries(tests, sequence, z.Lengths, 86000+i, 87000+i, verify)
		z.Pins[i] = must(tests[2].learn.Save(filepath.Join(dir, fmt.Sprintf("updated%d.json", i))))
		if z.Pins[i] != must(uninterrupted.Save(filepath.Join(dir, fmt.Sprintf("uninterrupted%d.json", i)))) {
			panic("replay mismatch")
		}
	})
	for j, name := range []string{"no-retry", "periodic", "bounded"} {
		x := allocate(z.Lengths)
		x.Name = name
		for i := range networks {
			x.add(&raw[i][j])
			for k, r := range raw[i][j].Phases {
				z.ByWorld[i][j][k] = r.All
			}
		}
		z.Methods[j] = x
		total := 0
		fmt.Println(name, x.PracticeQuestions)
		for k, q := range x.Phases {
			total += q.All.New
			delay := -1
			for j, v := range q.Aligned {
				if 5*(v[0]+v[1]) >= 4*p.Groups*networks {
					delay = 50 * j
					break
				}
			}
			fmt.Printf("%d 80%% %d windows, new %d/%d, ordinary %d\n", k, delay, q.All.New, q.All.Trials, q.All.Ordinary)
		}
		fmt.Println("new", total)
	}
	return z
}
