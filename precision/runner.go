package precision

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/WillBeebe/memoria/precision/internal/rules"
)

// LocalChecksums pins the SHA-256 digests of the local 4-bit model weights and tokenizer.
var LocalChecksums = map[string]string{
	"model.safetensors": "f2d29621aab300336ad645567ff38c42aac755513006ef4e8a579cf7ef5256d8",
	"tokenizer.json":    "aeb13307a71acd8fe81861d94ad54ab689df773318809eed3cbe794b4492dae4",
}

// VerifyLocalFolder checks that model.safetensors and tokenizer.json in folder
// match LocalChecksums.
func VerifyLocalFolder(folder string) error {
	for name, want := range LocalChecksums {
		f, err := os.Open(filepath.Join(folder, name))
		if err != nil {
			return fmt.Errorf("precision: open %s: %w", name, err)
		}
		h := sha256.New()
		_, copyErr := io.Copy(h, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		got := hex.EncodeToString(h.Sum(nil))
		if got != want {
			return fmt.Errorf("precision: %s sha256 %s != %s", name, got, want)
		}
	}
	return nil
}

// SelectedIndices returns the prompt indices evaluated for model ("mlx8", "8B", "14B")
// along with the Fari-policy batch size.
func SelectedIndices(model string, total int) ([]int, int, error) {
	small := model == "mlx8"
	if !small && model != "8B" && model != "14B" {
		return nil, 0, fmt.Errorf("precision: unsupported model %q", model)
	}
	batchU, err := rules.BatchSize(small)
	if err != nil {
		return nil, 0, err
	}
	if small {
		var idx []int
		for i := 0; i < 256 && i < total; i++ {
			ok, err := rules.IsStudentCluster(uint64(i / 32))
			if err != nil {
				return nil, 0, err
			}
			if ok {
				idx = append(idx, i)
			}
		}
		return idx, int(batchU), nil
	}
	idx := make([]int, total)
	for i := range idx {
		idx[i] = i
	}
	return idx, int(batchU), nil
}

// ForwardFunc evaluates a batch of prompt strings and returns token counts and
// [A, B, C] next-token logits for each prompt.
type ForwardFunc func(ctx context.Context, prompts []string) (tokens []int, logits [][3]float64, err error)

// RunConfig configures a paired precision evaluation run.
type RunConfig struct {
	Model    string
	JobsPath string
	OutPath  string
	Folder   string
	Device   string
	Forward  ForwardFunc
	Log      io.Writer
}

// RunJobs validates the input jobs digest, batches prompts across all 6 precision
// levels (0..5) using the Fari batch-size and student-cluster policies, and writes
// JSONL records matching the archived precision/results/*.jsonl format.
func RunJobs(ctx context.Context, cfg RunConfig) error {
	src, err := os.ReadFile(cfg.JobsPath)
	if err != nil {
		return err
	}
	digest := sha256Hex(src)
	if digest != JobsDigest && digest != ZerosDigest {
		return fmt.Errorf("precision: unexpected jobs digest %s", digest)
	}
	var jobs [][]string
	if err := json.Unmarshal(src, &jobs); err != nil {
		return err
	}
	if cfg.Model == "mlx8" && cfg.Folder != "" {
		if err := VerifyLocalFolder(cfg.Folder); err != nil {
			return err
		}
	}
	if cfg.Forward == nil {
		return fmt.Errorf("precision: missing Forward inference function")
	}
	indices, batch, err := SelectedIndices(cfg.Model, len(jobs))
	if err != nil {
		return err
	}
	rev := MLXRev
	if cfg.Model != "mlx8" {
		rev = Revs[cfg.Model]
	}
	device := cfg.Device
	if device == "" {
		device = "go-runner"
	}

	// Warm all six precision widths.
	warmEnd := batch
	if warmEnd > len(indices) {
		warmEnd = len(indices)
	}
	for d := 0; d < 6; d++ {
		prompts := make([]string, warmEnd)
		for k := 0; k < warmEnd; k++ {
			prompts[k] = jobs[indices[k]][d]
		}
		if _, _, err := cfg.Forward(ctx, prompts); err != nil {
			return fmt.Errorf("precision: warmup d=%d: %w", d, err)
		}
	}

	out, err := os.Create(cfg.OutPath)
	if err != nil {
		return err
	}
	defer out.Close()

	header := map[string]any{
		"revision": rev,
		"device":   device,
		"model":    cfg.Model,
		"batch":    batch,
		"inputs":   digest,
	}
	hb, err := json.Marshal(header)
	if err != nil {
		return err
	}
	if _, err := out.Write(append(hb, '\n')); err != nil {
		return err
	}

	// Deterministic LCG permutation seeded with 172921.
	state := uint64(172921)
	nextRand := func(n int) int {
		state = state*6364136223846793005 + 1442695040888963407
		return int((state >> 33) % uint64(n))
	}
	var order []int
	for start := 0; start < len(indices); start += batch {
		order = append(order, start)
	}
	for i := len(order) - 1; i > 0; i-- {
		j := nextRand(i + 1)
		order[i], order[j] = order[j], order[i]
	}

	for step, start := range order {
		end := start + batch
		if end > len(indices) {
			end = len(indices)
		}
		ids := indices[start:end]
		precs := []int{0, 1, 2, 3, 4, 5}
		for i := len(precs) - 1; i > 0; i-- {
			j := nextRand(i + 1)
			precs[i], precs[j] = precs[j], precs[i]
		}
		for _, d := range precs {
			prompts := make([]string, len(ids))
			for k, idx := range ids {
				prompts[k] = jobs[idx][d]
			}
			t0 := time.Now()
			toks, logits, err := cfg.Forward(ctx, prompts)
			if err != nil {
				return err
			}
			ms := math.Round(float64(time.Since(t0).Microseconds())) / 1000.0
			if ms <= 0 {
				ms = 0.001
			}
			rec := struct {
				I  []int        `json:"i"`
				D  int          `json:"d"`
				MS float64      `json:"ms"`
				N  []int        `json:"n"`
				Z  [][3]float64 `json:"z"`
			}{I: ids, D: d, MS: ms, N: toks, Z: logits}
			rb, err := json.Marshal(rec)
			if err != nil {
				return err
			}
			if _, err := out.Write(append(rb, '\n')); err != nil {
				return err
			}
		}
		if cfg.Log != nil {
			fmt.Fprintf(cfg.Log, "batch %d of %d\n", step+1, len(order))
		}
	}
	return nil
}

// HTTPForward returns a ForwardFunc that queries an OpenAI-compatible completions
// endpoint with logprobs for the three choice letters A, B, C.
func HTTPForward(client *http.Client, endpoint, apiKey, modelID string) ForwardFunc {
	if client == nil {
		client = http.DefaultClient
	}
	return func(ctx context.Context, prompts []string) ([]int, [][3]float64, error) {
		toks := make([]int, len(prompts))
		logits := make([][3]float64, len(prompts))
		for i, p := range prompts {
			body, _ := json.Marshal(map[string]any{
				"model":       modelID,
				"messages":    []map[string]string{{"role": "user", "content": p}},
				"max_tokens":  1,
				"temperature": 0,
				"logprobs":    true,
				"top_logprobs": 20,
			})
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
			if err != nil {
				return nil, nil, err
			}
			req.Header.Set("Content-Type", "application/json")
			if apiKey != "" {
				req.Header.Set("Authorization", "Bearer "+apiKey)
			}
			resp, err := client.Do(req)
			if err != nil {
				return nil, nil, err
			}
			var parsed struct {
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
			err = json.NewDecoder(resp.Body).Decode(&parsed)
			resp.Body.Close()
			if err != nil {
				return nil, nil, err
			}
			if resp.StatusCode != http.StatusOK || len(parsed.Choices) == 0 {
				return nil, nil, fmt.Errorf("precision: endpoint status %d", resp.StatusCode)
			}
			toks[i] = parsed.Usage.PromptTokens
			logits[i] = [3]float64{-20, -20, -20}
			if len(parsed.Choices[0].Logprobs.Content) > 0 {
				for _, lp := range parsed.Choices[0].Logprobs.Content[0].TopLogprobs {
					switch lp.Token {
					case "A":
						logits[i][0] = lp.Logprob
					case "B":
						logits[i][1] = lp.Logprob
					case "C":
						logits[i][2] = lp.Logprob
					}
				}
			}
		}
		return toks, logits, nil
	}
}
