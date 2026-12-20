package compose

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/WillBeebe/memoria/budget"
)

type composeCase struct {
	H       int      `json:"h"`
	B       int      `json:"b"`
	Start   int      `json:"start"`
	Choices []int    `json:"choices"`
	Bare    string   `json:"bare"`
	Full    string   `json:"full"`
	Reverse string   `json:"reverse"`
	Omit    []string `json:"omit"`
}

type indexDoc struct {
	Local []string      `json:"local"`
	Cases []composeCase `json:"cases"`
}

type stageBank struct {
	Kind   string   `json:"kind"`
	Counts [][3]int `json:"counts"`
}

func edgeIndex(b, s, v, x int) int {
	return ((b*3+s)*3+v)*3 + x
}

// Posteriors reconstructs per-stage greedy predictions from prefix{1,2,3}.jsonl.
func Posteriors(dir, prefix string) (map[string][]int, error) {
	pending, err := RolloutRequests(dir, prefix == "arrow")
	if err != nil {
		return nil, err
	}
	outputs := make(map[string][]int, len(pending))
	for j := 1; j <= 3; j++ {
		rows, err := readLogitJSONL(filepath.Join(dir, fmt.Sprintf("%s%d.jsonl", prefix, j)))
		if err != nil {
			return nil, err
		}
		if len(rows) != len(pending) {
			return nil, fmt.Errorf("posteriors %s%d len %d != %d", prefix, j, len(rows), len(pending))
		}
		var current []rolloutItem
		for i, item := range pending {
			outputs[item.Key] = append(outputs[item.Key], topFloat3(rows[i].Z))
			if len(item.Choices) > 1 {
				current = append(current, rolloutItem{Key: item.Key, Choices: item.Choices[1:]})
			}
		}
		pending = current
	}
	if len(pending) != 0 {
		return nil, errors.New("posteriors ended with pending items")
	}
	return outputs, nil
}

func blockInterval(values []float64) ([2]budget.PyFloat, error) {
	if len(values) != 16 {
		return [2]budget.PyFloat{}, fmt.Errorf("expected 16 block values, got %d", len(values))
	}
	r := budget.NewPyRandomInt(23563)
	boot := make([]float64, 10000)
	for i := 0; i < 10000; i++ {
		sum := 0.0
		for k := 0; k < 16; k++ {
			sum += values[r.ChoiceIndex(16)]
		}
		boot[i] = sum / 16.0
	}
	sort.Float64s(boot)
	return [2]budget.PyFloat{
		budget.PyRound(100.0*boot[249], 2),
		budget.PyRound(100.0*boot[9749], 2),
	}, nil
}

type scoredRow struct {
	B          int
	Start      int
	Choices    []int
	Target     int
	Lookup     int
	Controller int
	Event      int
	Sequence   int
	Arrow      int
	Bare       int
	Full       int
	Reverse    int
	Omit       []int
	Trail      []int
	Arrows     []int
	Visible    []int
}

func (r scoredRow) methodVal(name string) int {
	switch name {
	case "bare":
		return r.Bare
	case "full":
		return r.Full
	case "reverse":
		return r.Reverse
	case "sequence":
		return r.Sequence
	case "arrow":
		return r.Arrow
	case "controller":
		return r.Controller
	case "lookup":
		return r.Lookup
	default:
		if len(name) == 5 && name[:4] == "omit" {
			idx := int(name[4] - '0')
			return r.Omit[idx]
		}
		panic("unknown method " + name)
	}
}

type readoutDesc struct {
	Correct      int               `json:"correct"`
	ByBlock      []any             `json:"byBlock"`
	Block95      [2]budget.PyFloat `json:"block95"`
	StoredMatch  int               `json:"storedMatch"`
	EventCorrect int               `json:"eventCorrect"`
}

func describeReadout(rows []scoredRow, name string) (readoutDesc, error) {
	correct := 0
	storedMatch := 0
	eventCorrect := 0
	blockWins := make([]int, 16)
	blockCounts := make([]int, 16)
	for _, r := range rows {
		g := r.methodVal(name)
		if g == r.Target {
			correct++
			blockWins[r.B]++
		}
		blockCounts[r.B]++
		if g == r.Lookup {
			storedMatch++
		}
		if g == r.Event {
			eventCorrect++
		}
	}
	blocks := make([]float64, 16)
	byBlock := make([]any, 16)
	for b := 0; b < 16; b++ {
		m := float64(blockWins[b]) / float64(blockCounts[b])
		blocks[b] = m
		if blockWins[b] == 0 {
			byBlock[b] = 0
		} else if blockWins[b] == blockCounts[b] {
			byBlock[b] = 1
		} else {
			byBlock[b] = budget.PyRound(m, 6)
		}
	}
	iv, err := blockInterval(blocks)
	if err != nil {
		return readoutDesc{}, err
	}
	return readoutDesc{
		Correct:      correct,
		ByBlock:      byBlock,
		Block95:      iv,
		StoredMatch:  storedMatch,
		EventCorrect: eventCorrect,
	}, nil
}

type cycleStat struct {
	Groups       int `json:"groups"`
	AllCorrect   int `json:"allCorrect"`
	AllDifferent int `json:"allDifferent"`
}

func computeCycles(rows []scoredRow, stage int, method string) (cycleStat, error) {
	type pair struct{ a, b int }
	groups := map[string][]pair{}
	for _, r := range rows {
		var key bytes.Buffer
		fmt.Fprintf(&key, "%d:%d", r.B, r.Start)
		for j, v := range r.Choices {
			if j != stage {
				fmt.Fprintf(&key, ":%d", v)
			}
		}
		groups[key.String()] = append(groups[key.String()], pair{r.methodVal(method), r.Target})
	}
	allCorrect := 0
	allDiff := 0
	for _, g := range groups {
		if len(g) != 3 {
			return cycleStat{}, fmt.Errorf("expected cycle group len 3, got %d", len(g))
		}
		ys := []int{g[0].b, g[1].b, g[2].b}
		sort.Ints(ys)
		if ys[0] != 0 || ys[1] != 1 || ys[2] != 2 {
			return cycleStat{}, errors.New("cycle targets not [0,1,2]")
		}
		if g[0].a == g[0].b && g[1].a == g[1].b && g[2].a == g[2].b {
			allCorrect++
		}
		if g[0].a != g[1].a && g[0].a != g[2].a && g[1].a != g[2].a {
			allDiff++
		}
	}
	return cycleStat{Groups: len(groups), AllCorrect: allCorrect, AllDifferent: allDiff}, nil
}

func slicesEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Score scores the sealed student outputs and writes trace.json and score.json in dir.
func Score(dir string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	var idxData indexDoc
	if raw, err := os.ReadFile(filepath.Join(dir, "index.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &idxData); err != nil {
		return err
	}
	var truth []int
	if raw, err := os.ReadFile(filepath.Join(dir, "truth.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &truth); err != nil {
		return err
	}
	var paths [][4]int
	if raw, err := os.ReadFile(filepath.Join(dir, "paths.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &paths); err != nil {
		return err
	}

	seq, err := Posteriors(dir, "step")
	if err != nil {
		return err
	}
	arrow, err := Posteriors(dir, "arrow")
	if err != nil {
		return err
	}
	student, err := readLogitJSONL(filepath.Join(dir, "student.jsonl"))
	if err != nil {
		return err
	}
	predicted := make(map[string]int, len(student))
	for _, r := range student {
		predicted[r.ID] = topFloat3(r.Z)
	}

	stored := make([]int, 432)
	ties := 0
	for stage := 0; stage < 3; stage++ {
		var bank stageBank
		raw, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("stage-%d.json", stage+1)))
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &bank); err != nil {
			return err
		}
		for b := 0; b < 16; b++ {
			for v := 0; v < 3; v++ {
				for i := 0; i < 3; i++ {
					votes := bank.Counts[9*b+3*v+i]
					if votes[0]+votes[1]+votes[2] != 8 {
						return errors.New("expected 8 votes per edge")
					}
					best := topInt3(votes)
					stored[edgeIndex(b, stage, v, i)] = best
					eq := 0
					for _, c := range votes {
						if c == votes[best] {
							eq++
						}
					}
					if eq > 1 {
						ties++
					}
				}
			}
		}
	}

	local := make([]int, len(idxData.Local))
	for i, key := range idxData.Local {
		local[i] = predicted[key]
	}

	hashFiles := []string{
		"teacher.in", "teacher.jsonl", "student.in", "student.jsonl",
		"step1.in", "step1.jsonl", "step2.in", "step2.jsonl", "step3.in", "step3.jsonl",
		"arrow1.in", "arrow1.jsonl", "arrow2.in", "arrow2.jsonl", "arrow3.in", "arrow3.jsonl",
		"index.json", "truth.json", "paths.json",
	}
	hashes := make(budget.OrderedObject, 0, len(hashFiles))
	for _, f := range hashFiles {
		h, err := sha256File(filepath.Join(dir, f))
		if err != nil {
			return err
		}
		hashes = append(hashes, budget.KV{Key: f, Val: h})
	}

	learned, oneStepRead, oneStepCorrect := 0, 0, 0
	for i := range stored {
		if stored[i] == truth[i] {
			learned++
		}
		if stored[i] == local[i] {
			oneStepRead++
		}
		if local[i] == truth[i] {
			oneStepCorrect++
		}
	}

	uniqueFull := map[string]bool{}
	for _, q := range idxData.Cases {
		uniqueFull[q.Full] = true
	}
	if len(seq) != len(uniqueFull) {
		return fmt.Errorf("seq len %d != unique full %d", len(seq), len(uniqueFull))
	}

	var trace [][5]int
	panels := make(budget.OrderedObject, 0, 2)
	for _, h := range []int{2, 3} {
		var rows []scoredRow
		redacted := map[string][3]int{}
		if len(idxData.Cases) != len(paths) {
			return errors.New("cases and paths length mismatch")
		}
		for idx, q := range idxData.Cases {
			if q.H != h {
				continue
			}
			p := paths[idx]
			goal, lookup, controller, event := p[0], p[1], p[2], p[3]
			evalPath := func(bank []int) []int {
				trail := make([]int, 0, h)
				x := q.Start
				for j, v := range q.Choices {
					x = bank[edgeIndex(q.B, 3-h+j, v, x)]
					trail = append(trail, x)
				}
				return trail
			}
			visible := evalPath(stored)
			truthTrail := evalPath(truth)
			localTrail := evalPath(local)
			if goal != truthTrail[h-1] || lookup != visible[h-1] || controller != localTrail[h-1] {
				return errors.New("independent route composition mismatch")
			}
			reported := seq[q.Full]
			arrows := arrow[q.Full]
			if len(reported) != h || len(arrows) != h {
				return errors.New("reported/arrows length mismatch")
			}
			omits := make([]int, len(q.Omit))
			for j, key := range q.Omit {
				omits[j] = predicted[key]
				c := redacted[key]
				c[goal]++
				redacted[key] = c
			}
			cb := redacted[q.Bare]
			cb[goal]++
			redacted[q.Bare] = cb

			row := scoredRow{
				B:          q.B,
				Start:      q.Start,
				Choices:    q.Choices,
				Target:     goal,
				Lookup:     lookup,
				Controller: controller,
				Event:      event,
				Sequence:   reported[h-1],
				Arrow:      arrows[h-1],
				Bare:       predicted[q.Bare],
				Full:       predicted[q.Full],
				Reverse:    predicted[q.Reverse],
				Omit:       omits,
				Trail:      reported,
				Arrows:     arrows,
				Visible:    visible,
			}
			trace = append(trace, [5]int{row.Full, row.Sequence, row.Arrow, row.Controller, row.Lookup})
			rows = append(rows, row)
		}
		expectedN := 16
		for k := 0; k < h+1; k++ {
			expectedN *= 3
		}
		if len(rows) != expectedN {
			return fmt.Errorf("hop %d rows len %d != %d", h, len(rows), expectedN)
		}
		for _, c := range redacted {
			if c[0] != c[1] || c[1] != c[2] {
				return errors.New("redacted prompt label balance violated")
			}
		}

		methods := []string{"bare"}
		for j := 0; j < h; j++ {
			methods = append(methods, "omit"+strconv.Itoa(j))
		}
		methods = append(methods, "full", "reverse", "sequence", "arrow", "controller", "lookup")

		readouts := make(budget.OrderedObject, 0, len(methods))
		for _, m := range methods {
			desc, err := describeReadout(rows, m)
			if err != nil {
				return err
			}
			readouts = append(readouts, budget.KV{Key: m, Val: desc})
		}

		var firstTok [3]int
		arrowsAllCorrect, allStatesCorrect := 0, 0
		arrowStateMatches := make([]int, h)
		stateMatches := make([]int, h)
		for _, r := range rows {
			firstTok[r.Full]++
			if slicesEqual(r.Arrows, r.Visible) {
				arrowsAllCorrect++
			}
			if slicesEqual(r.Trail, r.Visible) {
				allStatesCorrect++
			}
			for j := 0; j < h; j++ {
				if r.Arrows[j] == r.Visible[j] {
					arrowStateMatches[j]++
				}
				if r.Trail[j] == r.Visible[j] {
					stateMatches[j]++
				}
			}
		}

		cycleMethods := []string{"full", "sequence", "arrow", "controller", "lookup"}
		cyclesObj := make(budget.OrderedObject, 0, len(cycleMethods))
		for _, m := range cycleMethods {
			list := make([]cycleStat, h)
			for j := 0; j < h; j++ {
				st, err := computeCycles(rows, j, m)
				if err != nil {
					return err
				}
				list[j] = st
			}
			cyclesObj = append(cyclesObj, budget.KV{Key: m, Val: list})
		}

		panel := budget.OrderedObject{
			{Key: "n", Val: len(rows)},
			{Key: "firstTokenCounts", Val: firstTok},
			{Key: "readouts", Val: readouts},
			{Key: "arrowsAllCorrect", Val: arrowsAllCorrect},
			{Key: "arrowStateMatches", Val: arrowStateMatches},
			{Key: "allStatesCorrect", Val: allStatesCorrect},
			{Key: "stateMatches", Val: stateMatches},
			{Key: "cycles", Val: cyclesObj},
		}
		panels = append(panels, budget.KV{Key: strconv.Itoa(h), Val: panel})
		fmt.Fprintf(stdout, "%d hops %d scored\n", h, len(rows))
	}

	out := budget.OrderedObject{
		{Key: "hashes", Val: hashes},
		{Key: "nEdges", Val: len(stored)},
		{Key: "ties", Val: ties},
		{Key: "learned", Val: learned},
		{Key: "oneStepRead", Val: oneStepRead},
		{Key: "oneStepCorrect", Val: oneStepCorrect},
		{Key: "uniqueStudentPrompts", Val: len(predicted)},
		{Key: "panels", Val: panels},
	}

	// Write trace.json matching Python json.dumps(trace) (compact arrays with ", " separators).
	var traceBuf bytes.Buffer
	traceBuf.WriteByte('[')
	for i, row := range trace {
		if i > 0 {
			traceBuf.WriteString(", ")
		}
		fmt.Fprintf(&traceBuf, "[%d, %d, %d, %d, %d]", row[0], row[1], row[2], row[3], row[4])
	}
	traceBuf.WriteByte(']')
	if err := os.WriteFile(filepath.Join(dir, "trace.json"), traceBuf.Bytes(), 0o644); err != nil {
		return err
	}

	scoreBytes, err := marshalIndentNoEscape(out)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "score.json"), scoreBytes, 0o644)
}
