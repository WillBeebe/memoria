// Package inference sends isolated prompts to the local study model.
package inference

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

var client = &http.Client{Timeout: 180 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func LocalPlan(prompt, model, schema string) (trial.Receipt, error) {
	r := trial.Receipt{Hash: trial.Hash(prompt)}
	raw, err := json.Marshal(map[string]any{
		"model": model, "stream": false, "raw": true, "prompt": trial.Wrap(prompt), "format": json.RawMessage(schema),
		"options": map[string]int{"temperature": 0, "seed": 17, "num_ctx": 1024, "num_predict": 160},
	})
	if err != nil {
		return r, err
	}
	resp, err := client.Post("http://127.0.0.1:18742/api/generate", "application/json", bytes.NewReader(raw))
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return r, err
	}
	if resp.StatusCode != http.StatusOK {
		return r, fmt.Errorf("local model returned %d: %.256s", resp.StatusCode, b)
	}
	var a struct {
		Response  string
		Done      bool
		Tokens    int `json:"prompt_eval_count"`
		Generated int `json:"eval_count"`
	}
	if err = json.Unmarshal(b, &a); err != nil {
		return r, err
	}
	if !a.Done || a.Tokens < 1 || a.Generated < 1 || a.Tokens+a.Generated >= 1024 {
		return r, fmt.Errorf("invalid token counts or incomplete response for %s", r.Hash)
	}
	r.Reply, r.Tokens, r.Generated = a.Response, a.Tokens, a.Generated
	return r, nil
}
