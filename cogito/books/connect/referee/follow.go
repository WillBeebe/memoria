package referee

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func FollowCases() ([]Case, error) {
	cs, err := Read()
	if err != nil {
		return nil, err
	}
	for _, file := range []string{"hold-years", "hold-units"} {
		var panel []Case
		if err := trial.Load("cases/"+file+".json", &panel); err != nil {
			return nil, err
		}
		cs = append(cs, panel...)
	}
	seen := map[int]bool{}
	for _, p := range Queries(cs) {
		if seen[p.Book] {
			return nil, fmt.Errorf("reused source %d", p.Book)
		}
		seen[p.Book] = true
	}
	return cs, nil
}

func opPrompt(c Case) string {
	return c.Ask + "\nWhich numerical operation selects the answer, min or max?"
}

func OneWord(cs []Case, ev []Evidence, routes []shelf.Result, typed bool) ([]Job, error) {
	selected := slices.Clone(routes)
	if typed {
		for i, v := range routes {
			selected[i].Global = shelf.Hit{}
			if v.Typed != nil {
				selected[i].Global = *v.Typed
			}
		}
	}
	all, err := Jobs(cs, ev, selected)
	if err != nil {
		return nil, err
	}
	var out []Job
	for _, j := range all {
		if j.Mode == "global" && j.Width == 1 {
			out = append(out, j)
		}
	}
	return out, nil
}

func FollowRequests(cs []Case, ev []Evidence, routes []shelf.Result) ([]trial.Input, error) {
	var out []trial.Input
	for _, c := range cs {
		out = append(out, trial.Input{Prompt: opPrompt(c), N: trial.Operation})
	}
	seen := map[string]bool{}
	for _, typed := range []bool{false, true} {
		jobs, err := OneWord(cs, ev, routes, typed)
		if err != nil {
			return nil, err
		}
		for _, req := range Requests(jobs) {
			if !seen[req.Prompt] {
				seen[req.Prompt] = true
				out = append(out, req)
			}
		}
	}
	return out, nil
}

type Follow struct {
	Panel          string  `json:"panel"`
	Units          bool    `json:"check_units"`
	Questions      int     `json:"questions"`
	Sources        int     `json:"sources"`
	Locations      int     `json:"reference_locations"`
	All            int     `json:"all_locations"`
	Direct         int     `json:"direct_joint"`
	DirectGrounded int     `json:"direct_joint_at_reference"`
	DirectCost     float64 `json:"median_direct_tokens"`
	Op             int     `json:"operation_correct"`
	Cost           float64 `json:"median_operation_tokens"`
	Max            int     `json:"max_operation_tokens"`
	Joint          int     `json:"streaming_joint"`
	Grounded       int     `json:"streaming_joint_at_reference"`
	Abstain        int     `json:"streaming_abstained"`
	Removed        int     `json:"removed_source_abstentions"`
}

func ReplayFollow() ([]Follow, error) {
	cs, err := FollowCases()
	if err != nil {
		return nil, err
	}
	var ev []Evidence
	var routes []shelf.Result
	if err := trial.Load("follow-support.json", &ev); err != nil {
		return nil, err
	}
	if err := trial.Load("follow-routes.json", &routes); err != nil {
		return nil, err
	}
	raw, err := receipts("follow-replies.jsonl")
	if err != nil {
		return nil, err
	}
	inputs, err := FollowRequests(cs, ev, routes)
	if err != nil || len(raw) != len(inputs) {
		return nil, errors.New("invalid follow-up receipts")
	}
	var out []Follow
	for _, typed := range []bool{false, true} {
		jobs, err := OneWord(cs, ev, routes, typed)
		if err != nil {
			return nil, err
		}
		for _, panel := range []string{"development", "fresh"} {
			r := Follow{Panel: panel, Units: typed}
			var cost, base []int
			for i, c := range cs {
				if (i < 24) != (panel == "development") {
					continue
				}
				j := jobs[i]
				r.Questions++
				r.Sources += len(j.Texts)
				r.Locations += j.Locations
				source := j.Locations == len(j.Texts)
				if source {
					r.All++
				}
				direct, err := Score(j, raw[trial.Hash(j.Prompt)])
				if err != nil {
					return nil, err
				}
				base = append(base, direct.Tokens)
				if direct.Joint {
					r.Direct++
				}
				if direct.Grounded {
					r.DirectGrounded++
				}
				answer, ok := raw[trial.Hash(opPrompt(c))]
				if !ok {
					return nil, errors.New("missing operation")
				}
				cost = append(cost, answer.Tokens)
				var reply struct{ Operation string }
				if json.Unmarshal([]byte(answer.Reply), &reply) != nil {
					reply.Operation = ""
				}
				if reply.Operation == c.Rule {
					r.Op++
				}
				computed := trial.Reduce(reply.Operation, j.Texts)
				if computed == "?" {
					r.Abstain++
				}
				exact := computed == j.Winner
				for k, w := range j.Texts {
					value, valid := shelf.Integer(w)
					if !valid || value != j.Expected[k] {
						exact = false
					}
					lost := slices.Clone(j.Texts)
					lost[k] = ""
					if trial.Reduce(reply.Operation, lost) == "?" {
						r.Removed++
					}
				}
				if exact {
					r.Joint++
					if source {
						r.Grounded++
					}
				}
			}
			r.DirectCost, r.Cost, r.Max = median(base), median(cost), slices.Max(cost)
			out = append(out, r)
		}
	}
	return out, nil
}
