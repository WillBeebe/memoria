// Command run sees only question strings and the authorized Nectere replies.
// The same binary replays without the model using request-bound receipts.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/WillBeebe/memoria/engine/lab"
	"github.com/WillBeebe/memoria/engine/lab/internal/receipt"
	"github.com/WillBeebe/memoria/engine/model"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func request(ctx context.Context, bin, snapshot string, batches []lab.Batch) []byte {
	var in bytes.Buffer
	enc := json.NewEncoder(&in)
	for _, q := range batches {
		check(enc.Encode(q))
	}
	args := []string{"exp", "memoria-recall", "--reader", filepath.Join(bin, "memoria-peer"), "--scope", "lab/shared", "--snapshot", "frozen/" + snapshot + ".memoria"}
	if batches == nil {
		args = append(args, "--list")
	}
	call := exec.CommandContext(ctx, filepath.Join(bin, "dag-ctl"), args...)
	call.Stdin = &in
	call.Stderr = os.Stderr
	b, err := call.Output()
	check(err)
	return b
}

// askOne runs the same two processes for an individual stored or new question.
// The final answer is released only after checking citations.
func askOne(ctx context.Context, bin, mode, question string, number int, s *receipt.Session) {
	switch mode {
	case "shared", "flat", "grouped", "individual":
	default:
		log.Fatal("expected shared, grouped, individual or flat")
	}
	snapshot := mode
	q := lab.Batch{Question: question, Limit: 2, Flat: mode == "flat"}
	if q.Flat {
		snapshot = "shared"
	} else {
		var names []string
		check(json.Unmarshal(request(ctx, bin, snapshot, nil), &names))
		var err error
		q.Rooms, err = s.Call(fmt.Sprintf("%s-route-%02d", mode, number)).Select(ctx, question, names)
		check(err)
	}
	var result lab.Result
	check(json.Unmarshal(request(ctx, bin, snapshot, []lab.Batch{q}), &result))
	raw, err := s.Call(fmt.Sprintf("%s-answer-%02d", mode, number)).Read(ctx, question, result.Hits, false)
	check(err)
	answer := raw.Supported(result.Hits)
	reply := struct {
		Question   string        `json:"question"`
		Rooms      []string      `json:"rooms,omitempty"`
		Candidates int           `json:"candidates"`
		Withheld   bool          `json:"withheld"`
		Answer     *model.Answer `json:"result,omitempty"`
	}{question, q.Rooms, result.Candidates, answer.Text == "", nil}
	if !reply.Withheld {
		reply.Answer = &answer
	}
	check(json.NewEncoder(os.Stdout).Encode(reply))
}

func main() {
	bin := flag.String("bin", "", "directory with dag-ctl and memoria-peer")
	demo := flag.Int("demo", 0, "replay just one question from the input array (1 to 36)")
	question := flag.String("question", "", "ask a new question with -live")
	mode := flag.String("mode", "shared", "one-question search mode")
	out := flag.String("out", "", "new result directory")
	live := flag.Bool("live", false, "use local model instead of replay")
	flag.Parse()
	if *bin == "" {
		log.Fatal("missing -bin")
	}
	if *question != "" {
		if !*live || *demo != 0 {
			log.Fatal("new questions require -live and no -demo")
		}
		s, err := receipt.New("")
		check(err)
		askOne(context.Background(), *bin, *mode, *question, 0, s)
		return
	}
	var qs []string
	check(json.NewDecoder(os.Stdin).Decode(&qs))
	if len(qs) != 36 {
		log.Fatal("expected 36 questions")
	}
	replay := "observed/calls.json"
	if *live {
		replay = ""
	}
	s, err := receipt.New(replay)
	check(err)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	if *demo != 0 {
		if *demo < 1 || *demo > len(qs) || *live {
			log.Fatal("invalid demo number or live flag")
		}
		askOne(ctx, *bin, *mode, qs[*demo-1], *demo-1, s)
		return
	}
	check(os.Mkdir(*out, 0700))
	var rows []lab.Row
	var plans []lab.Batch
	for modeID, mode := range lab.Modes {
		var results []lab.Result
		snapshot := mode
		if mode == "flat" || mode == "cold" {
			snapshot = "shared"
		}
		if modeID < 2 || modeID%2 == 0 {
			var names []string
			if modeID >= 2 {
				check(json.Unmarshal(request(ctx, *bin, snapshot, nil), &names))
			}
			plans = nil
			for i, q := range qs {
				batch := lab.Batch{Question: q, Limit: 2, Flat: mode == "flat"}
				if modeID >= 2 {
					batch.Rooms, err = s.Call(fmt.Sprintf("%s-route-%02d", mode, i)).Select(ctx, q, names)
					check(err)
				}
				plans = append(plans, batch)
			}
		}
		if mode != "cold" {
			r := json.NewDecoder(bytes.NewReader(request(ctx, *bin, snapshot, plans)))
			for range qs {
				var v lab.Result
				check(r.Decode(&v))
				if len(v.Hits) > 2 || v.Candidates < 1 {
					log.Fatal("invalid retrieval")
				}
				results = append(results, v)
			}
			if r.Decode(&struct{}{}) != io.EOF {
				log.Fatal("extra retrieval")
			}
		} else {
			results = make([]lab.Result, len(qs))
		}
		for i, q := range qs {
			raw, err := s.Call(fmt.Sprintf("%s-answer-%02d", mode, i)).Read(ctx, q, results[i].Hits, mode == "cold")
			check(err)
			rows = append(rows, lab.Row{Mode: mode, Number: i, Query: plans[i], Result: results[i], Raw: raw})
		}
		fmt.Fprintln(os.Stderr, "finished", mode)
		if *live {
			done, err := s.Finish()
			check(err)
			buf, err := json.Marshal(done)
			check(err)
			check(os.WriteFile(filepath.Join(*out, "calls.json"), buf, 0600))
		}
	}
	records, err := s.Finish()
	check(err)
	save := func(name string, v any) {
		data, err := json.MarshalIndent(v, "", "  ")
		check(err)
		check(os.WriteFile(filepath.Join(*out, name), append(data, '\n'), 0600))
	}
	save("calls.json", records)
	save("reader.json", rows)
}
