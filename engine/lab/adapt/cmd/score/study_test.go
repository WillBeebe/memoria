package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"

	"github.com/WillBeebe/memoria/engine/lab/adapt/internal/grade"
)

func TestFrozenScores(t *testing.T) {
	root := os.DirFS("../..")
	for _, prefix := range []string{"", "paraphrase/", "challenge/"} {
		t.Run(prefix+"results", func(t *testing.T) {
			var report any
			var err error
			switch prefix {
			case "challenge/":
				report, err = grade.Challenge(root, false)
			case "paraphrase/":
				report, err = grade.Evaluate(paraphrase{root}, false)
			default:
				report, err = grade.Evaluate(root, false)
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			want, err := fs.ReadFile(root, prefix+"results.json")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(append(got, '\n'), want) {
				t.Fatal("recorded scores changed")
			}
		})
	}
}

func TestRequireMatchedEvidence(t *testing.T) {
	files := fstest.MapFS{}
	for _, name := range []string{"data/notes.json", "challenge/data/notes.json", "challenge/data/probes.json", "challenge/extended/rooms.json", "challenge/observed/reader.json"} {
		b, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: b}
	}
	s, err := grade.Challenge(files, true)
	if err != nil || len(s) != 2 || len(s[1].Rows) != 96 {
		t.Fatal("incomplete comparison", err)
	}
	file := files["challenge/observed/reader.json"]
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(file.Data, &rows); err != nil {
		t.Fatal(err)
	}
	rows[1]["hits"] = json.RawMessage("[]")
	file.Data, err = json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := grade.Challenge(files, false); err == nil {
		t.Fatal("accepted unequal evidence")
	}
}
