// Command replay writes deterministic evidence curves for the local context study.
package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"

	"github.com/WillBeebe/memoria/reach"
)

const (
	queries   = 1024
	maxLength = 128
)

type counts struct {
	exact, lucky, abstain, reads, transitions, peak int
}

// Grade after the reader has stopped. No expected key or digit is available
// through the observer. A matching sum alone never counts as evidence.
func (c *counts) grade(d reach.Decision, keys []uint64, ring []reach.Record, start, k int) {
	c.reads += d.Reads
	c.transitions += d.Transitions
	c.peak = max(c.peak, d.Reads)
	if !d.Complete {
		c.abstain++
		return
	}
	sum, exact := 0, len(keys) == k
	for j := range k {
		want := ring[(start+j)%len(ring)]
		sum += int(want.Digit)
		exact = exact && keys[j] == want.Key
	}
	if d.Sum == sum {
		if exact {
			c.exact++
		} else {
			c.lucky++
		}
	}
}

func measure(store reach.Source, records []reach.Record, starts []int, k, b int, mode reach.Mode) counts {
	var c counts
	// The write-only trace is scorer storage, outside the decision loop.
	var trace [maxLength]uint64
	var used int
	record := func(id uint64) {
		trace[used] = id
		used++
	}
	for _, start := range starts {
		used = 0
		d := reach.Sum(store, records[start].Key, k, b, mode, record)
		c.grade(d, trace[:used], records, start, k)
	}
	return c
}

const header = "offset,records,buckets,budget,policy,queries"

type panel struct {
	n      int
	offset uint64
}

func curve(all *bytes.Buffer, store reach.Source, records []reach.Record, starts []int, b int, mode reach.Mode, id string) (string, error) {
	limit := min(maxLength, b)
	begin := all.Len()
	k95, at, failed, missed := 0, "", "", ""
	for k := 1; k <= limit; k++ {
		c := measure(store, records, starts, k, b, mode)
		if c.peak > b {
			return "", fmt.Errorf("%s exceeded read cap", id)
		}
		fmt.Fprintf(all, "%s,%d,%d,%d,%d,%d,%d,%d\n", id, k, c.exact, c.lucky, c.abstain, c.reads, c.transitions, c.peak)
		if failed != "" {
			continue
		}
		if 100*c.exact >= 95*len(starts) {
			k95, at = k, fmt.Sprint(c.exact)
		} else {
			failed, missed = fmt.Sprint(k), fmt.Sprint(c.exact)
		}
	}
	return fmt.Sprintf("%s,%d,%s,%s,%s,%d,%x", id, k95, at, failed, missed, limit, sha256.Sum256(all.Bytes()[begin:])), nil
}

func replay(path string) ([]byte, []byte, error) {
	var summary, all bytes.Buffer
	fmt.Fprintln(&summary, header+",k95,at_k95,first_failure_k,at_failure,limit,curve_sha256")
	fmt.Fprintln(&all, header+",k,exact,lucky_sum,abstain,reads,owner_changes,max_reads")
	// Offset zero is the frozen study. Four fresh rings check the 64-read
	// result after observing the primary panel.
	panels := []panel{
		{4096, 0}, {65536, 0}, {1048576, 0},
		{1048576, 10}, {1048576, 20}, {1048576, 30}, {1048576, 40},
	}
	for _, p := range panels {
		n := p.n
		budgets := []int{16, 64, 256}
		modes := []reach.Mode{reach.Pooled, reach.Fixed, reach.First, reach.Home}
		if p.offset != 0 {
			budgets = []int{64}
			modes = []reach.Mode{reach.Pooled, reach.Fixed}
		}
		records := ring(n, p.offset)
		if err := persist(path, records, p.offset); err != nil {
			return nil, nil, err
		}
		starts := make([]int, queries)
		rng := rand.New(rand.NewPCG(5+p.offset, 6+p.offset))
		for i := range starts {
			starts[i] = rng.IntN(n)
		}
		for _, buckets := range []int{32768, n / 4} {
			store, err := reopen(path, buckets, n)
			if err != nil {
				return nil, nil, err
			}
			for _, b := range budgets {
				for _, mode := range modes {
					id := fmt.Sprintf("%d,%d,%d,%d,%s,%d", p.offset, n, buckets, b, mode, queries)
					row, err := curve(&all, store, records, starts, b, mode, id)
					if err != nil {
						return nil, nil, err
					}
					fmt.Fprintln(&summary, row)
				}
			}
		}
	}
	return summary.Bytes(), all.Bytes(), nil
}

func main() {
	const dir = "build/reach"
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Fatal(err)
	}
	summary, curves, err := replay(filepath.Join(dir, "snapshot.bin"))
	if err != nil {
		log.Fatal(err)
	}
	for name, data := range map[string][]byte{"summary.csv": summary, "curves.csv": curves} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("Wrote capacity boundaries and full curves in build/reach/")
}
