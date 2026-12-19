package study

import (
	"fmt"
	"path/filepath"

	n "github.com/WillBeebe/memoria/neighborhood"
	p "github.com/WillBeebe/memoria/neighborhood/partners"
)

var inviteModes = []p.Strategy{p.Responsive, p.ResponsiveCouncil, p.CachedCouncil, p.AlternateCouncil, p.ScoreCouncil, p.LearnedCouncil}
var inviteNames = []string{"solo", "always", "cached", "alternating", "score", "learned"}

type Cost struct {
	Searches, Opportunities, Calls int
	// Each row gives first-slot evidence for low and high return tendency.
	Solo, Council [2]p.Edge
}
type DetectionPairs struct {
	LearnedOnly, OtherOnly, Both, Neither int
}
type InvitationArm struct {
	Pending                         int `json:",omitempty"`
	Name                            string
	All, AlternatingZone, OtherZone PanelCount
	PracticeQuestions               int
	Cost                            Cost
	Paired                          DetectionPairs
	Worlds                          [networks]PanelCount
	// Practice only. Columns follow the two groups of neighborhoods across
	// the reversal. Column zero starts in the alternating zone.
	Half [2][2]Cost
}
type InvitationStudy struct {
	Panel string
	Arms  []InvitationArm
	Pins  [networks]string
}

func (c *Cost) accumulate(x Cost, sign int) {
	c.Searches += x.Searches * sign
	c.Opportunities += x.Opportunities * sign
	c.Calls += x.Calls * sign
	for i := range 2 {
		for _, pair := range [][2]*p.Edge{{&c.Solo[i], &x.Solo[i]}, {&c.Council[i], &x.Council[i]}} {
			pair[0].Questions = uint32(int(pair[0].Questions) + int(pair[1].Questions)*sign)
			pair[0].Matches = uint32(int(pair[0].Matches) + int(pair[1].Matches)*sign)
		}
	}
}

func practiceCost(r *p.Reader, i int, mode p.Strategy) (v [2]Cost) {
	for g := range p.Groups {
		b := must(r.Preference(g))
		_, a, err := r.Advice(g)
		if err != nil {
			panic(err)
		}
		options, calls := a.Totals()
		if mode == p.ResponsiveCouncil {
			calls = b.Searches
		}
		v[(i+g/64)%2].accumulate(Cost{Searches: int(b.Searches), Opportunities: int(options), Calls: int(calls),
			Solo: [2]p.Edge{a.New.Solo.Replies, a.Returning.Solo.Replies}, Council: [2]p.Edge{a.New.Council.Replies, a.Returning.Council.Replies}}, 1)
	}
	return
}

func schedule(i, seed int, short bool) (seq []layout, lengths []int) {
	base := mixed(i, seed)
	original := worlds(i)[0]
	for k, a := range base {
		seq = append(seq, a)
		if !short {
			lengths = append(lengths, 1000)
			continue
		}
		start := 8 * ((i + k/5 + 1) % 2)
		copy(a[start:start+8], original[start:start+8])
		seq = append(seq, a)
		lengths = append(lengths, 150, 850)
	}
	return
}

func (c *DetectionPairs) pair(learned, other bool) {
	switch {
	case learned && other:
		c.Both++
	case learned:
		c.LearnedOnly++
	case other:
		c.OtherOnly++
	default:
		c.Neither++
	}
}

func invitationPanel(m *n.Model, dir string, hist Histories, short, confirmed bool) (z InvitationStudy) {
	seed := 101000
	z.Panel = "sustained"
	if short {
		seed = 104000
		z.Panel = "interrupted"
	}
	modes, names, prefix := inviteModes, inviteNames, "invite-"
	if confirmed {
		seed += 6000
		prefix = "confirmation-"
		modes = append(inviteModes[:len(inviteModes):len(inviteModes)], p.ConfirmedCouncil)
		names = append(inviteNames[:len(inviteNames):len(inviteNames)], "confirmed")
	}
	z.Arms = make([]InvitationArm, len(modes))
	var runs [networks][]InvitationArm
	var detections [networks][][]bool
	parallel(func(i int) {
		runs[i] = make([]InvitationArm, len(modes))
		detections[i] = make([][]bool, len(modes))
		tests := make([]runner, len(modes))
		seq, lengths := schedule(i, seed, short)
		for j, mode := range modes {
			tests[j] = runner{control: must(n.New(m, n.Selective)), probe: must(n.New(m, n.Selective)), learn: must(p.Load(m, contactPath(dir, i), hist[i].Digest, mode))}
			v := &runs[i][j]
			tests[j].scoreZone = func(k, zone int, x PanelCount) {
				if short {
					k /= 2
				}
				if zone == (i+k/5)%2 {
					v.AlternatingZone.add(x)
				} else {
					v.OtherZone.add(x)
				}
				detections[i][j] = append(detections[i][j], x.New == 1)
			}
		}
		var continuous *p.Reader
		path := func(stage string) string {
			return filepath.Join(dir, fmt.Sprintf(prefix+"%s-%s%d.json", z.Panel, stage, i))
		}
		check := func(t uint64, counts []uint8, ask n.Lookup, s *runner) {
			if tests[1].routes() != tests[2].routes() {
				panic("cached plan differs from always")
			}
			if t == 15000 || t == 20000 {
				half := int(t/5000) - 3
				for j, mode := range modes {
					v := &runs[i][j]
					v.Half[half] = practiceCost(tests[j].learn, i, mode)
					if half == 1 {
						for zone := range 2 {
							v.Half[1][zone].accumulate(v.Half[0][zone], -1)
						}
					}
				}
			}
			if t == 15000 {
				continuous = s.learn
				s.learn = must(p.Load(m, path("half"), must(continuous.Save(path("half"))), modes[len(modes)-1]))
			} else if t > 15000 {
				must(continuous.Practice(t, counts, ask))
			}
			if t >= 15000 && continuous.Routes() != s.routes() {
				panic("invitation changed after restart")
			}
		}
		raw := runSeries(tests[:], seq, lengths, seed+1000+i, seed+2000+i, check)
		for j, x := range raw {
			v := &runs[i][j]
			v.PracticeQuestions = x.PracticeQuestions
			for g := range p.Groups {
				_, a, err := tests[j].learn.Advice(g)
				if err != nil {
					panic(err)
				}
				if a.Pending {
					v.Pending++
				}
			}
			for _, phase := range x.Phases {
				v.All.add(phase.All)
			}
			if len(detections[i][j]) != 1600 {
				panic("probe count")
			}
		}
		z.Pins[i] = must(tests[len(tests)-1].learn.Save(path("final")))
		if z.Pins[i] != must(continuous.Save(path("continuous"))) {
			panic("invitation snapshot diverged")
		}
	})
	for j, name := range names {
		a := &z.Arms[j]
		a.Name = name
		for i := range networks {
			v := runs[i][j]
			a.Worlds[i] = v.All
			a.All.add(v.All)
			a.AlternatingZone.add(v.AlternatingZone)
			a.OtherZone.add(v.OtherZone)
			a.Pending += v.Pending
			a.PracticeQuestions += v.PracticeQuestions
			for half := range 2 {
				for zone := range 2 {
					a.Half[half][zone].accumulate(v.Half[half][zone], 1)
					a.Cost.accumulate(v.Half[half][zone], 1)
				}
			}
			for k, hit := range detections[i][j] {
				a.Paired.pair(detections[i][len(modes)-1][k], hit)
			}
		}
		fmt.Printf("%s %s %d new %d ordinary, calls %d/%d searches, %d opportunities\n", z.Panel, a.Name, a.All.New, a.All.Ordinary, a.Cost.Calls, a.Cost.Searches, a.Cost.Opportunities)
	}
	return
}

func Invitations(m *n.Model, dir string, h Histories, confirmed bool) [2]InvitationStudy {
	return [2]InvitationStudy{invitationPanel(m, dir, h, false, confirmed), invitationPanel(m, dir, h, true, confirmed)}
}
