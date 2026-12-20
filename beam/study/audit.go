// Package beam replays the priority-ordered beam search and independently scores summary.json.
package study

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/WillBeebe/memoria/beam/internal/policy"
	retrieve "github.com/WillBeebe/memoria/retrieve/study"
)

const scale = 1_000_000

var penalty = int64(math.Round(math.Log(49.0) * scale))

func parseMode(name string) policy.BeamMode {
	switch name {
	case "greedy":
		return policy.BeamModeModeGreedy
	case "blank":
		return policy.BeamModeModeBlank
	case "fixed":
		return policy.BeamModeModeFixed
	case "three":
		return policy.BeamModeModeThree
	case "six":
		return policy.BeamModeModeSix
	case "twelve":
		return policy.BeamModeModeTwelve
	case "shuffled":
		return policy.BeamModeModeShuffled
	case "lateFixed":
		return policy.BeamModeModeLateFixed
	case "lateReopen":
		return policy.BeamModeModeLateReopen
	default:
		return policy.BeamModeModeUnknown
	}
}

func modeWidth(m policy.BeamMode) (int, error) {
	w, err := policy.SelectBeamWidth(m)
	if err != nil {
		return 0, err
	}
	switch w {
	case policy.BeamWidthWidth1:
		return 1, nil
	case policy.BeamWidthWidth3:
		return 3, nil
	case policy.BeamWidthWidth6:
		return 6, nil
	case policy.BeamWidthWidth12:
		return 12, nil
	default:
		return 0, errors.New("unsupported beam mode")
	}
}

func modeLimit(m policy.BeamMode) (int, error) {
	lim, err := policy.SelectStepLimit(m)
	if err != nil {
		return 0, err
	}
	if lim == policy.StepLimitLimitThree {
		return 3, nil
	}
	return 6, nil
}

func modeHintsShown(m policy.BeamMode, step int) (int, error) {
	r, err := policy.HintsShown(m, step < 2, step == 2)
	if err != nil {
		return 0, err
	}
	switch r {
	case policy.HintRevealRevealNone:
		return 0, nil
	case policy.HintRevealRevealOne:
		return 1, nil
	default:
		return 3, nil
	}
}

type minstdRNG struct {
	seed int64
}

func (r *minstdRNG) next() float64 {
	r.seed = (16807 * r.seed) % 2147483647
	return float64(r.seed) / 2147483647.0
}

type graphRef struct {
	Relation    string     `json:"relation"`
	Description [][]string `json:"description"`
}

type graphCard struct {
	Lane int        `json:"lane"`
	Refs []graphRef `json:"refs"`
}

type indexDoc struct {
	Graph []graphCard `json:"graph"`
	Axes  [][]string  `json:"axes"`
}

type queryDoc struct {
	Description [][]string `json:"description"`
	Goal        string     `json:"goal"`
	Hints       []int      `json:"hints"`
}

type waveDoc struct {
	Opened [][]int `json:"opened"`
	Leader []int   `json:"leader"`
}

type altDoc struct {
	Path  []int   `json:"path"`
	Score float64 `json:"score"`
}

type searchRow struct {
	Waves        []waveDoc `json:"waves"`
	Path         []int     `json:"path"`
	Reads        int       `json:"reads"`
	Alternatives []altDoc  `json:"alternatives"`
	Unresolved   bool      `json:"unresolved"`
	Margin       float64   `json:"margin"`
	Score        float64   `json:"score"`
}

func loadJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func intSlicesEqual(a, b []int) bool {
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

func stringSlices2DEqual(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				return false
			}
		}
	}
	return true
}

type rankedChoice struct {
	cost int64
	idx  int
}

func validateFixtures(dir string) ([]graphCard, []queryDoc, [][]int, func([3]string) []rankedChoice, int, []retrieve.Card, error) {
	var lib retrieve.LibraryDoc
	if err := loadJSON(filepath.Join(dir, "..", "retrieve", "library.json"), &lib); err != nil {
		return nil, nil, nil, nil, 0, nil, err
	}
	cards := lib.Cards

	var idx indexDoc
	if err := loadJSON(filepath.Join(dir, "index.json"), &idx); err != nil {
		return nil, nil, nil, nil, 0, nil, err
	}
	graph := idx.Graph
	axes := idx.Axes
	if len(graph) != 4096 || len(axes) != 3 {
		return nil, nil, nil, nil, 0, nil, errors.New("unexpected graph/axes dimensions")
	}
	axisIndex := [3]map[string]int{{}, {}, {}}
	for d := 0; d < 3; d++ {
		if len(axes[d]) != 16 {
			return nil, nil, nil, nil, 0, nil, errors.New("expected 16 words per axis")
		}
		for k, w := range axes[d] {
			axisIndex[d][w] = k
		}
		if len(axisIndex[d]) != 16 {
			return nil, nil, nil, nil, 0, nil, errors.New("duplicate axis word")
		}
	}
	for d, j := range [3]int{0, 1, 17} {
		for _, entry := range lib.Menus[j] {
			if axes[d][entry.Index] != entry.Word {
				return nil, nil, nil, nil, 0, nil, errors.New("axis disagrees with library menu")
			}
		}
	}
	address := func(names []string) int {
		return axisIndex[0][names[0]]*256 + axisIndex[1][names[1]]*16 + axisIndex[2][names[2]]
	}

	revised := map[string]string{}
	if err := loadJSON(filepath.Join(dir, "..", "..", "retrieve", "paraphrase.json"), &revised); err != nil {
		return nil, nil, nil, nil, 0, nil, err
	}

	laneRNG := &minstdRNG{seed: 1480261}
	incoming := map[int][][]string{}
	for i, card := range graph {
		if card.Lane != int(laneRNG.next()*8) {
			return nil, nil, nil, nil, 0, nil, fmt.Errorf("card %d lane mismatch", i)
		}
		if len(card.Refs) != len(cards[i].Refs) {
			return nil, nil, nil, nil, 0, nil, errors.New("card refs len mismatch")
		}
		for rIdx, a := range card.Refs {
			b := cards[i].Refs[rIdx]
			altClues := make([]string, len(b.Names))
			for k, w := range b.Names {
				altClues[k] = revised[w]
			}
			wantDesc := [][]string{b.Clues, altClues}
			if a.Relation != b.Relation || !stringSlices2DEqual(a.Description, wantDesc) {
				return nil, nil, nil, nil, 0, nil, fmt.Errorf("card %d ref %d mismatch", i, rIdx)
			}
			incoming[address(b.Names)] = a.Description
		}
	}
	if len(incoming) != 4096 {
		return nil, nil, nil, nil, 0, nil, errors.New("expected 4096 incoming descriptions")
	}

	oldCards := map[int]bool{}
	for _, suffix := range []string{"targets", "extra-targets", "fresh-targets", "last-targets"} {
		var ts [][]int
		if err := loadJSON(filepath.Join(dir, "..", "retrieve", suffix+".json"), &ts); err != nil {
			return nil, nil, nil, nil, 0, nil, err
		}
		for _, p := range ts {
			for _, v := range p {
				oldCards[v] = true
			}
		}
	}
	var targets [][]int
	if err := loadJSON(filepath.Join(dir, "targets.json"), &targets); err != nil {
		return nil, nil, nil, nil, 0, nil, err
	}
	current := map[int]bool{}
	for _, t := range targets {
		for _, k := range t {
			if oldCards[k] {
				return nil, nil, nil, nil, 0, nil, errors.New("beam targets overlap retrieve targets")
			}
			current[k] = true
		}
	}
	if len(current) != 320 {
		return nil, nil, nil, nil, 0, nil, fmt.Errorf("expected 320 unique beam targets, got %d", len(current))
	}

	var queries []queryDoc
	if err := loadJSON(filepath.Join(dir, "queries.json"), &queries); err != nil {
		return nil, nil, nil, nil, 0, nil, err
	}
	if len(queries) != 128 || len(targets) != 128 {
		return nil, nil, nil, nil, 0, nil, errors.New("expected 128 queries and targets")
	}
	var baseReqs []retrieve.RequestItem
	if err := loadJSON(filepath.Join(dir, "..", "retrieve", "requests.json"), &baseReqs); err != nil {
		return nil, nil, nil, nil, 0, nil, err
	}

	noiseRNG := &minstdRNG{seed: 1073337}
	laneErrors := 0
	for i, q := range queries {
		t := targets[i]
		if i%2 == 1 {
			uniq := map[int]bool{}
			for _, x := range t {
				uniq[x] = true
			}
			for _, x := range targets[i-1] {
				uniq[x] = true
			}
			if t[0] != targets[i-1][0] || len(uniq) != 5 {
				return nil, nil, nil, nil, 0, nil, errors.New("paired beam targets invalid")
			}
		}
		if !stringSlices2DEqual(q.Description, incoming[t[0]]) || q.Goal != baseReqs[i%2].Goal {
			return nil, nil, nil, nil, 0, nil, fmt.Errorf("query %d description/goal mismatch", i)
		}
		for kIdx := 0; kIdx < len(t)-1; kIdx++ {
			k, j := t[kIdx], t[kIdx+1]
			prefix := "received"
			if i%2 == 1 {
				prefix = "sent"
			}
			var found *retrieve.CardRef
			for rIdx := range cards[k].Refs {
				r := &cards[k].Refs[rIdx]
				if strings.HasPrefix(r.Relation, prefix) {
					found = r
				}
			}
			if found == nil || address(found.Names) != j {
				return nil, nil, nil, nil, 0, nil, errors.New("target edge mismatch")
			}
		}
		if len(q.Hints) != len(t) {
			return nil, nil, nil, nil, 0, nil, errors.New("hints length mismatch")
		}
		for idxPos, k := range t {
			offset := 0
			if int(noiseRNG.next()*8) == 0 {
				offset = 1 + int(noiseRNG.next()*7)
			}
			if (graph[k].Lane+offset)%8 != q.Hints[idxPos] {
				return nil, nil, nil, nil, 0, nil, fmt.Errorf("hint mismatch at query %d pos %d", i, idxPos)
			}
			if offset != 0 {
				laneErrors++
			}
		}
	}

	rawScores, err := os.ReadFile(filepath.Join(dir, "..", "..", "beam", "results", "scores.jsonl"))
	if err != nil {
		return nil, nil, nil, nil, 0, nil, err
	}
	logits := map[string][]float64{}
	for _, line := range strings.Split(string(rawScores), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var pair [2]json.RawMessage
		if err := json.Unmarshal([]byte(line), &pair); err != nil {
			return nil, nil, nil, nil, 0, nil, err
		}
		var key string
		var vals []float64
		if err := json.Unmarshal(pair[0], &key); err != nil {
			return nil, nil, nil, nil, 0, nil, err
		}
		if err := json.Unmarshal(pair[1], &vals); err != nil {
			return nil, nil, nil, nil, 0, nil, err
		}
		logits[key] = vals
	}
	if len(logits) != 96 {
		return nil, nil, nil, nil, 0, nil, errors.New("expected 96 score logits")
	}

	sortedAxes := make([][]string, 3)
	for d := 0; d < 3; d++ {
		cp := append([]string(nil), axes[d]...)
		sort.Strings(cp)
		sortedAxes[d] = cp
	}
	matchesAnySortedAxis := func(ws []string) bool {
		for d := 0; d < 3; d++ {
			if len(ws) != len(sortedAxes[d]) {
				continue
			}
			eq := true
			for k := range ws {
				if ws[k] != sortedAxes[d][k] {
					eq = false
					break
				}
			}
			if eq {
				return true
			}
		}
		return false
	}

	rawFieldsIn, err := os.ReadFile(filepath.Join(dir, "fields.in"))
	if err != nil {
		return nil, nil, nil, nil, 0, nil, err
	}
	tables := map[string]map[string]int64{}
	for _, line := range strings.Split(string(rawFieldsIn), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var triple [3]json.RawMessage
		if err := json.Unmarshal([]byte(line), &triple); err != nil {
			return nil, nil, nil, nil, 0, nil, err
		}
		var h, prompt string
		var words []string
		if err := json.Unmarshal(triple[0], &h); err != nil {
			return nil, nil, nil, nil, 0, nil, err
		}
		if err := json.Unmarshal(triple[1], &prompt); err != nil {
			return nil, nil, nil, nil, 0, nil, err
		}
		if err := json.Unmarshal(triple[2], &words); err != nil {
			return nil, nil, nil, nil, 0, nil, err
		}
		zs := logits[h]
		if retrieve.Digest([]byte(prompt)) != h || len(words) != 16 || len(zs) != 16 || !matchesAnySortedAxis(words) {
			return nil, nil, nil, nil, 0, nil, errors.New("fields.in validation failed")
		}
		sumExp := 0.0
		for _, x := range zs {
			if math.IsNaN(x) || math.IsInf(x, 0) || x > 0 {
				return nil, nil, nil, nil, 0, nil, errors.New("invalid score logit")
			}
			sumExp += math.Exp(x)
		}
		denom := math.Log(sumExp)
		_, afterDesc, ok := strings.Cut(prompt, "Description: ")
		if !ok {
			return nil, nil, nil, nil, 0, nil, errors.New("missing Description in prompt")
		}
		clue, _, _ := strings.Cut(afterDesc, "<|im_end|>")
		tbl := make(map[string]int64, 16)
		for k, w := range words {
			tbl[w] = int64(math.Floor((zs[k]-denom)*scale + 0.5))
		}
		tables[clue] = tbl
	}
	if len(tables) != 96 {
		return nil, nil, nil, nil, 0, nil, errors.New("expected 96 tables")
	}

	rankCache := map[[3]string][]rankedChoice{}
	rank := func(key [3]string) []rankedChoice {
		if cached, ok := rankCache[key]; ok {
			return cached
		}
		choices := []rankedChoice{{cost: 0, idx: 0}}
		for d := 0; d < 3; d++ {
			clue := key[d]
			tbl := tables[clue]
			next := make([]rankedChoice, 0, len(choices)*16)
			for _, ch := range choices {
				for k, name := range axes[d] {
					next = append(next, rankedChoice{cost: ch.cost - tbl[name], idx: 16*ch.idx + k})
				}
			}
			sort.Slice(next, func(a, b int) bool {
				if next[a].cost != next[b].cost {
					return next[a].cost < next[b].cost
				}
				return next[a].idx < next[b].idx
			})
			if len(next) > 24 {
				next = next[:24]
			}
			choices = next
		}
		rankCache[key] = choices
		return choices
	}
	return graph, queries, targets, rank, laneErrors, cards, nil
}

type agendaItem struct {
	path []int
	cost int64
}

type finalItem struct {
	cost int64
	seq  int
	path []int
}

func replay(result searchRow, modeName string, i, language int, graph []graphCard, queries []queryDoc, rank func([3]string) []rankedChoice) error {
	mode := parseMode(modeName)
	width, err := modeWidth(mode)
	if err != nil {
		return err
	}
	limit, err := modeLimit(mode)
	if err != nil {
		return err
	}
	q := queries[i]
	hints := q.Hints
	if mode == policy.BeamModeModeShuffled {
		hints = queries[(i+2)%128].Hints
	} else if mode == policy.BeamModeModeBlank {
		hints = nil
	}

	agenda := map[int]agendaItem{}
	var finals []finalItem
	serial := 0
	push := func(prefix []int, cost int64, key []string) {
		rk := [3]string{key[0], key[1], key[2]}
		for _, ch := range rank(rk) {
			p := make([]int, len(prefix)+1)
			copy(p, prefix)
			p[len(prefix)] = ch.idx
			agenda[serial] = agendaItem{path: p, cost: cost + ch.cost}
			serial++
		}
	}
	debt := func(path []int, n int) int64 {
		m := len(path)
		if n < m {
			m = n
		}
		if len(hints) < m {
			m = len(hints)
		}
		var mismatches int64
		for k := 0; k < m; k++ {
			if graph[path[k]].Lane != hints[k] {
				mismatches++
			}
		}
		return penalty * mismatches
	}

	push(nil, 0, q.Description[language])
	var waves []waveDoc
	for step := 0; step < limit; step++ {
		shown, err := modeHintsShown(mode, step)
		if err != nil {
			return err
		}
		type orderItem struct {
			cost int64
			seq  int
		}
		var order []orderItem
		for seq, item := range agenda {
			if step >= 3 || len(item.path) == step+1 {
				order = append(order, orderItem{cost: item.cost + debt(item.path[:len(item.path)-1], shown), seq: seq})
			}
		}
		sort.Slice(order, func(a, b int) bool {
			if order[a].cost != order[b].cost {
				return order[a].cost < order[b].cost
			}
			return order[a].seq < order[b].seq
		})
		take := width
		if len(order) < take {
			take = len(order)
		}
		var batch []int
		for _, o := range order[:take] {
			if len(finals) == 0 || o.cost <= finals[0].cost {
				batch = append(batch, o.seq)
			}
		}
		if len(batch) == 0 {
			break
		}
		opened := make([][]int, 0, len(batch))
		for _, seq := range batch {
			item := agenda[seq]
			delete(agenda, seq)
			opened = append(opened, item.path)
			if len(item.path) == 3 {
				finals = append(finals, finalItem{cost: item.cost + debt(item.path, 3), seq: seq, path: item.path})
			} else {
				refs := graph[item.path[len(item.path)-1]].Refs
				prefix := "received"
				if i%2 == 1 {
					prefix = "sent"
				}
				var ref *graphRef
				for rIdx := range refs {
					if strings.HasPrefix(refs[rIdx].Relation, prefix) {
						ref = &refs[rIdx]
					}
				}
				if ref == nil {
					return errors.New("missing directional ref during replay")
				}
				push(item.path, item.cost, ref.Description[language])
			}
		}
		sort.Slice(finals, func(a, b int) bool {
			if finals[a].cost != finals[b].cost {
				return finals[a].cost < finals[b].cost
			}
			return finals[a].seq < finals[b].seq
		})
		var leader []int
		if len(finals) > 0 {
			leader = finals[0].path
		}
		waves = append(waves, waveDoc{Opened: opened, Leader: leader})
	}

	if len(waves) != len(result.Waves) || len(finals) == 0 || !intSlicesEqual(finals[0].path, result.Path) {
		return fmt.Errorf("replay %s[%d] waves/path mismatch", modeName, i)
	}
	totalReads := 0
	for wIdx, w := range waves {
		totalReads += len(w.Opened)
		rw := result.Waves[wIdx]
		if !intSlicesEqual(w.Leader, rw.Leader) || len(w.Opened) != len(rw.Opened) {
			return fmt.Errorf("replay %s[%d] wave %d mismatch", modeName, i, wIdx)
		}
		for oIdx := range w.Opened {
			if !intSlicesEqual(w.Opened[oIdx], rw.Opened[oIdx]) {
				return fmt.Errorf("replay %s[%d] wave %d opened %d mismatch", modeName, i, wIdx, oIdx)
			}
		}
	}
	if totalReads != result.Reads || len(finals) != len(result.Alternatives) {
		return fmt.Errorf("replay %s[%d] reads/alternatives mismatch", modeName, i)
	}
	for fIdx, f := range finals {
		alt := result.Alternatives[fIdx]
		if !intSlicesEqual(f.path, alt.Path) || math.Abs(-float64(f.cost)/scale-alt.Score) > 1e-12 {
			return fmt.Errorf("replay %s[%d] alt %d mismatch", modeName, i, fIdx)
		}
	}
	remaining := int64(math.MaxInt64)
	for _, item := range agenda {
		c := item.cost + debt(item.path[:len(item.path)-1], 3)
		if c < remaining {
			remaining = c
		}
	}
	if result.Unresolved != (remaining <= finals[0].cost) {
		return fmt.Errorf("replay %s[%d] unresolved mismatch", modeName, i)
	}
	minOther := remaining
	for _, f := range finals[1:] {
		if f.cost < minOther {
			minOther = f.cost
		}
	}
	gap := minOther - finals[0].cost
	if math.Abs(float64(gap)/scale-result.Margin) > 1e-12 || math.Abs(-float64(finals[0].cost)/scale-result.Score) > 1e-12 {
		return fmt.Errorf("replay %s[%d] margin/score mismatch", modeName, i)
	}
	return nil
}

// Audit runs the full independent beam replay and writes summary.json in dir.
func Audit(dir string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	graph, queries, targets, rank, laneErrors, cards, err := validateFixtures(dir)
	if err != nil {
		return err
	}
	search := map[string]map[string][]searchRow{}
	if err := loadJSON(filepath.Join(dir, "search.json"), &search); err != nil {
		return err
	}
	var maps [][]int
	if err := loadJSON(filepath.Join(dir, "beam-maps.json"), &maps); err != nil {
		return err
	}
	var answers retrieve.AnswersDoc
	if err := loadJSON(filepath.Join(dir, "beam-final.json"), &answers); err != nil {
		return err
	}
	if len(maps) != 1152 || len(answers.States) != 3456 {
		return errors.New("unexpected beam-maps/beam-final sizes")
	}
	log, err := retrieve.OpenLog(dir, "arrows", answers.Run)
	if err != nil {
		return err
	}

	summary := map[string]any{
		"laneErrors": laneErrors,
		"reason":     answers.Run,
	}

	scoreStates := func(paths [][]int, b int) (map[string]int, error) {
		c := map[string]int{
			"endpoint":      0,
			"followsOpened": 0,
			"joint":         0,
		}
		for i, p := range paths {
			j := 128*b + i
			turns := []int{cards[p[0]].Turn, cards[p[1]].Turn, cards[p[2]].Turn}
			if !intSlicesEqual(turns, maps[j]) {
				return nil, fmt.Errorf("beam-maps[%d] mismatch", j)
			}
			traces, err := retrieve.ReadArrow(i, j, turns, answers, log)
			if err != nil {
				return nil, err
			}
			targetTurns := []int{cards[targets[i][0]].Turn, cards[targets[i][1]].Turn, cards[targets[i][2]].Turn}
			hitPath := intSlicesEqual(p, targets[i])
			for _, tr := range traces {
				tgt := retrieve.Trace(targetTurns, tr.Start)
				if tr.Steps[len(tr.Steps)-1] == tgt[len(tgt)-1] {
					c["endpoint"]++
				}
				if intSlicesEqual(tr.Steps, retrieve.Trace(turns, tr.Start)) {
					c["followsOpened"]++
				}
				if hitPath && intSlicesEqual(tr.Steps, tgt) {
					c["joint"]++
				}
			}
		}
		return c, nil
	}

	expectedModes := []string{"greedy", "blank", "fixed", "three", "six", "twelve", "shuffled", "lateFixed", "lateReopen"}
	stateMethods := map[string]int{"greedy": 0, "blank": 1, "fixed": 2, "twelve": 3}

	for d, name := range []string{"original", "reworded"} {
		group := search[name]
		if len(group) != len(expectedModes) {
			return fmt.Errorf("unexpected mode count for %s", name)
		}
		groupOut := map[string]any{}
		for _, mode := range expectedModes {
			rows, ok := group[mode]
			if !ok || len(rows) != 128 {
				return fmt.Errorf("missing or invalid rows for %s/%s", name, mode)
			}
			c := map[string]int{
				"coverage":    0,
				"reads":       0,
				"unresolved":  0,
				"gapAbove2":   0,
				"rightAbove2": 0,
				"reopened":    0,
				"replaced":    0,
				"reopenHelp":  0,
				"reopenHarm":  0,
				"rescued":     0,
				"harmed":      0,
			}
			exact := make([]bool, 128)
			for i, item := range rows {
				t := targets[i]
				if err := replay(item, mode, i, d, graph, queries, rank); err != nil {
					return err
				}
				hit := intSlicesEqual(item.Path, t)
				exact[i] = hit
				for _, alt := range item.Alternatives {
					if intSlicesEqual(alt.Path, t) {
						c["coverage"]++
						break
					}
				}
				c["reads"] += item.Reads
				if item.Unresolved {
					c["unresolved"]++
				}
				if item.Margin >= 2 {
					c["gapAbove2"]++
					if hit {
						c["rightAbove2"]++
					}
				}
				if len(item.Waves) > 3 {
					c["reopened"]++
				}
				oldLeader := item.Waves[2].Leader
				if !intSlicesEqual(oldLeader, item.Path) {
					c["replaced"]++
				}
				reopenOut, err := policy.ClassifyReopen(hit, intSlicesEqual(oldLeader, t))
				if err != nil {
					return err
				}
				if reopenOut == policy.ReopenOutcomeReopenHelp {
					c["reopenHelp"]++
				} else if reopenOut == policy.ReopenOutcomeReopenHarm {
					c["reopenHarm"]++
				}
				baseline := intSlicesEqual(group["greedy"][i].Path, t)
				rescueOut, err := policy.ClassifyRescue(hit, baseline)
				if err != nil {
					return err
				}
				if rescueOut == policy.RescueOutcomeOutcomeRescued {
					c["rescued"]++
				} else if rescueOut == policy.RescueOutcomeOutcomeHarmed {
					c["harmed"]++
				}
			}
			exactSum, pairsSum := 0, 0
			for i := 0; i < 128; i++ {
				if exact[i] {
					exactSum++
				}
				if i%2 == 0 && exact[i] && exact[i+1] {
					pairsSum++
				}
			}
			c["exact"] = exactSum
			c["pairs"] = pairsSum
			if mIdx, ok := stateMethods[mode]; ok {
				paths := make([][]int, len(rows))
				for i, r := range rows {
					paths[i] = r.Path
				}
				st, err := scoreStates(paths, 4*d+mIdx)
				if err != nil {
					return err
				}
				for k, v := range st {
					c[k] = v
				}
			}
			groupOut[mode] = c
			fmt.Fprintf(stdout, "%s %s %d exact, %d covered, %d recovered after rollback\n",
				name, mode, c["exact"], c["coverage"], c["reopenHelp"])
		}
		summary[name] = groupOut
	}

	oracleStats, err := scoreStates(targets, 8)
	if err != nil {
		return err
	}
	summary["oracle"] = oracleStats
	if err := log.Check(); err != nil {
		return err
	}

	hashFiles := []string{
		"queries.json", "index.json", "targets.json", "fields.in",
		"../../beam/results/scores.jsonl", "search.json", "beam-maps.json", "beam-final.json",
	}
	hashes := map[string]string{}
	for _, f := range hashFiles {
		raw, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return err
		}
		hashes[f] = retrieve.Digest(raw)
	}
	summary["hashes"] = hashes

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(summary); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "summary.json"), buf.Bytes(), 0o644)
}
