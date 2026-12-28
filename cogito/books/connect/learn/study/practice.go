// Package study keeps prior observations and answer keys outside the runtime.
package study

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

type Practice struct {
	Case referee.Case
	Plan trial.Receipt
}
type Example struct {
	Book     int
	Property string
	Text     string
}

func Previous() ([]Practice, error) {
	cases, err := referee.FollowCases()
	if err != nil {
		return nil, err
	}
	for _, file := range []string{"ask/holdout.json", "ask/validation.json"} {
		var panel []referee.Case
		if err := trial.Load(file, &panel); err != nil {
			return nil, err
		}
		cases = append(cases, panel...)
	}
	previous := ask.Receipts{}
	for _, file := range []string{"ask/fields-plans.jsonl", "ask/validation-plans.jsonl"} {
		f, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		rs, err := ask.Read(f)
		f.Close()
		if err != nil {
			return nil, err
		}
		for k, v := range rs {
			previous[k] = v
		}
	}
	out := make([]Practice, 0, len(cases))
	for _, c := range cases {
		r, ok := previous[trial.Hash(c.Ask)]
		if !ok {
			return nil, fmt.Errorf("no prior plan for %s", c.ID)
		}
		out = append(out, Practice{c, r})
	}
	return out, nil
}

func (p Practice) Samples() []Example {
	var fields struct{ Property string }
	if json.Unmarshal([]byte(p.Plan.Reply), &fields) != nil || fields.Property == "" {
		return nil
	}
	var out []Example
	for _, p := range p.Case.Parts {
		words := strings.Fields(p.Quote)
		for i, w := range words {
			if n, ok := shelf.Integer(w); ok && n == p.Value {
				words[i] = "[number]"
			}
		}
		out = append(out, Example{p.Book, fields.Property, strings.Join(words, " ")})
	}
	return out
}

func (s Example) Prompt() string {
	return fmt.Sprintf("Property requested: %s\nVerified passage: %s\nCopy ONE word from the passage that expresses this property or its measurement unit near [number]. Choose a reusable word, never a name or number.", s.Property, s.Text)
}
