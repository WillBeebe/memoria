package speculate

import (
	"errors"
	"github.com/WillBeebe/memoria/speculate/rules"
	"math"
)

const (
	Full     = -1
	Adaptive = 0
	perStep  = 1e-7
)

var steps = [4]int{12, 100, 500, Horizon}
var tails = [4]float64{.05, .005, .0005, .00005}

type Band struct{ Low, High int }
type Plan struct {
	Origin, At int
	// Inclusive two-sided bands in forward displacement, indexed by absolute receipt tick.
	Bands   [Last / Every][4]Band
	Targets [K]int
}
type Estimate struct {
	Targets [K]int
	Removed float64
	Edges   int64
	Width   int
}
type Walk struct {
	Plan     Plan
	At       [4]Estimate
	MaxWidth int
}

// Narrower beams can have fewer than K live states. Never pad a forecast
// with destinations it discarded. Resolve equal probabilities in forward order.
func rank(p []float64, start int) [K]int {
	var best [K]float64
	var dst [K]int
	for j := range dst {
		dst[j] = -1
	}
	for d, x := range p {
		if x <= best[K-1] {
			continue
		}
		j := K - 1
		for j > 0 && x > best[j-1] {
			best[j] = best[j-1]
			dst[j] = dst[j-1]
			j--
		}
		best[j] = x
		dst[j] = (start + d) % Nodes
	}
	return dst
}

// Each tail is charged the entire unassigned probability. If that alone
// consumes its allowance, a one-sided exclusion would be unjustified.
func intervals(p []float64, lo, limit int, lost float64) (out [4]Band) {
	for i, tail := range tails {
		if lost >= tail {
			out[i] = Band{0, limit}
			continue
		}
		left, right := 0, len(p)-1
		for s := lost; left < right && s+p[left] <= tail; left++ {
			s += p[left]
		}
		for s := lost; right > left && s+p[right] <= tail; right-- {
			s += p[right]
		}
		out[i] = Band{lo + left, lo + right}
	}
	return out
}

// Predict walks a signal from origin at tick at to the common deadline.
// Full computes the reference distribution. Positive widths limit the
// contiguous frontier and Adaptive instead limits omitted probability.
func (g *Graph) Predict(origin, at, width int) (Walk, error) {
	if origin < 0 || origin >= Nodes || at < 0 || at >= Horizon || width < Full || width > 2*Horizon+1 || g.transitions[origin][0] == 0 {
		return Walk{}, errors.New("invalid walk")
	}
	var w Walk
	g.walk(origin, at, width, &w, nil)
	return w, nil
}
func (g *Graph) walk(origin, at, width int, w *Walk, final *[2*Horizon + 1]float64) {
	w.Plan.Origin, w.Plan.At = origin, at
	var one, two [2*Horizon + 1]float64
	p, q := &one, &two
	p[0] = 1
	lo, hi := 0, 0
	var lost float64
	var edges int64
	for t := at + 1; t <= Horizon; t++ {
		edges += 3 * int64(hi-lo+1)
		// Merge every path reaching a destination before dropping any states.
		g.expand(origin, lo, hi, p[:], q[:])
		p, q = q, p
		hi += 2
		if width != Full {
			cut := 0.0
			for lo < hi {
				left := p[lo] < p[hi]
				v := p[hi]
				if left {
					v = p[lo]
				}
				if !must(rules.Trim(width > 0, hi-lo+1 > width, cut+v <= perStep)) {
					break
				}
				cut += v
				if left {
					lo++
				} else {
					hi--
				}
			}
			lost += cut
		}
		span := p[lo : hi+1]
		w.MaxWidth = max(w.MaxWidth, len(span))
		if t%Every == 0 && t <= Last {
			w.Plan.Bands[t/Every-1] = intervals(span, lo, 2*(t-at), lost)
		}
		if t == Horizon || (at == 0 && (t == 12 || t == 100 || t == 500)) {
			idx := 3
			switch t {
			case 12:
				idx = 0
			case 100:
				idx = 1
			case 500:
				idx = 2
			}
			w.At[idx] = Estimate{rank(span, origin+lo), lost, edges, len(span)}
			if t == Horizon {
				w.Plan.Targets = w.At[idx].Targets
			}
			mass := lost
			for _, v := range span {
				mass += v
			}
			if math.Abs(mass-1) > 1e-10 || math.IsNaN(mass) {
				panic("probability was not conserved")
			}
		}
	}
	if final != nil {
		copy(final[lo:hi+1], p[lo:hi+1])
	}
}

// Force separate rounding so a fused multiply-add cannot change a saved forecast.
func (g *Graph) expand(origin, lo, hi int, p, q []float64) {
	q[lo], q[lo+1] = 0, 0
	for j := lo; j <= hi; j++ {
		e := &g.transitions[(origin+j)&(Nodes-1)]
		x := p[j]
		q[j] += float64(x * e[0])
		q[j+1] += float64(x * e[1])
		q[j+2] = x * e[2]
	}
}
