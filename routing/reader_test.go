package routing

import (
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"testing/fstest"

	"github.com/WillBeebe/memoria/routing/internal/rules"
)

func TestPinnedSources(t *testing.T) {
	data, err := os.ReadFile("policy.fari")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != rules.SourceSHA256 {
		t.Fatal("regenerate routing/internal/rules", err)
	}
	if _, err := LoadTables(fstest.MapFS{"budget/results/model.json": {Data: []byte("{}")}}); err == nil {
		t.Fatal("accepted altered training file")
	}
	if _, err := (&Tables{}).NewReader(Adaptive); err == nil {
		t.Fatal("accepted empty training tables")
	}
}

func TestSealedGrades(t *testing.T) {
	tables, err := LoadTables(os.DirFS(".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tables.NewReader("unknown"); err == nil {
		t.Fatal("unknown mode")
	}
	r, err := tables.NewReader(Adaptive)
	if err != nil {
		t.Fatal(err)
	}
	fork, err := r.Fork()
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := fork.Open()
	if err != nil {
		t.Fatal(err)
	}
	for turn := 0; turn < 180; turn++ {
		q, err := r.Open()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = r.Open(); err == nil {
			t.Fatal("double open")
		}
		if _, err = r.Fork(); err == nil {
			t.Fatal("fork while pending")
		}
		if q.Turn != turn {
			t.Fatal(q)
		}
		changed := q
		changed.Sources[0] = 17
		for _, wrong := range []Round{changed, foreign, {}} {
			if err := r.Resolve(wrong, [8]bool{}); err == nil {
				t.Fatal("bad ticket consumed a turn")
			}
		}
		if turn < 64 {
			for _, source := range q.Sources {
				if source != turn%4 || q.Probe != -1 {
					t.Fatal("warmup", q)
				}
			}
		} else {
			if turn < 160 && q.Probe < 0 {
				t.Fatal("unused early probe")
			}
			for d, j := range q.Sources {
				if (d == q.Probe) == (r.topics[d].leader() == j) {
					t.Fatal("unmarked probe", q)
				}
			}
		}
		if err := r.Resolve(q, [8]bool{true}); err != nil {
			t.Fatal(err)
		}
		if err := r.Resolve(q, [8]bool{}); err == nil {
			t.Fatal("duplicate")
		}
	}
	if fork.turn != 0 || fork.topics[0].sources[0].seen != 0 {
		t.Fatal("fork leaked state")
	}
	if err := fork.Resolve(foreign, [8]bool{}); err != nil {
		t.Fatal(err)
	}
}

func TestVoteOnceAndRearm(t *testing.T) {
	tables := &Tables{ready: true}
	for i := range tables.evidence {
		tables.evidence[i] = 100
	}
	r, _ := tables.NewReader(Adaptive)
	d := &r.topics[0]
	for _, tt := range []struct{ hits, stage, signal int }{
		{58, 0, 0}, {59, 2, 100}, {64, 2, 100}, {53, 2, 100}, {59, 2, 100}, {52, 1, 100}, {59, 2, 200},
	} {
		for i := 0; i < 64; i++ {
			d.sources[0].seen++
			r.observeSignal(d, 0, i < tt.hits)
		}
		if d.sources[0].stage != tt.stage || r.signal != tt.signal {
			t.Fatal(tt, r.signal, d.sources[0])
		}
	}
}

func TestAlarmWaitsAndPreempts(t *testing.T) {
	r, _ := (&Tables{ready: true}).NewReader(Adaptive)
	r.turn = 166
	d := &r.topics[3]
	for i := 0; i < 6; i++ {
		d.grade(i+160, false, false)
	}
	if d.budget != 12 || d.debt != 0 {
		t.Fatal("no burst")
	}
	r.trial = 1
	r.remaining = 2
	for i := 0; i < 12; i++ {
		q, err := r.Open()
		if err != nil || q.Probe != 3 || r.trial != -1 || r.remaining != 0 {
			t.Fatal("failed to preempt", q, err)
		}
		if err := r.Resolve(q, [8]bool{true, true, true, true, true, true, true, true}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 64; i++ {
		d.grade(178+i, false, false)
	}
	if d.ready != 242 || d.debt != 0 || d.budget != 0 {
		t.Fatal("cooldown", d)
	}
	d.grade(242, false, false)
	if d.debt != 3 {
		t.Fatal("permanent suppression")
	}
}
