package links

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/links/internal/policy"
)

// PyFloat formats a float64 identically to Python's json.dumps.
type PyFloat float64

func (f PyFloat) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if v == 0 {
		v = 0 // avoid -0.0 unless explicitly needed
	}
	s := strconv.FormatFloat(v, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return []byte(s), nil
}

// PyNum preserves Python's int vs float distinction (e.g., statistics.median).
type PyNum struct {
	Int     int64
	Float   float64
	IsFloat bool
}

func (n PyNum) MarshalJSON() ([]byte, error) {
	if n.IsFloat {
		return PyFloat(n.Float).MarshalJSON()
	}
	return []byte(strconv.FormatInt(n.Int, 10)), nil
}

func pyRound(x float64, ndigits int) PyFloat {
	s := strconv.FormatFloat(x, 'f', ndigits, 64)
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return PyFloat(x)
	}
	if v == 0 {
		v = 0
	}
	return PyFloat(v)
}

func pyMedianInts(xs []int) PyNum {
	cp := make([]int, len(xs))
	copy(cp, xs)
	sort.Ints(cp)
	n := len(cp)
	mid := n / 2
	if n%2 == 1 {
		return PyNum{Int: int64(cp[mid]), IsFloat: false}
	}
	return PyNum{Float: float64(cp[mid-1]+cp[mid]) / 2.0, IsFloat: true}
}

func meanFloat(xs []float64) float64 {
	var s float64
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

func stdevFloat(xs []float64, m float64) float64 {
	var ss float64
	for _, x := range xs {
		d := x - m
		ss += d * d
	}
	return math.Sqrt(ss / float64(len(xs)-1))
}

func interval(xs []float64) [3]PyFloat {
	m := meanFloat(xs)
	d := 1.96 * stdevFloat(xs, m) / math.Sqrt(float64(len(xs)))
	return [3]PyFloat{pyRound(m, 6), pyRound(m-d, 6), pyRound(m+d, 6)}
}

func ratio(x, n int64) *PyFloat {
	if n == 0 {
		return nil
	}
	r := pyRound(100.0*float64(x)/float64(n), 6)
	return &r
}

// OrderedPair encodes key-value pairs in insertion order.
type orderedKV struct {
	Key string
	Val any
}

type orderedMap []orderedKV

func (om orderedMap) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, kv := range om {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(kv.Key)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(kv.Val)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// Audit input structures matching build/links/audit.json.
type Config struct {
	Horizon int `json:"horizon"`
	High    int `json:"high"`
	Low     int `json:"low"`
}

type AuditFile struct {
	Config   Config       `json:"config"`
	Panels   []string     `json:"panels"`
	Methods  []string     `json:"methods"`
	Rounds   int          `json:"rounds"`
	Networks []NetworkRow `json:"networks"`
}

type NetworkRow struct {
	Seed        int         `json:"seed"`
	Reunion     PanelData   `json:"reunion"`
	Independent PanelData   `json:"independent"`
	Common      PanelData   `json:"common"`
	Rapid       PanelData   `json:"rapid"`
	Trace       string      `json:"trace"`
}

func (r *NetworkRow) panelData(name string) PanelData {
	switch name {
	case "reunion":
		return r.Reunion
	case "independent":
		return r.Independent
	case "common":
		return r.Common
	case "rapid":
		return r.Rapid
	default:
		return PanelData{}
	}
}

type GraphCounts struct {
	TP       int64 `json:"tp"`
	FP       int64 `json:"fp"`
	Positive int64 `json:"positive"`
	Total    int64 `json:"total"`
}

type DelayEvent struct {
	Possible int    `json:"possible"`
	Delays   []*int `json:"delays"`
}

type SwitchEvent struct {
	Join DelayEvent `json:"join"`
	Cut  DelayEvent `json:"cut"`
}

type PanelData struct {
	Hits     map[string]int64 `json:"hits"`
	Middle   map[string]int64 `json:"middle"`
	Bounds   []int64          `json:"bounds"`
	Graph    GraphCounts      `json:"graph"`
	Tail     *GraphCounts     `json:"tail"`
	Trip     []int64          `json:"trip"`
	Late     [][]int64        `json:"late"`
	Switches []SwitchEvent    `json:"switches"`
}

// Output structures matching links/results/score.json field order.
type UtilityOut struct {
	Decisions int64      `json:"decisions"`
	Hits      orderedMap `json:"hits"`
	Paired    orderedMap `json:"paired"`
}

type GraphOut struct {
	TP        int64    `json:"tp"`
	FP        int64    `json:"fp"`
	Positive  int64    `json:"positive"`
	Total     int64    `json:"total"`
	Precision *PyFloat `json:"precision"`
	Recall    *PyFloat `json:"recall"`
	FalseRate *PyFloat `json:"falseRate"`
}

type LatencyOut struct {
	Possible int64   `json:"possible"`
	Eligible int     `json:"eligible"`
	Missed   int     `json:"missed"`
	Median   PyNum   `json:"median"`
	Mean     PyFloat `json:"mean"`
}

type LatencyPair struct {
	Join []LatencyOut `json:"join"`
	Cut  []LatencyOut `json:"cut"`
}

type PanelOut struct {
	Decisions    int64        `json:"decisions"`
	Hits         orderedMap   `json:"hits"`
	Paired       orderedMap   `json:"paired"`
	Graph        GraphOut     `json:"graph"`
	Tail         *GraphOut    `json:"tail,omitempty"`
	Trip         []int64      `json:"trip,omitempty"`
	TripInterval *[3]PyFloat  `json:"tripInterval,omitempty"`
	Late         [][]int64    `json:"late,omitempty"`
	Latency      *LatencyPair `json:"latency,omitempty"`
	Middle       *UtilityOut  `json:"middle,omitempty"`
}

type Report struct {
	Config      Config   `json:"config"`
	Networks    int      `json:"networks"`
	First       string   `json:"first"`
	Trace       string   `json:"trace"`
	Reunion     PanelOut `json:"reunion"`
	Independent PanelOut `json:"independent"`
	Common      PanelOut `json:"common"`
	Rapid       PanelOut `json:"rapid"`
}

func panelEnum(name string) (policy.Panel, error) {
	switch name {
	case "reunion":
		return policy.PanelReunion, nil
	case "independent":
		return policy.PanelIndependent, nil
	case "common":
		return policy.PanelCommon, nil
	case "rapid":
		return policy.PanelRapid, nil
	default:
		return 0, fmt.Errorf("unknown panel %q", name)
	}
}

func computeUtility(data []PanelData, methods []string, useMiddle bool) UtilityOut {
	sizes := make([]int64, len(data))
	var totalDecisions int64
	for i, r := range data {
		if useMiddle {
			sizes[i] = 8 * (r.Bounds[1] - r.Bounds[0])
		} else {
			sizes[i] = 80000
		}
		totalDecisions += sizes[i]
	}
	hits := make(orderedMap, 0, len(methods))
	for _, m := range methods {
		var sum int64
		for _, r := range data {
			if useMiddle {
				sum += r.Middle[m]
			} else {
				sum += r.Hits[m]
			}
		}
		hits = append(hits, orderedKV{Key: m, Val: sum})
	}
	paired := make(orderedMap, 0, len(methods)-1)
	for _, m := range methods[1:] {
		xs := make([]float64, len(data))
		for i, r := range data {
			var liveVal, mVal int64
			if useMiddle {
				liveVal = r.Middle["live"]
				mVal = r.Middle[m]
			} else {
				liveVal = r.Hits["live"]
				mVal = r.Hits[m]
			}
			xs[i] = 100.0 * float64(liveVal-mVal) / float64(sizes[i])
		}
		paired = append(paired, orderedKV{Key: m, Val: interval(xs)})
	}
	return UtilityOut{Decisions: totalDecisions, Hits: hits, Paired: paired}
}

func computeGraph(data []PanelData, tail bool) (GraphOut, error) {
	var tp, fp, pos, total int64
	for _, r := range data {
		g := r.Graph
		if tail {
			g = *r.Tail
		}
		tp += g.TP
		fp += g.FP
		pos += g.Positive
		total += g.Total
	}
	valid, err := policy.ValidGraphCounts(tp >= 0 && tp <= pos, pos <= total, fp >= 0 && fp <= total-pos)
	if err != nil {
		return GraphOut{}, err
	}
	if !valid {
		return GraphOut{}, fmt.Errorf("invalid graph counts: tp=%d fp=%d pos=%d total=%d", tp, fp, pos, total)
	}
	return GraphOut{
		TP:        tp,
		FP:        fp,
		Positive:  pos,
		Total:     total,
		Precision: ratio(tp, tp+fp),
		Recall:    ratio(tp, pos),
		FalseRate: ratio(fp, total-pos),
	}, nil
}

func computeLatency(events []DelayEvent) (LatencyOut, error) {
	var possible int64
	var capped []int
	var missed int
	var sumCapped float64
	for _, e := range events {
		possible += int64(e.Possible)
		for _, d := range e.Delays {
			var raw uint64
			isMissed := d == nil
			if !isMissed {
				if *d < 0 || *d > 2000 {
					return LatencyOut{}, fmt.Errorf("delay out of range: %d", *d)
				}
				raw = uint64(*d)
			} else {
				missed++
			}
			ok, err := policy.ValidDelay(isMissed, raw)
			if err != nil || !ok {
				return LatencyOut{}, fmt.Errorf("invalid delay: missed=%v val=%d err=%v", isMissed, raw, err)
			}
			c, err := policy.CappedDelay(isMissed, raw)
			if err != nil {
				return LatencyOut{}, err
			}
			capped = append(capped, int(c))
			sumCapped += float64(c)
		}
	}
	return LatencyOut{
		Possible: possible,
		Eligible: len(capped),
		Missed:   missed,
		Median:   pyMedianInts(capped),
		Mean:     pyRound(sumCapped/float64(len(capped)), 3),
	}, nil
}

func computeChanges(data []PanelData, methods []string) ([]int64, [3]PyFloat, [][]int64, LatencyPair, UtilityOut, error) {
	tripLen := len(data[0].Trip)
	trip := make([]int64, tripLen)
	for _, r := range data {
		for i, v := range r.Trip {
			trip[i] += v
		}
	}
	if trip[0] != 2048 {
		return nil, [3]PyFloat{}, nil, LatencyPair{}, UtilityOut{}, fmt.Errorf("trip[0]=%d want 2048", trip[0])
	}
	for i := 1; i < len(trip); i++ {
		if trip[i] > trip[i-1] {
			return nil, [3]PyFloat{}, nil, LatencyPair{}, UtilityOut{}, fmt.Errorf("trip not non-increasing: %v", trip)
		}
	}
	late := make([][]int64, 3)
	for i := 0; i < 3; i++ {
		cols := len(data[0].Late[i])
		late[i] = make([]int64, cols)
		for _, r := range data {
			for j, v := range r.Late[i] {
				late[i][j] += v
			}
		}
	}
	indexSets := [][]int{{0}, {1}, {0, 1}}
	var joinLags, cutLags []LatencyOut
	for _, idxs := range indexSets {
		var joinEvents, cutEvents []DelayEvent
		for _, r := range data {
			for _, idx := range idxs {
				joinEvents = append(joinEvents, r.Switches[idx].Join)
				cutEvents = append(cutEvents, r.Switches[idx].Cut)
			}
		}
		jl, err := computeLatency(joinEvents)
		if err != nil {
			return nil, [3]PyFloat{}, nil, LatencyPair{}, UtilityOut{}, err
		}
		cl, err := computeLatency(cutEvents)
		if err != nil {
			return nil, [3]PyFloat{}, nil, LatencyPair{}, UtilityOut{}, err
		}
		joinLags = append(joinLags, jl)
		cutLags = append(cutLags, cl)
	}
	wantJoin := []int64{1536, 2048, 3584}
	wantCut := []int64{2048, 1536, 3584}
	for i := 0; i < 3; i++ {
		if joinLags[i].Possible != wantJoin[i] {
			return nil, [3]PyFloat{}, nil, LatencyPair{}, UtilityOut{}, fmt.Errorf("join possible[%d]=%d want %d", i, joinLags[i].Possible, wantJoin[i])
		}
		if cutLags[i].Possible != wantCut[i] {
			return nil, [3]PyFloat{}, nil, LatencyPair{}, UtilityOut{}, fmt.Errorf("cut possible[%d]=%d want %d", i, cutLags[i].Possible, wantCut[i])
		}
	}
	tripVals := make([]float64, len(data))
	for i, r := range data {
		tripVals[i] = 100.0 * float64(r.Trip[len(r.Trip)-1]) / 8.0
	}
	return trip, interval(tripVals), late, LatencyPair{Join: joinLags, Cut: cutLags}, computeUtility(data, methods, true), nil
}

// Score parses audit.json bytes, validates all invariants, and returns the Report and JSON bytes.
func Score(raw []byte, logOut io.Writer) (*Report, []byte, error) {
	var run AuditFile
	if err := json.Unmarshal(raw, &run); err != nil {
		return nil, nil, fmt.Errorf("decode audit: %w", err)
	}
	if len(run.Networks) != 256 {
		return nil, nil, fmt.Errorf("expected 256 networks, got %d", len(run.Networks))
	}
	for i, r := range run.Networks {
		if r.Seed != 140000+i {
			return nil, nil, fmt.Errorf("seed[%d]=%d want %d", i, r.Seed, 140000+i)
		}
	}
	if run.Rounds != 10000 || run.Config != (Config{Horizon: 384, High: 5, Low: 3}) {
		return nil, nil, fmt.Errorf("unexpected rounds=%d config=%+v", run.Rounds, run.Config)
	}
	wantMethods := []string{"live", "isolated", "pool", "frozen"}
	if len(run.Methods) != len(wantMethods) {
		return nil, nil, fmt.Errorf("unexpected methods: %v", run.Methods)
	}
	for i, m := range wantMethods {
		if run.Methods[i] != m {
			return nil, nil, fmt.Errorf("unexpected methods: %v", run.Methods)
		}
	}
	wantPanels := []string{"reunion", "independent", "common", "rapid"}
	if len(run.Panels) != len(wantPanels) {
		return nil, nil, fmt.Errorf("unexpected panels: %v", run.Panels)
	}
	for i, p := range wantPanels {
		if run.Panels[i] != p {
			return nil, nil, fmt.Errorf("unexpected panels: %v", run.Panels)
		}
	}

	h := sha256.New()
	for _, r := range run.Networks {
		h.Write([]byte(r.Trace))
	}
	rep := &Report{
		Config:   run.Config,
		Networks: len(run.Networks),
		First:    run.Networks[0].Trace,
		Trace:    hex.EncodeToString(h.Sum(nil)),
	}

	for _, panelName := range run.Panels {
		pe, err := panelEnum(panelName)
		if err != nil {
			return nil, nil, err
		}
		data := make([]PanelData, len(run.Networks))
		for i := range run.Networks {
			data[i] = run.Networks[i].panelData(panelName)
		}
		u := computeUtility(data, run.Methods, false)
		g, err := computeGraph(data, false)
		if err != nil {
			return nil, nil, err
		}
		if g.Total != 256*10000*28 {
			return nil, nil, fmt.Errorf("panel %s graph total=%d", panelName, g.Total)
		}
		out := PanelOut{
			Decisions: u.Decisions,
			Hits:      u.Hits,
			Paired:    u.Paired,
			Graph:     g,
		}
		incTail, err := policy.IncludeTail(pe)
		if err != nil {
			return nil, nil, err
		}
		if incTail {
			t, err := computeGraph(data, true)
			if err != nil {
				return nil, nil, err
			}
			out.Tail = &t
		}
		incChanges, err := policy.IncludeChanges(pe)
		if err != nil {
			return nil, nil, err
		}
		if incChanges {
			trip, tripCI, late, lags, mid, err := computeChanges(data, run.Methods)
			if err != nil {
				return nil, nil, err
			}
			out.Trip = trip
			out.TripInterval = &tripCI
			out.Late = late
			out.Latency = &lags
			out.Middle = &mid
			var lateSum int64
			for _, row := range late {
				for _, v := range row {
					lateSum += v
				}
			}
			if lateSum != out.Tail.TP+out.Tail.FP {
				return nil, nil, fmt.Errorf("late sum %d != tail tp+fp %d", lateSum, out.Tail.TP+out.Tail.FP)
			}
		}
		if logOut != nil {
			fmt.Fprintf(logOut, "%s %v %v\n", panelName, out.Hits, out.Paired)
		}
		switch panelName {
		case "reunion":
			rep.Reunion = out
		case "independent":
			rep.Independent = out
		case "common":
			rep.Common = out
		case "rapid":
			rep.Rapid = out
		}
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		return nil, nil, err
	}
	return rep, buf.Bytes(), nil
}

// ScoreDir reads <dir>/audit.json and writes <dir>/score.json.
func ScoreDir(dir string, logOut io.Writer) error {
	raw, err := os.ReadFile(filepath.Join(dir, "audit.json"))
	if err != nil {
		return err
	}
	_, out, err := Score(raw, logOut)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "score.json"), out, 0o644)
}
