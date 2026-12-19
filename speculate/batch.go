package speculate

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

type Method struct {
	Name  string
	View  View
	Width int
}

var methods = []Method{
	{"full", Shared, Full}, {"adaptive", Shared, Adaptive},
	{"one", Shared, 1}, {"four", Shared, 4}, {"twelve", Shared, 12}, {"32", Shared, 32}, {"64", Shared, 64},
	{"flat", Flat, Adaptive}, {"pooled", Pooled, Adaptive}, {"rotated", Rotated, Adaptive},
}

type Prediction struct {
	Monitor  int
	Plan     Plan
	Scores   [][4]Estimate
	MaxWidth []int
}
type Batch struct {
	BankID      string
	Methods     []Method
	Predictions []Prediction
}

func (b *Batch) Save(path string) error { return save(path, b) }
func LoadBatch(path, bankID string) (*Batch, string, error) {
	b := new(Batch)
	id, err := load(path, b)
	if err != nil {
		return nil, "", err
	}
	if b.BankID != bankID || len(b.Methods) != len(methods) || len(b.Predictions) != Roots {
		return nil, "", errors.New("wrong forecast source or shape")
	}
	for i, m := range methods {
		if m != b.Methods[i] {
			return nil, "", errors.New("changed comparison methods")
		}
	}
	seen := [Nodes]bool{}
	for _, r := range b.Predictions {
		if r.Monitor < 0 || r.Monitor >= Nodes || seen[r.Monitor] || r.Plan.Origin != (r.Monitor+1)%Nodes || r.Plan.At != 0 || len(r.Scores) != len(methods) || len(r.MaxWidth) != len(methods) || r.Plan.Targets != r.Scores[1][3].Targets {
			return nil, "", errors.New("invalid observer")
		}
		seen[r.Monitor] = true
	}
	return b, id, nil
}

// Forecast launches one independent computation per observer. There is
// one start gate, never a barrier between simulated steps. The callback
// receives finished roots in completion order on the caller's goroutine.
func Forecast(ctx context.Context, bank *Bank, bankID string, monitors []int, done func(int)) (*Batch, error) {
	if len(monitors) != Roots {
		return nil, errors.New("expected exactly 1,000 distinct observers")
	}
	seen := [Nodes]bool{}
	for _, id := range monitors {
		if id < 0 || id >= Nodes || seen[id] {
			return nil, errors.New("unknown or duplicate observer")
		}
		seen[id] = true
	}
	var graphs [4]*Graph
	for i := range graphs {
		g, err := bank.Graph(View(i))
		if err != nil {
			return nil, err
		}
		graphs[i] = g
	}
	b := &Batch{BankID: bankID, Methods: append([]Method(nil), methods...), Predictions: make([]Prediction, Roots)}
	ready := sync.WaitGroup{}
	ready.Add(Roots)
	start := make(chan struct{})
	results := make(chan int, Roots)
	for i, id := range monitors {
		go func() {
			ready.Done()
			<-start
			defer func() { results <- i }()
			origin := (id + 1) % Nodes
			r := &b.Predictions[i]
			r.Monitor = id
			r.Scores = make([][4]Estimate, len(methods))
			r.MaxWidth = make([]int, len(methods))
			var exact [2*Horizon + 1]float64
			for j, m := range methods {
				if ctx.Err() != nil {
					return
				}
				var w Walk
				var dist [2*Horizon + 1]float64
				graphs[m.View].walk(origin, 0, m.Width, &w, &dist)
				if j == 0 {
					exact = dist
				} else if m.View == Shared {
					gap := 0.0
					for d, p := range dist {
						if p > exact[d]+1e-12 {
							panic(fmt.Sprintf("pruning fabricated mass at %d", d))
						}
						gap += exact[d] - p
					}
					if delta := gap - w.At[3].Removed; delta > 1e-10 || delta < -1e-10 {
						panic("unaccounted probability")
					}
				}
				if j == 1 {
					r.Plan = w.Plan
				}
				r.Scores[j], r.MaxWidth[j] = w.At, w.MaxWidth
			}
		}()
	}
	ready.Wait()
	close(start)
	for range Roots {
		i := <-results
		if done != nil && ctx.Err() == nil {
			done(i)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return b, nil
}
