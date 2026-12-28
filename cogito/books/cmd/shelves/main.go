// Command shelves grows one collection, then runs independent probe readers.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"time"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/predict"
	"github.com/WillBeebe/memoria/cogito/books/study"
)

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func send(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	must(enc.Encode(v))
}

func get[T any](v T, err error) T { must(err); return v }
func child(dir, role, pin string, request, reply any) {
	path := get(os.Executable())
	c := exec.Command(path, "-role", role, "-pin", pin)
	c.Dir = dir
	c.Stdin = bytes.NewReader(get(json.Marshal(request)))
	c.Stderr = os.Stderr
	must(json.Unmarshal(get(c.Output()), reply))
}

type result struct {
	Books      int            `json:"books"`
	Pin        string         `json:"library_pin"`
	Text       int64          `json:"text_bytes"`
	Anchors    int            `json:"anchor_count"`
	Index      int64          `json:"anchor_bytes"`
	Manifest   int64          `json:"manifest_bytes"`
	Forecast   int64          `json:"count_snapshot_bytes"`
	Prior      study.Counts   `json:"before_each_book_36_words"`
	Scores     study.Scores   `json:"after_learning"`
	Same       bool           `json:"fresh_replies_identical"`
	Prediction predict.Result `json:"held_out_word_length"`
	BuildMS    float64        `json:"cumulative_ingest_ms"`
	StartupMS  float64        `json:"fresh_open_ms"`
	Heap       int64          `json:"fresh_reader_heap_bytes"`
	Online     study.Timing   `json:"live_warm"`
	Fresh      study.Timing   `json:"fresh_warm"`
}

type evidence struct {
	Checkpoints []result `json:"checkpoints"`
	Verified    int      `json:"full_texts_verified"`
}

func elapsed(start time.Time) float64 { return float64(time.Since(start)) / 1e6 }

func run(src, dir string, steps []int) evidence {
	var report evidence
	w := get(books.Create(dir))
	pool := filepath.Join(dir, "counts")
	must(os.Mkdir(pool, 0700))
	cat := get(os.Open(filepath.Join(src, "catalog.jsonl")))
	defer cat.Close()
	dec := json.NewDecoder(cat)
	var q study.Questions
	var k study.Key
	var prior study.Counts
	var training predict.Study
	var digests [][32]byte
	var build float64
	seen := map[[32]byte]bool{}
	for _, n := range steps {
		for id := len(digests) + 1; id <= n; id++ {
			var b struct {
				ID         int
				Title, URL string
			}
			must(dec.Decode(&b))
			if b.ID != id {
				log.Fatal("nonconsecutive catalog")
			}
			text := get(os.ReadFile(filepath.Join(src, "texts", fmt.Sprintf("%05d.txt", id))))
			h := sha256.Sum256(text)
			if seen[h] {
				log.Fatalf("duplicate book %d", id)
			}
			seen[h] = true
			digests = append(digests, h)
			panel, key, err := study.Probe(id, text)
			if err != nil {
				log.Fatalf("book %d: %v", id, err)
			}
			prior.Add(get(w.Find(panel.Cues[1])), key.Goals[1])
			q.Cues = append(q.Cues, panel.Cues...)
			q.Pages = append(q.Pages, panel.Pages...)
			k.Pages = append(k.Pages, key.Pages...)
			k.Goals = append(k.Goals, key.Goals...)
			start := time.Now()
			if err = training.Add(id, text); err != nil {
				log.Fatalf("book %d: %v", id, err)
			}
			must(w.Add(b.Title, b.URL, text))
			build += elapsed(start)
			if id%1000 == 0 {
				log.Printf("read %d books", id)
			}
		}
		start := time.Now()
		pin := get(w.Freeze())
		req := get(training.Publish(pool))
		build += elapsed(start)
		var forecast predict.Forecast
		child(pool, "forecast", "", req, &forecast)
		prediction := get(training.Score(forecast))
		live := get(study.Ask(w.Library, q))
		var fresh study.Response
		child(dir, "read", pin, q, &fresh)
		r := result{
			Books: n, Pin: pin, Text: w.Size(), Anchors: w.Routes, Index: int64(w.Routes) * 16,
			Manifest: get(os.Stat(filepath.Join(dir, pin+".json"))).Size(),
			Forecast: get(os.Stat(filepath.Join(pool, predict.Room, req.Pin+".json"))).Size(),
			Prior:    prior, Scores: get(study.Score(live.Replies, k)),
			Same: reflect.DeepEqual(live.Replies, fresh.Replies), Prediction: prediction,
			BuildMS: build, StartupMS: fresh.StartupMS, Heap: fresh.IndexHeap,
			Online: live.Timing, Fresh: fresh.Timing,
		}
		if !r.Same || r.Scores.Pages != n {
			log.Fatal("reader divergence or page recall failure")
		}
		report.Checkpoints = append(report.Checkpoints, r)
		log.Printf("checkpoint %d published at %s", n, pin)
	}
	must(w.Close())
	w = nil
	runtime.GC()
	// A third read reconstructs every page, including those never probed.
	l := get(books.Open(dir, report.Checkpoints[len(report.Checkpoints)-1].Pin))
	defer l.Close()
	for i, h := range digests {
		d := sha256.New()
		for j := 0; j*books.PageSize < l.Books[i].Size; j++ {
			d.Write(get(l.Page(i+1, j)))
		}
		if !bytes.Equal(d.Sum(nil), h[:]) {
			log.Fatalf("failed full reconstruction of book %d", i+1)
		}
		report.Verified++
	}
	return report
}

func main() {
	role := flag.String("role", "study", "study, extend, read, forecast, page or quote")
	src := flag.String("src", "", "input corpus directory")
	dir := flag.String("dir", ".", "library directory")
	pin := flag.String("pin", "", "trusted library version")
	id := flag.Int("book", 1, "one-based book number")
	page := flag.Int("page", 0, "zero-based page number")
	flag.Parse()
	switch *role {
	case "extend":
		l := get(books.Open(*dir, *pin))
		defer l.Close()
		panels := []study.Extended{{Seed: 35831}, {Seed: 83297}}
		for i := range l.Books {
			text := get(os.ReadFile(filepath.Join(*src, "texts", fmt.Sprintf("%05d.txt", i+1))))
			for j := range panels {
				if err := panels[j].Evaluate(l, i+1, text); err != nil {
					log.Fatalf("book %d %v", i+1, err)
				}
			}
		}
		send(panels)
	case "read":
		start := time.Now()
		l := get(books.Open(*dir, *pin))
		defer l.Close()
		elapsed := elapsed(start)
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		var q study.Questions
		must(json.NewDecoder(os.Stdin).Decode(&q))
		reply := get(study.Ask(l, q))
		reply.StartupMS, reply.IndexHeap = elapsed, int64(stats.HeapAlloc)
		send(reply)
	case "forecast":
		var req predict.Request
		must(json.NewDecoder(os.Stdin).Decode(&req))
		send(get(predict.Read(os.DirFS(*dir), req)))
	case "page", "quote":
		l := get(books.Open(*dir, *pin))
		defer l.Close()
		if *role == "page" {
			get(os.Stdout.Write(get(l.Page(*id, *page))))
			return
		}
		cue := get(io.ReadAll(io.LimitReader(os.Stdin, books.MaxCue+1)))
		m := get(l.Locate(cue))
		if m.Book == 0 {
			log.Fatal("no unique indexed match")
		}
		fmt.Fprintf(os.Stderr, "%s, byte %d\n", l.Books[m.Book-1].Title, m.Offset)
		get(os.Stdout.Write(m.Next))
	case "study":
		if *src == "" || *dir == "." {
			log.Fatal("provide -src corpus and -dir new-library")
		}
		send(run(*src, *dir, []int{1, 1000, 10000}))
	default:
		log.Fatal("unknown role")
	}
}
