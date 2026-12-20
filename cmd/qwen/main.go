// Command qwen verifies pinned Qwen model artifacts and runs or validates isolated ABC forward-pass jobs.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/WillBeebe/memoria/cmd/qwen/internal/policy"
)

const (
	pinnedSafetensorsSHA = "f2d29621aab300336ad645567ff38c42aac755513006ef4e8a579cf7ef5256d8"
	pinnedTokenizerSHA   = "aeb13307a71acd8fe81861d94ad54ab689df773318809eed3cbe794b4492dae4"
)

type promptJob struct {
	Key    string
	Prompt string
}

type logitEntry struct {
	Key      string
	TokenLen int
	Logits   [3]float64
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func verifyModelFolder(folder string) error {
	sHash, err := sha256File(filepath.Join(folder, "model.safetensors"))
	if err != nil {
		return err
	}
	tHash, err := sha256File(filepath.Join(folder, "tokenizer.json"))
	if err != nil {
		return err
	}
	v, err := policy.EvaluateModelArtifacts(sHash == pinnedSafetensorsSHA, tHash == pinnedTokenizerSHA)
	if err != nil {
		return err
	}
	if v.Tag() == policy.QwenVerdictTagQwenFail {
		reason, _ := v.QwenFailReason()
		return errors.New(reason.String())
	}
	return nil
}

func loadPromptJobs(path string) ([]promptJob, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var tuples [][2]string
	if err := json.Unmarshal(raw, &tuples); err != nil {
		return nil, err
	}
	jobs := make([]promptJob, len(tuples))
	for i, tup := range tuples {
		sum := sha256.Sum256([]byte(tup[1]))
		keyOK := hex.EncodeToString(sum[:]) == tup[0]
		v, err := policy.EvaluateLogitRecord(keyOK, true, true)
		if err != nil {
			return nil, err
		}
		if v.Tag() == policy.QwenVerdictTagQwenFail {
			reason, _ := v.QwenFailReason()
			return nil, fmt.Errorf("prompt %d: %s", i, reason.String())
		}
		jobs[i] = promptJob{Key: tup[0], Prompt: tup[1]}
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		return len(jobs[i].Prompt) < len(jobs[j].Prompt)
	})
	return jobs, nil
}

func validateLogitRecord(promptMap map[string]string, rec logitEntry) error {
	_, keyOK := promptMap[rec.Key]
	finite := true
	for _, x := range rec.Logits {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			finite = false
		}
	}
	v, err := policy.EvaluateLogitRecord(keyOK, rec.TokenLen > 0, finite)
	if err != nil {
		return err
	}
	if v.Tag() == policy.QwenVerdictTagQwenFail {
		reason, _ := v.QwenFailReason()
		return errors.New(reason.String())
	}
	return nil
}

func verifyLogitsFile(promptsPath, logitsPath string) (int, error) {
	jobs, err := loadPromptJobs(promptsPath)
	if err != nil {
		return 0, err
	}
	promptMap := make(map[string]string, len(jobs))
	for _, j := range jobs {
		promptMap[j.Key] = j.Prompt
	}
	raw, err := os.ReadFile(logitsPath)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var tuple []json.RawMessage
		if err := json.Unmarshal([]byte(line), &tuple); err != nil || len(tuple) != 3 {
			return 0, fmt.Errorf("invalid logit line %d", count+1)
		}
		var rec logitEntry
		var zs []float64
		if err := json.Unmarshal(tuple[0], &rec.Key); err != nil {
			return 0, err
		}
		if err := json.Unmarshal(tuple[1], &rec.TokenLen); err != nil {
			return 0, err
		}
		if err := json.Unmarshal(tuple[2], &zs); err != nil || len(zs) != 3 {
			return 0, fmt.Errorf("expected 3 logits on line %d", count+1)
		}
		rec.Logits = [3]float64{zs[0], zs[1], zs[2]}
		if err := validateLogitRecord(promptMap, rec); err != nil {
			return 0, fmt.Errorf("line %d: %w", count+1, err)
		}
		count++
	}
	if count != len(jobs) {
		return 0, fmt.Errorf("logits count %d != prompts count %d", count, len(jobs))
	}
	return count, nil
}

func queryLogprobsHTTP(ctx context.Context, client *http.Client, endpoint, apiKey, model, prompt string) (int, [3]float64, error) {
	payload := map[string]any{
		"model":        model,
		"messages":     []map[string]string{{"role": "user", "content": prompt}},
		"max_tokens":   1,
		"temperature":  0,
		"logprobs":     true,
		"top_logprobs": 20,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, [3]float64{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, [3]float64{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, [3]float64{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, [3]float64{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, [3]float64{}, fmt.Errorf("endpoint returned HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
		} `json:"usage"`
		Choices []struct {
			Logprobs struct {
				Content []struct {
					TopLogprobs []struct {
						Token   string  `json:"token"`
						Logprob float64 `json:"logprob"`
					} `json:"top_logprobs"`
				} `json:"content"`
			} `json:"logprobs"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return 0, [3]float64{}, err
	}
	if len(doc.Choices) == 0 || len(doc.Choices[0].Logprobs.Content) == 0 {
		return 0, [3]float64{}, errors.New("endpoint response missing logprobs")
	}
	var out [3]float64
	var seen [3]bool
	for _, tp := range doc.Choices[0].Logprobs.Content[0].TopLogprobs {
		switch tp.Token {
		case "A":
			out[0], seen[0] = tp.Logprob, true
		case "B":
			out[1], seen[1] = tp.Logprob, true
		case "C":
			out[2], seen[2] = tp.Logprob, true
		}
	}
	if !seen[0] || !seen[1] || !seen[2] {
		return 0, [3]float64{}, errors.New("top_logprobs missing one of A/B/C")
	}
	tokLen := doc.Usage.PromptTokens
	if tokLen <= 0 {
		tokLen = len(prompt)
	}
	return tokLen, out, nil
}

func main() {
	verifyOnly := flag.Bool("verify", false, "verify build/logits.jsonl against build/prompts.json and pinned model hashes")
	promptsPath := flag.String("prompts", filepath.Join("build", "prompts.json"), "path to prompts.json")
	logitsPath := flag.String("logits", filepath.Join("build", "logits.jsonl"), "path to logits.jsonl")
	endpoint := flag.String("endpoint", os.Getenv("MEMORIA_QWEN_ENDPOINT"), "OpenAI-compatible /v1/chat/completions logprobs endpoint")
	modelName := flag.String("model", "Qwen3-8B", "model identifier sent to endpoint")
	flag.Parse()

	if flag.NArg() > 0 {
		if err := verifyModelFolder(flag.Arg(0)); err != nil {
			fmt.Fprintf(os.Stderr, "qwen: pinned model verification failed: %v\n", err)
			os.Exit(1)
		}
	}

	if *verifyOnly {
		n, err := verifyLogitsFile(*promptsPath, *logitsPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "qwen verify: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("verified %d isolated forward-pass records\n", n)
		return
	}

	if *endpoint == "" {
		fmt.Fprintln(os.Stderr, "qwen: pass --endpoint (or MEMORIA_QWEN_ENDPOINT) for live inference, or --verify to validate recorded logits")
		os.Exit(2)
	}
	jobs, err := loadPromptJobs(*promptsPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "qwen: %v\n", err)
		os.Exit(1)
	}
	apiKey := os.Getenv("ADA_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("OPENAI_API_KEY")
	}
	client := &http.Client{Timeout: 60 * time.Second}
	outFile, err := os.Create(*logitsPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "qwen: %v\n", err)
		os.Exit(1)
	}
	defer outFile.Close()

	start := time.Now()
	for i, job := range jobs {
		nTok, zs, err := queryLogprobsHTTP(context.Background(), client, *endpoint, apiKey, *modelName, job.Prompt)
		if err != nil {
			fmt.Fprintf(os.Stderr, "qwen job %d (%s): %v\n", i, job.Key, err)
			os.Exit(1)
		}
		line, err := json.Marshal([]any{job.Key, nTok, []float64{zs[0], zs[1], zs[2]}})
		if err != nil {
			fmt.Fprintf(os.Stderr, "qwen: %v\n", err)
			os.Exit(1)
		}
		if _, err := outFile.Write(append(line, '\n')); err != nil {
			fmt.Fprintf(os.Stderr, "qwen: %v\n", err)
			os.Exit(1)
		}
		if (i+1)%96 == 0 {
			fmt.Printf("%d %.2f\n", i+1, time.Since(start).Seconds())
		}
	}
	fmt.Printf("done %d %.2f\n", len(jobs), time.Since(start).Seconds())
}
