package study

import (
	"slices"
	"testing"

	s "github.com/WillBeebe/memoria/speculate"
)

func TestUnseenSuffixOnlyChangesScore(t *testing.T) {
	g, err := Train().Graph(s.Shared)
	if err != nil {
		t.Fatal(err)
	}
	w, err := g.Predict(0, 0, s.Adaptive)
	if err != nil {
		t.Fatal(err)
	}
	b := &s.Batch{Predictions: make([]s.Prediction, s.Roots)}
	paths := make([]path, s.Roots)
	for i := range paths {
		b.Predictions[i].Plan = w.Plan
		for tick := s.Every; tick <= s.Last; tick += s.Every {
			band := w.Plan.Bands[tick/s.Every-1][1]
			paths[i][tick] = (band.Low + band.High) / 2
		}
		paths[i][s.Horizon] = w.Plan.Targets[0]
	}
	before, trace := evaluate(b, g, paths, s.Selective, true, nil)
	for i := range paths {
		for tick := s.Last + 1; tick <= s.Horizon; tick++ {
			paths[i][tick] = s.Nodes - 1
		}
	}
	after, next := evaluate(b, g, paths, s.Selective, true, nil)
	if before.Top12 != s.Roots || after.Top12 != 0 || before.Wakes != 0 || after.Wakes != 0 ||
		!slices.Equal(trace, next) || len(next) != s.Last/s.Every {
		t.Fatal("hidden suffix leaked into decisions or failed to change the score")
	}
}
