package bank

import (
	"errors"
	"fmt"
	"strings"
)

// Auto requests the shortest representation preserving a unique leader.
const Auto = -1

// Context validates a symbol history and returns the two suffix coordinates.
func Context(history string) (a, b int, err error) {
	if len(history) < 2 || len(history) > 6 || strings.Trim(history, "ABC") != "" {
		return 0, 0, errors.New("memoria: expected 2 to 6 symbols from ABC")
	}
	n := len(history)
	return int(history[n-2] - 'A'), int(history[n-1] - 'A'), nil
}

// rates implements precision/policy.fari using exact integer operations. The
// numerator stays below 2^48, including at the largest supported bank size.
func rates(counts [3]int, digits int) (values [3]int64, places int, err error) {
	if digits < Auto || digits > 5 {
		return values, Auto, errors.New("memoria: expected auto or 0 to 5 decimals")
	}
	var total int64
	for _, v := range counts {
		if v < 0 || v > 12*maxWriters {
			return values, Auto, errors.New("memoria: invalid count")
		}
		total += int64(v)
	}
	if total > 12*maxWriters {
		return values, Auto, errors.New("memoria: too much evidence")
	}
	if total == 0 {
		return values, Auto, nil
	}
	scale := int64(1)
	for d := 0; d <= 5; d++ {
		for k, n := range counts {
			values[k] = (200*int64(n)*scale + total) / (2 * total)
		}
		if d == digits || (digits == Auto && leader(values) >= 0) {
			return values, d, nil
		}
		scale *= 10
	}
	return values, Auto, nil
}

func leader[T int | int64](row [3]T) int {
	for k, n := range row {
		if n > row[(k+1)%3] && n > row[(k+2)%3] {
			return k
		}
	}
	return -1
}

// Prompt formats unsmoothed frequencies. The prompt and precision are nil
// when the context is unseen or automatic precision cannot break a tie.
func Prompt(history string, counts [3]int, digits int) (*string, *int, error) {
	if _, _, err := Context(history); err != nil {
		return nil, nil, err
	}
	values, places, err := rates(counts, digits)
	if err != nil || places < 0 {
		return nil, nil, err
	}
	var labels [3]string
	for k, v := range values {
		s := fmt.Sprintf("%0*d", places+1, v)
		if places != 0 {
			split := len(s) - places
			s = s[:split] + "." + s[split:]
		}
		labels[k] = s
	}
	prefix := "Recent symbols: "
	if len(history) == 6 {
		prefix = "Last six: "
	}
	msg := prefix + strings.Join(strings.Split(history, ""), " ") +
		". For this context historical frequencies were A " + labels[0] + "%, B " + labels[1] + "%, C " + labels[2] + "%. Which symbol has the highest probability of occurring next? Answer with one letter only: A, B or C."
	return &msg, &places, nil
}
