// Package study owns the synthetic world. The runtime receives only counts
// and the replies to questions it actually asks.
package study

import (
	"math/rand/v2"

	n "github.com/WillBeebe/memoria/neighborhood"
)

const (
	panels = 32
	ticks  = 1000
)

type frame struct {
	tick         uint64
	schedule     [n.Levels][n.Leaves]bool
	normal, slow [n.Leaves]uint8
}

func (f *frame) lookup(t uint64, a n.Address) (bool, bool) {
	if t != f.tick || !a.Valid() {
		return false, false
	}
	return f.schedule[a.Level][a.Index], true
}

func rng(seed int) *rand.Rand { return rand.New(rand.NewPCG(uint64(seed), 58713)) }

// Each site has its own routine lateness and response to maintenance.
// Planned work one level up affects a random subset of entire child groups.
// The independent failure uses the same node draws with a higher late rate.
func (f *frame) draw(r *rand.Rand, t int, calibrate int, scheduled bool, plannedZone int) {
	f.tick = uint64(t)
	var boost [n.Leaves]int
	for level := range n.Levels {
		if level > calibrate {
			break
		}
		span := 1 << (3 * level)
		for i := range n.Size(level) {
			active := r.IntN(1000) < [4]int{22, 13, 9, 6}[level]
			if level == calibrate {
				active = scheduled
			}
			if level == 3 && i == plannedZone {
				active = true
			}
			f.schedule[level][i] = active
			if !active {
				continue
			}
			if level == 0 {
				boost[i] += 175 + (i*117)%360
				continue
			}
			childSpan := span / n.Branch
			share := 235 + (i*83+level*37)%400
			for child := range n.Branch {
				if r.IntN(1000) >= share {
					continue
				}
				base := i*span + child*childSpan
				for k := base; k < base+childSpan; k++ {
					boost[k] += 260 + (i*119+level*67)%230
				}
			}
		}
	}
	for i := range n.Leaves {
		rate := 25 + (i*59+i/16*23)%121 + boost[i]
		var a, b uint8
		for range n.Nodes {
			u := r.IntN(1000)
			if u < rate {
				a++
			}
			if u < rate+450 {
				b++
			}
		}
		f.normal[i], f.slow[i] = a, b
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

type Calibration struct {
	Digest       string
	CentralLimit int
	Windows      int
}

// Train uses fresh, complete worlds at each scale. A higher observation is
// measured after the previously trained lower readers have actually acted.
func Train(path string) Calibration {
	room := n.NewRoom()
	var bounds [n.Levels][n.Leaves]n.Bounds
	var f frame
	for level := range n.Levels {
		r := rng(31000 + level)
		for tick := 1; tick <= 1280; tick++ {
			scheduled := tick > 1024
			f.draw(r, tick, level, scheduled, -1)
			counts := f.normal
			for l := 0; l < level; l++ {
				var next [n.Leaves]uint8
				for i := range n.Size(l) {
					if counts[i] == 0 {
						continue
					}
					a := n.Address{Level: l, Index: i}
					e := must(bounds[l][i].Assess(f.tick, a, int(counts[i]), n.Selective, f.lookup))
					if e.Forwarded {
						next[i/n.Branch]++
					}
				}
				counts = next
			}
			for i := range n.Size(level) {
				a := n.Address{Level: level, Index: i}
				err := room.Observe(n.Observation{Subject: a, Count: int(counts[i]), Scheduled: scheduled, Training: true, Resolved: true, Complete: true})
				if err != nil {
					panic(err)
				}
			}
		}
		for i := range n.Size(level) {
			bounds[level][i] = must(room.Bounds(n.Address{Level: level, Index: i}))
		}
	}
	c := Calibration{Digest: must(room.Save(path)), Windows: n.Subjects * 1280}
	m := must(room.Freeze())
	engine := must(n.New(m, n.Selective))
	var hist [n.Leaves + 1]int
	r := rng(32000)
	for t := 1; t <= 2048; t++ {
		f.draw(r, t, n.Levels, false, -1)
		out := must(engine.Step(f.tick, f.normal[:], f.lookup, nil))
		hist[out.ByLevel[0].Sent]++
	}
	seen := 0
	for i, v := range hist {
		seen += v
		if seen*100 >= 99*2048 {
			c.CentralLimit = i
			break
		}
	}
	return c
}
