package reliability

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/WillBeebe/memoria/cogito/reliability/internal/policy"
)

func TestPolicySource(t *testing.T) {
	b, err := os.ReadFile("policy.fari")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != policy.SourceSHA256 {
		t.Fatal("regenerate internal/policy/policy_gen.go")
	}
}

func fit(t *testing.T, samples []Sample) Model {
	t.Helper()
	m, err := Fit(samples)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Validate(); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCalibration(t *testing.T) {
	// Accepting all eight covered cases nets 7 - 2 = 5. Accepting
	// just the five high-margin cases nets 5 without errors.
	var rows []Sample
	for i := range 8 {
		s := Signals{Coverage: 100, Margin: 59}
		if i < 5 {
			s.Margin = 71
		}
		rows = append(rows, Sample{s, i != 7})
	}
	rows = append(rows, Sample{Signals{Margin: 100}, true})
	saved := slices.Clone(rows)
	m := fit(t, rows)
	if m.Feature != "margin" || m.Threshold != 60 || m.Accepted != 5 || m.Correct != 5 || m.Samples != 9 {
		t.Fatal(m)
	}
	if !slices.Equal(rows, saved) {
		t.Fatal("fit changed the evidence")
	}
	slices.Reverse(rows)
	if fit(t, rows) != m {
		t.Fatal("order affected selection")
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var restored Model
	if err = json.Unmarshal(b, &restored); err != nil || restored != m {
		t.Fatalf("round trip: %v, %v", err, restored)
	}
	for _, s := range []Signals{{Coverage: 90, Margin: 60}, {Coverage: 90, Margin: 59}, {Margin: 100}} {
		pass, err := restored.Trust(s)
		if err != nil || pass != (s.Coverage > 0 && s.Margin >= 60) {
			t.Fatalf("%v: %t %v", s, pass, err)
		}
	}
}

func TestWithhold(t *testing.T) {
	good := Sample{Signals{Coverage: 100}, true}
	bad := Sample{Signals{Coverage: 100}, false}
	for _, rows := range [][]Sample{nil, {good, good, good, good}, {good, good, good, good, bad, bad}, {bad, bad, bad, bad, bad}} {
		m := fit(t, rows)
		pass, err := m.Trust(good.Signals)
		if m.Feature != "none" || m.Accepted != 0 || m.Samples != len(rows) || err != nil || pass {
			t.Fatal(m, err)
		}
	}
	m := fit(t, []Sample{good, good, good, good, good})
	if m.Feature != "coverage" || m.Threshold != 0 {
		t.Fatal(m)
	}
}

// Replay every possible percentage on either side of each threshold
// against a plain Go comparison, including the missing coverage veto.
func TestSignals(t *testing.T) {
	for i, feature := range []string{"coverage", "margin", "agreement", "support", "proximity"} {
		for cut := 10; cut <= 100; cut += 10 {
			m := Model{Feature: feature, Threshold: cut, Samples: 5, Accepted: 5, Correct: 5}
			m.Digest = m.digest()
			for value := -1; value <= 101; value++ {
				v := [5]int{100, 0, 0, 0, 0}
				v[i] = value
				s := Signals{v[0], v[1], v[2], v[3], v[4]}
				got, err := m.Trust(s)
				invalid := value < 0 || value > 100
				if (err != nil) != invalid || got != (!invalid && value >= cut) {
					t.Fatal(m, s, got, err)
				}
				if invalid {
					if _, err := Fit([]Sample{{s, true}}); err == nil {
						t.Fatal("accepted invalid calibration signal", s)
					}
				}
				s.Coverage = 0
				if got, _ := m.Trust(s); got {
					t.Fatal("accepted missing evidence", s)
				}
			}
		}
	}
}

func TestSnapshotDamage(t *testing.T) {
	m := Model{Feature: "support", Threshold: 60, Samples: 20, Accepted: 10, Correct: 9}
	m.Digest = m.digest()
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*Model){
		func(x *Model) { x.Feature = "unknown" },
		func(x *Model) { x.Feature = "none" },
		func(x *Model) { x.Accepted = 4; x.Correct = 4 },
		func(x *Model) { x.Correct = 6 },
		func(x *Model) { x.Accepted = 21 },
		func(x *Model) { x.Correct = 11 },
		func(x *Model) { x.Threshold = 65 },
		func(x *Model) { x.Threshold = 110 },
	} {
		bad := m
		edit(&bad)
		bad.Digest = bad.digest()
		if pass, err := bad.Trust(Signals{Coverage: 100, Support: 100}); err == nil || pass {
			t.Fatal("accepted corrupt model", bad)
		}
	}
	m.Threshold = 70
	if pass, err := m.Trust(Signals{Coverage: 100, Support: 100}); err == nil || pass {
		t.Fatal("accepted stale digest")
	}
}
