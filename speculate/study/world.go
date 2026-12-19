// Package study owns synthetic outcomes. The graph code cannot import this package.
package study

import (
	"math/rand/v2"

	s "github.com/WillBeebe/memoria/speculate"
)

type rates struct{ hold, skip int }

func landscape() [s.Nodes]rates {
	// Hidden regional variation at three scales. No probabilities are passed
	// to the graph learner, including for sites with no training examples.
	r := rand.New(rand.NewPCG(16051, 87011))
	var a, b rates
	var world [s.Nodes]rates
	for i := range world {
		if i%256 == 0 {
			a = rates{15 + r.IntN(230), 15 + r.IntN(160)}
		}
		if i%16 == 0 {
			b = rates{r.IntN(40), r.IntN(40)}
		}
		world[i] = rates{a.hold + b.hold + r.IntN(20), a.skip + b.skip + r.IntN(20)}
	}
	return world
}
func (p rates) step(x int) int {
	if x < p.hold {
		return 0
	}
	if x >= 1000-p.skip {
		return 2
	}
	return 1
}
func Train() *s.Bank {
	r := rand.New(rand.NewPCG(410000, 1))
	bank := s.NewBank()
	for id, p := range landscape() {
		n := [8]int{0, 0, 4, 4, 8, 16, 32, 256}[r.IntN(8)]
		for range n {
			if err := bank.Observe(s.Observation{Node: id, Step: p.step(r.IntN(1000)), Resolved: true, Training: true}); err != nil {
				panic(err)
			}
		}
	}
	return bank
}
func Monitors() []int { return rand.New(rand.NewPCG(420000, 1)).Perm(s.Nodes)[:s.Roots] }

type path [s.Horizon + 1]int

func outcomes(incident bool, seed int) []path {
	return panel(seed, func(int) bool { return incident })
}

func panel(seed int, affected func(int) bool) []path {
	w := landscape()
	paths := make([]path, s.Roots)
	for i, id := range Monitors() {
		incident := affected(i)
		r := rand.New(rand.NewPCG(uint64(seed+i), 1))
		position := (id + 1) % s.Nodes
		paths[i][0] = position
		for t := 1; t <= s.Horizon; t++ {
			step, extra := w[position].step(r.IntN(1000)), r.IntN(1000)
			if incident && t > 400 && t <= 500 && extra < 550 {
				step = 0
			}
			position = (position + step) % s.Nodes
			paths[i][t] = position
		}
	}
	return paths
}
