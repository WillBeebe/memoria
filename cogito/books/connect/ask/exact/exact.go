// Package exact resolves numeric comparisons and identity matches with Fari.
package exact

import "github.com/WillBeebe/memoria/cogito/books/connect/ask/exact/internal/policy"

// Choose returns the zero-based position of the unique minimum or maximum.
// It requires "min" or "max" and two or three positive integers of at most
// nine digits. A missing observation (zero), invalid input or tie returns -1.
func Choose(op string, values []int) int {
	// Fari validates the original count. The unused third slot in a
	// two-way comparison needs an in-range placeholder.
	slots := [3]int{0, 0, 1}
	copy(slots[:], values)
	return index(policy.Winner(op, uint64(len(values)), uint64(slots[0]), uint64(slots[1]), uint64(slots[2])))
}

// Select returns the zero-based position of the sole matching record.
// Zero or multiple matches return -1.
func Select(matches []bool) int {
	var count, last uint64
	for i, matched := range matches {
		if matched {
			count++
			last = uint64(i + 1)
		}
	}
	return index(policy.Unique(count, last))
}

// Both Fari decisions reserve zero for abstention and number slots from one.
func index(slot uint64, err error) int {
	if err != nil {
		return -1
	}
	return int(slot) - 1
}
