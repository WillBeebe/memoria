package study

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/WillBeebe/memoria/retrieve/internal/policy"
)

type writtenTrace struct {
	Mode    string   `json:"mode"`
	Path    []int    `json:"path"`
	Queries []string `json:"queries"`
	Links   []int    `json:"links"`
}

type writtenDoc struct {
	Words  string         `json:"words"`
	Unique int            `json:"unique"`
	Links  RunMeta        `json:"links"`
	Traces []writtenTrace `json:"traces"`
}

// Check verifies greedy written or guided searches and writes query-score.json or guide-score.json.
func Check(dir string, fresh bool, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	var lib LibraryDoc
	if err := loadJSON(dir, "library", &lib); err != nil {
		return err
	}
	cards := lib.Cards
	words := [3]map[string]int{{}, {}, {}}
	for d, menuIdx := range [3]int{0, 1, 17} {
		for _, entry := range lib.Menus[menuIdx] {
			words[d][entry.Word] = entry.Index
		}
	}
	address := func(key []string) int {
		return 256*words[0][key[0]] + 16*words[1][key[1]] + words[2][key[2]]
	}

	var baseRequests []RequestItem
	var extraRequests []RequestItem
	var baseTargets [][]int
	var extraTargets [][]int
	if err := loadJSON(dir, "requests", &baseRequests); err != nil {
		return err
	}
	if err := loadJSON(dir, "extra", &extraRequests); err != nil {
		return err
	}
	if err := loadJSON(dir, "targets", &baseTargets); err != nil {
		return err
	}
	if err := loadJSON(dir, "extra-targets", &extraTargets); err != nil {
		return err
	}

	requests := append(append([]RequestItem{}, baseRequests...), extraRequests...)
	targets := append(append([][]int{}, baseTargets...), extraTargets...)
	oldCards := map[int]bool{}
	if fresh {
		for _, p := range targets {
			for _, x := range p {
				oldCards[x] = true
			}
		}
		requests = nil
		targets = nil
		if err := loadJSON(dir, "fresh", &requests); err != nil {
			return err
		}
		if err := loadJSON(dir, "fresh-targets", &targets); err != nil {
			return err
		}
		if len(requests) != 128 || len(targets) != 128 {
			return errors.New("expected 128 fresh requests/targets")
		}
	} else {
		if len(requests) != 256 || len(targets) != 256 {
			return errors.New("expected 256 requests/targets")
		}
		for _, p := range targets[:128] {
			for _, x := range p {
				oldCards[x] = true
			}
		}
	}

	newSlice := targets
	if !fresh {
		newSlice = targets[128:]
	}
	newCards := map[int]bool{}
	disjoint := true
	for _, p := range newSlice {
		for _, x := range p {
			newCards[x] = true
			if oldCards[x] {
				disjoint = false
			}
		}
	}
	splitVerdict, err := policy.EvaluatePanelSplit(disjoint, len(newCards) == 320)
	if err != nil {
		return err
	}
	if splitVerdict.Tag() == policy.AuditVerdictTagAuditFail {
		reason, _ := splitVerdict.AuditFailReason()
		return errors.New(reason.String())
	}

	dictionary := map[string]string{}
	for _, c := range cards {
		for _, r := range c.Refs {
			for k, w := range r.Names {
				dictionary[w] = r.Clues[k]
			}
		}
	}
	inbound := func(ref CardRef) bool {
		return ref.Relation == "received a shipment from"
	}

	for i, q := range requests {
		if len(q.Names) != len(q.Clues) {
			return errors.New("names/clues length mismatch")
		}
		for k, w := range q.Names {
			if dictionary[w] != q.Clues[k] {
				return fmt.Errorf("request %d clue mismatch", i)
			}
		}
		if q.Goal != baseRequests[i%2].Goal {
			return fmt.Errorf("request %d goal mismatch", i)
		}
		path := []int{address(q.Names)}
		for hop := 0; hop < 2; hop++ {
			var found *CardRef
			for idx := range cards[path[len(path)-1]].Refs {
				r := &cards[path[len(path)-1]].Refs[idx]
				match, err := policy.EvaluateDirectionMatch(directionOf(i), inbound(*r))
				if err != nil {
					return err
				}
				if match {
					if found != nil {
						return errors.New("multiple matching refs")
					}
					found = r
				}
			}
			if found == nil {
				return errors.New("missing ref")
			}
			path = append(path, address(found.Names))
		}
		if !intSlicesEqual(path, targets[i]) {
			return fmt.Errorf("target %d mismatch", i)
		}
		if i%2 == 1 {
			uniq := map[int]bool{}
			for _, x := range path {
				uniq[x] = true
			}
			for _, x := range targets[i-1] {
				uniq[x] = true
			}
			if targets[i-1][0] != path[0] || len(uniq) != 5 {
				return errors.New("paired target invariant failed")
			}
		}
	}

	dataName := "written"
	wordsFile := "words.jsonl"
	linksName := "links"
	if fresh {
		dataName = "guided"
		wordsFile = "terms.jsonl"
		linksName = "branches"
	}
	var data writtenDoc
	if err := loadJSON(dir, dataName, &data); err != nil {
		return err
	}
	rawWords, err := os.ReadFile(filepath.Join(dir, wordsFile))
	if err != nil {
		return err
	}
	if Digest(rawWords) != data.Words {
		return fmt.Errorf("%s digest mismatch", wordsFile)
	}
	outputs := map[string]string{}
	wordLines := 0
	for _, line := range strings.Split(string(rawWords), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		wordLines++
		var tuple []json.RawMessage
		if err := json.Unmarshal([]byte(line), &tuple); err != nil || len(tuple) != 4 {
			return fmt.Errorf("parse %s failed", wordsFile)
		}
		var key, answer string
		if err := json.Unmarshal(tuple[0], &key); err != nil {
			return err
		}
		if err := json.Unmarshal(tuple[3], &answer); err != nil {
			return err
		}
		outputs[key] = answer
	}
	if len(outputs) != wordLines || len(outputs) != data.Unique {
		return errors.New("words unique count mismatch")
	}

	linksLog, err := OpenLog(dir, linksName, data.Links)
	if err != nil {
		return err
	}
	n := len(targets)
	if len(data.Traces) != n*2 {
		return errors.New("unexpected trace count")
	}

	axisSorted := make([]string, 3)
	for d := 0; d < 3; d++ {
		names := make([]string, 0, len(words[d]))
		for w := range words[d] {
			names = append(names, w)
		}
		sort.Strings(names)
		axisSorted[d] = strings.Join(names, ", ")
	}
	guide := "Use only these names.\n" + strings.Join(axisSorted, "\n") + "\n"

	seen := map[string]bool{}
	for j, row := range data.Traces {
		question := requests[j%n]
		mode := "clues"
		if j >= n {
			if fresh {
				mode = "guide"
			} else {
				mode = "names"
			}
		}
		if mode != row.Mode {
			return fmt.Errorf("trace %d mode %s != %s", j, row.Mode, mode)
		}
		refNames := question.Names
		refClues := question.Clues
		path := []int{}
		queries := []string{}
		picks := []int{}
		for hop := 0; hop < 3; hop++ {
			termsSrc := refClues
			if mode == "names" {
				termsSrc = refNames
			}
			prefix := ""
			if mode == "guide" {
				prefix = guide
			}
			prompt := Chat(prefix + "Identify the animal, fruit and musical instrument, in that order. Use one common English noun for each. Reply with just the three lowercase names separated by commas.\n" + strings.Join(termsSrc, " / "))
			key := Digest([]byte(prompt))
			seen[key] = true
			answer, ok := outputs[key]
			if !ok {
				return fmt.Errorf("missing output key %s", key)
			}
			queries = append(queries, answer)
			cleaned := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(answer)), ".")
			parts := strings.Split(cleaned, ",")
			terms := make([]string, len(parts))
			valid := len(parts) == 3
			for k, p := range parts {
				terms[k] = strings.TrimSpace(p)
				if valid {
					if _, exists := words[k][terms[k]]; !exists {
						valid = false
					}
				}
			}
			if !valid {
				break
			}
			path = append(path, address(terms))
			if hop == 2 {
				break
			}
			refs := cards[path[len(path)-1]].Refs
			opts := make([]string, len(refs))
			for k, r := range refs {
				opts[k] = "The current company " + r.Relation + " this company."
			}
			msg := Chat(question.Goal + " Which other company do you visit next? Answer with its option letter only.\n" + Options(opts))
			pick, err := linksLog.Decision(msg, "AB")
			if err != nil {
				return err
			}
			picks = append(picks, pick)
			refNames = refs[pick].Names
			refClues = refs[pick].Clues
		}
		if !intSlicesEqual(path, row.Path) || !intSlicesEqual(picks, row.Links) || strings.Join(queries, "\x00") != strings.Join(row.Queries, "\x00") {
			return fmt.Errorf("trace %d mismatch", j)
		}
	}
	if len(seen) != len(outputs) {
		return errors.New("unused outputs in words/terms jsonl")
	}
	if err := linksLog.Check(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Verified all generated queries, exact matches, link decisions and withheld keys.")

	mapsName := "maps"
	finalName := "final"
	reasonName := "compose"
	if fresh {
		mapsName = "guided-maps"
		finalName = "guided-final"
		reasonName = "combine"
	}
	var turns [][]int
	var answers AnswersDoc
	if err := loadJSON(dir, mapsName, &turns); err != nil {
		return err
	}
	if err := loadJSON(dir, finalName, &answers); err != nil {
		return err
	}
	reasonLog, err := OpenLog(dir, reasonName, answers.Run)
	if err != nil {
		return err
	}

	paths := make([][]int, 0, 3*n)
	for _, tr := range data.Traces {
		paths = append(paths, tr.Path)
	}
	paths = append(paths, targets...)
	if len(turns) != 3*n || len(paths) != 3*n || len(answers.States) != 9*n {
		return errors.New("unexpected turns/paths/states counts")
	}

	summary := map[string]any{
		"links":         data.Links,
		"uniqueQueries": data.Unique,
		"words":         data.Words,
		"reason":        answers.Run,
	}
	payload := func(path []int) []int {
		out := make([]int, len(path))
		for i, k := range path {
			out[i] = cards[k].Turn
		}
		return out
	}

	for base := 0; base < 3*n; base += 128 {
		group := base / n
		mode := []string{"clues", "names", "oracle"}[group]
		if fresh && group == 1 {
			mode = "guide"
		}
		panelPrefix := "original"
		if fresh {
			panelPrefix = "fresh"
		} else if base%n != 0 {
			panelPrefix = "extra"
		}
		panelName := panelPrefix + "_" + mode

		exact := make([]bool, 128)
		counts := map[string]int{}
		prefix := []int{0, 0, 0}
		for j := base; j < base+128; j++ {
			path := paths[j]
			target := targets[j%n]
			hit := intSlicesEqual(path, target)
			exact[j-base] = hit
			for k := 0; k < 3; k++ {
				if len(path) >= k+1 && intSlicesEqual(path[:k+1], target[:k+1]) {
					prefix[k]++
				}
			}
			counts["oppositePaths"] += boolInt(intSlicesEqual(path, targets[(j%n)^1]))
			counts["shiftedPaths"] += boolInt(intSlicesEqual(path, targets[(j+2)%n]))
			if group < 2 {
				row := data.Traces[j]
				counts["queries"] += len(row.Queries)
				for x, pick := range row.Links {
					counts["linkCalls"]++
					match, err := policy.EvaluateDirectionMatch(directionOf(j), inbound(cards[path[x]].Refs[pick]))
					if err != nil {
						return err
					}
					counts["linkCorrect"] += boolInt(match)
				}
			}
			if len(path) != 3 {
				if turns[j] != nil || answers.States[3*j] != nil || answers.States[3*j+1] != nil || answers.States[3*j+2] != nil {
					return fmt.Errorf("expected nil turns/states for incomplete path %d", j)
				}
				continue
			}
			counts["completed"]++
			if !intSlicesEqual(turns[j], payload(path)) {
				return fmt.Errorf("turns[%d] payload mismatch", j)
			}
			every := true
			traces, err := ReadArrow(j%128, j, turns[j], answers, reasonLog)
			if err != nil {
				return err
			}
			for _, tr := range traces {
				gold := Trace(payload(target), tr.Start)
				visible := Trace(payload(path), tr.Start)
				stepsMatchGold := intSlicesEqual(tr.Steps, gold)
				endpointMatches := tr.Steps[len(tr.Steps)-1] == gold[len(gold)-1]
				counts["followsOpened"] += boolInt(intSlicesEqual(tr.Steps, visible))
				counts["endpoint"] += boolInt(endpointMatches)
				counts["allStates"] += boolInt(stepsMatchGold)
				outcome, err := policy.ClassifyStepOutcome(hit, stepsMatchGold, endpointMatches)
				if err != nil {
					return err
				}
				counts["luckyEndpoint"] += boolInt(outcome == policy.StepOutcomeOutcomeLuckyEndpoint)
				counts["joint"] += boolInt(outcome == policy.StepOutcomeOutcomeJointExact)
				counts["rightPathEndpoint"] += boolInt(outcome == policy.StepOutcomeOutcomeJointExact || outcome == policy.StepOutcomeOutcomeRightPathEndpoint)
				counts["lookupOnOpened"] += boolInt(visible[len(visible)-1] == gold[len(gold)-1])
				every = every && stepsMatchGold
			}
			counts["jointAllStarts"] += boolInt(hit && every)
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
		panel := map[string]any{
			"prefix": prefix,
			"exact":  exactSum,
			"pairs":  pairsSum,
		}
		for k, v := range counts {
			panel[k] = v
		}
		summary[panelName] = panel
		fmt.Fprintf(stdout, "%s %v pairs %d completed %d endpoint %d joint %d\n",
			panelName, prefix, pairsSum, counts["completed"], counts["endpoint"], counts["joint"])
	}
	if err := reasonLog.Check(); err != nil {
		return err
	}

	hashNames := []string{"extra", "extra-targets", "written", "maps", "final"}
	outFile := "query-score.json"
	if fresh {
		hashNames = []string{"fresh", "fresh-targets", "guided", "guided-maps", "guided-final"}
		outFile = "guide-score.json"
	}
	hashes := map[string]string{}
	for _, f := range hashNames {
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
	return os.WriteFile(filepath.Join(dir, outFile), rawOut, 0o644)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
