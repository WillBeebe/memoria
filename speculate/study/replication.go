package study

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"

	s "github.com/WillBeebe/memoria/speculate"
)

type Exposure struct {
	Affected, Unchanged, Detected, False, FirstReceipt int
	Checks, Wakes, Replans, NeverWoke, Queued, Top12   int
	Edges                                              int64
}

type Rotation struct {
	Gate        string
	Total       Exposure
	MedianDelay float64
	SleepPct    float64
	Panels      [100]Exposure
}

// Replicate rotates the affected set after every complete session. The
// monitor only receives observations. Scoring knows the affected identities.
func Replicate(bank *s.Bank, id, source, library, out string) error {
	b, _, err := s.LoadBatch(source, id)
	if err != nil {
		return err
	}
	g, err := bank.Graph(s.Shared)
	if err != nil {
		return err
	}
	near, err := s.LoadNear(library, id)
	if err != nil {
		return err
	}
	if *g.Prepare(id) != *near {
		return fmt.Errorf("cached prediction rows differ")
	}
	reports := [2]Rotation{{Gate: "long999"}, {Gate: "short999"}}
	var delays [2][]int
	for j := range reports[0].Panels {
		affected := func(i int) bool { return i%100 == j }
		paths := panel(450000+1000*j, affected)
		for k := range reports {
			d := diagnostic{}
			if k == 1 {
				d.near = near
			}
			x, _ := evaluate(b, g, paths, s.Strict, false, &d)
			r := &reports[k]
			for _, v := range []*Exposure{&r.Panels[j], &r.Total} {
				v.Checks += x.Receipts
				v.Wakes += x.Wakes
				v.Replans += x.Replans
				v.NeverWoke += s.Roots - x.Observers
				v.Queued += x.Queued
				v.Top12 += x.Top12
				v.Edges += d.Edges
			}
			for i, t := range d.first {
				if affected(i) {
					delay := t
					if delay == 0 {
						delay = 200
					}
					delays[k] = append(delays[k], delay)
				}
				for _, v := range []*Exposure{&r.Panels[j], &r.Total} {
					if affected(i) {
						v.Affected++
						if t > 0 {
							v.Detected++
						}
						if t == s.Every {
							v.FirstReceipt++
						}
					} else {
						v.Unchanged++
						if t > 0 {
							v.False++
						}
					}
				}
			}
			if r.Panels[j].Affected != 10 || r.Panels[j].Unchanged != 990 {
				return fmt.Errorf("invalid denominators on rotation %d", j)
			}
		}
	}
	for i := range reports {
		r := &reports[i]
		slices.Sort(delays[i])
		n := len(delays[i])
		r.MedianDelay = float64(delays[i][n/2]+delays[i][(n-1)/2]) / 2
		r.SleepPct = rounded(100 * (1 - float64(r.Total.Wakes+r.Total.Queued)/float64(s.Horizon*s.Roots*len(r.Panels))))
		fmt.Printf("%s %+v median %g sleep %g%%\n", r.Gate, r.Total, r.MedianDelay, r.SleepPct)
	}
	data, err := json.MarshalIndent(reports, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, append(data, '\n'), 0644)
}
