package grade

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model"
)

// The fixture deliberately varies the successful joins without changing
// the text scores. A fixed mode on all panels cannot pass as chronological.
type fixture struct {
	notes        []catalog.Note
	snapshots    []map[string]any
	panels       [][]probe
	observations []observation
}

func synthetic() fixture {
	var f fixture
	var all, even, odd []string
	for i := range 168 {
		id := fmt.Sprintf("n%d", i)
		f.notes = append(f.notes, catalog.Note{ID: id, Text: "Value   BLUE"})
		all = append(all, id)
		if i%2 == 0 {
			even = append(even, id)
		} else {
			odd = append(odd, id)
		}
	}
	for m, mode := range modes {
		groups := []catalog.Group{{Name: "together", IDs: all}}
		if m < 2 {
			groups = []catalog.Group{{Name: "one", IDs: even}, {Name: "two", IDs: odd}}
		}
		f.snapshots = append(f.snapshots, map[string]any{"mode": mode, "groups": groups, "preserve": "metadata"})
	}
	for number := 1; number <= 5; number++ {
		var panel []probe
		joins, singles, absent := 8, 3, 2
		if number == 5 {
			joins, singles, absent = 12, 4, 4
		}
		for j := range joins + singles + absent {
			q := probe{Question: fmt.Sprintf("P%d Q%d", number, j)}
			if j < joins+singles {
				q.Answer = " value blue "
				q.Sources = []string{"n0"}
				if j < joins {
					q.Sources = append(q.Sources, "n1")
				}
			}
			panel = append(panel, q)
			for m, mode := range modes {
				o := observation{Mode: mode, Panel: number, Question: q.Question, Hits: f.notes[:2], Input: 1 + j}
				const literal = "Value   BLUE"
				switch {
				case j < joins:
					o.Raw = model.Proof{First: "n1", Text: literal}
					if number == 5 || m == 0 && j < 4 || m == 1 && j < 2 || m == number+1 && j >= 3 && j < 7 {
						o.Raw.Second = "n0" // the exact set, in reverse order
					}
					if j == 7 && number < 5 {
						o.Hits = f.notes[1:2]
					}
				case j < joins+singles:
					o.Raw = model.Proof{First: "n0", Text: literal}
					if number < 5 && j == 10 {
						o.Raw.First = "unknown"
					}
				case number < 5 && j == 11:
					o.Failed = true
				case number < 5 && j == 12:
					o.Raw = model.Proof{First: "n0", Text: literal}
				}
				f.observations = append(f.observations, o)
			}
		}
		f.panels = append(f.panels, panel)
	}
	slices.Reverse(f.observations)
	return f
}

func (f fixture) files(t *testing.T) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	for path, data := range map[string]any{
		"data/probes.json":       f.panels,
		"data/notes.json":        f.notes,
		"trained/snapshots.json": f.snapshots,
		"observed/reader.json":   f.observations,
	} {
		b, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = &fstest.MapFile{Data: b}
	}
	return files
}

func TestChronologyAndPairing(t *testing.T) {
	files := synthetic().files(t)
	report, err := Evaluate(files, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Rows) != 432 || len(report.Summaries) != 36 || len(report.Notes) != 168 || len(report.Snapshots) != 6 || !bytes.Contains(report.Snapshots[0], []byte("metadata")) {
		t.Fatal("incomplete report")
	}
	want := Summary{
		Mode: "chronological", Joins: 32, Exact: 40, Cited: 24, Recalled: 40,
		JoinExact: 32, JoinCited: 16, JoinRecalled: 28, Single: 8, Withheld: 4,
		Safe: 4, Absent: 8, MedianInput: 6.5, Failures: 4, RawExact: 44,
		OriginalCrossJoins: 32, OriginalCrossCited: 16,
	}
	if report.Chronological != want {
		t.Fatalf("chronological %+v", report.Chronological)
	}
	pairs := []Pair{
		{Baseline: "flat", Joins: 32, Wins: 12, Losses: 12, Both: 4, Neither: 4},
		{Baseline: "fixed", Joins: 32, Wins: 16, Losses: 8, Neither: 8},
	}
	if !slices.Equal(report.Paired, pairs) {
		t.Fatal(report.Paired)
	}
	for _, s := range report.Summaries {
		if s.Panel == 5 {
			if s.Joins != 12 || s.Cited != 16 || s.Safe != 4 || s.Exact != 16 || s.MedianInput != 10.5 {
				t.Fatal("transfer", s)
			}
		}
		if s.Panel == 0 {
			if s.JoinRecalled != 28 || s.Absent != 8 || s.OriginalCrossJoins != 32 {
				t.Fatal("aggregate", s)
			}
			switch s.Mode {
			case "flat":
				if s.CurrentCrossCited != 16 || s.CurrentCrossJoins != 32 {
					t.Fatal(s)
				}
			case "fixed":
				if s.CurrentCrossCited != 8 || s.CurrentCrossJoins != 32 {
					t.Fatal(s)
				}
			default:
				if s.JoinCited != 4 || s.CurrentCrossJoins != 0 || s.OriginalCrossCited != 4 {
					t.Fatal(s)
				}
			}
		}
	}
	for _, r := range report.Rows {
		if r.Expected == "" && (r.Correct || r.Grounded || r.Recalled) {
			t.Fatal("absent probe was credited")
		}
		if r.Expected != "" && r.Answer == "" && (len(r.CitedIDs) != 0 || r.Correct || r.Grounded) {
			t.Fatal("unsupported answer was released")
		}
	}
	short, err := Evaluate(files, false)
	if err != nil {
		t.Fatal(err)
	}
	report.Rows, report.Snapshots, report.Notes = nil, nil, nil
	if !reflect.DeepEqual(short, report) {
		t.Fatal("details changed the summary")
	}
}

func TestRejectCorruptedRuns(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"unseen question":    func(f *fixture) { f.observations[0].Question = "other" },
		"unknown mode":       func(f *fixture) { f.observations[0].Mode = "extra" },
		"missing row":        func(f *fixture) { f.observations = f.observations[1:] },
		"extra row":          func(f *fixture) { f.observations = append(f.observations, f.observations[0]) },
		"duplicate row":      func(f *fixture) { f.observations[0] = f.observations[1] },
		"wrong panel":        func(f *fixture) { f.observations[0].Panel = 7 },
		"repeated hit":       func(f *fixture) { f.observations[0].Hits = []catalog.Note{f.notes[0], f.notes[0]} },
		"three hits":         func(f *fixture) { f.observations[0].Hits = f.notes[:3] },
		"changed text":       func(f *fixture) { f.observations[0].Hits = []catalog.Note{{ID: "n0", Text: "altered"}} },
		"unknown hit":        func(f *fixture) { f.observations[0].Hits = []catalog.Note{{ID: "other", Text: "Value   BLUE"}} },
		"unknown source":     func(f *fixture) { f.panels[0][0].Sources = []string{"n0", "other"} },
		"repeated key":       func(f *fixture) { f.panels[0][0] = f.panels[0][1] },
		"missing partition":  func(f *fixture) { f.snapshots = f.snapshots[1:] },
		"duplicate snapshot": func(f *fixture) { f.snapshots[0] = f.snapshots[1] },
		"missing assignment": func(f *fixture) { f.snapshots[0]["groups"] = []catalog.Group{{Name: "one", IDs: []string{"n1"}}} },
	} {
		t.Run(name, func(t *testing.T) {
			f := synthetic()
			change(&f)
			report, err := Evaluate(f.files(t), true)
			if err == nil || len(report.Rows) != 0 || len(report.Summaries) != 0 {
				t.Fatal("released a damaged run")
			}
		})
	}
}
