package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/WillBeebe/memoria/reach"
)

func TestGrade(t *testing.T) {
	r := []reach.Record{{Key: 21, Digit: 7}, {Key: 22, Digit: 4}}
	var c counts
	d := reach.Decision{Sum: 11, Complete: true, Reads: 2}
	c.grade(d, []uint64{22, 21}, r, 0, 2)
	c.grade(d, []uint64{21, 22}, r, 0, 2)
	d.Sum++
	c.grade(d, []uint64{21, 22}, r, 0, 2)
	if c.lucky != 1 || c.exact != 1 || c.reads != 6 {
		t.Fatal(c)
	}
}

// Reconstruct cost directly from 1-based ranks, independent of the reader,
// including paths which wrap past the last record.
func TestCosts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot")
	records := ring(256, 0)
	if err := persist(path, records, 0); err != nil {
		t.Fatal(err)
	}
	store, err := reopen(path, 32, len(records))
	if err != nil {
		t.Fatal(err)
	}
	rank := make(map[uint64]int)
	for owner, shard := range store {
		for bin, rows := range shard {
			for i, r := range rows {
				if int(r.Key%32) != bin*reach.Shards+owner {
					t.Fatal("misrouted record")
				}
				rank[r.Key] = i + 1
			}
		}
	}
	if len(rank) != len(records) {
		t.Fatal("missing record")
	}
	for start, r := range records {
		cost := 0
		for k := 1; k <= 12; k++ {
			cost += rank[records[(start+k-1)%len(records)].Key]
			for _, b := range []int{cost - 1, cost} {
				d := reach.Sum(store, r.Key, k, b, reach.Pooled, nil)
				if d.Complete != (b == cost) || d.Reads > b || (d.Complete && d.Reads != cost) {
					t.Fatal(start, k, b, d)
				}
			}
		}
	}
	if _, err := reopen(path, 32, len(records)+1); err == nil {
		t.Fatal("truncated snapshot accepted")
	}
	if _, err := reopen(path, 32, len(records)-1); err == nil {
		t.Fatal("extra record accepted")
	}
}

func TestPanel(t *testing.T) {
	if testing.Short() {
		t.Skip("full evidence panel")
	}
	got, _, err := replay(filepath.Join(t.TempDir(), "snapshot"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../summary.csv")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("capacity boundary or complete curve digest changed", err)
	}
}
