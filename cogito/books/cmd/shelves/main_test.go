package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/bank"
	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/predict"
	"github.com/WillBeebe/memoria/cogito/books/study"
)

// The integration test relaunches this binary in both read-only roles.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "-role" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestTransfer(t *testing.T) {
	dir := t.TempDir()
	must(os.Mkdir(filepath.Join(dir, "texts"), 0700))
	cat := get(os.Create(filepath.Join(dir, "catalog.jsonl")))
	for i := 1; i <= 3; i++ {
		fmt.Fprintf(cat, "{\"id\":%d,\"title\":\"story %d\"}\n", i, i)
		f := get(os.Create(filepath.Join(dir, "texts", fmt.Sprintf("%05d.txt", i))))
		for j := range 1200 {
			fmt.Fprintf(f, "chapter%dstory%d ", j, i)
		}
		must(f.Close())
	}
	must(cat.Close())
	dst := filepath.Join(dir, "library")
	r := run(dir, dst, []int{1, 3})
	if r.Verified != 3 || len(r.Checkpoints) != 2 {
		t.Fatal(r)
	}
	for _, point := range r.Checkpoints {
		if !point.Same || point.Scores.Long.Correct != point.Books || point.Scores.Broken.Abstain != point.Books {
			t.Fatal(point)
		}
		l := get(books.Open(dst, point.Pin))
		panel := study.Extended{Seed: 83297}
		must(panel.Evaluate(l, 1, get(os.ReadFile(filepath.Join(dir, "texts", "00001.txt")))))
		if panel.Sparse.Correct != 1 {
			t.Fatal(panel)
		}
		must(l.Close())
	}
}

func TestArchive(t *testing.T) {
	var r evidence
	must(json.Unmarshal(get(os.ReadFile("../../results.json")), &r))
	if r.Verified != 10000 || len(r.Checkpoints) != 3 {
		t.Fatal("wrong study size")
	}
	for i, n := range []int{1, 1000, 10000} {
		p := r.Checkpoints[i]
		reader := get(bank.Open(os.DirFS("../../counts"), predict.Room, p.Prediction.Pin))
		if reader.Writers() != n || p.Prediction.Probes != 12*n || p.Books != n || !p.Same || p.Scores.Pages != n || p.Scores.Broken.Abstain != n || p.Scores.Long.Wrong != 0 || p.Scores.Long.Correct+p.Scores.Long.Abstain != n || p.Index != 16*int64(p.Anchors) {
			t.Fatal(p)
		}
	}
	var panels []study.Extended
	must(json.Unmarshal(get(os.ReadFile("../../extension.json")), &panels))
	if len(panels) != 2 || panels[0].Base != r.Checkpoints[2].Scores.Long {
		t.Fatal("missing matched follow-up")
	}
	for _, p := range panels {
		if p.Base.Correct+p.Recovered-p.Lost != p.Sparse.Correct || p.Sparse.Correct+p.Sparse.Abstain != 10000 || p.Sparse.Wrong != 0 || p.Sparse.Pages >= p.Long.Pages {
			t.Fatal(p)
		}
	}
}

// TestCorpus replays all ingestion and transfer decisions. Use temporary
// space next to the source instead of assuming a multi-GB system temp dir.
func TestCorpus(t *testing.T) {
	src := os.Getenv("BOOK_SOURCE")
	if src == "" {
		t.Skip("set BOOK_SOURCE to the extracted PG-19 directory")
	}
	tmp, err := os.MkdirTemp(filepath.Dir(src), ".shelves-replay-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmp)
	var want evidence
	must(json.Unmarshal(get(os.ReadFile("../../results.json")), &want))
	got := run(src, filepath.Join(tmp, "replay"), []int{1, 1000, 10000})
	if got.Verified != want.Verified {
		t.Fatal(got.Verified)
	}
	for i, p := range got.Checkpoints {
		ref := want.Checkpoints[i]
		t.Logf("%d books, ingest %.2f ms, open %.2f ms, median page %d ns", p.Books, p.BuildMS, p.StartupMS, p.Fresh.PageNS)
		ref.Heap, ref.StartupMS, ref.BuildMS, ref.Online, ref.Fresh = p.Heap, p.StartupMS, p.BuildMS, p.Online, p.Fresh
		if p != ref {
			t.Errorf("checkpoint %d diverged\n%+v\n%+v", i, p, ref)
		}
	}
}
