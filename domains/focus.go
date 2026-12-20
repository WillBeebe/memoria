package domains

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/WillBeebe/memoria/domains/internal/rules"
)

type focusArmItem struct {
	Key     string   `json:"key"`
	Options []string `json:"options"`
}

type focusKeyRow struct {
	Four    string       `json:"four"`
	Sixteen string       `json:"sixteen"`
	Full    focusArmItem `json:"full"`
	Renamed focusArmItem `json:"renamed"`
}

// FocusScore scores the single-row diagnostic separately from the primary
// experiment, writing focused.json and focus-score.json under build/domains
// (or build/domains-new if confirm) and returning the serialized score JSON.
func FocusScore(repoRoot string, confirm bool, w io.Writer) ([]byte, error) {
	sub := "domains"
	logDir := filepath.Join(repoRoot, "domains", "results")
	expectedHash := "d3fc88c71eaa596841c6c28a14cecf0edf455bbc9b1056bf0e3115bb74508d78"
	if confirm {
		sub = "domains-new"
		logDir = filepath.Join(repoRoot, "domains", "results", "new")
		expectedHash = "98653c907501d09e4e85c80b9770cb7608d5d0bc3496e62af6bf85aefbaee47f"
	}
	root := filepath.Join(repoRoot, "build", sub)
	sourcePath := filepath.Join(root, "focus.in")
	logPath := filepath.Join(logDir, "focus.jsonl")

	srcHash, err := sha256File(sourcePath)
	if err != nil {
		return nil, err
	}
	if srcHash != expectedHash {
		return nil, fmt.Errorf("domains: focus.in hash %s != %s", srcHash, expectedHash)
	}
	answers, err := readAnswersLog(sourcePath, logPath)
	if err != nil {
		return nil, err
	}
	if len(answers) != 576 {
		return nil, fmt.Errorf("domains: expected 576 focus answers, got %d", len(answers))
	}

	var history []map[string][]historyEvent
	var focusKeys []focusKeyRow
	var choices []choiceRow
	var requests []requestRow
	var truth []heldRow
	if err := loadJSON(filepath.Join(root, "history.json"), &history); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "focus-keys.json"), &focusKeys); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "choices.json"), &choices); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "requests.json"), &requests); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "held.json"), &truth); err != nil {
		return nil, err
	}
	if len(focusKeys) != 288 || len(choices) != 288 || len(requests) != 288 || len(truth) != 288 {
		return nil, fmt.Errorf("domains: expected 288 focus rows")
	}

	nFour, err := rules.FocusWindow(false)
	if err != nil {
		return nil, err
	}
	nSixteen, err := rules.FocusWindow(true)
	if err != nil {
		return nil, err
	}

	predictions := make([]map[string]*string, 0, 288)
	for i := 0; i < 288; i++ {
		job := focusKeys[i]
		prior := choices[i]
		q := requests[i]
		picks := make(map[string]*string, 4)

		for _, arm := range []struct {
			name    string
			item    focusArmItem
			renamed bool
		}{
			{"full", job.Full, false},
			{"renamed", job.Renamed, true},
		} {
			wantOpts, err := expectedArmOptions(q.Label, arm.renamed)
			if err != nil {
				return nil, err
			}
			if !equalStrSlice(arm.item.Options, wantOpts) {
				return nil, fmt.Errorf("domains: focus row %d arm %s options mismatch", i, arm.name)
			}
			picks[arm.name] = parseAnswerChoice(arm.item.Options, answers[arm.item.Key])
		}

		sortedLabel := append([]string(nil), q.Label...)
		sort.Strings(sortedLabel)
		priorTopic := prior.Choices["topic"]
		if priorTopic == nil {
			return nil, fmt.Errorf("domains: missing prior topic on row %d", i)
		}
		for _, pair := range []struct {
			n    int
			arm  string
			want string
		}{
			{int(nFour), "four", job.Four},
			{int(nSixteen), "sixteen", job.Sixteen},
		} {
			events := history[q.World][*priorTopic][:pair.n]
			best := bestSource(events, sortedLabel)
			if best != pair.want {
				return nil, fmt.Errorf("domains: focus row %d arm %s best %s != %s", i, pair.arm, best, pair.want)
			}
			b := best
			picks[pair.arm] = &b
		}
		predictions = append(predictions, picks)
	}

	var predBuf bytes.Buffer
	predEnc := json.NewEncoder(&predBuf)
	predEnc.SetEscapeHTML(false)
	if err := predEnc.Encode(predictions); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(root, "focused.json"), predBuf.Bytes(), 0o644); err != nil {
		return nil, err
	}

	respHash, err := sha256File(logPath)
	if err != nil {
		return nil, err
	}
	sameSrc := 0
	for _, p := range predictions {
		if p["full"] != nil && p["renamed"] != nil && *p["full"] == *p["renamed"] {
			sameSrc++
		}
	}
	summary := map[string]any{
		"responses":  respHash,
		"sameSource": sameSrc,
	}
	for _, arm := range []string{"full", "renamed", "four", "sixteen"} {
		spec, corr, inv := 0, 0, 0
		for i, p := range predictions {
			t := truth[i]
			pick := p[arm]
			if pick == nil {
				inv++
				continue
			}
			if *pick == t.Specialist {
				spec++
			}
			if v, ok := t.Reports[*pick]; ok && v == t.Outcome {
				corr++
			}
		}
		summary[arm] = map[string]int{"specialist": spec, "correct": corr, "invalid": inv}
	}

	paired := func(metric string) map[string]any {
		hit := func(s *string, t heldRow) int {
			if s == nil {
				return 0
			}
			if metric == "specialist" {
				if *s == t.Specialist {
					return 1
				}
				return 0
			}
			if v, ok := t.Reports[*s]; ok && v == t.Outcome {
				return 1
			}
			return 0
		}
		delta := make([]int, 288)
		gained, lost := 0, 0
		for i := 0; i < 288; i++ {
			d := hit(predictions[i]["full"], truth[i]) - hit(choices[i].Choices["full"], truth[i])
			delta[i] = d
			if d == 1 {
				gained++
			} else if d == -1 {
				lost++
			}
		}
		groups := make([]int, 12)
		for g := 0; g < 12; g++ {
			sum := 0
			for k := 0; k < 24; k++ {
				sum += delta[g*24+k]
			}
			groups[g] = sum
		}
		rng := newPyRandom(407816)
		boot := make([]int, 10000)
		for i := range boot {
			boot[i] = rng.ChoicesSumInt(groups, 12)
		}
		sort.Ints(boot)
		return map[string]any{
			"gained":     gained,
			"lost":       lost,
			"perNetwork": groups,
			"intervalPP": []pyFloat{
				pyFloat(pyRound(float64(boot[249])*100.0/288.0, 2)),
				pyFloat(pyRound(float64(boot[9749])*100.0/288.0, 2)),
			},
		}
	}
	summary["paired"] = map[string]any{
		"specialist": paired("specialist"),
		"correct":    paired("correct"),
	}
	letters := make(map[string]int)
	for _, x := range focusKeys {
		letters[answers[x.Full.Key]]++
	}
	summary["letters"] = letters

	var outBuf bytes.Buffer
	outEnc := json.NewEncoder(&outBuf)
	outEnc.SetEscapeHTML(false)
	outEnc.SetIndent("", "  ")
	if err := outEnc.Encode(summary); err != nil {
		return nil, err
	}
	outBytes := outBuf.Bytes()
	if err := os.WriteFile(filepath.Join(root, "focus-score.json"), outBytes, 0o644); err != nil {
		return nil, err
	}
	if w != nil {
		fmt.Fprintf(w, "Focused reader sameSource=%d\n", sameSrc)
	}
	return outBytes, nil
}
