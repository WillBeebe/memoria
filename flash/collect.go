// Package flash implements optional Ada API collection and sealed multi-reader scoring.
package flash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WillBeebe/memoria/flash/internal/policy"
	retrieve "github.com/WillBeebe/memoria/retrieve/study"
)

const (
	AdaModel        = "tencent/deepseek/deepseek-flash"
	DefaultEndpoint = "https://ada.containerlabs.io/v1/chat/completions"
	FrozenPlainSHA  = "f94265ce599940ab477d2ee6a64f07f4b4ee6743720eeb051c4188ecbc12a795"
	FrozenLocalSHA  = "4e3acccff46712adc5c6686bec8d1c033493d4167b392e0d732b2c485d28ce45"
)

type adaResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		Provider                string `json:"provider"`
		PromptTokens            int    `json:"prompt_tokens"`
		CompletionTokens        int    `json:"completion_tokens"`
		CompletionTokensDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
}

func classifyHTTPStatus(code int) policy.HTTPStatusClass {
	if code >= 200 && code < 300 {
		return policy.HTTPStatusClassStatusOK
	}
	switch code {
	case 429, 500, 502, 503, 504:
		return policy.HTTPStatusClassStatusRetryable
	default:
		return policy.HTTPStatusClassStatusFatal
	}
}

func askAda(ctx context.Context, client *http.Client, endpoint, apiKey, key, text string) ([]any, error) {
	payload := map[string]any{
		"model":       AdaModel,
		"messages":    []map[string]string{{"role": "user", "content": text}},
		"temperature": 0,
		"thinking":    map[string]string{"type": "disabled"},
		"max_tokens":  20,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	var doc adaResponse
	for attempt := 0; attempt < 4; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "application/json")

		resp, err := client.Do(req)
		if err != nil {
			dec, _ := policy.EvaluateRetry(policy.HTTPStatusClassStatusRetryable, attempt == 3)
			if dec == policy.RetryDecisionRetryAbort {
				return nil, err
			}
			time.Sleep(time.Duration(3*(1<<attempt)) * time.Second)
			continue
		}
		raw, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		statusClass := classifyHTTPStatus(resp.StatusCode)
		dec, _ := policy.EvaluateRetry(statusClass, attempt == 3)
		switch dec {
		case policy.RetryDecisionRetryProceed:
			if readErr != nil {
				return nil, readErr
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				return nil, err
			}
			goto done
		case policy.RetryDecisionRetryWait:
			delaySec := 3 * (1 << attempt)
			if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
				if n, err := strconv.Atoi(ra); err == nil && n > delaySec {
					delaySec = n
				}
			}
			time.Sleep(time.Duration(delaySec) * time.Second)
		default:
			return nil, fmt.Errorf("Ada returned HTTP %d", resp.StatusCode)
		}
	}

done:
	verdict, err := policy.EvaluateAdaResponse(doc.Model == AdaModel, doc.Usage.Provider == "tencent")
	if err != nil {
		return nil, err
	}
	if verdict != policy.AdaResponseVerdictAdaAccept || len(doc.Choices) == 0 {
		return nil, errors.New("Unexpected model or provider")
	}
	choice := doc.Choices[0]
	record := map[string]any{
		"prompt_tokens":     doc.Usage.PromptTokens,
		"completion_tokens": doc.Usage.CompletionTokens,
		"reasoning_tokens":  doc.Usage.CompletionTokensDetails.ReasoningTokens,
	}
	return []any{key, AdaModel, choice.FinishReason, choice.Message.Content, record}, nil
}

// Collect sends the frozen synthetic questions in plain.in to Ada and appends deepseek.jsonl.
func Collect(ctx context.Context, dir, endpoint, apiKey string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	if endpoint == "" {
		if base := strings.TrimRight(os.Getenv("ADA_BASE_URL"), "/"); base != "" {
			endpoint = base + "/chat/completions"
		} else {
			endpoint = DefaultEndpoint
		}
	}
	if apiKey == "" {
		apiKey = os.Getenv("ADA_API_KEY")
	}
	if apiKey == "" {
		return errors.New("ADA_API_KEY is required")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "plain.in"))
	if err != nil {
		return err
	}
	if retrieve.Digest(raw) != FrozenPlainSHA {
		return errors.New("Expected frozen input")
	}
	type job struct {
		key, text string
	}
	var jobs []job
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var pair [2]string
		if err := json.Unmarshal([]byte(line), &pair); err != nil {
			return err
		}
		jobs = append(jobs, job{key: pair[0], text: pair[1]})
	}

	outPath := filepath.Join(dir, "deepseek.jsonl")
	var previous []string
	if prevRaw, err := os.ReadFile(outPath); err == nil {
		for _, line := range strings.Split(string(prevRaw), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var arr []json.RawMessage
			if err := json.Unmarshal([]byte(line), &arr); err != nil || len(arr) == 0 {
				return errors.New("Inconsistent partial file")
			}
			var id string
			if err := json.Unmarshal(arr[0], &id); err != nil {
				return err
			}
			previous = append(previous, id)
		}
	}
	if len(previous) > len(jobs) {
		return errors.New("Inconsistent partial file")
	}
	for i, id := range previous {
		if jobs[i].key != id {
			return errors.New("Inconsistent partial file")
		}
	}

	f, err := os.OpenFile(outPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	client := &http.Client{Timeout: 45 * time.Second}
	for i := len(previous); i < len(jobs); i += 8 {
		end := i + 8
		if end > len(jobs) {
			end = len(jobs)
		}
		batch := jobs[i:end]
		results := make([][]any, len(batch))
		errs := make([]error, len(batch))
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for idx, jb := range batch {
			wg.Add(1)
			go func(idx int, jb job) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				results[idx], errs[idx] = askAda(ctx, client, endpoint, apiKey, jb.key, jb.text)
			}(idx, jb)
		}
		wg.Wait()
		for idx, e := range errs {
			if e != nil {
				return e
			}
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(results[idx]); err != nil {
				return err
			}
			if _, err := f.Write(buf.Bytes()); err != nil {
				return err
			}
		}
		if i%40 == 0 || end >= len(jobs) {
			fmt.Fprintf(stdout, "Completed %d\n", end)
		}
	}
	return nil
}
