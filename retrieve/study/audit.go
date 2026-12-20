// Package retrieve independently reconstructs directory choices, directed paths, arrow traces,
// greedy written queries, and single-field paraphrases for the Memoria retrieval studies.
package study

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/WillBeebe/memoria/retrieve/internal/policy"
)

// Digest returns the lowercase hex SHA-256 of raw bytes.
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Chat wraps a question in the exact Qwen chat template used by the retrieval studies.
func Chat(question string) string {
	return "<|im_start|>user\n" + question + "<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n"
}

// Options formats choice lines with A., B., C., ... prefixes.
func Options(lines []string) string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = fmt.Sprintf("%c. %s", byte('A'+i), line)
	}
	return strings.Join(out, "\n")
}

// RunMeta mirrors the logged run metadata block in paths.json / answers.json / written.json.
type RunMeta struct {
	Calls  int    `json:"calls"`
	Hash   string `json:"hash"`
	Tokens int    `json:"tokens"`
	Unique int    `json:"unique"`
}

// Log verifies and replays deterministic logit JSONL recordings.
type Log struct {
	Rows       map[string][]float64
	Used       map[string]int
	Calls      int
	HashOK     bool
	UniqueOK   bool
	TokensOK   bool
	TotalCalls int
}

// OpenLog loads and checks name.jsonl in dir against meta.
func OpenLog(dir, name string, meta RunMeta) (*Log, error) {
	raw, err := os.ReadFile(filepath.Join(dir, name+".jsonl"))
	if err != nil {
		return nil, err
	}
	l := &Log{
		Rows:   make(map[string][]float64),
		Used:   make(map[string]int),
		Calls:  meta.Calls,
		HashOK: Digest(raw) == meta.Hash,
	}
	tokens := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var tuple []json.RawMessage
		if err := json.Unmarshal([]byte(line), &tuple); err != nil {
			return nil, fmt.Errorf("parse %s.jsonl: %w", name, err)
		}
		if len(tuple) != 3 {
			return nil, fmt.Errorf("invalid row len %d in %s.jsonl", len(tuple), name)
		}
		var key string
		var n int
		var z []float64
		if err := json.Unmarshal(tuple[0], &key); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tuple[1], &n); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tuple[2], &z); err != nil {
			return nil, err
		}
		if _, dup := l.Rows[key]; dup {
			return nil, fmt.Errorf("duplicate key %s in %s.jsonl", key, name)
		}
		l.Rows[key] = z
		tokens += n
	}
	l.UniqueOK = len(l.Rows) == meta.Unique
	l.TokensOK = tokens == meta.Tokens
	v, err := policy.EvaluateLogAudit(l.HashOK, l.UniqueOK, l.TokensOK, true, true)
	if err != nil {
		return nil, err
	}
	if v.Tag() == policy.AuditVerdictTagAuditFail {
		reason, _ := v.AuditFailReason()
		return nil, fmt.Errorf("log %s open failed: %s", name, reason.String())
	}
	return l, nil
}

func marshalCompact(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}

func marshalSortedIndent(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func argmax(z []float64) int {
	best := 0
	for i := 1; i < len(z); i++ {
		if z[i] > z[best] {
			best = i
		}
	}
	return best
}

// Decision looks up the recorded argmax choice for (text, alphabet).
func (l *Log) Decision(text, alphabet string) (int, error) {
	raw, err := marshalCompact([2]string{text, alphabet})
	if err != nil {
		return 0, err
	}
	key := Digest(raw)
	z, ok := l.Rows[key]
	if !ok {
		return 0, fmt.Errorf("missing decision key %s", key)
	}
	if len(z) != len(alphabet) {
		return 0, fmt.Errorf("logit len %d != alphabet len %d", len(z), len(alphabet))
	}
	l.Used[key]++
	l.TotalCalls++
	return argmax(z), nil
}

// Check verifies every recorded row was consumed and total call count matches.
func (l *Log) Check() error {
	allUsed := len(l.Used) == len(l.Rows)
	if allUsed {
		for k := range l.Rows {
			if l.Used[k] == 0 {
				allUsed = false
				break
			}
		}
	}
	v, err := policy.EvaluateLogAudit(l.HashOK, l.UniqueOK, l.TokensOK, allUsed, l.TotalCalls == l.Calls)
	if err != nil {
		return err
	}
	if v.Tag() == policy.AuditVerdictTagAuditFail {
		reason, _ := v.AuditFailReason()
		return errors.New("log check failed: " + reason.String())
	}
	return nil
}

// CheckAllRowsUsed verifies every row was queried at least once (used when calls exceed one panel).
func (l *Log) CheckAllRowsUsed() error {
	allUsed := len(l.Used) == len(l.Rows)
	if allUsed {
		for k := range l.Rows {
			if l.Used[k] == 0 {
				allUsed = false
				break
			}
		}
	}
	v, err := policy.EvaluateLogAudit(l.HashOK, l.UniqueOK, l.TokensOK, allUsed, true)
	if err != nil {
		return err
	}
	if v.Tag() == policy.AuditVerdictTagAuditFail {
		reason, _ := v.AuditFailReason()
		return errors.New("log usage check failed: " + reason.String())
	}
	return nil
}

// Trace computes the 3-stage mod-3 trajectory from start through turns.
func Trace(turns []int, start int) []int {
	path := make([]int, len(turns))
	cur := start
	for i, t := range turns {
		cur = (cur + t) % 3
		path[i] = cur
	}
	return path
}

// AnswersDoc represents answers.json / final.json / beam-final.json.
type AnswersDoc struct {
	Run    RunMeta `json:"run"`
	States [][]int `json:"states"`
}

var perm3 = [6][3]int{
	{0, 1, 2},
	{0, 2, 1},
	{1, 0, 2},
	{1, 2, 0},
	{2, 0, 1},
	{2, 1, 0},
}

// ArrowTrace holds one starting symbol and its 3 model steps.
type ArrowTrace struct {
	Start int
	Steps []int
}

// ReadArrow reconstructs all 3 arrow reasoning prompts for (i, index, opened) and checks against answers.
func ReadArrow(i, index int, opened []int, answers AnswersDoc, reason *Log) ([]ArrowTrace, error) {
	symbols := [4]string{"123", "PQR", "XYZ", "ABC"}
	layout := (i*89 + 19) % 216
	lines := make([]string, len(opened))
	pow6 := 1
	for j, t := range opened {
		perm := perm3[(layout/pow6)%6]
		pow6 *= 6
		pairs := make([]string, 3)
		for idx, x := range perm {
			pairs[idx] = fmt.Sprintf("%c -> %c", symbols[j][x], symbols[j+1][(x+t)%3])
		}
		lines[j] = fmt.Sprintf("Stage %d: %s", j+1, strings.Join(pairs, ", "))
	}
	stageBlock := strings.Join(lines, "\n")
	out := make([]ArrowTrace, 0, 3)
	for start := 0; start < 3; start++ {
		x := string(symbols[0][start])
		text := Chat("Follow the maps in stage number order.\n"+stageBlock+
			fmt.Sprintf("\nStart at %s. Complete the route. Separate the symbols with arrows.", x)) + x + " -> "
		steps := make([]int, 0, 3)
		for _, alphabet := range symbols[1:] {
			v, err := reason.Decision(text, alphabet)
			if err != nil {
				return nil, err
			}
			steps = append(steps, v)
			text += string(alphabet[v]) + " -> "
		}
		if !intSlicesEqual(steps, answers.States[3*index+start]) {
			return nil, fmt.Errorf("arrow steps mismatch at index=%d start=%d", index, start)
		}
		out = append(out, ArrowTrace{Start: start, Steps: steps})
	}
	return out, nil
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

func loadJSON(dir, name string, dst any) error {
	raw, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

// CardRef represents a directed link from a library card.
type CardRef struct {
	Relation string   `json:"relation"`
	Names    []string `json:"names"`
	Clues    []string `json:"clues"`
}

// Card represents one of the 4,096 library archive cards.
type Card struct {
	Turn int       `json:"turn"`
	Refs []CardRef `json:"refs"`
}

// MenuEntry represents a [word, index] pair in library.menus.
type MenuEntry struct {
	Word  string
	Index int
}

func (m *MenuEntry) UnmarshalJSON(b []byte) error {
	var raw [2]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if err := json.Unmarshal(raw[0], &m.Word); err != nil {
		return err
	}
	return json.Unmarshal(raw[1], &m.Index)
}

// LibraryDoc represents library.json.
type LibraryDoc struct {
	Cards []Card        `json:"cards"`
	Menus [][]MenuEntry `json:"menus"`
}

// RequestItem represents one entry in requests.json / extra.json / fresh.json / last.json.
type RequestItem struct {
	Goal  string   `json:"goal"`
	Names []string `json:"names"`
	Clues []string `json:"clues"`
}

type pathTrace struct {
	Mode    string `json:"mode"`
	Actions []int  `json:"actions"`
	Path    []int  `json:"path"`
}

type pathsDoc struct {
	Run    RunMeta     `json:"run"`
	Traces []pathTrace `json:"traces"`
}

func reverseMenu(in []MenuEntry) []MenuEntry {
	out := make([]MenuEntry, len(in))
	for i := range in {
		out[i] = in[len(in)-1-i]
	}
	return out
}

func reverseRefs(in []CardRef) []CardRef {
	out := make([]CardRef, len(in))
	for i := range in {
		out[i] = in[len(in)-1-i]
	}
	return out
}

func directionOf(i int) policy.DirectionKind {
	if i%2 == 1 {
		return policy.DirectionKindDirDownstream
	}
	return policy.DirectionKindDirUpstream
}

// Audit runs the independent reconstruction and scoring for build/retrieve/score.json.
func Audit(dir string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	var lib LibraryDoc
	var queries []RequestItem
	var targets [][]int
	if err := loadJSON(dir, "library", &lib); err != nil {
		return err
	}
	if err := loadJSON(dir, "requests", &queries); err != nil {
		return err
	}
	if err := loadJSON(dir, "targets", &targets); err != nil {
		return err
	}
	cards, menus := lib.Cards, lib.Menus
	if len(cards) != 4096 || len(menus) != 273 || len(queries) != 128 || len(targets) != 128 {
		return errors.New("unexpected library/queries/targets dimensions")
	}

	axes := [3]int{0, 1, 17}
	vocab := [3]map[string]int{{}, {}, {}}
	for d, p := range axes {
		for _, entry := range menus[p] {
			vocab[d][entry.Word] = entry.Index
		}
	}
	for j, menu := range menus {
		d := 0
		if j >= 1 {
			d++
		}
		if j >= 17 {
			d++
		}
		if len(menu) != 16 {
			return fmt.Errorf("menu %d len %d != 16", j, len(menu))
		}
		seenIdx := make([]bool, 16)
		for _, entry := range menu {
			if entry.Index < 0 || entry.Index >= 16 || seenIdx[entry.Index] || vocab[d][entry.Word] != entry.Index {
				return fmt.Errorf("menu %d invalid entry %+v", j, entry)
			}
			seenIdx[entry.Index] = true
		}
	}

	address := func(names []string) int {
		return vocab[0][names[0]]*256 + vocab[1][names[1]]*16 + vocab[2][names[2]]
	}
	relations := [2]string{"received a shipment from", "sent a shipment to"}
	for _, card := range cards {
		if len(card.Refs) != 2 {
			return errors.New("card must have 2 refs")
		}
		r0, r1 := card.Refs[0].Relation, card.Refs[1].Relation
		if !((r0 == relations[0] && r1 == relations[1]) || (r0 == relations[1] && r1 == relations[0])) {
			return errors.New("card relations mismatch")
		}
	}

	codes := map[string]string{}
	checkClues := func(names, clues []string) error {
		if len(names) != len(clues) {
			return errors.New("names/clues length mismatch")
		}
		for i, word := range names {
			clue := clues[i]
			if prev, ok := codes[word]; ok && prev != clue {
				return fmt.Errorf("inconsistent clue for %s", word)
			}
			codes[word] = clue
			for _, tok := range strings.Fields(clue) {
				if tok == word {
					return fmt.Errorf("word %s appears in clue %q", word, clue)
				}
			}
		}
		return nil
	}
	for _, q := range queries {
		if err := checkClues(q.Names, q.Clues); err != nil {
			return err
		}
	}
	for _, c := range cards {
		for _, r := range c.Refs {
			if err := checkClues(r.Names, r.Clues); err != nil {
				return err
			}
		}
	}
	uniqClues := map[string]bool{}
	for _, v := range codes {
		uniqClues[v] = true
	}
	if len(codes) != 48 || len(uniqClues) != 48 {
		return errors.New("expected 48 unique word-clue pairs")
	}

	roots := map[int]bool{}
	for i, q := range queries {
		if strings.Contains(q.Goal, "downstream") != (i%2 == 1) {
			return fmt.Errorf("query %d goal direction mismatch", i)
		}
		expected := []int{address(q.Names)}
		for hop := 0; hop < 2; hop++ {
			refs := cards[expected[len(expected)-1]].Refs
			found := -1
			for _, r := range refs {
				match, err := policy.EvaluateDirectionMatch(directionOf(i), r.Relation == relations[0])
				if err != nil {
					return err
				}
				if match {
					found = address(r.Names)
					break
				}
			}
			if found < 0 {
				return errors.New("missing matching relation")
			}
			expected = append(expected, found)
		}
		if !intSlicesEqual(expected, targets[i]) {
			return fmt.Errorf("target %d mismatch", i)
		}
		if i%2 == 1 {
			if strings.Join(queries[i-1].Names, ",") != strings.Join(q.Names, ",") {
				return errors.New("paired query names mismatch")
			}
			uniq := map[int]bool{}
			for _, x := range targets[i-1] {
				uniq[x] = true
			}
			for _, x := range expected {
				uniq[x] = true
			}
			if len(uniq) != 5 {
				return errors.New("paired paths should cover 5 distinct cards")
			}
			roots[expected[0]] = true
		}
	}
	if len(roots) != 64 {
		return fmt.Errorf("expected 64 unique roots, got %d", len(roots))
	}

	var paths pathsDoc
	if err := loadJSON(dir, "paths", &paths); err != nil {
		return err
	}
	findLog, err := OpenLog(dir, "find", paths.Run)
	if err != nil {
		return err
	}
	if len(paths.Traces) != 384 {
		return fmt.Errorf("expected 384 path traces, got %d", len(paths.Traces))
	}

	type modeRow struct {
		path  []int
		local []bool
	}
	modeOrder := []string{"clues", "names", "reverse"}
	results := map[string][]modeRow{}
	facets := [3]string{"animal", "fruit", "musical instrument"}

	for i, row := range paths.Traces {
		q := queries[i%128]
		mode := row.Mode
		if mode != modeOrder[i/128] {
			return fmt.Errorf("trace %d unexpected mode %s", i, mode)
		}
		curNames := q.Names
		curClues := q.Clues
		var stages []int
		var actions []int
		var local []bool
		for stage := 0; stage < 3; stage++ {
			pos := 0
			for d, facet := range facets {
				menu := menus[pos+axes[d]]
				if mode == "reverse" {
					menu = reverseMenu(menu)
				}
				clueTerms := curClues
				if mode == "names" {
					clueTerms = curNames
				}
				clue := strings.Join(clueTerms, " / ")
				opts := make([]string, len(menu))
				for k, e := range menu {
					opts[k] = e.Word
				}
				text := Chat(fmt.Sprintf("Find the archive record described by these three clues:\n%s\nSelect the %s that matches. Answer with its option letter only.\n%s",
					clue, facet, Options(opts)))
				idx, err := findLog.Decision(text, "ABCDEFGHIJKLMNOP")
				if err != nil {
					return err
				}
				actions = append(actions, idx)
				entry := menu[idx]
				local = append(local, entry.Word == curNames[d])
				pos = pos*16 + entry.Index
			}
			stages = append(stages, pos)
			if stage < 2 {
				links := cards[pos].Refs
				if mode == "reverse" {
					links = reverseRefs(links)
				}
				opts := make([]string, len(links))
				for k, r := range links {
					opts[k] = "The current company " + r.Relation + " this company."
				}
				text := Chat(q.Goal + " Which other company do you visit next? Answer with its option letter only.\n" + Options(opts))
				idx, err := findLog.Decision(text, "AB")
				if err != nil {
					return err
				}
				actions = append(actions, idx)
				chosen := links[idx]
				curNames = chosen.Names
				curClues = chosen.Clues
				match, err := policy.EvaluateDirectionMatch(directionOf(i), chosen.Relation == relations[0])
				if err != nil {
					return err
				}
				local = append(local, match)
			}
		}
		if !intSlicesEqual(actions, row.Actions) || !intSlicesEqual(stages, row.Path) {
			return fmt.Errorf("trace %d actions/path mismatch", i)
		}
		allLocal := true
		for _, ok := range local {
			if !ok {
				allLocal = false
				break
			}
		}
		if allLocal != intSlicesEqual(stages, targets[i%128]) {
			return fmt.Errorf("trace %d local/target equivalence failed", i)
		}
		results[mode] = append(results[mode], modeRow{path: stages, local: local})
	}
	if err := findLog.Check(); err != nil {
		return err
	}

	var answers AnswersDoc
	if err := loadJSON(dir, "answers", &answers); err != nil {
		return fmt.Errorf("missing model answers: %w", err)
	}
	reasonLog, err := OpenLog(dir, "reason", answers.Run)
	if err != nil {
		return err
	}
	var turns [][]int
	if err := loadJSON(dir, "turns", &turns); err != nil {
		return err
	}
	if len(turns) != 512 || len(answers.States) != 1536 {
		return errors.New("unexpected turns/answers lengths")
	}

	oracleRows := make([]modeRow, len(targets))
	for i, t := range targets {
		oracleRows[i] = modeRow{path: t, local: []bool{}}
	}
	results["oracle"] = oracleRows

	summary := map[string]any{
		"search": paths.Run,
		"reason": answers.Run,
	}

	allModes := []string{"clues", "names", "reverse", "oracle"}
	for group, mode := range allModes {
		rows := results[mode]
		exact := make([]bool, len(rows))
		count := map[string]int{
			"followsOpened":     0,
			"endpoint":          0,
			"luckyEndpoint":     0,
			"allStates":         0,
			"joint":             0,
			"rightPathEndpoint": 0,
			"lookupOnOpened":    0,
			"alwaysA":           0,
			"oppositeEndpoint":  0,
			"shiftedEndpoint":   0,
			"jointAllStarts":    0,
		}
		for i, r := range rows {
			exact[i] = intSlicesEqual(r.path, targets[i])
			index := 128*group + i
			intended := []int{cards[targets[i][0]].Turn, cards[targets[i][1]].Turn, cards[targets[i][2]].Turn}
			opened := []int{cards[r.path[0]].Turn, cards[r.path[1]].Turn, cards[r.path[2]].Turn}
			if !intSlicesEqual(turns[index], opened) {
				return fmt.Errorf("turns mismatch at group=%d i=%d", group, i)
			}
			traces, err := ReadArrow(i, index, opened, answers, reasonLog)
			if err != nil {
				return err
			}
			allStarts := true
			for _, tr := range traces {
				gold := Trace(intended, tr.Start)
				visible := Trace(opened, tr.Start)
				stepsMatchGold := intSlicesEqual(tr.Steps, gold)
				endpointMatches := tr.Steps[len(tr.Steps)-1] == gold[len(gold)-1]
				if intSlicesEqual(tr.Steps, visible) {
					count["followsOpened"]++
				}
				if endpointMatches {
					count["endpoint"]++
				}
				if stepsMatchGold {
					count["allStates"]++
				}
				outcome, err := policy.ClassifyStepOutcome(exact[i], stepsMatchGold, endpointMatches)
				if err != nil {
					return err
				}
				switch outcome {
				case policy.StepOutcomeOutcomeJointExact:
					count["joint"]++
					count["rightPathEndpoint"]++
				case policy.StepOutcomeOutcomeRightPathEndpoint:
					count["rightPathEndpoint"]++
				case policy.StepOutcomeOutcomeLuckyEndpoint:
					count["luckyEndpoint"]++
				}
				if visible[len(visible)-1] == gold[len(gold)-1] {
					count["lookupOnOpened"]++
				}
				if gold[len(gold)-1] == 0 {
					count["alwaysA"]++
				}
				opp := answers.States[3*(128*group+(i^1))+tr.Start]
				if opp[len(opp)-1] == gold[len(gold)-1] {
					count["oppositeEndpoint"]++
				}
				shf := answers.States[3*(128*group+((i+2)%128))+tr.Start]
				if shf[len(shf)-1] == gold[len(gold)-1] {
					count["shiftedEndpoint"]++
				}
				allStarts = allStarts && stepsMatchGold
			}
			if exact[i] && allStarts {
				count["jointAllStarts"]++
			}
		}

		exactSum, pairsSum := 0, 0
		for i := 0; i < len(exact); i++ {
			if exact[i] {
				exactSum++
			}
			if i%2 == 0 && exact[i] && exact[i+1] {
				pairsSum++
			}
		}
		prefix := make([]int, 3)
		shiftedPaths, oppositePaths := 0, 0
		for i, r := range rows {
			for j := 1; j <= 3; j++ {
				if intSlicesEqual(r.path[:j], targets[i][:j]) {
					prefix[j-1]++
				}
			}
			if intSlicesEqual(r.path, targets[(i+2)%128]) {
				shiftedPaths++
			}
			if intSlicesEqual(r.path, targets[i^1]) {
				oppositePaths++
			}
		}
		localLen := len(rows[0].local)
		localCounts := make([]int, localLen)
		firstMiss := make([]int, localLen)
		for _, r := range rows {
			prevAll := true
			for j := 0; j < localLen; j++ {
				if r.local[j] {
					localCounts[j]++
				} else if prevAll {
					firstMiss[j]++
					prevAll = false
				}
			}
		}
		fmSum := 0
		for _, x := range firstMiss {
			fmSum += x
		}
		if fmSum+exactSum != 128 || count["alwaysA"] != 128 {
			return fmt.Errorf("mode %s invariant failed: firstMiss+exact=%d alwaysA=%d", mode, fmSum+exactSum, count["alwaysA"])
		}

		panel := map[string]any{
			"exact":         exactSum,
			"pairs":         pairsSum,
			"prefix":        prefix,
			"local":         localCounts,
			"firstMiss":     firstMiss,
			"shiftedPaths":  shiftedPaths,
			"oppositePaths": oppositePaths,
		}
		for k, v := range count {
			panel[k] = v
		}
		summary[mode] = panel
		fmt.Fprintf(stdout, "%s exact %d /128, pairs %d /64, endpoint %d /384, joint %d /384\n",
			mode, exactSum, pairsSum, count["endpoint"], count["joint"])
	}
	if err := reasonLog.Check(); err != nil {
		return err
	}

	sameAfterRev, correctBoth := 0, 0
	for i := 0; i < 128; i++ {
		a, b, t := results["clues"][i].path, results["reverse"][i].path, targets[i]
		if intSlicesEqual(a, b) {
			sameAfterRev++
			if intSlicesEqual(a, t) {
				correctBoth++
			}
		}
	}
	summary["sameAfterReversal"] = sameAfterRev
	summary["correctBothOrders"] = correctBoth

	hashes := map[string]string{}
	for _, f := range []string{"library", "requests", "targets", "turns", "paths", "answers"} {
		raw, err := os.ReadFile(filepath.Join(dir, f+".json"))
		if err != nil {
			return err
		}
		hashes[f] = Digest(raw)
	}
	summary["hashes"] = hashes

	rawOut, err := marshalSortedIndent(summary)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "score.json"), rawOut, 0o644)
}
