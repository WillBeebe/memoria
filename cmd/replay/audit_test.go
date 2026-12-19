package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestAuditPilot(t *testing.T) {
	if testing.Short() {
		t.Skip("rebuilds the pilot twice")
	}
	dir := t.TempDir()
	build := filepath.Join(dir, "build")
	saved := os.DirFS("../../results/pilot")
	if err := os.CopyFS(build, saved); err != nil {
		t.Fatal(err)
	}
	p, err := simulate(filepath.Join(build, "pool-test"), pilot)
	if err != nil {
		t.Fatal(err)
	}
	jobs, _, err := p.promptKeys()
	if err != nil {
		t.Fatal(err)
	}
	var inputs [][2]string
	for key, text := range jobs {
		inputs = append(inputs, [2]string{key, text})
	}
	for name, v := range map[string]any{
		"prompts":  inputs,
		"features": p.features(),
		"answers":  p.answers,
		"queries":  p.queries,
		"pool":     object{{"root", "build/pool-test"}, {"versions", p.versions}},
	} {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(build, name+".json"), append(data, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Ensure the replay produces its own sign-flip report.
	path := filepath.Join(build, "checks.json")
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := audit(dir, "pilot"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("wrong pilot audit: %v", err)
	}
}

func TestAuditPrompts(t *testing.T) {
	jobs := make(prompts)
	a, b := jobs.key("first"), jobs.key("second")
	files := fstest.MapFS{
		"prompts.json": {},
		"logits.jsonl": {Data: []byte("[\"" + a + "\",1,[0,0,1]]\n[\"" + b + "\",1,[0,1,0]]\n")},
	}
	for i, rows := range [][][]string{
		{{b, "second"}, {a, "first"}},
		{{a, "first"}},
		{{a, "first"}, {a, "first"}},
		{{a, "first"}, {b, "wrong"}},
		{{a, "first"}, {"", ""}},
		{{a, "first"}, {b}},
	} {
		raw, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		files["prompts.json"].Data = raw
		if _, _, err := responses(files, jobs); (err == nil) != (i == 0) {
			t.Errorf("case %d: %v", i, err)
		}
	}
}

func TestAuditBanks(t *testing.T) {
	expected := fstest.MapFS{
		"room/version.json": {Data: []byte("bank")},
		"room/version.ids":  {Data: []byte("registry")},
	}
	files := fstest.MapFS{
		"pool/room/version.json": expected["room/version.json"],
		"pool/room/version.ids":  expected["room/version.ids"],
	}
	tree := map[string]object{"room": {{"1", "version"}}}
	if err := compareBanks(files, expected, "build/pool", tree); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"pool", "build/../pool", "build/."} {
		if err := compareBanks(files, expected, root, tree); err == nil {
			t.Errorf("accepted pool root %q", root)
		}
	}
	for name, record := range files {
		files[name] = &fstest.MapFile{Data: []byte("corrupt")}
		if err := compareBanks(files, expected, "build/pool", tree); err == nil {
			t.Errorf("accepted altered %s", name)
		}
		files[name] = record
	}
}
