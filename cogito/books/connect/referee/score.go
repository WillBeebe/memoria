package referee

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/cogito/books/connect/internal/policy"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

type Row struct {
	Job
	Reply    string `json:"reply"`
	Tokens   int    `json:"tokens"`
	Win      bool   `json:"win"`
	Joint    bool   `json:"joint"`
	Grounded bool   `json:"grounded"`
	Abstain  bool   `json:"abstain"`
}

type Summary struct {
	Mode     string  `json:"mode"`
	Width    int     `json:"width,omitempty"`
	N        int     `json:"questions"`
	Wins     int     `json:"correct_choice"`
	Joint    int     `json:"joint"`
	Grounded int     `json:"joint_at_reference"`
	Abstain  int     `json:"abstained"`
	Words    float64 `json:"median_evidence_words"`
	Tokens   float64 `json:"median_input_tokens"`
	Max      int     `json:"max_input_tokens"`
}
type BridgeRow struct {
	LinkJob
	Reply  string `json:"reply"`
	Tokens int    `json:"tokens"`
	Win    bool   `json:"win"`
	Joint  bool   `json:"joint"`
}
type LinkSummary struct {
	Run    string  `json:"run"`
	Mode   string  `json:"mode"`
	N      int     `json:"questions"`
	Wins   int     `json:"letter_matches"`
	Joint  int     `json:"letter_and_text_matches"`
	Words  float64 `json:"median_evidence_words"`
	Tokens float64 `json:"median_input_tokens"`
	Max    int     `json:"max_input_tokens"`
}
type Report struct {
	Model       string        `json:"model"`
	Weights     string        `json:"weights_sha256"`
	Cases       int           `json:"questions"`
	Parts       int           `json:"book_probes"`
	Prompts     int           `json:"unique_comparison_prompts"`
	Named       int           `json:"named_locations_found"`
	Global      int           `json:"global_locations_found"`
	Comparisons []Summary     `json:"comparisons"`
	Bridges     []LinkSummary `json:"authorship"`
}

func median(v []int) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	return float64(s[(len(s)-1)/2]+s[len(s)/2]) / 2
}

func receipts(file string) (map[string]trial.Receipt, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]trial.Receipt{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		var r trial.Receipt
		if json.Unmarshal(s.Bytes(), &r) != nil || len(r.Hash) != 64 || r.Tokens <= 0 || r.Generated <= 0 || out[r.Hash].Tokens > 0 {
			return nil, errors.New("bad receipt")
		}
		out[r.Hash] = r
	}
	return out, s.Err()
}

func Score(j Job, r trial.Receipt) (Row, error) {
	row := Row{Job: j, Reply: r.Reply, Tokens: r.Tokens}
	if r.Hash != trial.Hash(j.Prompt) {
		return row, errors.New("missing or crossed receipt for " + j.ID)
	}
	var v struct {
		A, B, C *int
		Winner  string
	}
	if json.Unmarshal([]byte(r.Reply), &v) != nil {
		return row, nil
	}
	row.Abstain = v.Winner == "?"
	row.Win = v.Winner == j.Winner
	ok := true
	for i, n := range j.Expected {
		ptr := []*int{v.A, v.B, v.C}[i]
		if ptr == nil || *ptr != n {
			ok = false
		}
	}
	row.Joint = row.Win && ok
	var err error
	row.Grounded, err = policy.Grounded(row.Win, ok, j.Locations == len(j.Expected))
	return row, err
}

func summarize(rows []Row) []Summary {
	var out []Summary
	for _, mode := range []string{"prior", "marked", "swap", "omit", "oracle", "named", "global"} {
		for _, w := range []int{0, 1, 3, 7, 15, 31} {
			s := Summary{Mode: mode, Width: w}
			var tokens, words []int
			for _, r := range rows {
				if r.Mode != mode || r.Width != w {
					continue
				}
				s.N++
				if r.Win {
					s.Wins++
				}
				if r.Joint {
					s.Joint++
				}
				if r.Grounded {
					s.Grounded++
				}
				if r.Abstain {
					s.Abstain++
				}
				tokens = append(tokens, r.Tokens)
				words = append(words, r.Words)
			}
			if len(tokens) > 0 {
				s.Tokens, s.Max, s.Words = median(tokens), slices.Max(tokens), median(words)
				out = append(out, s)
			}
		}
	}
	return out
}

func normalize(a string) string {
	return strings.ToLower(strings.Trim(strings.Join(strings.Fields(a), " "), " .!\""))
}

func LinkScores(explicit bool) ([]LinkSummary, []BridgeRow, error) {
	run := "initial"
	if explicit {
		run = "explicit"
	}
	jobs, err := LinkPanel(nil, explicit)
	if err != nil {
		return nil, nil, err
	}
	raw, err := receipts("bridge-" + run + ".jsonl")
	if err != nil {
		return nil, nil, err
	}
	if len(raw) != len(jobs) {
		return nil, nil, errors.New("bad link receipt count")
	}
	var stats []LinkSummary
	var detail []BridgeRow
	for _, mode := range []string{"full", "short", "rotate", "no_link", "no_target"} {
		s := LinkSummary{Mode: mode, Run: run}
		var words, tokens []int
		for _, j := range jobs {
			if j.Mode != mode {
				continue
			}
			r, ok := raw[trial.Hash(j.Prompt)]
			if !ok {
				return nil, nil, errors.New("missing bridge response")
			}
			var v struct{ Answer, Winner string }
			valid := json.Unmarshal([]byte(r.Reply), &v) == nil
			hit := valid && v.Winner == j.Winner
			joint := hit && normalize(v.Answer) == normalize(j.Answer)
			detail = append(detail, BridgeRow{j, r.Reply, r.Tokens, hit, joint})
			s.N++
			if hit {
				s.Wins++
			}
			if joint {
				s.Joint++
			}
			words = append(words, j.Words)
			tokens = append(tokens, r.Tokens)
		}
		if len(tokens) == 0 {
			return nil, nil, fmt.Errorf("missing mode %s", mode)
		}
		s.Tokens, s.Max, s.Words = median(tokens), slices.Max(tokens), median(words)
		stats = append(stats, s)
	}
	return stats, detail, nil
}

func Replay() (Report, []Row, error) {
	s := Report{Model: trial.Model, Weights: trial.Digest}
	cs, err := Read()
	if err != nil {
		return s, nil, err
	}
	var ev []Evidence
	var routes []shelf.Result
	if err = trial.Load("support.json", &ev); err != nil {
		return s, nil, err
	}
	if err = trial.Load("routes.json", &routes); err != nil {
		return s, nil, err
	}
	jobs, err := Jobs(cs, ev, routes)
	if err != nil {
		return s, nil, err
	}
	raw, err := receipts("replies.jsonl")
	if err != nil {
		return s, nil, err
	}
	if len(raw) != len(Requests(jobs)) {
		return s, nil, errors.New("bad comparison receipt count")
	}
	s.Prompts, s.Cases, s.Parts = len(raw), len(cs), len(ev)
	for i, r := range routes {
		same := func(h shelf.Hit) bool { return h.Book == ev[i].Oracle.Book && h.Word == ev[i].Oracle.Word }
		if same(r.Named) {
			s.Named++
		}
		if same(r.Global) {
			s.Global++
		}
	}
	var rows []Row
	for _, j := range jobs {
		row, err := Score(j, raw[trial.Hash(j.Prompt)])
		if err != nil {
			return s, nil, err
		}
		rows = append(rows, row)
	}
	s.Comparisons = summarize(rows)
	for _, explicit := range []bool{false, true} {
		stats, _, err := LinkScores(explicit)
		if err != nil {
			return s, nil, err
		}
		s.Bridges = append(s.Bridges, stats...)
	}
	return s, rows, nil
}
