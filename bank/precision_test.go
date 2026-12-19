package bank

import (
	"crypto/sha256"
	"fmt"
	"math/big"
	"os"
	"strings"
	"testing"
)

func TestPrecisionPolicy(t *testing.T) {
	src, err := os.ReadFile("../precision/policy.fari")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(src)) != "af1550072742df1e26ff2df5f5c29d9937bd95ea86bab6494d03963cb312af21" {
		t.Fatal("precision/policy.fari changed, review the native rounding and precision selection rules")
	}
	for _, tc := range []struct {
		counts [3]int
		digits int
		expect string
	}{
		{[3]int{1, 7, 0}, 0, "A 13%, B 88%, C 0%"},
		{[3]int{1, 2, 0}, 5, "A 33.33333%, B 66.66667%, C 0.00000%"},
		{[3]int{1, 1, 0}, 2, "A 50.00%, B 50.00%, C 0.00%"},
	} {
		msg, places, err := Prompt("CABAAB", tc.counts, tc.digits)
		if err != nil || msg == nil || places == nil || *places != tc.digits || !strings.Contains(*msg, tc.expect) || !strings.HasPrefix(*msg, "Last six: C A B A A B. ") {
			t.Errorf("bad rendering for %+v", tc)
		}
	}
	for _, row := range [][3]int{{1, 1, 0}, {}, {5_999_997, 5_999_998, 5}} {
		// Only equal counts (or a leader hidden even at five digits) abstain.
		msg, places, err := Prompt("AB", row, Auto)
		if err != nil || msg != nil || places != nil {
			t.Errorf("expected abstention for %v, got %v %v", row, msg, err)
		}
	}
	for _, row := range [][3]int{{-1, 0, 0}, {12_000_000, 1, 0}} {
		if _, _, err := Prompt("AB", row, Auto); err == nil {
			t.Errorf("invalid counts %v accepted", row)
		}
	}
	for _, d := range []int{-2, 6} {
		if _, _, err := Prompt("AB", [3]int{1, 2, 3}, d); err == nil {
			t.Errorf("invalid digits %d accepted", d)
		}
	}
	for d, delta := range []int{100000, 10000, 1000, 100, 10, 1} {
		_, places, err := Prompt("AB", [3]int{4_000_000, 4_000_000 + delta, 2_000_000 - delta}, Auto)
		if err != nil || places == nil || *places != d {
			t.Errorf("wrong precision for delta %d", delta)
		}
	}
}

// Use rational arithmetic and FloatString's half-away-from-zero rounding as
// an independent oracle through the largest supported population.
func TestExactRounding(t *testing.T) {
	for _, n := range []int{1, 8, 32, 4999, 10_000_000, 11_999_999, 12_000_000} {
		for pct := 0; pct <= 100; pct++ {
			a := n * pct / 100
			row := [3]int{a, (n - a) / 2, (n - a + 1) / 2}
			first := -1
			for d := 0; d <= 5; d++ {
				got, digits, err := rates(row, d)
				if err != nil || digits != d {
					t.Fatal(err)
				}
				for k, x := range row {
					want := big.NewRat(100*int64(x), int64(n)).FloatString(d)
					z := strings.TrimLeft(strings.ReplaceAll(want, ".", ""), "0")
					if z == "" {
						z = "0"
					}
					if fmt.Sprint(got[k]) != z {
						t.Fatalf("%v, places %d, got %d, want %s", row, d, got[k], z)
					}
				}
				top := max(got[0], got[1], got[2])
				matches := 0
				for _, v := range got {
					if v == top {
						matches++
					}
				}
				if matches == 1 && first < 0 {
					first = d
				}
			}
			if _, got, err := rates(row, Auto); err != nil || got != first {
				t.Fatalf("auto for %v gave %d, want %d", row, got, first)
			}
		}
	}
}
