package main

import (
	"github.com/WillBeebe/memoria/lessons"
	"strings"
	"testing"
)

func TestCoverage(t *testing.T) {
	row := "| [Search](p.md) | Hold | Reason. [Evidence](out.json) |\n"
	records := []lessons.Record{{Source: "nectere", Protocol: "lab/p.md", Evidence: "lab/out.json", Status: "Hold"}}
	if n, err := checkTable("nectere", "lab", row, records); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	for _, s := range []string{"", row + row, strings.Replace(row, "Hold", "Baseline", 1), strings.Replace(row, "out.json", "new.json", 1), row + strings.Replace(row, "p.md", "extra.md", 1)} {
		if _, err := checkTable("nectere", "lab", s, records); err == nil {
			t.Fatalf("accepted changed register %q", s)
		}
	}
}
