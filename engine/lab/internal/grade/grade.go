// Package grade is the only consumer of held-out answers after the trial.
package grade

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine/lab"
	"github.com/WillBeebe/memoria/engine/lab/internal/receipt"
)

type Key struct {
	Question string   `json:"question"`
	Answer   string   `json:"answer"`
	Sources  []string `json:"sources"`
}
type Row struct {
	lab.Row
	Expected string   `json:"expected"`
	Sources  []string `json:"sources"`
	Answer   string   `json:"answer"`
	Correct  bool     `json:"correct"`
	Grounded bool     `json:"grounded"`
	Recalled bool     `json:"recalled"`
}
type Summary struct {
	Mode           string  `json:"mode"`
	Correct        int     `json:"correct"`
	RawCorrect     int     `json:"raw_correct"`
	Grounded       int     `json:"grounded"`
	Recalled       int     `json:"recalled"`
	Single         int     `json:"single"`
	Double         int     `json:"double"`
	Withheld       int     `json:"withheld"`
	Unsupported    int     `json:"unsupported_abstentions"`
	Failures       int     `json:"generation_failures"`
	MeanCandidates float64 `json:"mean_candidates"`
	MedianInput    float64 `json:"median_input"`
}
type Report struct {
	Summaries []Summary `json:"summaries"`
	Rows      []Row     `json:"rows,omitempty"`
}

func load(path string, value any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, value)
}
func same(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}
func Evaluate() (Report, error) {
	var keys []Key
	var rows []lab.Row
	var calls map[string]receipt.Record
	var report Report
	for p, v := range map[string]any{"data/questions.json": &keys, "observed/reader.json": &rows, "observed/calls.json": &calls} {
		if err := load(p, v); err != nil {
			return report, err
		}
	}
	if len(keys) != 36 || len(rows) != len(keys)*len(lab.Modes) || len(calls) != 396 {
		return report, errors.New("incomplete panel")
	}
	for j, mode := range lab.Modes {
		s := Summary{Mode: mode}
		var costs []int
		for i, key := range keys {
			r := rows[j*len(keys)+i]
			if r.Mode != mode || r.Number != i || r.Query.Question != key.Question {
				return report, errors.New("mismatched question or mode")
			}
			a := r.Raw
			if mode != "cold" {
				a = a.Supported(r.Result.Hits)
			}
			d := Row{Row: r, Expected: key.Answer, Sources: key.Sources, Answer: a.Text}
			if len(key.Sources) == 0 {
				if a.Text == "" {
					s.Unsupported++
				}
			} else {
				if same(r.Raw.Text, key.Answer) {
					s.RawCorrect++
				}
				if a.Text == "" {
					s.Withheld++
				}
				d.Correct = same(a.Text, key.Answer)
				d.Recalled = true
				for _, id := range key.Sources {
					matched := false
					for _, hit := range r.Result.Hits {
						if hit.ID == id {
							matched = true
						}
					}
					if !matched {
						d.Recalled = false
					}
				}
				if d.Recalled {
					s.Recalled++
				}
				if d.Correct {
					s.Correct++
					if len(key.Sources) == 1 {
						s.Single++
					} else {
						s.Double++
					}
					d.Grounded = d.Recalled && len(a.Sources) == len(key.Sources)
					for _, id := range key.Sources {
						if !slices.Contains(a.Sources, id) {
							d.Grounded = false
						}
					}
					if d.Grounded {
						s.Grounded++
					}
				}
			}
			report.Rows = append(report.Rows, d)
			s.MeanCandidates += float64(r.Result.Candidates)
			call, ok := calls[fmt.Sprintf("%s-answer-%02d", mode, i)]
			if !ok {
				return report, errors.New("missing answer receipt")
			}
			if call.Failure != 0 {
				s.Failures++
				continue
			}
			cost := call.Input
			if j >= 2 {
				route := calls[fmt.Sprintf("%s-route-%02d", lab.Modes[j-j%2], i)]
				if route.Input == 0 {
					return report, errors.New("missing room receipt")
				}
				cost += route.Input
			}
			costs = append(costs, cost)
		}
		slices.Sort(costs)
		n := len(costs)
		if n == 0 {
			return report, errors.New("no successful generations")
		}
		s.MedianInput = float64(costs[n/2]+costs[(n-1)/2]) / 2
		s.MeanCandidates = math.Round(s.MeanCandidates*100/float64(len(keys))) / 100
		report.Summaries = append(report.Summaries, s)
	}
	return report, nil
}
