package routing

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
)

func read(t *testing.T, file string, v any) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, v); err != nil {
		t.Fatal(err)
	}
}

// Rebuild each reader's policy before consulting the frozen evaluation.
func TestTrustLedger(t *testing.T) {
	var in struct {
		Kind, Digest string
		Rows         [][]any
	}
	read(t, "../trust/results/ledger.json", &in)
	compact, err := json.Marshal([]any{in.Kind, in.Rows})
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(compact)) != in.Digest || len(in.Rows) != 21 {
		t.Fatal("invalid trust fixture", err)
	}
	cells := make(map[string]Counts)
	for _, row := range in.Rows {
		k := row[0].(string) + "." + row[1].(string)
		if _, ok := cells[k]; ok {
			t.Fatal("duplicate", k)
		}
		cells[k] = Counts{int(row[2].(float64)), int(row[3].(float64))}
	}
	type policy struct {
		One, Three float64
		PreferPeer bool
	}
	got := map[string]policy{}
	for reader, peer := range map[string]string{"qwen": "deepseek", "deepseek": "qwen"} {
		strength := func(group string) float64 {
			var trials [4]Counts
			for i := range trials {
				k := fmt.Sprintf("path.%s.%s.level%d", reader, group, i)
				trials[i] = cells[k]
				if trials[i].total() != 256 {
					t.Fatal("missing trial", k)
				}
			}
			return Reliance(trials)
		}
		pick := Promote(reader, peer, []string{"a", "b"}, "b", cells["term."+reader+"."+peer])
		got[reader] = policy{strength("one"), strength("three"), pick == "b"}
	}
	var want struct {
		Ledger string
		Policy map[string]policy
		Lanes  map[string]float64
	}
	read(t, "../trust/results/score.json", &want)
	if in.Digest != want.Ledger || len(want.Policy) != 2 || len(want.Lanes) != 3 {
		t.Fatal("invalid score fixture")
	}
	for reader, v := range want.Policy {
		if got[reader] != v {
			t.Errorf("%s: got %#v want %#v", reader, got[reader], v)
		}
	}
	for lane, p := range want.Lanes {
		if math.Abs(LaneAccuracy(cells["lanes."+lane])-p) > 0.0000005 {
			t.Error(lane)
		}
	}
}

func TestTrustCannotInsertOrAmplify(t *testing.T) {
	for _, tt := range []struct {
		peer, report string
		c            Counts
		want         string
	}{
		{"other", "b", Counts{2, 0}, "a"}, {"other", "b", Counts{3, 1}, "b"},
		{"other", "b", Counts{3, 2}, "a"}, {"other", "b", Counts{4, 2}, "b"},
		{"self", "b", Counts{4, 0}, "a"}, {"other", "x", Counts{4, 0}, "a"},
		{"other", "b", Counts{4, -1}, "a"}, {"other", "b", Counts{1_000_000_000, 1}, "a"},
	} {
		if got := Promote("self", tt.peer, []string{"a", "b"}, tt.report, tt.c); got != tt.want {
			t.Errorf("%+v got %s", tt, got)
		}
	}
	if Reliance([4]Counts{{1, 2}, {3, 0}, {3, 0}, {3, 0}}) != .25 || Reliance([4]Counts{{1, 2}, {3, 0}, {4, 0}, {3, 0}}) != 0 {
		t.Fatal("tie or incomplete comparison")
	}
}

func TestMatchedGuard(t *testing.T) {
	var l Ledger
	ids := []string{"west", "north"}
	choose := func(topic string, width int, incumbent string, margin int) Choice {
		t.Helper()
		v, err := l.Choose(topic, ids, width, incumbent, margin)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := choose("Weather", 0, "", 0); got.Source != "" {
		t.Fatal(got)
	}
	add := func(turn int, a, b bool) {
		t.Helper()
		if err := l.Observe("Weather", turn, map[string]bool{"north": a, "west": b}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 32; i++ {
		add(i, true, false)
	}
	for i := 0; i < 8; i++ {
		add(i+32, i < 6, i < 7)
	}
	if choose("Weather", 8, "", 0).Source != "west" || choose("Weather", 8, "north", 2).Source != "north" {
		t.Fatal("one win margin")
	}
	add(40, false, true)
	if got := choose("Weather", 8, "north", 2); got.Source != "west" || got.Hits != 7 || got.Total != 8 || got.Pooled {
		t.Fatal(got)
	}
	if got := choose("Weather", 0, "", 0); got.Source != "north" || got.Hits != 38 || got.Pooled {
		t.Fatal(got)
	}
	if got := choose("New", 8, "", 0); !got.Pooled || got.Source != "north" || got.Total != 41 {
		t.Fatal(got)
	}
	for _, grades := range []map[string]bool{{"north": false}, {"north": false, "different": true}} {
		if err := l.Observe("Weather", 41, grades); err == nil {
			t.Fatal("unmatched grades accepted")
		}
	}
	if err := l.Observe("Weather", 40, map[string]bool{"north": false, "west": true}); err == nil {
		t.Fatal("stale grades accepted")
	}
	add(41, true, false)
	if got := choose("Weather", 32, "", 0); got.Hits != 29 || got.Total != 32 {
		t.Fatal(got)
	}
	if _, err := l.Choose("New", ids, 8, "west", 2); err == nil {
		t.Fatal("pooled challenger acted as incumbent")
	}
	if err := l.Observe("New", 0, map[string]bool{"north": false, "west": true}); err != nil {
		t.Fatal(err)
	}
	if got := choose("New", 8, "north", 1); got.Source != "north" || got.Pooled {
		t.Fatal("short window changed incumbent", got)
	}
}
