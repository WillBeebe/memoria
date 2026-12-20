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

type resolvedRow struct {
	Path    []int      `json:"path"`
	Queries [][]string `json:"queries"`
	Choices []int      `json:"choices"`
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

// RunFields reconstructs the single-field condition from saved raw model words and writes field-score.json.
func RunFields(dir string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	var catalog LibraryDoc
	if err := loadJSON(dir, "library", &catalog); err != nil {
		return err
	}
	cards := catalog.Cards
	axes := [3]map[string]int{{}, {}, {}}
	for d, menuIdx := range [3]int{0, 1, 17} {
		for _, entry := range catalog.Menus[menuIdx] {
			axes[d][entry.Word] = entry.Index
		}
	}
	original := map[string]string{}
	for _, card := range cards {
		for _, r := range card.Refs {
			for k, w := range r.Names {
				original[w] = r.Clues[k]
			}
		}
	}

	altRaw, err := os.ReadFile(filepath.Join(dir, "..", "..", "retrieve", "paraphrase.json"))
	if err != nil {
		return err
	}
	alternate := map[string]string{}
	if err := json.Unmarshal(altRaw, &alternate); err != nil {
		return err
	}
	if len(original) != len(alternate) {
		return errors.New("original and alternate vocab sizes differ")
	}
	allClues := map[string]bool{}
	for k, v := range original {
		if _, ok := alternate[k]; !ok {
			return fmt.Errorf("missing alternate key %s", k)
		}
		allClues[v] = true
		allClues[alternate[k]] = true
	}
	if len(allClues) != 96 {
		return fmt.Errorf("expected 96 distinct clues, got %d", len(allClues))
	}

	rawFields, err := os.ReadFile(filepath.Join(dir, "fields.jsonl"))
	if err != nil {
		return err
	}
	words := map[string]string{}
	fieldLineCount := 0
	for _, line := range strings.Split(string(rawFields), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fieldLineCount++
		var tuple []json.RawMessage
		if err := json.Unmarshal([]byte(line), &tuple); err != nil || len(tuple) != 4 {
			return errors.New("parse fields.jsonl failed")
		}
		var key, answer string
		if err := json.Unmarshal(tuple[0], &key); err != nil {
			return err
		}
		if err := json.Unmarshal(tuple[3], &answer); err != nil {
			return err
		}
		words[key] = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(answer)), ".")
	}
	if len(words) != 96 || fieldLineCount != 96 {
		return errors.New("expected 96 entries in fields.jsonl")
	}

	rawInputs, err := os.ReadFile(filepath.Join(dir, "fields.in"))
	if err != nil {
		return err
	}
	prompts := map[string]string{}
	for _, line := range strings.Split(string(rawInputs), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var pair [2]string
		if err := json.Unmarshal([]byte(line), &pair); err != nil {
			return err
		}
		prompts[pair[0]] = pair[1]
	}
	if len(prompts) != len(words) {
		return errors.New("fields.in and fields.jsonl key sets differ")
	}
	for k := range prompts {
		if _, ok := words[k]; !ok {
			return errors.New("fields.in key missing from fields.jsonl")
		}
	}

	axisSorted := make([]string, 3)
	for j := 0; j < 3; j++ {
		names := make([]string, 0, len(axes[j]))
		for w := range axes[j] {
			names = append(names, w)
		}
		sort.Strings(names)
		axisSorted[j] = strings.Join(names, ", ")
	}
	labels := [3]string{"animal", "fruit", "musical instrument"}
	ask := func(j int, clue string) (string, error) {
		text := Chat(fmt.Sprintf("Choose the %s that best matches the description. Reply with just the matching name.\nOptions: %s\nDescription: %s",
			labels[j], axisSorted[j], clue))
		key := Digest([]byte(text))
		if prompts[key] != text {
			return "", fmt.Errorf("prompt mismatch for key %s", key)
		}
		return words[key], nil
	}

	summary := map[string]any{
		"words":  Digest(rawFields),
		"inputs": Digest(rawInputs),
	}
	for _, spec := range []struct {
		name  string
		vocab map[string]string
	}{
		{"original", original},
		{"alternate", alternate},
	} {
		mistakes := map[string]string{}
		for j, axis := range axes {
			for w := range axis {
				a, err := ask(j, spec.vocab[w])
				if err != nil {
					return err
				}
				if a != w {
					mistakes[w] = a
				}
			}
		}
		summary[spec.name] = map[string]any{
			"correct": 48 - len(mistakes),
			"errors":  mistakes,
		}
	}

	oldCards := map[int]bool{}
	for _, file := range []string{"targets", "extra-targets", "fresh-targets"} {
		var ts [][]int
		if err := loadJSON(dir, file, &ts); err != nil {
			return err
		}
		for _, p := range ts {
			for _, x := range p {
				oldCards[x] = true
			}
		}
	}
	var lastTargets [][]int
	if err := loadJSON(dir, "last-targets", &lastTargets); err != nil {
		return err
	}
	newCards := map[int]bool{}
	disjoint := true
	for _, p := range lastTargets {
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

	var guided writtenDoc
	if err := loadJSON(dir, "guided", &guided); err != nil {
		return err
	}
	linksLog, err := OpenLog(dir, "branches", guided.Links)
	if err != nil {
		return err
	}
	var answers AnswersDoc
	if err := loadJSON(dir, "field-final", &answers); err != nil {
		return err
	}
	reasonLog, err := OpenLog(dir, "states", answers.Run)
	if err != nil {
		return err
	}
	var maps [][]int
	if err := loadJSON(dir, "field-maps", &maps); err != nil {
		return err
	}
	var rows []resolvedRow
	if err := loadJSON(dir, "resolved", &rows); err != nil {
		return err
	}
	if len(rows) != 384 || len(maps) != 640 || len(answers.States) != 1920 {
		return errors.New("unexpected resolved/maps/states counts")
	}

	var baseRequests []RequestItem
	if err := loadJSON(dir, "requests", &baseRequests); err != nil {
		return err
	}

	addrOf := func(terms []string) int {
		return axes[0][terms[0]]*256 + axes[1][terms[1]]*16 + axes[2][terms[2]]
	}
	payload := func(path []int) []int {
		out := make([]int, len(path))
		for i, idx := range path {
			out[i] = cards[idx].Turn
		}
		return out
	}

	var hits [][]bool
	blocks := []string{"fresh", "last", "reworded", "freshOracle", "lastOracle"}
	for block, name := range blocks {
		panel := "last"
		if block == 0 || block == 3 {
			panel = "fresh"
		}
		var targets [][]int
		var reqs []RequestItem
		if err := loadJSON(dir, panel+"-targets", &targets); err != nil {
			return err
		}
		if err := loadJSON(dir, panel, &reqs); err != nil {
			return err
		}
		vocab := original
		if block == 2 {
			vocab = alternate
		}
		counts := map[string]int{}
		exact := make([]bool, len(reqs))
		prefix := []int{0, 0, 0}

		for i, q := range reqs {
			target := targets[i]
			if q.Goal != baseRequests[i%2].Goal || target[0] != addrOf(q.Names) {
				return fmt.Errorf("block %s req %d goal/start mismatch", name, i)
			}
			for k := 0; k < len(target)-1; k++ {
				src, dest := target[k], target[k+1]
				var found *CardRef
				for idx := range cards[src].Refs {
					r := &cards[src].Refs[idx]
					match, err := policy.EvaluateDirectionMatch(directionOf(i), strings.HasPrefix(r.Relation, "received"))
					if err != nil {
						return err
					}
					if match {
						found = r
					}
				}
				if found == nil || addrOf(found.Names) != dest {
					return fmt.Errorf("block %s req %d edge mismatch", name, i)
				}
			}
			if i%2 == 1 {
				uniq := map[int]bool{}
				for _, x := range targets[i-1] {
					uniq[x] = true
				}
				for _, x := range target {
					uniq[x] = true
				}
				if len(uniq) != 5 || targets[i-1][0] != target[0] {
					return errors.New("paired targets invariant failed")
				}
			}
			at := block*128 + i
			var path []int
			if block < 3 {
				curNames := q.Names
				path = []int{}
				queries := [][]string{}
				picks := []int{}
				for hop := 0; hop < 3; hop++ {
					terms := make([]string, len(curNames))
					valid := true
					for j, word := range curNames {
						ans, err := ask(j, vocab[word])
						if err != nil {
							return err
						}
						terms[j] = ans
						if _, ok := axes[j][ans]; !ok {
							valid = false
						}
					}
					queries = append(queries, terms)
					if !valid {
						break
					}
					path = append(path, addrOf(terms))
					if hop == 2 {
						break
					}
					refs := cards[path[len(path)-1]].Refs
					opts := make([]string, len(refs))
					for k, r := range refs {
						opts[k] = "The current company " + r.Relation + " this company."
					}
					text := Chat(q.Goal + " Which other company do you visit next? Answer with its option letter only.\n" + Options(opts))
					pick, err := linksLog.Decision(text, "AB")
					if err != nil {
						return err
					}
					chosen := refs[pick]
					curNames = chosen.Names
					picks = append(picks, pick)
					match, err := policy.EvaluateDirectionMatch(directionOf(i), strings.HasPrefix(chosen.Relation, "received"))
					if err != nil {
						return err
					}
					counts["linkCorrect"] += boolInt(match)
					counts["linkCalls"]++
				}
				if !intSlicesEqual(rows[at].Path, path) || !intSlicesEqual(rows[at].Choices, picks) || !stringSlices2DEqual(rows[at].Queries, queries) {
					return fmt.Errorf("resolved[%d] mismatch", at)
				}
			} else {
				path = target
			}
			hit := intSlicesEqual(path, target)
			exact[i] = hit
			for k := 0; k < 3; k++ {
				if len(path) >= k+1 && intSlicesEqual(path[:k+1], target[:k+1]) {
					prefix[k]++
				}
			}
			counts["oppositePaths"] += boolInt(intSlicesEqual(path, targets[i^1]))
			counts["shiftedPaths"] += boolInt(intSlicesEqual(path, targets[(i+2)%128]))
			if len(path) < 3 {
				if maps[at] != nil || answers.States[3*at] != nil || answers.States[3*at+1] != nil || answers.States[3*at+2] != nil {
					return fmt.Errorf("expected nil map/states for incomplete %d", at)
				}
				continue
			}
			if !intSlicesEqual(maps[at], payload(path)) {
				return fmt.Errorf("maps[%d] payload mismatch", at)
			}
			counts["completed"]++
			every := true
			traces, err := ReadArrow(i, at, maps[at], answers, reasonLog)
			if err != nil {
				return err
			}
			for _, tr := range traces {
				intended := Trace(payload(target), tr.Start)
				opened := Trace(maps[at], tr.Start)
				stepsMatchGold := intSlicesEqual(tr.Steps, intended)
				endpointMatches := tr.Steps[len(tr.Steps)-1] == intended[len(intended)-1]
				counts["followsOpened"] += boolInt(intSlicesEqual(tr.Steps, opened))
				counts["endpoint"] += boolInt(endpointMatches)
				outcome, err := policy.ClassifyStepOutcome(hit, stepsMatchGold, endpointMatches)
				if err != nil {
					return err
				}
				counts["luckyEndpoint"] += boolInt(outcome == policy.StepOutcomeOutcomeLuckyEndpoint)
				counts["joint"] += boolInt(outcome == policy.StepOutcomeOutcomeJointExact)
				every = every && stepsMatchGold
			}
			counts["jointAllStarts"] += boolInt(hit && every)
		}
		if len(exact) != 128 {
			return errors.New("expected 128 exact flags")
		}
		hits = append(hits, exact)
		exactSum, pairsSum := 0, 0
		for i := 0; i < 128; i++ {
			if exact[i] {
				exactSum++
			}
			if i%2 == 0 && exact[i] && exact[i+1] {
				pairsSum++
			}
		}
		panelObj := map[string]any{
			"exact":  exactSum,
			"prefix": prefix,
			"pairs":  pairsSum,
		}
		for k, v := range counts {
			panelObj[k] = v
		}
		summary[name] = panelObj
		fmt.Fprintf(stdout, "%s %v pairs %d joint %d endpoint %d\n", name, prefix, pairsSum, counts["joint"], counts["endpoint"])
	}
	if err := reasonLog.Check(); err != nil {
		return err
	}
	if err := linksLog.CheckAllRowsUsed(); err != nil {
		return err
	}

	bothPhrasings := 0
	for i := 0; i < 128; i++ {
		if hits[1][i] && hits[2][i] {
			bothPhrasings++
		}
	}
	summary["correctBothPhrasings"] = bothPhrasings
	summary["run"] = answers.Run
	hashes := map[string]string{}
	for _, f := range []string{"last", "last-targets", "resolved", "field-maps", "field-final"} {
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
	return os.WriteFile(filepath.Join(dir, "field-score.json"), rawOut, 0o644)
}
