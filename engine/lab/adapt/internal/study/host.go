// Package study contains the local Comlink launcher. No question keys or
// graph topology enter the fresh question-answering process.
package study

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab"
)

const Scope = "lab/adapt"

var Modes = []string{"flat", "fixed", "step1", "step2", "step3", "step4"}

func Read(file string, v any) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
func Write(file string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(b, '\n'), 0600)
}

// The trusted host grants the same full scope to every mode. Flat in
// this protocol selects all IDs. The peer chooses its ranking algorithm
// from the frozen snapshot. No requester can ask for a different budget.
func Lookup(ctx context.Context, bin, snapshot string, questions []string) ([][]catalog.Note, error) {
	return LookupCatalog(ctx, bin, snapshot, questions, 168)
}

// LookupCatalog also checks the expected size of an extended grant.
func LookupCatalog(ctx context.Context, bin, snapshot string, questions []string, size int) ([][]catalog.Note, error) {
	var in bytes.Buffer
	enc := json.NewEncoder(&in)
	for _, q := range questions {
		if err := enc.Encode(lab.Batch{Question: q, Flat: true, Limit: 2}); err != nil {
			return nil, err
		}
	}
	cmd := exec.CommandContext(ctx, filepath.Join(bin, "dag-ctl"), "exp", "memoria-recall", "--reader", filepath.Join(bin, "memoria-peer"), "--scope", Scope, "--snapshot", snapshot)
	cmd.Stdin = &in
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	var hits [][]catalog.Note
	for range questions {
		var r lab.Result
		if decoder.Decode(&r) != nil || len(r.Hits) > 2 || r.Candidates != size {
			return nil, errors.New("invalid Memoria reply")
		}
		hits = append(hits, r.Hits)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("extra Memoria reply")
	}
	return hits, nil
}
