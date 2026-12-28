// Package planner is the model interface. It has no study, book or grading imports.
package planner

import (
	"encoding/json"
	"strings"
	"unicode"
)

type Budget struct {
	Name   string
	Prefix string
}

var Budgets = []Budget{
	{"bare", ""},
	{"brief", "Plan searches, one per option in order.\n"},
	{"short", "Plan book searches. Use min for earlier or smaller, max for later or larger. One query per option in order, including event and unit. For author links give one query.\n"},
	{"guide", "Plan searches for a library. Do not answer. For comparisons choose min for earlier, first, shorter or fewer and max for later, last, higher or greater. Write a separate short search phrase for each option in question order. Repeat the relevant event and unit in each phrase, using year for dates. Never invent the numbers. For an author's birthplace use birthplace and a single query naming the work. To find a work use title and a single query describing the author's birth.\n"},
}

type Plan struct {
	Operation string   `json:"operation"`
	Queries   []string `json:"queries"`
}

func Decode(reply string) (Plan, bool) {
	var p Plan
	if json.Unmarshal([]byte(reply), &p) != nil {
		return Plan{}, false
	}
	if p.Operation == "" {
		var f fields
		if json.Unmarshal([]byte(reply), &f) != nil {
			return Plan{}, false
		}
		p = f.expand()
	}
	switch p.Operation {
	case "min", "max":
		if len(p.Queries) < 2 || len(p.Queries) > 3 {
			return p, false
		}
	case "birthplace", "title":
		if len(p.Queries) != 1 {
			return p, false
		}
	default:
		return p, false
	}
	seen := map[string]bool{}
	for _, q := range p.Queries {
		key := strings.ToLower(strings.Join(strings.Fields(q), " "))
		if key == "" || len(q) > 512 || seen[key] || strings.IndexFunc(q, unicode.IsLetter) < 0 {
			return p, false
		}
		seen[key] = true
	}
	return p, true
}

// One schema for all budgets and questions. It never sets a question-specific arity.
const Schema = `{"type":"object","properties":{"operation":{"enum":["min","max","birthplace","title"]},"queries":{"type":"array","minItems":1,"maxItems":3,"items":{"type":"string"}}},"required":["operation","queries"],"additionalProperties":false}`

const Large = "qwen3:30b-a3b"
const LargeDigest = "58574f2e94b99fb9e4391408b57e5aeaaaec10f6384e9a699fc2cb43a5c8eabf"
