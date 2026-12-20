// Package compose implements rollout, scoring, holdout/merge verification, and independent audit
// for the multi-stage Memoria route composition experiments.
package compose

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/compose/internal/policy"
)

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func sha256File(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return sha256Hex(raw), nil
}

func shortDigest(s string) string {
	return sha256Hex([]byte(s))[:20]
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

func marshalIndentNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type rolloutItem struct {
	Key     string
	Prompt  string
	Choices []string
}

type pairRow struct {
	Key  string
	Text string
}

type logitRow struct {
	ID string
	N  int
	Z  [3]float64
}

func readPairJSONL(path string) ([]pairRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []pairRow
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var arr [2]string
		if err := json.Unmarshal([]byte(line), &arr); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		out = append(out, pairRow{Key: arr[0], Text: arr[1]})
	}
	return out, nil
}

func readLogitJSONL(path string) ([]logitRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []logitRow
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var tuple []json.RawMessage
		if err := json.Unmarshal([]byte(line), &tuple); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		if len(tuple) != 3 {
			return nil, fmt.Errorf("unexpected tuple len %d in %s", len(tuple), path)
		}
		var r logitRow
		if err := json.Unmarshal(tuple[0], &r.ID); err != nil {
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

func topFloat3(z [3]float64) int {
	best := 0
	if z[1] > z[best] {
		best = 1
	}
	if z[2] > z[best] {
		best = 2
	}
	return best
}

func topInt3(z [3]int) int {
	best := 0
	if z[1] > z[best] {
		best = 1
	}
	if z[2] > z[best] {
		best = 2
	}
	return best
}

// RolloutRequests builds the constrained greedy rollout prompts from student.in in dir.
func RolloutRequests(dir string, arrows bool) ([]rolloutItem, error) {
	pairs, err := readPairJSONL(filepath.Join(dir, "student.in"))
	if err != nil {
		return nil, err
	}
	var rows []rolloutItem
	for _, p := range pairs {
		dec, err := policy.EvaluateRolloutPrompt(
			strings.HasPrefix(p.Text, "<|im_start|>user\nFollow"),
			strings.Contains(p.Text, "unknown"),
			strings.Contains(p.Text, "order.\nStage 1:"),
			strings.Contains(p.Text, "Stage 3:"),
		)
		if err != nil {
			return nil, err
		}
		if dec == policy.PromptDecisionPromptSkip {
			continue
		}
		hops := 2
		choices := []string{"XYZ", "ABC"}
		if dec == policy.PromptDecisionPromptThreeHop {
			hops = 3
			choices = []string{"PQR", "XYZ", "ABC"}
		}
		start, tail, ok := strings.Cut(p.Text, ". Where do you end after stage ")
		if !ok || !strings.HasPrefix(tail, strconv.Itoa(hops)+"?") {
			return nil, fmt.Errorf("malformed prompt tail for key %s", p.Key)
		}
		prompt := start + ". Give the output of each stage in order, one symbol per stage.<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\nStage 1:\n"
		if arrows {
			symbol := start[len(start)-1:]
			prompt = start + ". Complete the route. Separate the symbols with arrows.<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n" + symbol + " -> "
		}
		rows = append(rows, rolloutItem{Key: p.Key, Prompt: prompt, Choices: choices})
	}
	return rows, nil
}

// RunRollout generates step{1..3}.in or arrow{1..3}.in and replays (or executes) each stage.
func RunRollout(dir string, execute, arrows bool) error {
	pending, err := RolloutRequests(dir, arrows)
	if err != nil {
		return err
	}
	prefix := "step"
	if arrows {
		prefix = "arrow"
	}
	for stage := 1; stage <= 3; stage++ {
		base := filepath.Join(dir, fmt.Sprintf("%s%d", prefix, stage))
		inPath := base + ".in"
		jsonlPath := base + ".jsonl"

		var inBuf bytes.Buffer
		queries := make([][3]string, len(pending))
		for i, item := range pending {
			q := [3]string{shortDigest(item.Prompt), item.Prompt, item.Choices[0]}
			queries[i] = q
			line, err := marshalCompact(q)
			if err != nil {
				return err
			}
			inBuf.Write(line)
			inBuf.WriteByte('\n')
		}
		if err := os.WriteFile(inPath, inBuf.Bytes(), 0o644); err != nil {
			return err
		}
		if execute {
			inFile, err := os.Open(inPath)
			if err != nil {
				return err
			}
			outFile, err := os.Create(jsonlPath)
			if err != nil {
				_ = inFile.Close()
				return err
			}
			cmd := exec.Command("./reader", "Qwen3-8B-Q8_0.gguf", "8")
			cmd.Dir = dir
			cmd.Stdin = inFile
			cmd.Stdout = outFile
			cmd.Stderr = os.Stderr
			runErr := cmd.Run()
			_ = inFile.Close()
			_ = outFile.Close()
			if runErr != nil {
				return runErr
			}
		}
		results, err := readLogitJSONL(jsonlPath)
		if err != nil {
			return err
		}
		if len(results) != len(pending) {
			return fmt.Errorf("stage %d result count %d != pending %d", stage, len(results), len(pending))
		}
		var following []rolloutItem
		for i, item := range pending {
			r := results[i]
			if r.ID != queries[i][0] || r.N <= 0 || r.N > 128 {
				return fmt.Errorf("stage %d row %d mismatch id=%s n=%d", stage, i, r.ID, r.N)
			}
			for _, x := range r.Z {
				if math.IsNaN(x) || math.IsInf(x, 0) {
					return fmt.Errorf("stage %d row %d non-finite logit", stage, i)
				}
			}
			if len(item.Choices) > 1 {
				sym := item.Choices[0][topFloat3(r.Z)]
				sep := fmt.Sprintf("\nStage %d:\n", stage+1)
				if arrows {
					sep = " -> "
				}
				following = append(following, rolloutItem{
					Key:     item.Key,
					Prompt:  item.Prompt + string(sym) + sep,
					Choices: item.Choices[1:],
				})
			}
		}
		pending = following
	}
	if len(pending) != 0 {
		return errors.New("rollout ended with pending items")
	}
	return nil
}
