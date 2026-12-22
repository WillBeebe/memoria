// Package reach tests how much linked evidence a bounded reader can combine.
// The record store and independent scoring trace live outside the reader.
package reach

import "github.com/WillBeebe/memoria/reach/internal/policy"

const Shards = 8

type Record struct {
	Key, Next uint64
	Digit     uint8
}

// Source yields a single candidate from the requested key's bucket, in stored
// order. A false response ends the bucket without charging a record read.
type Source interface {
	Candidate(key uint64, rank int) (Record, bool)
}

type Mode string

const (
	Pooled Mode = "pooled"
	Fixed  Mode = "fixed"
	First  Mode = "first"
	Home   Mode = "home"
)

type Decision struct {
	Sum, Reads, Transitions int
	Complete                bool
}

// Sum walks exactly length links or abstains. The optional observer receives
// accepted keys for scoring and cannot return information to the reader.
func Sum(store Source, key uint64, length, budget int, mode Mode, observe func(uint64)) Decision {
	var d Decision
	if length < 1 || budget < length || (mode != Pooled && mode != Fixed && mode != First && mode != Home) {
		return d
	}
	home := key % Shards
	previous := home
	for i := 0; i < length; i++ {
		owner := key % Shards
		quota := budget / length
		if i < budget%length {
			quota++
		}
		for rank := 0; ; rank++ {
			later := length - i - 1
			allowed, err := policy.MayRead(budget-d.Reads > later, mode != Fixed, rank < quota, mode == Home, owner == home)
			if err != nil || !allowed {
				return d
			}
			if owner != previous {
				d.Transitions++
				previous = owner
			}
			candidate, ok := store.Candidate(key, rank)
			if !ok {
				return d
			}
			d.Reads++
			if mode != First && candidate.Key != key {
				continue
			}
			if observe != nil {
				observe(candidate.Key)
			}
			d.Sum += int(candidate.Digit)
			key = candidate.Next
			break
		}
	}
	d.Complete = true
	return d
}
