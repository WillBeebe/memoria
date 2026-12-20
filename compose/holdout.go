package compose

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/WillBeebe/memoria/budget"
	"github.com/WillBeebe/memoria/compose/internal/policy"
)

var (
	pairArrowRe = regexp.MustCompile(`(\w) -> (\w)`)
	startCharRe = regexp.MustCompile(`Start at (.)`)
	start123Re  = regexp.MustCompile(`Start at ([123])`)
)

func promptSignature(text string) string {
	matches := pairArrowRe.FindAllStringSubmatch(text, -1)
	pairs := make([]string, len(matches))
	for i, m := range matches {
		pairs[i] = m[1] + "->" + m[2]
	}
	sort.Strings(pairs)
	startMatch := startCharRe.FindStringSubmatch(text)
	start := ""
	if len(startMatch) == 2 {
		start = startMatch[1]
	}
	return strings.Join(pairs, ",") + "|" + start
}

type holdoutCase struct {
	Key      string `json:"key"`
	B        int    `json:"b"`
	Start    int    `json:"start"`
	Variants []int  `json:"variants"`
	Sources  []int  `json:"sources"`
	First    []int  `json:"first"`
}

// VerifyHoldout scores unseen three-stage combinations in a holdout or merge directory and writes score.json.
func VerifyHoldout(dir string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	baseName := filepath.Base(absDir)
	var panelKind policy.HoldoutPanelKind
	switch baseName {
	case "merge":
		panelKind = policy.HoldoutPanelKindPanelMerge
	case "holdout":
		panelKind = policy.HoldoutPanelKindPanelHoldout
	default:
		panelKind = policy.HoldoutPanelKindPanelUnknown
	}
	isMerge := panelKind == policy.HoldoutPanelKindPanelMerge
	if panelKind == policy.HoldoutPanelKindPanelUnknown {
		v, _ := policy.EvaluateHoldoutUniqueness(panelKind, false, false)
		reason, _ := v.AuditFailReason()
		return errors.New(reason.String())
	}

	var caseList []holdoutCase
	if raw, err := os.ReadFile(filepath.Join(absDir, "cases.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &caseList); err != nil {
		return err
	}
	cases := make(map[string]holdoutCase, len(caseList))
	for _, r := range caseList {
		cases[r.Key] = r
	}

	parentDir := filepath.Dir(absDir)
	prior := map[string]bool{}
	parentPairs, err := readPairJSONL(filepath.Join(parentDir, "student.in"))
	if err != nil {
		return err
	}
	for _, p := range parentPairs {
		prior[p.Text] = true
	}
	if isMerge {
		holdoutPairs, err := readPairJSONL(filepath.Join(parentDir, "holdout", "student.in"))
		if err != nil {
			return err
		}
		for _, p := range holdoutPairs {
			prior[p.Text] = true
		}
	}
	oldSigs := map[string]bool{}
	for t := range prior {
		if !strings.Contains(t, "unknown") && strings.Contains(t, "Stage 3:") {
			oldSigs[promptSignature(t)] = true
		}
	}
	if len(oldSigs) != 648 {
		return fmt.Errorf("expected 648 old signatures, got %d", len(oldSigs))
	}

	predictions, err := Posteriors(absDir, "arrow")
	if err != nil {
		return err
	}
	if len(cases) != 648 || len(predictions) != 648 {
		return fmt.Errorf("expected 648 cases/predictions, got %d/%d", len(cases), len(predictions))
	}

	var gold []int
	if raw, err := os.ReadFile(filepath.Join(parentDir, "truth.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &gold); err != nil {
		return err
	}
	bank := make([][][3]int, 3)
	for s := 0; s < 3; s++ {
		var sb stageBank
		raw, err := os.ReadFile(filepath.Join(parentDir, fmt.Sprintf("stage-%d.json", s+1)))
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &sb); err != nil {
			return err
		}
		bank[s] = sb.Counts
	}

	curPairs, err := readPairJSONL(filepath.Join(absDir, "student.in"))
	if err != nil {
		return err
	}
	current := map[string]bool{}
	robust := map[string][]bool{}
	seen := map[[5]int]bool{}
	byBlock := make([]int, 8)
	states := []int{0, 0, 0}
	allRight, agree := 0, 0
	var target [3]int
	labels := [4]string{"123", "PQR", "XYZ", "ABC"}

	for _, item := range curPairs {
		if prior[item.Text] || shortDigest(item.Text) != item.Key {
			return fmt.Errorf("duplicate or digest mismatch for key %s", item.Key)
		}
		sig := promptSignature(item.Text)
		current[sig] = true
		row, ok := cases[item.Key]
		if !ok {
			return fmt.Errorf("missing case %s", item.Key)
		}
		b := row.B
		if b < 0 || b >= 8 || row.Start < 0 || row.Start >= 3 || len(row.Variants) != 3 {
			return errors.New("invalid holdout row bounds")
		}
		for _, v := range row.Variants {
			if v < 0 || v > 2 {
				return errors.New("invalid variant")
			}
		}
		seen[[5]int{b, row.Start, row.Variants[0], row.Variants[1], row.Variants[2]}] = true
		wantSources := []int{b, (b + 5) % 16, (b + 10) % 16}
		if !slicesEqual(row.Sources, wantSources) {
			return errors.New("unexpected sources")
		}
		if isMerge {
			if len(row.First) != 3 || !(row.First[0] == b && b < row.First[1] && row.First[1] < row.First[2] && row.First[2] < 16) {
				return errors.New("invalid merge first blocks")
			}
			uniq := map[int]bool{}
			for _, x := range row.First {
				uniq[x] = true
			}
			for _, x := range row.Sources[1:] {
				uniq[x] = true
			}
			if len(uniq) != 5 {
				return errors.New("merge sources not 5 distinct blocks")
			}
		} else {
			if !slicesEqual(row.First, []int{b, b, b}) {
				return errors.New("holdout first blocks mismatch")
			}
		}

		mStart := start123Re.FindStringSubmatch(item.Text)
		if len(mStart) != 2 {
			return errors.New("missing Start at [123]")
		}
		x := int(mStart[1][0] - '1')
		if x != row.Start {
			return errors.New("start mismatch")
		}
		y := x
		lines := strings.Split(item.Text, "\n")
		route := make([]int, 0, 3)
		for s, v := range row.Variants {
			src := row.Sources[s]
			pairs := pairArrowRe.FindAllStringSubmatch(lines[2+s], -1)
			pairMap := map[byte]byte{}
			rhsSet := map[byte]bool{}
			for _, m := range pairs {
				pairMap[m[1][0]] = m[2][0]
				rhsSet[m[2][0]] = true
			}
			if len(pairs) != 3 || len(pairMap) != 3 {
				return errors.New("stage must have 3 distinct left symbols")
			}
			imgVerdict, err := policy.EvaluateStageImageSize(isMerge, s == 0, len(rhsSet) == 2, len(rhsSet) == 3)
			if err != nil {
				return err
			}
			if imgVerdict.Tag() == policy.AuditVerdictTagAuditFail {
				reason, _ := imgVerdict.AuditFailReason()
				return errors.New(reason.String())
			}
			for _, m := range pairs {
				idx := strings.IndexByte(labels[s], m[1][0])
				rhsIdx := strings.IndexByte(labels[s+1], m[2][0])
				block := src
				if s == 0 {
					block = row.First[idx]
				}
				counts := bank[s][block*9+3*v+idx]
				if rhsIdx != topInt3(counts) {
					return errors.New("prompt edge disagrees with vote bank")
				}
			}
			x = strings.IndexByte(labels[s+1], pairMap[labels[s][x]])
			yBlock := src
			if s == 0 {
				yBlock = row.First[y]
			}
			y = gold[yBlock*27+s*9+v*3+y]
			route = append(route, x)
			if predictions[item.Key][s] == x {
				states[s]++
			}
		}
		target[y]++
		pred := predictions[item.Key]
		matched := slicesEqual(route, pred)
		robust[sig] = append(robust[sig], matched)
		if matched {
			allRight++
		}
		if x == y {
			agree++
		}
		if pred[len(pred)-1] == y {
			byBlock[b]++
		}
	}
	if len(seen) != 648 || target != [3]int{216, 216, 216} {
		return errors.New("holdout coverage or target balance failed")
	}

	overlap := 0
	for sig := range current {
		if oldSigs[sig] {
			overlap++
		}
	}
	uVerdict, err := policy.EvaluateHoldoutUniqueness(panelKind, overlap == 0, overlap == len(current))
	if err != nil {
		return err
	}
	if uVerdict.Tag() == policy.AuditVerdictTagAuditFail {
		reason, _ := uVerdict.AuditFailReason()
		return errors.New(reason.String())
	}

	correctAllLayouts := 0
	for _, list := range robust {
		ok := true
		for _, v := range list {
			if !v {
				ok = false
				break
			}
		}
		if ok {
			correctAllLayouts++
		}
	}

	totalCorrect := 0
	for _, c := range byBlock {
		totalCorrect += c
	}

	hashFiles := []string{"student.in", "arrow1.jsonl", "arrow2.jsonl", "arrow3.jsonl"}
	hashes := make(budget.OrderedObject, 0, len(hashFiles))
	for _, f := range hashFiles {
		h, err := sha256File(filepath.Join(absDir, f))
		if err != nil {
			return err
		}
		hashes = append(hashes, budget.KV{Key: f, Val: h})
	}

	result := budget.OrderedObject{
		{Key: "uniqueIgnoringOrder", Val: len(current)},
		{Key: "alsoSeenIgnoringOrder", Val: overlap},
		{Key: "correctInAllLayouts", Val: correctAllLayouts},
		{Key: "n", Val: len(cases)},
		{Key: "correct", Val: totalCorrect},
		{Key: "byBlock", Val: byBlock},
		{Key: "states", Val: states},
		{Key: "allCorrect", Val: allRight},
		{Key: "lookup", Val: agree},
		{Key: "hashes", Val: hashes},
	}
	rawOut, err := marshalIndentNoEscape(result)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(absDir, "score.json"), rawOut, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s %d correct, %d complete, by block %v\n", baseName, totalCorrect, allRight, byBlock)
	return nil
}
