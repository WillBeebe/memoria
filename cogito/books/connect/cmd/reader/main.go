// Command reader performs local inference, one independent chat per distinct
// prompt. No gold key, question IDs, source choices or other messages.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

const base = "http://127.0.0.1:18741/api/"

var client = &http.Client{Timeout: 180 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func fetch(path string, data any, out any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	resp, err := client.Post(base+path, "application/json", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("local inference returned %d: %.300s", resp.StatusCode, b)
	}
	return json.Unmarshal(b, out)
}

func responseSchema(n int) (map[string]any, error) {
	fields := map[string]any{}
	var keys []string
	switch n {
	case 2, 3, trial.AuthorOption:
		var choices []string
		for i := range n {
			letter := string(rune('A' + i))
			keys = append(keys, letter)
			choices = append(choices, letter)
			fields[letter] = map[string]any{"type": "integer"}
		}
		if n == trial.AuthorOption {
			choices = []string{"A", "B", "C"}
			keys = []string{"answer"}
		}
		keys = append(keys, "winner")
		fields["winner"] = map[string]any{"enum": append(choices, "?")}
	case trial.Operation:
		keys = []string{"operation"}
		fields["operation"] = map[string]any{"enum": []string{"min", "max"}}
	case trial.ExtractRelation:
		keys = []string{"person", "kind", "value"}
		fields["kind"] = map[string]any{"enum": []string{"birth", "work"}}
	case trial.ExtractValue:
		keys = []string{"person", "value"}
	case trial.AuthorAnswer:
		keys = []string{"surname", "answer"}
	default:
		return nil, fmt.Errorf("unknown response contract %d", n)
	}
	for _, k := range keys {
		if fields[k] == nil {
			fields[k] = map[string]any{"type": "string"}
		}
	}
	return map[string]any{"type": "object", "properties": fields, "required": keys, "additionalProperties": false}, nil
}

func ask(in trial.Input) (trial.Receipt, error) {
	p := in.Prompt
	var a struct {
		Content   string `json:"response"`
		Done      bool
		Tokens    int `json:"prompt_eval_count"`
		Generated int `json:"eval_count"`
	}
	schema, err := responseSchema(in.N)
	if err != nil {
		return trial.Receipt{}, err
	}
	err = fetch("generate", map[string]any{
		"model": trial.Model, "stream": false, "raw": true, "prompt": trial.Wrap(p), "format": schema,
		"options": map[string]int{"temperature": 0, "seed": 17, "num_ctx": 1024, "num_predict": 56},
	}, &a)
	if err != nil {
		return trial.Receipt{}, err
	}
	if !a.Done || a.Tokens < 1 || a.Generated < 1 || a.Tokens+a.Generated >= 1024 {
		return trial.Receipt{}, fmt.Errorf("incomplete reply %+v", a)
	}
	return trial.Receipt{Hash: trial.Hash(p), Reply: a.Content, Tokens: a.Tokens, Generated: a.Generated}, nil
}

func main() {
	var prompts []trial.Input
	if err := json.NewDecoder(os.Stdin).Decode(&prompts); err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	for i, p := range prompts {
		r, err := ask(p)
		if err != nil {
			log.Fatal(err)
		}
		if err = enc.Encode(r); err != nil {
			log.Fatal(err)
		}
		if (i+1)%50 == 0 || i+1 == len(prompts) {
			log.Printf("%d / %d", i+1, len(prompts))
		}
	}
}
