// Package handoff independently rebuilds vote banks, scores log-space handoff methods,
// verifies batch lane isolation, and generates lane-swapped isolation batches.
package study

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/handoff/internal/policy"
)

type caseRow struct {
	Key     string `json:"key"`
	Cell    int    `json:"cell"`
	History string `json:"history"`
	Counts  []int  `json:"counts"`
}

type casesDoc struct {
	Queries []caseRow `json:"queries"`
	Rows    []caseRow `json:"rows"`
}

type versionMeta struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

type manifestDoc struct {
	Input    string                 `json:"input"`
	Output   string                 `json:"output"`
	SHA256   string                 `json:"sha256"`
	Source   string                 `json:"source"`
	Versions map[string]versionMeta `json:"versions"`
}

type methodScore struct {
	Correct int     `json:"correct"`
	Shift   int     `json:"shift"`
	Ties    int     `json:"ties"`
	Loss    float64 `json:"loss"`
}

type scoreDoc struct {
	Bare struct {
		Input  string `json:"input"`
		Output string `json:"output"`
		SHA256 string `json:"sha256"`
	} `json:"bare"`
	Methods map[string]methodScore `json:"methods"`
}

type bankDoc struct {
	Kind   string   `json:"kind"`
	Source string   `json:"source"`
	Counts [][3]int `json:"counts"`
}

type logitRow struct {
	Key string
	N   int
	Z   [3]float64
}

func sha256File(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func readJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func readJSONL(path string) ([]logitRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []logitRow
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var tuple []json.RawMessage
		if err := json.Unmarshal([]byte(line), &tuple); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		if len(tuple) != 3 {
			return nil, fmt.Errorf("invalid tuple len %d in %s", len(tuple), path)
		}
		var r logitRow
		if err := json.Unmarshal(tuple[0], &r.Key); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tuple[1], &r.N); err != nil {
			return nil, err
		}
		var zs []float64
		if err := json.Unmarshal(tuple[2], &zs); err != nil {
			return nil, err
		}
		if len(zs) != 3 {
			return nil, fmt.Errorf("expected 3 logits in %s, got %d", path, len(zs))
		}
		r.Z = [3]float64{zs[0], zs[1], zs[2]}
		out = append(out, r)
	}
	return out, nil
}

func top3(a [3]float64) int {
	best := 0
	if a[1] > a[best] {
		best = 1
	}
	if a[2] > a[best] {
		best = 2
	}
	return best
}

func abcIndex(c byte) int {
	switch c {
	case 'A':
		return 0
	case 'B':
		return 1
	case 'C':
		return 2
	default:
		return -1
	}
}

// Auditor holds paths and loaded fixtures for one handoff phase (discovery or validation).
type Auditor struct {
	Root       string
	Validation bool
	BuildDir   string
	ResultsDir string
	Cases      casesDoc
	Manifest   manifestDoc
	Score      scoreDoc
	Out        io.Writer
}

// NewAuditor loads cases, manifest, and score fixtures for the requested phase.
func NewAuditor(root string, validation bool, out io.Writer) (*Auditor, error) {
	if out == nil {
		out = os.Stdout
	}
	sub := ""
	if validation {
		sub = "validation"
	}
	buildDir := filepath.Join(root, "build", "handoff", sub)
	resultsDir := filepath.Join(root, "handoff", "results", sub)
	a := &Auditor{
		Root:       root,
		Validation: validation,
		BuildDir:   buildDir,
		ResultsDir: resultsDir,
		Out:        out,
	}
	if err := readJSON(filepath.Join(buildDir, "cases.json"), &a.Cases); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(buildDir, "manifest.json"), &a.Manifest); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(buildDir, "score.json"), &a.Score); err != nil {
		return nil, err
	}
	return a, nil
}

// PanelChecks verifies disjoint histories, paired rooms, 4,608 forecasts, and all five snapshots.
func (a *Auditor) PanelChecks() error {
	rows := a.Cases.Rows
	q := a.Cases.Queries

	countsOK := len(rows) == 4608 && len(q) == 1152

	rowHist := make(map[string]bool, len(rows))
	for _, r := range rows {
		rowHist[r.History] = true
	}
	disjoint := true
	for _, r := range q {
		if rowHist[r.History] {
			disjoint = false
			break
		}
	}

	cellsBalanced := true
	checkSample := func(sample []caseRow, expectedPerCell int) bool {
		cellCounts := make(map[int]int, 288)
		type pair struct {
			cell int
			hist string
		}
		seen := make(map[pair]bool, len(sample))
		for _, x := range sample {
			cellCounts[x.Cell]++
			p := pair{x.Cell, x.History}
			if seen[p] {
				return false
			}
			seen[p] = true
			if len(x.History) < 2 {
				return false
			}
			c1 := abcIndex(x.History[len(x.History)-2])
			c2 := abcIndex(x.History[len(x.History)-1])
			if c1 < 0 || c2 < 0 || 3*c1+c2 != x.Cell%9 {
				return false
			}
		}
		if len(cellCounts) != 288 {
			return false
		}
		for c := 0; c < 288; c++ {
			if cellCounts[c] != expectedPerCell {
				return false
			}
		}
		return true
	}
	if !checkSample(rows, 16) || !checkSample(q, 4) {
		cellsBalanced = false
	}

	pairsValid := true
	for i, r := range q {
		peerIdx := i - 36
		if (i/36)%2 == 0 {
			peerIdx = i + 36
		}
		if peerIdx < 0 || peerIdx >= len(q) {
			pairsValid = false
			break
		}
		paired := q[peerIdx]
		if paired.History != r.History || paired.Cell/9 != (r.Cell/9)^1 {
			pairsValid = false
			break
		}
	}

	hashesValid := true
	for _, name := range []string{"teacher", "bare"} {
		inDigest, err := sha256File(filepath.Join(a.BuildDir, name+".in"))
		if err != nil {
			return err
		}
		outDigest, err := sha256File(filepath.Join(a.ResultsDir, name+".jsonl"))
		if err != nil {
			return err
		}
		wantIn := a.Manifest.Input
		wantOut := a.Manifest.SHA256
		if wantOut == "" {
			wantOut = a.Manifest.Output
		}
		if name == "bare" {
			wantIn = a.Score.Bare.Input
			wantOut = a.Score.Bare.SHA256
			if wantOut == "" {
				wantOut = a.Score.Bare.Output
			}
		}
		if inDigest != wantIn || outDigest != wantOut {
			hashesValid = false
			break
		}
	}

	votes, err := readJSONL(filepath.Join(a.ResultsDir, "teacher.jsonl"))
	if err != nil {
		return err
	}
	banksMatch := len(votes) == 4608
	if banksMatch {
		for i, r := range rows {
			sum := 0
			for _, c := range r.Counts {
				sum += c
			}
			if r.Key != votes[i].Key || sum != 12 {
				banksMatch = false
				break
			}
		}
	}
	if banksMatch {
		keys := make([]string, 0, len(a.Manifest.Versions))
		for k := range a.Manifest.Versions {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, nStr := range keys {
			v := a.Manifest.Versions[nStr]
			nVal, err := strconv.Atoi(nStr)
			if err != nil {
				return err
			}
			gotDigest, err := sha256File(filepath.Join(a.BuildDir, v.File))
			if err != nil {
				return err
			}
			if gotDigest != v.SHA256 {
				banksMatch = false
				break
			}
			var bank bankDoc
			if err := readJSON(filepath.Join(a.BuildDir, v.File), &bank); err != nil {
				return err
			}
			if bank.Kind != "memoria-qwen3-votes-v1" || bank.Source != a.Manifest.Source || len(bank.Counts) != 288 {
				banksMatch = false
				break
			}
			expected := make([][3]int, 288)
			for i, vote := range votes {
				if i%16 < nVal {
					expected[rows[i].Cell][top3(vote.Z)]++
				}
			}
			for c := 0; c < 288; c++ {
				if expected[c] != bank.Counts[c] {
					banksMatch = false
					break
				}
			}
			if !banksMatch {
				break
			}
		}
	}

	verdict, err := policy.EvaluatePanelIntegrity(countsOK, disjoint, cellsBalanced, pairsValid, hashesValid, banksMatch)
	if err != nil {
		return err
	}
	if verdict.Tag() == policy.AuditVerdictTagAuditFail {
		reason, _ := verdict.AuditFailReason()
		return errors.New("panel_checks failed: " + reason.String())
	}
	fmt.Fprintln(a.Out, "Verified disjoint histories, paired rooms, 4,608 forecasts and all five snapshots.")
	return nil
}

// Measure independently rescores all numeric, wrong-room, and direct baselines in log space.
func (a *Auditor) Measure() error {
	bareRows, err := readJSONL(filepath.Join(a.ResultsDir, "bare.jsonl"))
	if err != nil {
		return err
	}
	raw := make(map[string][3]float64, len(bareRows))
	for _, r := range bareRows {
		raw[r.Key] = r.Z
	}
	var answers [][2]int
	if err := readJSON(filepath.Join(a.BuildDir, "answers.json"), &answers); err != nil {
		return err
	}
	q := a.Cases.Queries
	rows := a.Cases.Rows
	if len(answers) != len(q) || len(q) != 1152 {
		return fmt.Errorf("expected 1152 answers and queries, got %d/%d", len(answers), len(q))
	}

	check := func(name string, logs [][3]float64) error {
		actual, ok := a.Score.Methods[name]
		if !ok {
			return fmt.Errorf("missing method %q in score.json", name)
		}
		correct, shift, ties := 0, 0, 0
		loss := 0.0
		if len(logs) == len(q) {
			for i, z := range logs {
				y := answers[i][0]
				sh := answers[i][1]
				k := top3(z)
				if k == y {
					correct++
				}
				if k == sh {
					shift++
				}
				eq := 0
				for _, x := range z {
					if x == z[k] {
						eq++
					}
				}
				if eq > 1 {
					ties++
				}
				sumExp := math.Exp(z[0]-z[k]) + math.Exp(z[1]-z[k]) + math.Exp(z[2]-z[k])
				loss += math.Log(sumExp) + z[k] - z[y]
			}
		}
		roundedLoss := math.RoundToEven((loss/float64(len(q)))*1e6) / 1e6
		verdict, err := policy.EvaluateScoreMatch(
			len(logs) == len(q),
			actual.Correct == correct,
			actual.Shift == shift,
			actual.Ties == ties,
			math.Abs(actual.Loss-roundedLoss) < 1e-9,
		)
		if err != nil {
			return err
		}
		if verdict.Tag() == policy.ScoreVerdictTagScoreMismatch {
			reason, _ := verdict.ScoreMismatchReason()
			return fmt.Errorf("score %s mismatch (%s): actual=%+v got=(%d,%d,%d,%.6f)",
				name, reason.String(), actual, correct, shift, ties, roundedLoss)
		}
		return nil
	}

	bareLogs := make([][3]float64, len(q))
	for i, r := range q {
		bareLogs[i] = raw[r.Key]
	}
	if err := check("bare", bareLogs); err != nil {
		return err
	}

	if !a.Validation {
		textRows, err := readJSONL(filepath.Join(a.ResultsDir, "text.jsonl"))
		if err != nil {
			return err
		}
		texts := make(map[string][3]float64, len(textRows))
		for _, r := range textRows {
			texts[r.Key] = r.Z
		}
		var keys []string
		if err := readJSON(filepath.Join(a.BuildDir, "keys.json"), &keys); err != nil {
			return err
		}
		textLogs := make([][3]float64, len(keys))
		for i, k := range keys {
			textLogs[i] = texts[k]
		}
		if err := check("text", textLogs); err != nil {
			return err
		}
	}

	verKeys := make([]string, 0, len(a.Manifest.Versions))
	for k := range a.Manifest.Versions {
		verKeys = append(verKeys, k)
	}
	sort.Strings(verKeys)
	for _, nStr := range verKeys {
		nVal, err := strconv.Atoi(nStr)
		if err != nil {
			return err
		}
		var bank bankDoc
		if err := readJSON(filepath.Join(a.BuildDir, a.Manifest.Versions[nStr].File), &bank); err != nil {
			return err
		}
		v := bank.Counts
		logs := map[string][][3]float64{
			"numeric":  make([][3]float64, 0, len(q)),
			"swap":     make([][3]float64, 0, len(q)),
			"teacher":  make([][3]float64, 0, len(q)),
			"observed": make([][3]float64, 0, len(q)),
			"soft":     make([][3]float64, 0, len(q)),
			"mismatch": make([][3]float64, 0, len(q)),
		}
		for _, r := range q {
			i := r.Cell
			other := ((i/9)^1)*9 + i%9
			z := raw[r.Key]
			for _, spec := range []struct {
				key string
				j   int
				t   float64
			}{
				{"numeric", i, 1},
				{"swap", other, 1},
				{"soft", i, 8},
				{"mismatch", other, 8},
			} {
				var out [3]float64
				for k := 0; k < 3; k++ {
					out[k] = z[k]/spec.t + math.Log(float64(v[spec.j][k]+1))
				}
				logs[spec.key] = append(logs[spec.key], out)
			}
			var tLog [3]float64
			for k := 0; k < 3; k++ {
				tLog[k] = math.Log(float64(v[i][k] + 1))
			}
			logs["teacher"] = append(logs["teacher"], tLog)

			var obsSum [3]int
			for _, obs := range rows[i*16 : i*16+nVal] {
				for k := 0; k < 3; k++ {
					obsSum[k] += obs.Counts[k]
				}
			}
			var obsLog [3]float64
			for k := 0; k < 3; k++ {
				obsLog[k] = math.Log(float64(1 + obsSum[k]))
			}
			logs["observed"] = append(logs["observed"], obsLog)
		}
		for _, key := range []string{"numeric", "swap", "teacher", "observed", "soft", "mismatch"} {
			if err := check(key+nStr, logs[key]); err != nil {
				return err
			}
		}
	}
	fmt.Fprintln(a.Out, "Independent log-space scoring matches all numeric, wrong-room and direct baselines.")
	return nil
}

// Isolation verifies batch-lane and single-sequence inference isolation.
func (a *Auditor) Isolation() error {
	for _, spec := range []struct{ name, unit string }{
		{"teacher", "unit"},
		{"bare", "solo"},
	} {
		batches, err := readJSONL(filepath.Join(a.ResultsDir, spec.name+".jsonl"))
		if err != nil {
			return err
		}
		if a.Validation {
			lanes, err := readJSONL(filepath.Join(a.ResultsDir, spec.name+"-lanes.jsonl"))
			if err != nil {
				return err
			}
			countOK := len(lanes) == 64 && len(batches) >= 8
			headerMatch := countOK
			scoreMatch := countOK
			if countOK {
				for i := 0; i < 8; i++ {
					la, lb := lanes[i*8+i], batches[i]
					if la.Key != lb.Key || la.N != lb.N {
						headerMatch = false
					}
					for k := 0; k < 3; k++ {
						if math.Abs(la.Z[k]-lb.Z[k]) >= 1e-4 {
							scoreMatch = false
						}
					}
				}
			}
			verdict, err := policy.EvaluateIsolation(countOK, headerMatch, scoreMatch)
			if err != nil {
				return err
			}
			if verdict.Tag() == policy.IsolationVerdictTagIsolationFail {
				reason, _ := verdict.IsolationFailReason()
				return fmt.Errorf("isolation %s failed: %s", spec.name, reason.String())
			}
		} else {
			single, err := readJSONL(filepath.Join(a.ResultsDir, spec.unit+".jsonl"))
			if err != nil {
				return err
			}
			countOK := len(single) == 16 && len(batches) >= 16
			headerMatch := countOK
			scoreMatch := countOK
			if countOK {
				for i := 0; i < 16; i++ {
					if single[i].Key != batches[i].Key || single[i].N != batches[i].N {
						headerMatch = false
					}
					if top3(single[i].Z) != top3(batches[i].Z) {
						scoreMatch = false
					}
				}
			}
			verdict, err := policy.EvaluateIsolation(countOK, headerMatch, scoreMatch)
			if err != nil {
				return err
			}
			if verdict.Tag() == policy.IsolationVerdictTagIsolationFail {
				reason, _ := verdict.IsolationFailReason()
				return fmt.Errorf("isolation %s failed: %s", spec.name, reason.String())
			}
		}
	}
	fmt.Fprintln(a.Out, "Sequence checks passed.")
	return nil
}

// BuildCheckBatch holds each of the 8 lanes fixed in turn and replaces its 7 batch companions.
func BuildCheckBatch(rows []string) ([]string, error) {
	if len(rows) < 16 {
		return nil, fmt.Errorf("check-batch requires at least 16 rows, got %d", len(rows))
	}
	out := make([]string, 0, 64)
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			src, err := policy.SelectBatchLane(i == j)
			if err != nil {
				return nil, err
			}
			if src == policy.BatchLaneSourceLaneOriginal {
				out = append(out, rows[j])
			} else {
				out = append(out, rows[8+j])
			}
		}
	}
	return out, nil
}
