package grade

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestFrozenComparison(t *testing.T) {
	t.Chdir("../..")
	report, err := Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range report.Rows {
		if row.Grounded && (!row.Correct || !row.Recalled) {
			t.Fatal("provenance mismatch")
		}
		if row.Mode == "cold" && len(row.Result.Hits) != 0 {
			t.Fatal("evidence leaked to cold reader")
		}
	}
	for _, i := range []int{2, 4, 6} {
		for q := range 36 {
			a, b := report.Rows[i*36+q], report.Rows[(i+1)*36+q]
			if !slices.Equal(a.Query.Rooms, b.Query.Rooms) || a.Result.Candidates != b.Result.Candidates {
				t.Fatal("unmatched shuffle")
			}
		}
	}
	report.Rows = nil
	got, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("results.json")
	if err != nil || !bytes.Equal(append(got, '\n'), want) {
		t.Fatal("results have changed", err)
	}
}
