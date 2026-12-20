package compose

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/compose/internal/policy"
)

var lastSixRe = regexp.MustCompile(`Last six: [ABC]( [ABC]){5}[.]`)

type composeManifest struct {
	Input     string `json:"input"`
	Output    string `json:"output"`
	Snapshots []struct {
		File   string `json:"file"`
		Digest string `json:"digest"`
	} `json:"snapshots"`
}

type composeScoreSummary struct {
	Hashes map[string]string `json:"hashes"`
	Panels map[string]struct {
		N        int `json:"n"`
		Readouts map[string]struct {
			Correct int `json:"correct"`
		} `json:"readouts"`
	} `json:"panels"`
}

// AuditTeacher verifies every one-step teacher input and recovers all three snapshots from raw votes.
func AuditTeacher(dir string, stdout io.Writer) ([][][]int, error) {
	if stdout == nil {
		stdout = os.Stdout
	}
	var manifest composeManifest
	if raw, err := os.ReadFile(filepath.Join(dir, "manifest.json")); err != nil {
		return nil, err
	} else if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	inHash, err := sha256File(filepath.Join(dir, "teacher.in"))
	if err != nil {
		return nil, err
	}
	outHash, err := sha256File(filepath.Join(dir, "teacher.jsonl"))
	if err != nil {
		return nil, err
	}
	if inHash != manifest.Input || outHash != manifest.Output {
		return nil, errors.New("teacher input/output hash mismatch")
	}
	data, err := readPairJSONL(filepath.Join(dir, "teacher.in"))
	if err != nil {
		return nil, err
	}
	logits, err := readLogitJSONL(filepath.Join(dir, "teacher.jsonl"))
	if err != nil {
		return nil, err
	}
	if len(data) != 3456 || len(logits) != 3456 {
		return nil, fmt.Errorf("expected 3456 teacher rows, got %d/%d", len(data), len(logits))
	}

	counts := make([][][3]int, 3)
	for s := 0; s < 3; s++ {
		counts[s] = make([][3]int, 288)
	}
	forbidden := []string{"Stage", "Start at", " -> ", "unknown", "route", "map:"}
	for j := 0; j < len(data); j++ {
		wantID := fmt.Sprintf("t%d", j)
		if data[j].Key != wantID || logits[j].ID != wantID {
			return nil, fmt.Errorf("teacher id mismatch at %d", j)
		}
		prompt := data[j].Text
		if strings.Count(prompt, "<|im_start|>user") != 1 || strings.Count(prompt, "%") != 3 || !lastSixRe.MatchString(prompt) {
			return nil, fmt.Errorf("teacher prompt format error at %d", j)
		}
		for _, w := range forbidden {
			if strings.Contains(prompt, w) {
				return nil, fmt.Errorf("teacher prompt leaked %q at %d", w, j)
			}
		}
		for _, x := range logits[j].Z {
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return nil, fmt.Errorf("non-finite teacher logit at %d", j)
			}
		}
		block := (j / 8) / 27
		rem := (j / 8) % 27
		stage := rem / 9
		pos := rem % 9
		counts[stage][9*block+pos][topFloat3(logits[j].Z)]++
	}

	saved := make([][][]int, 3)
	for j, meta := range manifest.Snapshots {
		h, err := sha256File(filepath.Join(dir, meta.File))
		if err != nil {
			return nil, err
		}
		if h != meta.Digest {
			return nil, fmt.Errorf("snapshot %s digest mismatch", meta.File)
		}
		var doc stageBank
		raw, err := os.ReadFile(filepath.Join(dir, meta.File))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		if doc.Kind != "memoria-qwen3-votes-v1" || len(doc.Counts) != 288 {
			return nil, fmt.Errorf("invalid snapshot %s", meta.File)
		}
		for c := 0; c < 288; c++ {
			if doc.Counts[c] != counts[j][c] {
				return nil, fmt.Errorf("snapshot %s count mismatch at %d", meta.File, c)
			}
		}
		saved[j] = make([][]int, 16)
		for b := 0; b < 16; b++ {
			saved[j][b] = make([]int, 9)
			for p := 0; p < 9; p++ {
				saved[j][b][p] = topInt3(counts[j][b*9+p])
			}
		}
	}
	fmt.Fprintln(stdout, "Verified every one-step teacher input and recovered all three snapshots from raw votes.")
	return saved, nil
}

// AuditCrossed verifies all local and depth 2/3 crossed prompts and incomplete prompt label balance.
func AuditCrossed(dir string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	saved, err := AuditTeacher(dir, stdout)
	if err != nil {
		return err
	}
	var truth []int
	if raw, err := os.ReadFile(filepath.Join(dir, "truth.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &truth); err != nil {
		return err
	}
	var idx indexDoc
	if raw, err := os.ReadFile(filepath.Join(dir, "index.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &idx); err != nil {
		return err
	}
	items, err := readPairJSONL(filepath.Join(dir, "student.in"))
	if err != nil {
		return err
	}
	prompts := make(map[string]string, len(items))
	for _, it := range items {
		if shortDigest(it.Text) != it.Key {
			return fmt.Errorf("student.in digest mismatch for %s", it.Key)
		}
		if _, dup := prompts[it.Key]; dup {
			return fmt.Errorf("duplicate student.in key %s", it.Key)
		}
		prompts[it.Key] = it.Text
	}
	if len(idx.Local) != 432 {
		return fmt.Errorf("expected 432 local prompts, got %d", len(idx.Local))
	}
	letters := [4]string{"123", "PQR", "XYZ", "ABC"}
	for i, key := range idx.Local {
		stage := (i / 9) % 3
		text := prompts[key]
		if strings.Count(text, " -> ") != 3 || strings.Contains(text, "Stage") {
			return fmt.Errorf("malformed local prompt %d", i)
		}
		if !strings.Contains(text, fmt.Sprintf("Input: %c.", letters[stage][i%3])) {
			return fmt.Errorf("local input symbol mismatch at %d", i)
		}
		pairs := pairArrowRe.FindAllStringSubmatch(text, -1)
		srcs := make([]byte, len(pairs))
		for k, m := range pairs {
			srcs[k] = m[1][0]
			pos := ((i%9)/3)*3 + strings.IndexByte(letters[stage], m[1][0])
			if m[2][0] != "ABC"[saved[stage][i/27][pos]] {
				return fmt.Errorf("local mapping mismatch at %d", i)
			}
		}
		sort.Slice(srcs, func(a, b int) bool { return srcs[a] < srcs[b] })
		want := []byte(letters[stage])
		sort.Slice(want, func(a, b int) bool { return want[a] < want[b] })
		if string(srcs) != string(want) {
			return fmt.Errorf("local domain mismatch at %d", i)
		}
	}

	for _, h := range []int{2, 3} {
		var cases []composeCase
		for _, r := range idx.Cases {
			if r.H == h {
				cases = append(cases, r)
			}
		}
		expectedLen := 16
		for k := 0; k < h+1; k++ {
			expectedLen *= 3
		}
		if len(cases) != expectedLen {
			return fmt.Errorf("depth %d case count %d != %d", h, len(cases), expectedLen)
		}
		seen := map[string]bool{}
		hidden := map[string][3]int{}
		for _, q := range cases {
			var kb strings.Builder
			fmt.Fprintf(&kb, "%d:%d", q.B, q.Start)
			for _, v := range q.Choices {
				fmt.Fprintf(&kb, ":%d", v)
			}
			kStr := kb.String()
			if seen[kStr] {
				return fmt.Errorf("duplicate depth %d case %s", h, kStr)
			}
			seen[kStr] = true

			text := prompts[q.Full]
			if strings.Count(text, " -> ") != 3*h || !strings.Contains(text, fmt.Sprintf("Start at %c.", letters[3-h][q.Start])) {
				return fmt.Errorf("full prompt check failed for %s", q.Full)
			}
			var stages []string
			for _, line := range strings.Split(text, "\n") {
				if strings.HasPrefix(line, "Stage ") {
					stages = append(stages, line)
				}
			}
			if len(stages) != h {
				return fmt.Errorf("expected %d stage lines, got %d", h, len(stages))
			}
			rev := make([]string, len(stages))
			for j := range stages {
				rev[j] = stages[len(stages)-1-j]
			}
			if prompts[q.Reverse] != strings.Replace(text, strings.Join(stages, "\n"), strings.Join(rev, "\n"), 1) {
				return errors.New("reverse prompt mismatch")
			}
			x := q.Start
			for j, v := range q.Choices {
				line := stages[j]
				stage := 3 - h + j
				pairs := pairArrowRe.FindAllStringSubmatch(line, -1)
				srcs := make([]byte, len(pairs))
				for k, m := range pairs {
					srcs[k] = m[1][0]
					idxInStage := strings.IndexByte(letters[stage], m[1][0])
					if m[2][0] != letters[stage+1][saved[stage][q.B][3*v+idxInStage]] {
						return errors.New("stage edge disagrees with teacher bank")
					}
				}
				sort.Slice(srcs, func(a, b int) bool { return srcs[a] < srcs[b] })
				want := []byte(letters[stage])
				sort.Slice(want, func(a, b int) bool { return want[a] < want[b] })
				if string(srcs) != string(want) {
					return errors.New("stage domain mismatch")
				}
				if prompts[q.Omit[j]] != strings.Replace(text, line, fmt.Sprintf("Stage %d: unknown", j+1), 1) {
					return errors.New("omit prompt mismatch")
				}
				x = truth[q.B*27+stage*9+v*3+x]
			}
			for _, hk := range append(append([]string{}, q.Omit...), q.Bare) {
				c := hidden[hk]
				c[x]++
				hidden[hk] = c
			}
		}
		balanceOK := len(seen) == expectedLen
		for _, c := range hidden {
			if c[0] != c[1] || c[1] != c[2] {
				balanceOK = false
				break
			}
		}
		v, err := policy.EvaluateComposeAudit(true, balanceOK, true, true)
		if err != nil {
			return err
		}
		if v.Tag() == policy.AuditVerdictTagAuditFail {
			reason, _ := v.AuditFailReason()
			return errors.New(reason.String())
		}
		fmt.Fprintf(stdout, "Depth %d all cases covered. Every incomplete prompt has exactly balanced labels.\n", h)
	}
	return nil
}

// AuditMetrics independently rescores single-pass predictions and omissions against score.json.
func AuditMetrics(dir string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	var score composeScoreSummary
	if raw, err := os.ReadFile(filepath.Join(dir, "score.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &score); err != nil {
		return err
	}
	hashesOK := true
	for name, want := range score.Hashes {
		got, err := sha256File(filepath.Join(dir, name))
		if err != nil || got != want {
			hashesOK = false
			break
		}
	}
	var idx indexDoc
	if raw, err := os.ReadFile(filepath.Join(dir, "index.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &idx); err != nil {
		return err
	}
	var ys [][4]int
	if raw, err := os.ReadFile(filepath.Join(dir, "paths.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &ys); err != nil {
		return err
	}
	studentRows, err := readLogitJSONL(filepath.Join(dir, "student.jsonl"))
	if err != nil {
		return err
	}
	logits := make(map[string]int, len(studentRows))
	for _, r := range studentRows {
		logits[r.ID] = topFloat3(r.Z)
	}

	metricsOK := true
	for _, h := range []int{2, 3} {
		panel := score.Panels[strconv.Itoa(h)]
		names := []string{"full", "reverse", "bare"}
		for i := 0; i < h; i++ {
			names = append(names, fmt.Sprintf("omit%d", i))
		}
		for _, name := range names {
			count := 0
			for i, q := range idx.Cases {
				if q.H != h {
					continue
				}
				var key string
				switch {
				case strings.HasPrefix(name, "omit"):
					key = q.Omit[int(name[len(name)-1]-'0')]
				case name == "full":
					key = q.Full
				case name == "reverse":
					key = q.Reverse
				case name == "bare":
					key = q.Bare
				}
				if logits[key] == ys[i][0] {
					count++
				}
			}
			if count != panel.Readouts[name].Correct {
				metricsOK = false
			}
			if (strings.HasPrefix(name, "omit") || name == "bare") && count*3 != panel.N {
				metricsOK = false
			}
		}
	}
	v, err := policy.EvaluateComposeAudit(hashesOK, true, metricsOK, true)
	if err != nil {
		return err
	}
	if v.Tag() == policy.AuditVerdictTagAuditFail {
		reason, _ := v.AuditFailReason()
		return errors.New(reason.String())
	}
	fmt.Fprintln(stdout, "Independent exact rescoring of single-pass predictions and omissions passed.")
	return nil
}

// AuditStates reconstructs every intermediate rollout prefix without consulting the actual route.
func AuditStates(dir string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	studentIn, err := readPairJSONL(filepath.Join(dir, "student.in"))
	if err != nil {
		return err
	}
	type kv struct{ k, s string }
	var forwardOrder []kv
	for _, p := range studentIn {
		if strings.Contains(p.Text, "order.\nStage 1:") && !strings.Contains(p.Text, "unknown") {
			head, _, _ := strings.Cut(p.Text, ". Where do you end")
			forwardOrder = append(forwardOrder, kv{k: p.Key, s: head})
		}
	}
	var score composeScoreSummary
	if raw, err := os.ReadFile(filepath.Join(dir, "score.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &score); err != nil {
		return err
	}
	var idx indexDoc
	if raw, err := os.ReadFile(filepath.Join(dir, "index.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &idx); err != nil {
		return err
	}
	var ys [][4]int
	if raw, err := os.ReadFile(filepath.Join(dir, "paths.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &ys); err != nil {
		return err
	}

	statesOK := true
	for _, fmtName := range []string{"step", "arrow"} {
		trails := make(map[string][]int, len(forwardOrder))
		for stage := 0; stage < 3; stage++ {
			inRaw, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%s%d.in", fmtName, stage+1)))
			if err != nil {
				return err
			}
			inLines := strings.Split(strings.TrimRight(string(inRaw), "\n"), "\n")
			outputs, err := readLogitJSONL(filepath.Join(dir, fmt.Sprintf("%s%d.jsonl", fmtName, stage+1)))
			if err != nil {
				return err
			}
			var pending []kv
			for _, item := range forwardOrder {
				if stage < 2 || strings.Contains(item.s, "Stage 3:") {
					pending = append(pending, item)
				}
			}
			if len(pending) != len(inLines) || len(pending) != len(outputs) {
				statesOK = false
				break
			}
			for i, item := range pending {
				var inp [3]string
				if err := json.Unmarshal([]byte(inLines[i]), &inp); err != nil {
					return err
				}
				uid, text, alphabet := inp[0], inp[1], inp[2]
				out := outputs[i]
				if uid != out.ID || uid != shortDigest(text) {
					statesOK = false
				}
				for _, x := range out.Z {
					if math.IsNaN(x) || math.IsInf(x, 0) {
						statesOK = false
					}
				}
				valid := []string{"XYZ", "ABC"}
				if strings.Contains(item.s, "Stage 3:") {
					valid = []string{"PQR", "XYZ", "ABC"}
				}
				if alphabet != valid[stage] || !strings.HasPrefix(text, item.s+". ") || strings.Count(text, "<|im_start|>assistant") != 1 {
					statesOK = false
				}
				parts := strings.Split(text, "</think>\n\n")
				partial := parts[len(parts)-1]
				traceChars := make([]string, len(trails[item.k]))
				for j, x := range trails[item.k] {
					traceChars[j] = string(valid[j][x])
				}
				var expected string
				if fmtName == "step" {
					var sb strings.Builder
					for j, v := range traceChars {
						fmt.Fprintf(&sb, "Stage %d:\n%s\n", j+1, v)
					}
					fmt.Fprintf(&sb, "Stage %d:\n", stage+1)
					expected = sb.String()
				} else {
					segs := make([]string, 0, len(traceChars)+2)
					segs = append(segs, item.s[len(item.s)-1:])
					segs = append(segs, traceChars...)
					segs = append(segs, "")
					expected = strings.Join(segs, " -> ")
				}
				if partial != expected {
					statesOK = false
				}
				trails[item.k] = append(trails[item.k], topFloat3(out.Z))
			}
		}
		readoutName := "sequence"
		if fmtName == "arrow" {
			readoutName = "arrow"
		}
		for _, h := range []int{2, 3} {
			success := 0
			for i, q := range idx.Cases {
				if q.H != h {
					continue
				}
				t := trails[q.Full]
				if len(t) > 0 && t[len(t)-1] == ys[i][0] {
					success++
				}
			}
			if success != score.Panels[strconv.Itoa(h)].Readouts[readoutName].Correct {
				statesOK = false
			}
		}
	}
	v, err := policy.EvaluateComposeAudit(true, true, true, statesOK)
	if err != nil {
		return err
	}
	if v.Tag() == policy.AuditVerdictTagAuditFail {
		reason, _ := v.AuditFailReason()
		return errors.New(reason.String())
	}
	fmt.Fprintln(stdout, "Every intermediate input carried only the model’s previous predictions.")
	return nil
}
