package exact

import (
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books/connect/ask/exact/internal/policy"
)

func TestPolicySource(t *testing.T) {
	src, err := os.ReadFile("policy.fari")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(src)) != policy.SourceSHA256 {
		t.Fatal("regenerate internal/policy/policy_gen.go from policy.fari")
	}
}

// Use independent library extrema and count their occurrences. Exercise
// equal leaders, losing ties, invalid operands and both inclusive bounds.
func TestChoose(t *testing.T) {
	check := func(values []int) {
		t.Helper()
		for _, op := range []string{"min", "max"} {
			saved := slices.Clone(values)
			best := slices.Min(values)
			if op == "max" {
				best = slices.Max(values)
			}
			valid := true
			count := 0
			for _, n := range values {
				if n <= 0 || n > 999999999 {
					valid = false
				}
				if n == best {
					count++
				}
			}
			want := -1
			if valid && count == 1 {
				want = slices.Index(values, best)
			}
			if got := Choose(op, values); got != want || !slices.Equal(saved, values) {
				t.Fatalf("Choose(%q, %v) = %d, want %d. Input after call %v", op, saved, got, want, values)
			}
		}
	}
	domain := []int{-1, 0, 1, 2, 3, 999999998, 999999999, 1000000000}
	for _, a := range domain {
		for _, b := range domain {
			check([]int{a, b})
			for _, c := range domain {
				check([]int{a, b, c})
			}
		}
	}
}

func TestInvalidRequests(t *testing.T) {
	for _, op := range []string{"", "sum", "MIN", "min ", "m\x00x", "mé"} {
		for _, values := range [][]int{{5, 9}, {7, 3, 1}} {
			if got := Choose(op, values); got != -1 {
				t.Errorf("accepted %q with %v, got %d", op, values, got)
			}
		}
	}
	for _, values := range [][]int{nil, {}, {1}, {1, 2, 3, 4}} {
		if got := Choose("min", values); got != -1 {
			t.Errorf("accepted arity %d, got %d", len(values), got)
		}
	}
}

func TestSelect(t *testing.T) {
	for width := range 9 {
		for mask := range 1 << width {
			matches := make([]bool, width)
			for i := range matches {
				matches[i] = mask&(1<<i) != 0
			}
			want := slices.Index(matches, true)
			if want != -1 && slices.Contains(matches[want+1:], true) {
				want = -1
			}
			if got := Select(matches); got != want {
				t.Fatalf("Select(%v) = %d, want %d", matches, got, want)
			}
		}
	}
	matches := make([]bool, 10000)
	matches[9999] = true
	if got := Select(matches); got != 9999 {
		t.Fatalf("last match returned %d", got)
	}
	matches[0] = true
	if got := Select(matches); got != -1 {
		t.Fatalf("ambiguous match returned %d", got)
	}
}
