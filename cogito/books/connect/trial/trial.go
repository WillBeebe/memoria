// Package trial defines the transfer boundary. A reader receives only a
// single user message at a time. Content hashes join responses to the key.
package trial

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const Model = "qwen3:4b"
const Digest = "3e4cb14174460404e7a233e531675303b2fbf7749c02f91864fe311ab6344e4f"

type Receipt struct {
	Hash      string `json:"hash"`
	Reply     string `json:"reply"`
	Tokens    int    `json:"tokens"`
	Generated int    `json:"generated"`
}

func Hash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func Load(file string, out any) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func Prompt(ask string, texts []string, prior bool) string {
	names := "A B C"[:2*len(texts)-1]
	var b strings.Builder
	fmt.Fprintln(&b, ask)
	if prior {
		fmt.Fprintf(&b, "Use your own knowledge. Options are in %s order.\n", names)
	} else {
		for i, text := range texts {
			if text == "" {
				text = "[missing]"
			}
			fmt.Fprintf(&b, "%c: %s\n", 'A'+i, text)
		}
	}
	b.WriteString("Report each option’s number, then the winning letter.")
	if !prior {
		b.WriteString(" If any excerpt is missing, use 0 there and ? for the winner.")
	}
	return b.String()
}

// Positive N counts numeric evidence slots. Other values identify the
// response contract for one of the fixed auxiliary tasks.
const (
	AuthorOption    = 0
	Operation       = -1
	ExtractRelation = -2
	AuthorAnswer    = -3
	ExtractValue    = -4
)

type Input struct {
	Prompt string `json:"prompt"`
	N      int    `json:"n"`
}

func Wrap(p string) string {
	return "<|im_start|>user\n" + p + "<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n"
}
