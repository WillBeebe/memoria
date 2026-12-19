package study

import (
	"fmt"
	"sync"

	n "github.com/WillBeebe/memoria/neighborhood"
)

var cases = [...]string{"single", "group", "district", "zone", "scattered", "scheduled zone"}

type Traffic struct {
	Windows, RootWakes, CentralWakes, CentralMessages, WithoutContext int
	Activity                                                          [n.Levels]n.Activity
}

func (s *Traffic) add(o *n.Result, blind *n.Result, limit int) {
	s.Windows++
	if o.Root() {
		s.RootWakes++
	}
	if o.ByLevel[0].Sent > limit {
		s.CentralWakes++
	}
	s.CentralMessages += o.ByLevel[0].Sent
	if blind.Root() {
		s.WithoutContext++
	}
	for l, x := range o.ByLevel {
		v := &s.Activity[l]
		v.Checks += x.Checks
		v.Questions += x.Questions
		v.Sent += x.Sent
		v.Explained += x.Explained
	}
}

type Comparison struct {
	Scenario                                                                                     string
	Cases, MatchedWakes, TargetReports, NewTargetReports, RootWakes, NewRootWakes, LostRootWakes int
	CentralWakes, NewCentralWakes, WithoutContext                                                int
}
type Scores struct {
	Calibration                                        Calibration
	Panels, Ticks, EquivalenceWindows, AlwaysQuestions int
	Ordinary, Interventions, PlannedControl            Traffic
	Cases                                              [6]Comparison
	Examples                                           [6][n.Levels]n.Activity
	FirstExplanation                                   [n.Levels]*n.Event
}

type readers struct{ selective, always, blind *n.Engine }

func observers(m *n.Model) readers {
	return readers{must(n.New(m, n.Selective)), must(n.New(m, n.AlwaysAsk)), must(n.New(m, n.NoContext))}
}
func (r readers) run(f *frame, counts []uint8, traffic *Traffic, s *Scores, trace func(n.Event)) (n.Result, n.Result) {
	out := must(r.selective.Step(f.tick, counts, f.lookup, trace))
	all := must(r.always.Step(f.tick, counts, f.lookup, nil))
	blind := must(r.blind.Step(f.tick, counts, nil, nil))
	if !out.SameDecisions(&all) {
		panic("selective questions changed the decision")
	}
	for l, v := range all.ByLevel {
		if v.Questions != n.Size(l) || v.Explained != out.ByLevel[l].Explained {
			panic("incomplete comparison")
		}
		s.AlwaysQuestions += v.Questions
	}
	s.EquivalenceWindows++
	traffic.add(&out, &blind, s.Calibration.CentralLimit)
	return out, blind
}

// compare pairs a perturbed window with its own unmodified control. Counts
// at a target reflect the address of the injection, never a different group.
func (v *Comparison) compare(a n.Address, before, after, blind *n.Result, limit int) {
	v.Cases++
	if before.Root() {
		v.MatchedWakes++
	}
	if after.Root() {
		v.RootWakes++
	}
	if after.Root() && !before.Root() {
		v.NewRootWakes++
	}
	if before.Root() && !after.Root() {
		v.LostRootWakes++
	}
	if after.ByLevel[0].Sent > limit {
		v.CentralWakes++
		if before.ByLevel[0].Sent <= limit {
			v.NewCentralWakes++
		}
	}
	if blind.Root() {
		v.WithoutContext++
	}
	if a.Valid() && after.Sent(a) {
		v.TargetReports++
		if !before.Sent(a) {
			v.NewTargetReports++
		}
	}
}

func run(m *n.Model, c Calibration, seed int) Scores {
	s := Scores{Calibration: c, Panels: 1, Ticks: ticks}
	r := rng(seed)
	control, changed := observers(m), observers(m)
	var f frame
	trace := func(e n.Event) {
		if e.Explained && s.FirstExplanation[e.Subject.Level] == nil {
			s.FirstExplanation[e.Subject.Level] = &e
		}
	}
	for tick := 1; tick <= ticks; tick++ {
		k := (tick - 1) % 10
		a := n.Address{Level: -1, Index: -1}
		planned := -1
		if k < 4 || k == 5 {
			level := min(k, 3)
			a = n.Address{Level: level, Index: r.IntN(n.Size(level))}
			if k == 5 {
				planned = a.Index
			}
		}
		f.draw(r, tick, n.Levels, false, planned)
		traffic := &s.Ordinary
		if planned >= 0 {
			traffic = &s.PlannedControl
		}
		if s.FirstExplanation[0] != nil && s.FirstExplanation[1] != nil && s.FirstExplanation[2] != nil && s.FirstExplanation[3] != nil {
			trace = nil
		}
		before, _ := control.run(&f, f.normal[:], traffic, &s, trace)
		if k >= len(cases) {
			continue
		}
		counts := f.normal
		if k == 4 {
			for group := range n.Size(1) {
				i := group*n.Branch + r.IntN(n.Branch)
				counts[i] = f.slow[i]
			}
		} else {
			span := 1 << (a.Level * 3)
			base := a.Index * span
			copy(counts[base:base+span], f.slow[base:base+span])
		}
		after, blind := changed.run(&f, counts[:], &s.Interventions, &s, nil)
		if tick <= 10 {
			s.Examples[k] = after.ByLevel
		}
		s.Cases[k].compare(a, &before, &after, &blind, c.CentralLimit)
	}
	return s
}
func (s *Traffic) combine(r Traffic) {
	s.Windows += r.Windows
	s.RootWakes += r.RootWakes
	s.CentralWakes += r.CentralWakes
	s.WithoutContext += r.WithoutContext
	s.CentralMessages += r.CentralMessages
	for l, x := range r.Activity {
		a := &s.Activity[l]
		a.Checks += x.Checks
		a.Questions += x.Questions
		a.Sent += x.Sent
		a.Explained += x.Explained
	}
}

func Score(m *n.Model, c Calibration) Scores {
	var blocks [panels]Scores
	var wg sync.WaitGroup
	for p := range panels {
		wg.Go(func() { blocks[p] = run(m, c, 50000+p) })
	}
	wg.Wait()
	out := Scores{Calibration: c, Panels: panels, Ticks: ticks, Examples: blocks[0].Examples, FirstExplanation: blocks[0].FirstExplanation}
	for _, block := range blocks {
		out.Ordinary.combine(block.Ordinary)
		out.PlannedControl.combine(block.PlannedControl)
		out.Interventions.combine(block.Interventions)
		out.EquivalenceWindows += block.EquivalenceWindows
		out.AlwaysQuestions += block.AlwaysQuestions
		for k, x := range block.Cases {
			v := &out.Cases[k]
			v.Scenario = cases[k]
			v.Cases += x.Cases
			v.MatchedWakes += x.MatchedWakes
			v.TargetReports += x.TargetReports
			v.NewTargetReports += x.NewTargetReports
			v.RootWakes += x.RootWakes
			v.NewRootWakes += x.NewRootWakes
			v.LostRootWakes += x.LostRootWakes
			v.CentralWakes += x.CentralWakes
			v.NewCentralWakes += x.NewCentralWakes
			v.WithoutContext += x.WithoutContext
		}
	}
	fmt.Printf("ordinary %+v\nplanned %+v\ninterventions %+v\n", out.Ordinary, out.PlannedControl, out.Interventions)
	for _, v := range out.Cases {
		fmt.Printf("%+v\n", v)
	}
	return out
}
