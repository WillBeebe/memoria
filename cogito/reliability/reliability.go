// Package reliability learns a single rule for accepting or withholding
// an answer. Only resolved calibration cases belong in Fit.
package reliability

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/WillBeebe/memoria/cogito/reliability/internal/policy"
)

// Signals are percentages from 0 to 100. Higher is better. A question
// with a missing required source must have zero Coverage.
type Signals struct {
	Coverage  int `json:"coverage"`
	Margin    int `json:"margin"`
	Agreement int `json:"agreement"`
	Support   int `json:"support"`
	Proximity int `json:"proximity"`
}

type Sample struct {
	Signals Signals `json:"signals"`
	Correct bool    `json:"correct"`
}

// Model includes calibration counts. Correct counts only accepted cases.
// Feature "none" withholds every answer.
type Model struct {
	Feature   string `json:"feature"`
	Threshold int    `json:"threshold"`
	Samples   int    `json:"samples"`
	Accepted  int    `json:"accepted"`
	Correct   int    `json:"correct"`
	Digest    string `json:"digest"`
}

const minAccepted = 5

var features = []string{"coverage", "margin", "agreement", "support", "proximity"}

// Fit tries one cutoff at a time, including accepting all covered
// questions. Ties favor fewer mistakes, then the first rule in grid
// order. No positive gain or insufficient support means abstention.
func Fit(samples []Sample) (Model, error) {
	best := Model{Feature: "none", Samples: len(samples)}
	for cut := 0; cut <= 100; cut += 10 {
		for _, feature := range features {
			if cut == 0 && feature != "coverage" {
				continue
			}
			m := Model{Feature: feature, Threshold: cut, Samples: len(samples)}
			for i, s := range samples {
				pass, err := m.decide(s.Signals)
				if err != nil {
					return Model{}, fmt.Errorf("sample %d: %w", i, err)
				}
				if pass {
					m.Accepted++
					if s.Correct {
						m.Correct++
					}
				}
			}
			if m.Accepted >= minAccepted && (m.gain() > best.gain() ||
				m.gain() == best.gain() && m.wrong() < best.wrong()) {
				best = m
			}
		}
	}
	best.Digest = best.digest()
	return best, nil
}

func (m Model) wrong() int { return m.Accepted - m.Correct }
func (m Model) gain() int  { return m.Correct - 2*m.wrong() }

func (m Model) digest() string {
	s := fmt.Sprintf("%s/%s/%d/%d/%d/%d", policy.SourceSHA256, m.Feature, m.Threshold, m.Samples, m.Accepted, m.Correct)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))
}

// Validate checks structural consistency and detects accidental changes
// to the decision, support counts or underlying Fari policy.
func (m Model) Validate() error {
	if m.Samples < 0 || m.Samples > math.MaxInt/3 || m.Accepted < 0 || m.Accepted > m.Samples ||
		m.Correct < 0 || m.Correct > m.Accepted {
		return errors.New("invalid calibration counts")
	}
	if m.Feature == "none" {
		if m.Accepted != 0 || m.Threshold != 0 {
			return errors.New("invalid abstention rule")
		}
	} else if !slices.Contains(features, m.Feature) || m.Threshold < 0 || m.Threshold > 100 || m.Threshold%10 != 0 ||
		m.Threshold == 0 && m.Feature != "coverage" || m.Accepted < minAccepted || m.gain() <= 0 {
		return errors.New("invalid calibration rule")
	}
	if m.Digest != m.digest() {
		return errors.New("reliability snapshot mismatch")
	}
	return nil
}

func (m Model) decide(s Signals) (bool, error) {
	return policy.Trust(m.Feature, uint64(m.Threshold), uint64(s.Coverage), uint64(s.Margin),
		uint64(s.Agreement), uint64(s.Support), uint64(s.Proximity))
}

// Trust returns false and an error on malformed snapshots or signals.
func (m Model) Trust(s Signals) (bool, error) {
	if err := m.Validate(); err != nil {
		return false, err
	}
	return m.decide(s)
}
