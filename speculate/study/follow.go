package study

import (
	"encoding/json"
	"fmt"
	s "github.com/WillBeebe/memoria/speculate"
	"os"
	"slices"
)

type diagnostic struct {
	near  *s.Near
	first [s.Roots]int
	Edges int64
}

func (d *diagnostic) record(i, t int) {
	if t > 400 && t <= 600 && d.first[i] == 0 {
		d.first[i] = t - 400
	}
}

type Case struct {
	Scenario, Gate                                           string
	Wakes, Observers, Replans, Top12, Checks                 int
	Queued, MaxWait                                          int
	Edges                                                    int64
	SleepPct                                                 float64
	Affected, Detected, EarlierThanControl, False, Unchanged int
	Delay                                                    float64
}

func Follow(bank *s.Bank, id, source, library, out string) error {
	batch, _, err := s.LoadBatch(source, id)
	if err != nil {
		return err
	}
	graph, err := bank.Graph(s.Shared)
	if err != nil {
		return err
	}
	near, err := s.LoadNear(library, id)
	if err != nil {
		return err
	}
	if *graph.Prepare(id) != *near {
		return fmt.Errorf("cached prediction rows differ")
	}
	normal, all := outcomes(false, 440000), outcomes(true, 440000)
	sparse := slices.Clone(normal)
	for i := range sparse {
		if i%100 == 0 {
			sparse[i] = all[i]
		}
		if !slices.Equal(normal[i][:401], all[i][:401]) {
			return fmt.Errorf("mismatched prefix")
		}
	}
	var report []Case
	for _, name := range []string{"long99", "long999", "short999"} {
		p := s.Strict
		if name == "long99" {
			p = s.Selective
		}
		var baseline [s.Roots]int
		for j, paths := range [][]path{normal, sparse, all} {
			var d diagnostic
			if name == "short999" {
				d.near = near
			}
			x, _ := evaluate(batch, graph, paths, p, false, &d)
			if j == 0 {
				baseline = d.first
			}
			r := Case{Gate: name, Scenario: []string{"normal", "sparse", "widespread"}[j],
				Wakes: x.Wakes, Observers: x.Observers, Replans: x.Replans, Top12: x.Top12, Checks: x.Receipts,
				Queued: x.Queued, MaxWait: x.MaxWait, Edges: d.Edges, SleepPct: x.SleepPct}
			var delays []int
			for i, t := range d.first {
				if j == 2 || j == 1 && i%100 == 0 {
					r.Affected++
					if t > 0 {
						r.Detected++
						if baseline[i] == 0 || t < baseline[i] {
							r.EarlierThanControl++
						}
					} else {
						t = 200
					}
					delays = append(delays, t)
				} else {
					r.Unchanged++
					if t != baseline[i] {
						panic("unrelated watcher changed")
					}
					if t != 0 {
						r.False++
					}
				}
			}
			if r.Affected != [3]int{0, 10, s.Roots}[j] {
				panic("wrong denominator")
			}
			if n := len(delays); n > 0 {
				slices.Sort(delays)
				r.Delay = float64(delays[n/2]+delays[(n-1)/2]) / 2
			}
			fmt.Printf("%+v\n", r)
			report = append(report, r)
		}
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, append(data, '\n'), 0644)
}
