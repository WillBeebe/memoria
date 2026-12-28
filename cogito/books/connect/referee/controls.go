package referee

import (
	"encoding/json"
	"errors"
	"reflect"

	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

type Control struct {
	Omit       Summary `json:"with_one_writer_removed"`
	Operations int     `json:"legend_operations_correct"`
	Questions  int     `json:"legend_questions"`
	Median     float64 `json:"median_prompt_tokens"`
	Joint      int     `json:"legend_joint"`
	Grounded   int     `json:"legend_joint_at_reference"`
}

func MissingWriter() ([]Job, error) {
	cs, err := Read()
	if err != nil {
		return nil, err
	}
	var ev []Evidence
	var parts [][]shelf.Result
	var full []shelf.Result
	if err = trial.Load("partitions.json", &parts); err != nil {
		return nil, err
	}
	if err = trial.Load("support.json", &ev); err != nil {
		return nil, err
	}
	if err = trial.Load("routes.json", &full); err != nil {
		return nil, err
	}
	merged, err := shelf.Merge(parts, -1)
	if err != nil || !reflect.DeepEqual(merged, full) {
		return nil, errors.New("partition mismatch")
	}
	required := make(map[string][shelf.Writers]bool, len(cs))
	for _, c := range cs {
		var owners [shelf.Writers]bool
		for _, p := range c.Parts {
			owners[p.Book%shelf.Writers] = true
		}
		required[c.ID] = owners
	}
	var jobs []Job
	for id := range shelf.Writers {
		less, err := shelf.Merge(parts, id)
		if err != nil {
			return nil, err
		}
		panel, err := Jobs(cs, ev, less)
		if err != nil {
			return nil, err
		}
		for _, j := range panel {
			if j.Mode != "global" || j.Width != 7 || !required[j.ID][id] {
				continue
			}
			for _, n := range j.Books {
				if n != 0 && n%shelf.Writers == id {
					return nil, errors.New("excluded writer leaked")
				}
			}
			jobs = append(jobs, j)
		}
	}
	if len(jobs) == 0 || len(jobs) != len(ev) {
		return nil, errors.New("incomplete missing writer panel")
	}
	return jobs, nil
}

func legend(c Case) string {
	return "Use min for earlier, first, smaller or fewer. Use max for later, last, larger or more. Select the operation for this question.\n" + c.Ask
}

func ControlRequests() ([]trial.Input, error) {
	jobs, err := MissingWriter()
	if err != nil {
		return nil, err
	}
	out := Requests(jobs)
	cs, err := FollowCases()
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		out = append(out, trial.Input{Prompt: legend(c), N: trial.Operation})
	}
	return out, nil
}

func ReplayControls() (Control, error) {
	var s Control
	raw, err := receipts("controls.jsonl")
	if err != nil {
		return s, err
	}
	jobs, err := MissingWriter()
	if err != nil {
		return s, err
	}
	var rows []Row
	for _, j := range jobs {
		r, err := Score(j, raw[trial.Hash(j.Prompt)])
		if err != nil {
			return s, err
		}
		rows = append(rows, r)
	}
	s.Omit = summarize(rows)[0]
	var ev []Evidence
	var routes []shelf.Result
	if err = trial.Load("follow-support.json", &ev); err != nil {
		return s, err
	}
	if err = trial.Load("follow-routes.json", &routes); err != nil {
		return s, err
	}
	cs, err := FollowCases()
	if err != nil {
		return s, err
	}
	if len(raw) != len(Requests(jobs))+len(cs) {
		return s, errors.New("control count mismatch")
	}
	typed, err := OneWord(cs, ev, routes, true)
	if err != nil {
		return s, err
	}
	var tokens []int
	for i, c := range cs {
		r, ok := raw[trial.Hash(legend(c))]
		if !ok {
			return s, errors.New("missing legend reply")
		}
		tokens = append(tokens, r.Tokens)
		s.Questions++
		var v struct{ Operation string }
		if json.Unmarshal([]byte(r.Reply), &v) != nil {
			continue
		}
		if v.Operation == c.Rule {
			s.Operations++
		}
		j := typed[i]
		good := trial.Reduce(v.Operation, j.Texts) == j.Winner
		for k, w := range j.Texts {
			n, ok := shelf.Integer(w)
			if !ok || n != j.Expected[k] {
				good = false
			}
		}
		if good {
			s.Joint++
			if j.Locations == len(j.Texts) {
				s.Grounded++
			}
		}
	}
	s.Median = median(tokens)
	return s, nil
}
