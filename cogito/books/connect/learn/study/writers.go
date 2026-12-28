package study

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/WillBeebe/memoria/cogito/association"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
	"github.com/WillBeebe/memoria/engine"
)

// The instructor validates passage identity. Each worker gets only its
// inputs. There is no permission to inspect another worker's observations.
func writers(practice []Practice, advice bool) ([]association.Record, error) {
	var receipts ask.Receipts
	if advice {
		f, err := os.Open("learn/writers.jsonl")
		if err != nil {
			return nil, err
		}
		defer f.Close()
		receipts, err = ask.Read(f)
		if err != nil {
			return nil, err
		}
	}
	var groups [shelf.Writers][]association.Observation
	for _, p := range practice {
		for _, e := range p.Samples() {
			var nomination struct{ Word string }
			if advice {
				h := trial.Hash(e.Prompt())
				r, ok := receipts[h]
				if !ok {
					return nil, errors.New("missing proposal")
				}
				delete(receipts, h)
				if json.Unmarshal([]byte(r.Reply), &nomination) != nil {
					nomination.Word = ""
				}
			}
			id := e.Book % shelf.Writers
			groups[id] = append(groups[id], association.Observation{Source: strconv.Itoa(e.Book), Property: e.Property, Text: e.Text, Nomination: nomination.Word})
		}
	}
	if len(receipts) != 0 {
		return nil, errors.New("extra proposals")
	}
	c := engine.New()
	var tasks []engine.Task
	for i, group := range groups {
		id := fmt.Sprintf("writer%d", i)
		scope := fmt.Sprintf("books/inbox%d", i)
		buf, err := json.Marshal(group)
		if err != nil {
			return nil, err
		}
		if _, err = c.Publish(scope, 0, buf); err != nil {
			return nil, err
		}
		v, err := c.View(scope)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, engine.Task{ID: id, View: v, Work: func(ctx context.Context, v engine.View) ([]byte, error) {
			buf, _, err := v.Read(scope)
			if err != nil {
				return nil, err
			}
			var observations []association.Observation
			if err := json.Unmarshal(buf, &observations); err != nil {
				return nil, err
			}
			var records []association.Record
			for _, o := range observations {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				rec, err := association.Observe(id, o)
				if err != nil {
					return nil, err
				}
				records = append(records, rec)
			}
			return json.Marshal(records)
		}})
	}
	batches, err := engine.Run(context.Background(), tasks)
	if err != nil {
		return nil, err
	}
	var records []association.Record
	for _, batch := range batches {
		var r []association.Record
		if err := json.Unmarshal(batch, &r); err != nil {
			return nil, err
		}
		records = append(records, r...)
	}
	return records, nil
}
