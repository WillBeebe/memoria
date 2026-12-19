package routing

import (
	"errors"
	"math"
)

// TeacherVotes is a single teacher-forecast cell in A, B, C order. Keep
// these forecasts separate from verified outcomes in the predictive bank.
type TeacherVotes [3]uint32

// Posterior combines likelihoods from student logits and a smoothed teacher
// prior, as in handoff/votes.fari. Zero votes recover the bare distribution.
// A higher temperature weakens the student relative to the teacher.
func (v TeacherVotes) Posterior(logits [3]float64, temperature float64) ([3]float64, error) {
	var p [3]float64
	if !(temperature > 0) || math.IsInf(temperature, 0) || uint64(v[0])+uint64(v[1])+uint64(v[2]) > 1_000_000 {
		return p, errors.New("routing: invalid temperature or vote total")
	}
	for _, x := range logits {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return p, errors.New("routing: nonfinite logit")
		}
	}
	peak := max(logits[0], logits[1], logits[2])
	var sum float64
	for k, x := range logits {
		p[k] = math.Exp((x-peak)/temperature) * float64(1+v[k])
		sum += p[k]
	}
	for k := range p {
		p[k] /= sum
	}
	return p, nil
}

// LanePenalty returns the nonnegative cost of contradicting an eight-lane
// report in millionths of a natural log unit, matching beam/search.cjs.
// Use Reliance for reader strength. Missing reports incur no cost.
func LanePenalty(c Counts, strength float64) int {
	p := LaneAccuracy(c)
	if p <= .125 || !(strength > 0 && strength <= 1) {
		return 0
	}
	return int(math.Round(1e6 * strength * math.Log(7*p/(1-p))))
}
