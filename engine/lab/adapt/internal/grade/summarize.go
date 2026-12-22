package grade

import (
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model"
)

func exact(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// Grade only the released answer. The supporting citation test is a set
// comparison, while the original key order remains available in the details.
func resolve(p probe, o observation) Row {
	return released(p, o, o.Raw.Supported(o.Hits))
}

func released(p probe, o observation, a model.Answer) Row {
	if o.Failed {
		a = model.Answer{}
	}
	r := Row{
		Mode: o.Mode, Panel: o.Panel, Question: p.Question, Expected: p.Answer,
		Sources: append([]string{}, p.Sources...), Hits: append([]catalog.Note{}, o.Hits...),
		Answer: a.Text, CitedIDs: append([]string{}, a.Sources...),
	}
	if p.Answer == "" {
		return r
	}
	r.Correct = exact(a.Text, p.Answer)
	r.Grounded = r.Correct && len(a.Sources) == len(p.Sources)
	r.Recalled = true
	for _, id := range p.Sources {
		if !slices.Contains(a.Sources, id) {
			r.Grounded = false
		}
		if !slices.ContainsFunc(o.Hits, func(n catalog.Note) bool { return n.ID == id }) {
			r.Recalled = false
		}
	}
	return r
}

type bucket struct {
	Summary
	inputs []int
}

func (b *bucket) add(r Row, o observation, original, current rooms) {
	if o.Failed {
		b.Failures++
	} else {
		b.inputs = append(b.inputs, o.Input)
	}
	if r.Expected == "" {
		b.Absent++
		if r.Answer == "" {
			b.Safe++
		}
		return
	}
	if !o.Failed && exact(o.Raw.Text, r.Expected) {
		b.RawExact++
	}
	if r.Answer == "" {
		b.Withheld++
	}
	if r.Correct {
		b.Exact++
	}
	if r.Grounded {
		b.Cited++
	}
	if r.Recalled {
		b.Recalled++
	}
	if len(r.Sources) == 1 {
		if r.Correct {
			b.Single++
		}
		return
	}
	b.Joins++
	if r.Correct {
		b.JoinExact++
	}
	if r.Grounded {
		b.JoinCited++
	}
	if r.Recalled {
		b.JoinRecalled++
	}
	a, z := r.Sources[0], r.Sources[1]
	if original[a] != original[z] {
		b.OriginalCrossJoins++
		if r.Grounded {
			b.OriginalCrossCited++
		}
	}
	if current[a] != current[z] {
		b.CurrentCrossJoins++
		if r.Grounded {
			b.CurrentCrossCited++
		}
	}
}

func (b *bucket) finish(mode string, panel int) Summary {
	b.Mode, b.Panel = mode, panel
	if n := len(b.inputs); n != 0 {
		slices.Sort(b.inputs)
		b.MedianInput = (float64(b.inputs[(n-1)/2]) + float64(b.inputs[n/2])) / 2
	}
	return b.Summary
}

func (p *Pair) add(won, baseline bool) {
	p.Joins++
	switch {
	case won && baseline:
		p.Both++
	case won:
		p.Wins++
	case baseline:
		p.Losses++
	default:
		p.Neither++
	}
}

func summarize(panels [][]probe, assignments map[string]rooms, readings map[key]observation, details bool) Report {
	report := Report{Paired: []Pair{{Baseline: "flat"}, {Baseline: "fixed"}}}
	var totals [len(modes)][6]bucket
	var chronological bucket
	for i, panel := range panels {
		number := i + 1
		for _, p := range panel {
			var cited [len(modes)]bool
			for m, mode := range modes {
				o := readings[key{mode, number, p.Question}]
				row := resolve(p, o)
				cited[m] = row.Grounded
				if details {
					report.Rows = append(report.Rows, row)
				}
				original, current := assignments["flat"], assignments[mode]
				totals[m][number].add(row, o, original, current)
				if number <= 4 {
					totals[m][0].add(row, o, original, current)
					if m == number+1 { // step i on panel i only
						chronological.add(row, o, original, current)
					}
				}
			}
			if number <= 4 && p.Answer != "" && len(p.Sources) == 2 {
				for m := range report.Paired {
					report.Paired[m].add(cited[number+1], cited[m])
				}
			}
		}
	}
	for m, mode := range modes {
		for panel := range totals[m] {
			report.Summaries = append(report.Summaries, totals[m][panel].finish(mode, panel))
		}
	}
	report.Chronological = chronological.finish("chronological", 0)
	return report
}
