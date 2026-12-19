package study

import (
	"fmt"
	"path/filepath"

	n "github.com/WillBeebe/memoria/neighborhood"
	p "github.com/WillBeebe/memoria/neighborhood/partners"
)

const intervals = 10

var modes = [...]p.Strategy{p.Never, p.Periodic, p.Bounded, p.Frequent, p.Medium, p.Sparse, p.Pooled, p.Adaptive, p.Consilium}
var modeNames = [len(modes)]string{"never", "periodic", "bounded", "frequent", "medium", "sparse", "pooled", "adaptive", "consilium"}

type Evolution struct {
	// Index zero follows groups that start in the repeating zone throughout.
	Scores             [2][5]int
	Searches, Revisits [2]int
}
type Change struct{ Expected, Same, Opposite int }
type BalanceMethod struct {
	Name                                  string
	PracticeQuestions                     int
	All, Early, Late, Repeating, Shuffled PanelCount
	Worlds                                [networks]PanelCount
	Trace                                 [intervals]Evolution
	Shift                                 [2]Change
	Pins                                  [networks]string
}
type BalanceStudy []BalanceMethod

func mixed(i, seed int) (seq [intervals]layout) {
	r := rng(seed + i)
	a, b := worlds(i)[0], shuffle(r)
	for k := range seq {
		seq[k] = shuffle(r)
		start := 8 * ((i + k/5) % 2)
		repeated := &b
		if k%5%2 == 1 {
			repeated = &a
		}
		copy(seq[k][start:start+8], repeated[start:start+8])
	}
	return
}

type meterLog struct {
	last     [p.Groups]p.Balance
	midpoint [p.Groups]uint8
}

func (l *meterLog) sample(i, k int, r *p.Reader, result *BalanceMethod) {
	v := &result.Trace[k]
	for g := range p.Groups {
		z := (g/64 + i) % 2
		b := must(r.Preference(g))
		v.Scores[z][b.Score]++
		v.Searches[z] += int(b.Searches - l.last[g].Searches)
		v.Revisits[z] += int(b.Revisits - l.last[g].Revisits)
		l.last[g] = b
		if k == 4 {
			l.midpoint[g] = b.Score
		}
		if k == 9 {
			c := &result.Shift[z]
			switch {
			case b.Score == l.midpoint[g]:
				c.Same++
			case (b.Score < l.midpoint[g]) == (z == 0):
				c.Expected++
			default:
				c.Opposite++
			}
		}
	}
}

// CompareBalance never supplies a regime label, group identity map or
// evaluation bit to the learner. runSeries enforces frame-by-frame budgets.
func CompareBalance(m *n.Model, dir string, hist Histories) BalanceStudy {
	return compare(m, dir, hist, 92000, "", modes[:], modeNames[:])
}

func Challenge(m *n.Model, dir string, hist Histories) BalanceStudy {
	return compare(m, dir, hist, 95000, "challenge-", []p.Strategy{p.Medium, p.Adaptive, p.Consilium, p.FixedCouncil, p.Responsive, p.ResponsiveCouncil}, []string{"medium", "adaptive", "consilium", "fixed-council", "responsive", "responsive-council"})
}

func compare(m *n.Model, dir string, hist Histories, seed int, prefix string, modes []p.Strategy, modeNames []string) (result BalanceStudy) {
	result = make(BalanceStudy, len(modes))
	var runs [networks]BalanceStudy
	lengths := make([]int, intervals)
	for k := range lengths {
		lengths[k] = 1000
	}
	parallel(func(i int) {
		runs[i] = make(BalanceStudy, len(modes))
		tests := make([]runner, len(modes))
		log := make([]meterLog, len(modes))
		uninterrupted := make([]*p.Reader, len(modes))
		for j, mode := range modes {
			tests[j] = runner{control: must(n.New(m, n.Selective)), probe: must(n.New(m, n.Selective)), learn: must(p.Load(m, contactPath(dir, i), hist[i].Digest, mode))}
			v := &runs[i][j]
			tests[j].scoreZone = func(k, zone int, x PanelCount) {
				if zone == (i+k/5)%2 {
					v.Repeating.add(x)
				} else {
					v.Shuffled.add(x)
				}
			}
		}
		file := func(j int, stage string) string {
			return filepath.Join(dir, fmt.Sprintf("%s-%s%d.json", prefix+modeNames[j], stage, i))
		}
		check := func(t uint64, counts []uint8, ask n.Lookup, _ *runner) {
			for j, mode := range modes {
				if mode < p.Adaptive {
					continue
				}
				r := tests[j].learn
				if t%1000 == 0 {
					log[j].sample(i, int(t-10000)/1000-1, r, &runs[i][j])
				}
				if t == 15000 {
					uninterrupted[j] = r
					path := file(j, "half")
					tests[j].learn = must(p.Load(m, path, must(r.Save(path)), mode))
				} else if t > 15000 {
					must(uninterrupted[j].Practice(t, counts, ask))
				}
				if t >= 15000 && uninterrupted[j].Routes() != tests[j].routes() {
					panic("different restart choices")
				}
			}
		}
		seq := mixed(i, seed)
		raw := runSeries(tests[:], seq[:], lengths, seed+1000+i, seed+2000+i, check)
		for j, x := range raw {
			v := &runs[i][j]
			v.PracticeQuestions = x.PracticeQuestions
			for _, phase := range x.Phases {
				v.All.add(phase.All)
				v.Early.add(phase.Early)
				v.Late.add(phase.Late)
			}
			if uninterrupted[j] != nil {
				v.Pins[i] = must(tests[j].learn.Save(file(j, "final")))
				if must(uninterrupted[j].Save(file(j, "continuous"))) != v.Pins[i] {
					panic("different restart state")
				}
			}
		}
	})
	for j, name := range modeNames {
		v := &result[j]
		v.Name = name
		for i := range runs {
			x := &runs[i][j]
			v.Worlds[i] = x.All
			v.Pins[i] = x.Pins[i]
			v.PracticeQuestions += x.PracticeQuestions
			v.All.add(x.All)
			v.Early.add(x.Early)
			v.Late.add(x.Late)
			v.Repeating.add(x.Repeating)
			v.Shuffled.add(x.Shuffled)
			for z, c := range x.Shift {
				v.Shift[z].Expected += c.Expected
				v.Shift[z].Same += c.Same
				v.Shift[z].Opposite += c.Opposite
				for k, b := range x.Trace {
					a := &v.Trace[k]
					a.Searches[z] += b.Searches[z]
					a.Revisits[z] += b.Revisits[z]
					for score, n := range b.Scores[z] {
						a.Scores[z][score] += n
					}
				}
			}
		}
		fmt.Printf("%s %d new (%d recurring, %d shuffled), %d ordinary, %d questions, shifts %+v\n", v.Name, v.All.New, v.Repeating.New, v.Shuffled.New, v.All.Ordinary, v.PracticeQuestions, v.Shift)
	}
	return
}
