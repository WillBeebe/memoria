package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// audit checks artifacts built by the historical study, including a fresh
// inference run. Only the deterministic inputs are fixed. Reconstruct the
// Fari banks from seeds in isolation and never write to the audited pool.
func audit(root, phase string) error {
	var s study
	switch phase {
	case "pilot":
		s = pilot
	case "confirm", "scale":
		s = confirm
	default:
		return fmt.Errorf("unknown audit phase %q", phase)
	}
	build, err := os.OpenRoot(filepath.Join(root, "build"))
	if err != nil {
		return err
	}
	defer build.Close()
	tmp, err := os.MkdirTemp("", "memoria-audit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	p, err := simulate(tmp, s)
	if err != nil {
		return err
	}
	jobs, large, err := p.promptKeys()
	if err != nil {
		return err
	}
	files := build.FS()
	if err := verifyJSON(files, "queries.json", p.queries, false); err != nil {
		return err
	}
	if err := verifyJSON(files, "answers.json", p.answers, false); err != nil {
		return err
	}
	if phase == "scale" {
		return p.auditScale(files, os.DirFS(tmp), large)
	}
	return p.auditPanel(build, os.DirFS(tmp), jobs)
}

// Compare every immutable counter file and contributor registry byte for
// byte. The reconstructed versions bind the predecessor, room, counts and
// registry digest. Never use an untrusted version as a filename.
func compareBanks(build, expected fs.FS, root string, versions map[string]object) error {
	folder, ok := strings.CutPrefix(root, "build/")
	if !ok || !fs.ValidPath(folder) || strings.Contains(folder, "/") || folder == "." {
		return fmt.Errorf("invalid build pool %q", root)
	}
	for room, levels := range versions {
		for _, level := range levels {
			for _, ext := range []string{".json", ".ids"} {
				name := room + "/" + level.value.(string) + ext
				want, err := fs.ReadFile(expected, name)
				if err != nil {
					return err
				}
				got, err := fs.ReadFile(build, folder+"/"+name)
				if err != nil {
					return err
				}
				if !bytes.Equal(got, want) {
					return fmt.Errorf("unexpected bank contents: %s", name)
				}
			}
		}
	}
	return nil
}

// An exact key set binds each model input to the independently rebuilt
// prompt. Identical prompts must share one response.
func responses(files fs.FS, jobs prompts) (outputs, string, error) {
	raw, err := fs.ReadFile(files, "prompts.json")
	if err != nil {
		return nil, "", err
	}
	var records [][]string
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, "", err
	}
	if len(records) != len(jobs) {
		return nil, "", errors.New("wrong prompt count")
	}
	seen := make(map[string]bool)
	for i, r := range records {
		if len(r) != 2 || r[1] == "" || jobs[r[0]] != r[1] || seen[r[0]] {
			return nil, "", fmt.Errorf("unexpected, repeated or altered prompt %d", i)
		}
		seen[r[0]] = true
	}
	buf, err := fs.ReadFile(files, "logits.jsonl")
	if err != nil {
		return nil, "", err
	}
	out, err := decodeLogits(buf, jobs)
	return out, digest(buf), err
}

func (p *panel) features() [questions]object {
	var rows [questions]object
	for i, x := range p.rows {
		var history object
		for j, n := range sizes[:5] {
			history = append(history, entry{strconv.Itoa(n), x.evidence[j].Probs})
		}
		rows[i] = object{{"history", history}, {"plain", x.plain}, {"informed", x.raw}}
		if p.name == "confirm" {
			rows[i] = append(rows[i], entry{"advice", x.advice}, entry{"rates", x.rates})
		}
	}
	return rows
}

func (p *panel) auditPanel(build *os.Root, expected fs.FS, jobs prompts) error {
	files := build.FS()
	raw, err := fs.ReadFile(files, "pool.json")
	if err != nil {
		return err
	}
	var pool struct{ Root string }
	if err := json.Unmarshal(raw, &pool); err != nil {
		return err
	}
	if err := verifyJSON(files, "pool.json", object{{"root", pool.Root}, {"versions", p.versions}}, false); err != nil {
		return err
	}
	if err := compareBanks(files, expected, pool.Root, p.versions); err != nil {
		return err
	}
	manifest, err := p.manifest()
	if err != nil {
		return err
	}
	if err := verifyJSON(files, "manifest.json", json.RawMessage(manifest), true); err != nil {
		return err
	}
	if err := verifyJSON(files, "features.json", p.features(), false); err != nil {
		return err
	}
	out, hash, err := responses(files, jobs)
	if err != nil {
		return err
	}
	scores, checks, pairs := p.score(out, digest(manifest), hash)
	if err := verifyJSON(files, "pairs.json", pairs, false); err != nil {
		return err
	}
	if err := verifyJSON(files, "score.json", scores, true); err != nil {
		return err
	}
	data, err := json.MarshalIndent(checks, "", "  ")
	if err != nil {
		return err
	}
	return build.WriteFile("checks.json", append(data, '\n'), 0644)
}

func (p *panel) auditScale(build, expected fs.FS, jobs prompts) error {
	files, err := fs.Sub(build, "scale/build")
	if err != nil {
		return err
	}
	raw, err := fs.ReadFile(build, "extended-root")
	if err != nil {
		return err
	}
	if err := verifyJSON(files, "tree.json", p.tree, false); err != nil {
		return err
	}
	if err := compareBanks(build, expected, strings.TrimSpace(string(raw)), p.tree); err != nil {
		return err
	}
	if err := verifyJSON(files, "data.json", p.scaleRows(), false); err != nil {
		return err
	}
	out, _, err := responses(files, jobs)
	if err != nil {
		return err
	}
	scores, err := p.scale(out)
	if err != nil {
		return err
	}
	return verifyJSON(files, "score.json", scores, true)
}
