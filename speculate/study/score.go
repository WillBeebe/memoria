package study

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"

	"github.com/WillBeebe/memoria/pulse"
	s "github.com/WillBeebe/memoria/speculate"
)

type Checkpoint struct {
	Step, First, Top12  int
	Edges               int64
	MeanWidth, Retained float64
}
type Search struct {
	Name   string
	Peak   int
	Scores [4]Checkpoint
}
type Trial struct {
	Name                                                                      string
	Receipts, Wakes, Replans, Changes, Observers, PreChange, Detected, Misses int
	Queued, MaxWait, Peak                                                     int
	MedianDelay, SleepPct                                                     float64
	First, Top12, Gained, Lost                                                int
}
type Example struct {
	Time, Forward, Low, High, Target int
	Wake, Revised                    bool
}
type Report struct {
	Observations      uint64
	Levels            [s.Depth + 1]int
	Memory, Forecasts string
	Search            []Search
	Normal, Incident  []Trial
	Example           []Example
}

func rounded(x float64) float64 { return math.Round(x*1e9) / 1e9 }
func compare(b *s.Batch, paths []path) []Search {
	summaries := make([]Search, len(b.Methods))
	for j, m := range b.Methods {
		a := &summaries[j]
		a.Name = m.Name
		for k, t := range [4]int{12, 100, 500, 1000} {
			v := &a.Scores[k]
			v.Step = t
			for i, row := range b.Predictions {
				a.Peak = max(a.Peak, row.MaxWidth[j])
				estimate := row.Scores[j][k]
				if estimate.Targets[0] == paths[i][t] {
					v.First++
				}
				if slices.Contains(estimate.Targets[:], paths[i][t]) {
					v.Top12++
				}
				v.Edges += estimate.Edges
				v.MeanWidth += float64(estimate.Width)
				v.Retained += 1 - estimate.Removed
			}
			v.MeanWidth = rounded(v.MeanWidth / s.Roots)
			v.Retained = rounded(v.Retained / s.Roots)
		}
	}
	return summaries
}

var names = []string{"frozen", "every250", "every25", "outside90", "outside99", "outside999"}

func evaluate(b *s.Batch, g *s.Graph, paths []path, policy s.Policy, example bool, extra *diagnostic) (Trial, []Example) {
	const slots = 64
	queue, err := pulse.NewWatchers(s.Roots, slots, 24, s.Horizon)
	if err != nil {
		panic(err)
	}
	m := make([]*s.Monitor, s.Roots)
	events := make([]s.Event, s.Roots)
	ever := make([]bool, s.Roots)
	delays := make([]int, s.Roots)
	for i, r := range b.Predictions {
		if r.Plan.Origin != paths[i][0] {
			panic("wrong monitor order")
		}
		m[i], err = s.Install(r.Plan, policy)
		if extra != nil && extra.near != nil {
			m[i], err = s.InstallNear(r.Plan, extra.near)
		}
		if err != nil {
			panic(err)
		}
		delays[i] = 200
	}
	v := Trial{Name: names[policy]}
	var trace []Example
	for t := s.Every; t <= s.Last; t += s.Every {
		pending := 0
		var sample Example
		if example {
			origin := paths[0][0]
			plan := m[0].Prediction()
			base := (plan.Origin + s.Nodes - origin) % s.Nodes
			band := plan.Bands[t/s.Every-1][1]
			sample = Example{Time: t, Forward: (paths[0][t] + s.Nodes - origin) % s.Nodes, Low: base + band.Low, High: base + band.High}
		}
		// All paths have one receipt at this timestamp. No engine work for
		// an ordinary receipt. Only the observed position enters the monitor.
		if policy != s.Frozen && (policy != s.Periodic || t%250 == 0) {
			for i, monitor := range m {
				e, wake, err := monitor.Check(t, paths[i][t])
				if err != nil {
					panic(err)
				}
				v.Receipts++
				if !wake {
					continue
				}
				if err = queue.Wake(int64(t), i); err != nil {
					panic(err)
				}
				events[i] = e
				pending++
				if i == 0 {
					sample.Wake = true
				}
				if extra != nil {
					extra.record(i, t)
				}
				if !ever[i] {
					ever[i] = true
					v.Observers++
				}
				if t <= 400 {
					v.PreChange++
				}
				if t > 400 && t <= 600 && delays[i] == 200 {
					delays[i] = t - 400
					v.Detected++
				}
			}
		}
		// 1,000 jobs drain within 16 ticks at 64 slots. No later receipt
		// can reach a worker before the older event is acknowledged.
		for now := t; pending > 0; now++ {
			if now >= t+s.Every {
				panic("receipt overrun")
			}
			var jobs [slots]pulse.Ticket
			n := 0
			for n < slots {
				r, _, ready, err := queue.Take(int64(now))
				if err != nil {
					panic(err)
				}
				if !ready {
					break
				}
				jobs[n] = r
				n++
				v.Queued += now - t
				v.MaxWait = max(v.MaxWait, now-t)
				v.Wakes++
			}
			if n == 0 {
				panic("lost wake")
			}
			for _, r := range jobs[:n] {
				i := r.Node
				revised, changed, err := m[i].Resolve(g, events[i])
				if err != nil {
					panic(err)
				}
				if revised {
					v.Replans++
				}
				if changed {
					v.Changes++
				}
				if i == 0 {
					sample.Revised = revised
				}
				if err = queue.Park(int64(now+1), r); err != nil {
					panic(err)
				}
				pending--
			}
		}
		if example {
			sample.Target = (m[0].Targets()[0] + s.Nodes - paths[0][0]) % s.Nodes
			trace = append(trace, sample)
		}
	}
	stats, _, err := queue.Snapshot(s.Horizon)
	if err != nil {
		panic(err)
	}
	if stats.SleepTicks+int64(v.Queued+v.Wakes) != s.Roots*s.Horizon || stats.Requests != int64(v.Wakes) || stats.Replies != stats.Requests || stats.InFlight != 0 || stats.Tasks != 0 || stats.Expired != 0 {
		panic("invalid wake accounting")
	}
	v.Peak = stats.Peak
	v.SleepPct = rounded(100 * float64(stats.SleepTicks) / (s.Roots * s.Horizon))
	v.Misses = s.Roots - v.Detected
	slices.Sort(delays)
	v.MedianDelay = float64(delays[s.Roots/2-1]+delays[s.Roots/2]) / 2
	for i, monitor := range m {
		if extra != nil {
			extra.Edges += monitor.Expansions()
		}
		actual := paths[i][s.Horizon]
		target := monitor.Targets()
		if target[0] == actual {
			v.First++
		}
		hit := slices.Contains(target[:], actual)
		base := slices.Contains(b.Predictions[i].Plan.Targets[:], actual)
		if hit {
			v.Top12++
		}
		if hit && !base {
			v.Gained++
		}
		if !hit && base {
			v.Lost++
		}
	}
	return v, trace
}
func Score(bank *s.Bank, id, source, out string) error {
	b, forecastID, err := s.LoadBatch(source, id)
	if err != nil {
		return err
	}
	g, err := bank.Graph(s.Shared)
	if err != nil {
		return err
	}
	normal, incident := outcomes(false, 430000), outcomes(true, 430000)
	for i := range normal {
		if !slices.Equal(normal[i][:401], incident[i][:401]) {
			panic("different histories")
		}
	}
	z := Report{Observations: bank.Total, Levels: g.Levels(), Memory: id, Forecasts: forecastID, Search: compare(b, normal)}
	for _, r := range z.Search {
		fmt.Printf("%-10s peak %4d final %+v\n", r.Name, r.Peak, r.Scores[3])
	}
	for p := s.Frozen; p <= s.Strict; p++ {
		a, _ := evaluate(b, g, normal, p, false, nil)
		c, tr := evaluate(b, g, incident, p, p == s.Selective, nil)
		if a.PreChange != c.PreChange {
			panic("future influenced wake")
		}
		if p == s.Selective {
			z.Example = tr
		}
		z.Normal = append(z.Normal, a)
		z.Incident = append(z.Incident, c)
		fmt.Printf("%s normal %+v\n%s incident %+v\n", a.Name, a, c.Name, c)
	}
	data, err := json.MarshalIndent(z, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, append(data, '\n'), 0644)
}
