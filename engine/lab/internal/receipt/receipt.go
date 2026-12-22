// Package receipt collects one local model response per named call or
// verifies every request against an offline record without invoking a model.
package receipt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/WillBeebe/memoria/engine/model"
)

type Record struct {
	Hash    string `json:"hash"`
	Reply   string `json:"response"`
	Input   int    `json:"prompt_eval_count"`
	Output  int    `json:"eval_count"`
	Failure int    `json:"failed_http_status,omitempty"`
}
type Session struct {
	mu     sync.Mutex
	replay map[string]Record
	done   map[string]Record
}

func New(path string) (*Session, error) {
	s := &Session{done: map[string]Record{}}
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &s.replay); err != nil || len(s.replay) == 0 {
			return nil, errors.New("empty replay")
		}
	}
	return s, nil
}

func (s *Session) Call(id string) model.Generate {
	return func(ctx context.Context, r model.Request) (string, error) {
		prompt := "<|im_start|>user\n" + r.Prompt + "<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n"
		body, err := json.Marshal(map[string]any{"model": "qwen3:4b", "prompt": prompt, "format": r.Schema, "raw": true, "stream": false, "options": map[string]int{"temperature": 0, "num_ctx": 8192, "num_predict": 1600, "seed": 17}})
		if err != nil {
			return "", err
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(body))
		rec, ok := s.replay[id]
		if s.replay != nil {
			if !ok || rec.Hash != hash {
				return "", fmt.Errorf("changed or missing request %s", id)
			}
		} else {
			req, err := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1:18743/api/generate", bytes.NewReader(body))
			if err != nil {
				return "", err
			}
			client := http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			resp, err := client.Do(req)
			if err != nil {
				return "", err
			}
			defer resp.Body.Close()
			var v struct {
				Record
				Done   bool
				Reason string `json:"done_reason"`
			}
			if resp.StatusCode == 500 && strings.Contains(id, "-answer-") {
				// No model answer is available. Keep a marked abstention so
				// a failed request cannot silently drop a case or trigger a retry.
				v.Failure = resp.StatusCode
				v.Reply = "{}"
				fmt.Fprintln(os.Stderr, "inference failure", id)
			} else if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&v) != nil || !v.Done || v.Reason == "length" {
				return "", fmt.Errorf("incomplete local generation %s (status %d)", id, resp.StatusCode)
			}
			rec = v.Record
			rec.Hash = hash
		}
		if rec.Failure != 0 {
			if rec.Failure != 500 || rec.Reply != "{}" || !strings.Contains(id, "-answer-") {
				return "", errors.New("invalid failed call")
			}
		} else if rec.Input < 1 || rec.Output < 1 || rec.Input+rec.Output >= 8192 || !json.Valid([]byte(rec.Reply)) {
			return "", fmt.Errorf("invalid generation %s", id)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, exists := s.done[id]; exists {
			return "", errors.New("duplicate generation")
		}
		s.done[id] = rec
		if s.replay == nil {
			fmt.Fprintln(os.Stderr, id, rec.Input, rec.Output)
		}
		return rec.Reply, nil
	}
}

func (s *Session) Finish() (map[string]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.replay != nil && len(s.replay) != len(s.done) {
		return nil, errors.New("unused responses")
	}
	return s.done, nil
}
