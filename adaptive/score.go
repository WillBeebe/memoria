package adaptive

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/adaptive/internal/policy"
)

// PyFloat formats float64 identically to Python's json.dumps.
type PyFloat float64

func (f PyFloat) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if v == 0 {
		v = 0
	}
	s := strconv.FormatFloat(v, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return []byte(s), nil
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

// mt19937 matches CPython's random.Random(str) and choices(range(256), k=256).
type mt19937 struct {
	mt    [624]uint32
	index int
}

func (m *mt19937) initGenrand(s uint32) {
	m.mt[0] = s
	for i := 1; i < 624; i++ {
		m.mt[i] = 1812433253*(m.mt[i-1]^(m.mt[i-1]>>30)) + uint32(i)
	}
	m.index = 624
}

func (m *mt19937) initByArray(key []uint32) {
	m.initGenrand(19650218)
	i, j := 1, 0
	k := 624
	if len(key) > k {
		k = len(key)
	}
	for ; k > 0; k-- {
		m.mt[i] = (m.mt[i] ^ ((m.mt[i-1] ^ (m.mt[i-1] >> 30)) * 1664525)) + key[j] + uint32(j)
		i++
		j++
		if i >= 624 {
			m.mt[0] = m.mt[623]
			i = 1
		}
		if j >= len(key) {
			j = 0
		}
	}
	for k = 623; k > 0; k-- {
		m.mt[i] = (m.mt[i] ^ ((m.mt[i-1] ^ (m.mt[i-1] >> 30)) * 1566083941)) - uint32(i)
		i++
		if i >= 624 {
			m.mt[0] = m.mt[623]
			i = 1
		}
	}
	m.mt[0] = 0x80000000
}

func newPyRandomString(seed string) *mt19937 {
	b := []byte(seed)
	sum := sha512.Sum512(b)
	full := make([]byte, len(b)+len(sum))
	copy(full, b)
	copy(full[len(b):], sum[:])
	for len(full) > 0 && full[0] == 0 {
		full = full[1:]
	}
	m := &mt19937{}
	if len(full) == 0 {
		m.initByArray([]uint32{0})
		return m
	}
	nWords := (len(full) + 3) / 4
	key := make([]uint32, nWords)
	for w := 0; w < nWords; w++ {
		var val uint32
		for byteIdx := 0; byteIdx < 4; byteIdx++ {
			pos := len(full) - 1 - (w*4 + byteIdx)
			if pos >= 0 {
				val |= uint32(full[pos]) << (8 * byteIdx)
			}
		}
		key[w] = val
	}
	m.initByArray(key)
	return m
}

func (m *mt19937) uint32() uint32 {
	const (
		n         = 624
		mid       = 397
		matrixA   = 0x9908b0df
		upperMask = 0x80000000
		lowerMask = 0x7fffffff
	)
	mag01 := [2]uint32{0x0, matrixA}
	if m.index >= n {
		var kk int
		for kk = 0; kk < n-mid; kk++ {
			y := (m.mt[kk] & upperMask) | (m.mt[kk+1] & lowerMask)
			m.mt[kk] = m.mt[kk+mid] ^ (y >> 1) ^ mag01[y&0x1]
		}
		for ; kk < n-1; kk++ {
			y := (m.mt[kk] & upperMask) | (m.mt[kk+1] & lowerMask)
			m.mt[kk] = m.mt[kk+(mid-n)] ^ (y >> 1) ^ mag01[y&0x1]
		}
		y := (m.mt[n-1] & upperMask) | (m.mt[0] & lowerMask)
		m.mt[n-1] = m.mt[mid-1] ^ (y >> 1) ^ mag01[y&0x1]
		m.index = 0
	}
	y := m.mt[m.index]
	m.index++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	y ^= y >> 18
	return y
}

func (m *mt19937) random() float64 {
	a := m.uint32() >> 5
	b := m.uint32() >> 6
	return (float64(a)*67108864.0 + float64(b)) * (1.0 / 9007199254740992.0)
}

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

// Audit input structures matching build/adaptive/audit.json.
type AuditFile struct {
	Trace    string          `json:"trace"`
	Methods  []string        `json:"methods"`
	Paths    []string        `json:"paths"`
	Options  json.RawMessage `json:"options"`
	Networks []NetworkRow    `json:"networks"`
}

type NetworkRow struct {
	Seed  int      `json:"seed"`
	RUR   PathData `json:"RUR"`
	URU   PathData `json:"URU"`
	R     PathData `json:"R"`
	U     PathData `json:"U"`
	Trace string   `json:"trace"`
}

func (n *NetworkRow) pathData(p string) PathData {
	switch p {
	case "RUR":
		return n.RUR
	case "URU":
		return n.URU
	case "R":
		return n.R
	case "U":
		return n.U
	default:
		return PathData{}
	}
}

type PhaseMetric struct {
	Hits   int64 `json:"hits"`
	Probes int64 `json:"probes"`
}

type MethodMetric struct {
	Hits     int64         `json:"hits"`
	Probes   int64         `json:"probes"`
	Cases    int64         `json:"cases"`
	Contacts int64         `json:"contacts"`
	Adopted  int64         `json:"adopted"`
	Phases   []PhaseMetric `json:"phases"`
}

type SwitchRecord struct {
	To           string  `json:"to"`
	Pre          float64 `json:"pre"`
	Post         float64 `json:"post"`
	Lag          int64   `json:"lag"`
	Crossed      int64   `json:"crossed"`
	InitiallyOld int64   `json:"initiallyOld"`
	Placebo      float64 `json:"placebo"`
}

type PathData struct {
	Bounds   []int64                 `json:"bounds"`
	Metrics  map[string]MethodMetric `json:"metrics"`
	Switches []SwitchRecord          `json:"switches"`
}

// Output structures matching adaptive/results/score.json field order.
type FullTotals struct {
	Hits     int64 `json:"hits"`
	Probes   int64 `json:"probes"`
	Cases    int64 `json:"cases"`
	Contacts int64 `json:"contacts"`
	Adopted  int64 `json:"adopted"`
}

type RegimeTotals struct {
	Hits   int64 `json:"hits"`
	Probes int64 `json:"probes"`
}

type PerformanceOut struct {
	Rounds int64      `json:"rounds"`
	Totals orderedMap `json:"totals"`
	Change orderedMap `json:"change"`
}

type LagOut struct {
	N      int      `json:"n"`
	Within int64    `json:"within"`
	Delay  *PyFloat `json:"delay"`
}

type MovementOut struct {
	Pre          PyFloat    `json:"pre"`
	Post         PyFloat    `json:"post"`
	Movement     [3]PyFloat `json:"movement"`
	Placebo      [3]PyFloat `json:"placebo"`
	Adjusted     [3]PyFloat `json:"adjusted"`
	All          LagOut     `json:"all"`
	InitiallyOld LagOut     `json:"initiallyOld"`
}

type Report struct {
	Trace         string          `json:"trace"`
	FirstTrace    string          `json:"firstTrace"`
	Options       json.RawMessage `json:"options"`
	Mixed         PerformanceOut  `json:"mixed"`
	RUR           PerformanceOut  `json:"RUR"`
	URU           PerformanceOut  `json:"URU"`
	R             PerformanceOut  `json:"R"`
	U             PerformanceOut  `json:"U"`
	DuringR       PerformanceOut  `json:"duringR"`
	ToR           MovementOut     `json:"toR"`
	DuringU       PerformanceOut  `json:"duringU"`
	ToU           MovementOut     `json:"toU"`
	Primary       bool            `json:"primary"`
	BeatsAllFixed bool            `json:"beatsAllFixed"`
}

type bootstrapper struct {
	samples [][256]byte
	denoms  map[string][]int64
}

func newBootstrapper(seed string) *bootstrapper {
	rng := newPyRandomString(seed)
	samples := make([][256]byte, 10000)
	for i := range samples {
		for j := 0; j < 256; j++ {
			samples[i][j] = byte(int(rng.random() * 256.0))
		}
	}
	return &bootstrapper{
		samples: samples,
		denoms:  make(map[string][]int64),
	}
}

func countsKey(counts []int64) string {
	var b strings.Builder
	for i, c := range counts {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(c, 10))
	}
	return b.String()
}

func (b *bootstrapper) interval(delta []float64, counts []int64) [3]PyFloat {
	key := countsKey(counts)
	denom, ok := b.denoms[key]
	if !ok {
		denom = make([]int64, len(b.samples))
		for i := range b.samples {
			var s int64
			for _, idx := range b.samples[i] {
				s += counts[idx]
			}
			denom[i] = s
		}
		b.denoms[key] = denom
	}
	draws := make([]float64, len(b.samples))
	for i := range b.samples {
		var s float64
		for _, idx := range b.samples[i] {
			s += delta[idx]
		}
		draws[i] = 100.0 * s / float64(denom[i])
	}
	sort.Float64s(draws)
	var sumDelta float64
	var sumCounts int64
	for i := range delta {
		sumDelta += delta[i]
		sumCounts += counts[i]
	}
	point := 100.0 * sumDelta / float64(sumCounts)
	return [3]PyFloat{pyRound(point, 6), pyRound(draws[249], 6), pyRound(draws[9749], 6)}
}

func computeLag(events []SwitchRecord) LagOut {
	if len(events) == 0 {
		return LagOut{N: 0, Within: 0, Delay: nil}
	}
	var within, sumLag int64
	for _, e := range events {
		within += e.Crossed
		sumLag += e.Lag
	}
	d := pyRound(float64(sumLag)/float64(len(events)), 4)
	return LagOut{N: len(events), Within: within, Delay: &d}
}

// Score parses audit.json bytes, validates invariants, applies Fari scoring rules, and returns Report and JSON.
func Score(raw []byte, logOut io.Writer) (*Report, []byte, error) {
	var panel AuditFile
	if err := json.Unmarshal(raw, &panel); err != nil {
		return nil, nil, fmt.Errorf("decode audit: %w", err)
	}
	nets := panel.Networks
	methods := panel.Methods
	if len(nets) != 256 {
		return nil, nil, fmt.Errorf("expected 256 networks, got %d", len(nets))
	}
	h := sha256.New()
	for i, n := range nets {
		if n.Seed != 100000+i {
			return nil, nil, fmt.Errorf("seed[%d]=%d want %d", i, n.Seed, 100000+i)
		}
		h.Write([]byte(n.Trace))
	}
	gotTrace := hex.EncodeToString(h.Sum(nil))
	if panel.Trace != gotTrace {
		return nil, nil, fmt.Errorf("trace mismatch: panel=%s computed=%s", panel.Trace, gotTrace)
	}
	wantPaths := []string{"RUR", "URU", "R", "U"}
	if len(panel.Paths) != len(wantPaths) {
		return nil, nil, fmt.Errorf("unexpected paths: %v", panel.Paths)
	}
	for i, p := range wantPaths {
		if panel.Paths[i] != p {
			return nil, nil, fmt.Errorf("unexpected paths: %v", panel.Paths)
		}
	}

	boot := newBootstrapper("memoria-adaptive-interval-v1")

	performance := func(paths []string, regime string) (PerformanceOut, map[string][3]PyFloat, error) {
		hits := make(map[string][]int64, len(methods))
		totals := make(orderedMap, 0, len(methods))
		var firstCases int64
		hasFirstCases := false

		for _, m := range methods {
			hits[m] = make([]int64, 0, len(nets))
			var full FullTotals
			var reg RegimeTotals
			for i := range nets {
				var correct int64
				for _, p := range paths {
					r := nets[i].pathData(p).Metrics[m]
					if regime != "" {
						for j := 0; j < len(p); j++ {
							inc, err := policy.IncludeRegime(true, string(p[j]) == regime)
							if err != nil {
								return PerformanceOut{}, nil, err
							}
							if inc {
								correct += r.Phases[j].Hits
								reg.Probes += r.Phases[j].Probes
							}
						}
					} else {
						correct += r.Hits
						full.Cases += r.Cases
						full.Contacts += r.Contacts
						full.Adopted += r.Adopted
						full.Probes += r.Probes
					}
				}
				hits[m] = append(hits[m], correct)
				if regime != "" {
					reg.Hits += correct
				} else {
					full.Hits += correct
				}
			}
			if regime != "" {
				totals = append(totals, orderedKV{Key: m, Val: reg})
			} else {
				if !hasFirstCases {
					firstCases = full.Cases
					hasFirstCases = true
				} else if full.Cases != firstCases {
					return PerformanceOut{}, nil, fmt.Errorf("cases mismatch for %s: %d vs %d", m, full.Cases, firstCases)
				}
				totals = append(totals, orderedKV{Key: m, Val: full})
			}
		}

		ticks := make([]int64, len(nets))
		var sumTicks int64
		counts := make([]int64, len(nets))
		for i := range nets {
			var t int64
			for _, p := range paths {
				pd := nets[i].pathData(p)
				for j := 0; j < len(p); j++ {
					inc, err := policy.IncludeRegime(regime != "", string(p[j]) == regime)
					if err != nil {
						return PerformanceOut{}, nil, err
					}
					if inc {
						t += pd.Bounds[j+1] - pd.Bounds[j]
					}
				}
			}
			ticks[i] = t
			sumTicks += t
			counts[i] = 8 * t
		}

		changes := make(orderedMap, 0, len(methods)-2)
		changeMap := make(map[string][3]PyFloat, len(methods)-2)
		for _, m := range methods[1 : len(methods)-1] {
			delta := make([]float64, len(nets))
			for i := range nets {
				delta[i] = float64(hits["adaptive"][i] - hits[m][i])
			}
			iv := boot.interval(delta, counts)
			changes = append(changes, orderedKV{Key: m, Val: iv})
			changeMap[m] = iv
		}
		return PerformanceOut{Rounds: sumTicks, Totals: totals, Change: changes}, changeMap, nil
	}

	movement := func(target string) (MovementOut, error) {
		dir, err := policy.MovementDirection(target == "R")
		if err != nil {
			return MovementOut{}, err
		}
		sign := -1.0
		if dir == policy.DirectionTowardR {
			sign = 1.0
		}
		move := make([]float64, len(nets))
		placebo := make([]float64, len(nets))
		adjusted := make([]float64, len(nets))
		counts := make([]int64, len(nets))
		var allEvents, initOld []SwitchRecord
		var sumPre, sumPost float64

		for i := range nets {
			var pair []SwitchRecord
			for _, p := range []string{"RUR", "URU"} {
				for _, r := range nets[i].pathData(p).Switches {
					if r.To == target {
						pair = append(pair, r)
					}
				}
			}
			if len(pair) != 2 {
				return MovementOut{}, fmt.Errorf("network %d target %s: expected 2 switches, got %d", i, target, len(pair))
			}
			var mv, pl float64
			for _, r := range pair {
				allEvents = append(allEvents, r)
				if r.InitiallyOld != 0 {
					initOld = append(initOld, r)
				}
				sumPre += r.Pre
				sumPost += r.Post
				mv += sign * (r.Post - r.Pre)
				pl += r.Placebo
			}
			move[i] = mv
			placebo[i] = pl
			adjusted[i] = mv - pl
			counts[i] = 2
		}

		nEv := float64(len(allEvents))
		return MovementOut{
			Pre:          pyRound(100.0*(sumPre/nEv), 6),
			Post:         pyRound(100.0*(sumPost/nEv), 6),
			Movement:     boot.interval(move, counts),
			Placebo:      boot.interval(placebo, counts),
			Adjusted:     boot.interval(adjusted, counts),
			All:          computeLag(allEvents),
			InitiallyOld: computeLag(initOld),
		}, nil
	}

	mixed, mixedChanges, err := performance([]string{"RUR", "URU"}, "")
	if err != nil {
		return nil, nil, err
	}
	pRUR, _, err := performance([]string{"RUR"}, "")
	if err != nil {
		return nil, nil, err
	}
	pURU, _, err := performance([]string{"URU"}, "")
	if err != nil {
		return nil, nil, err
	}
	pR, _, err := performance([]string{"R"}, "")
	if err != nil {
		return nil, nil, err
	}
	pU, _, err := performance([]string{"U"}, "")
	if err != nil {
		return nil, nil, err
	}
	duringR, _, err := performance([]string{"RUR", "URU"}, "R")
	if err != nil {
		return nil, nil, err
	}
	toR, err := movement("R")
	if err != nil {
		return nil, nil, err
	}
	duringU, _, err := performance([]string{"RUR", "URU"}, "U")
	if err != nil {
		return nil, nil, err
	}
	toU, err := movement("U")
	if err != nil {
		return nil, nil, err
	}

	primary, err := policy.PrimaryPassed(
		float64(mixedChanges["lifelong"][1]) >= 0,
		float64(mixedChanges["targeted"][1]) >= 0,
		float64(toR.Movement[1]) > 0,
		float64(toU.Movement[1]) > 0,
	)
	if err != nil {
		return nil, nil, err
	}
	beatsAllFixed, err := policy.BeatsAllFixed(
		float64(mixedChanges["fixedR"][1]) > 0,
		float64(mixedChanges["fixedU"][1]) > 0,
		float64(mixedChanges["fixedHalf"][1]) > 0,
	)
	if err != nil {
		return nil, nil, err
	}
	if _, err := policy.ClassifyVerdict(primary, beatsAllFixed); err != nil {
		return nil, nil, err
	}

	rep := &Report{
		Trace:         panel.Trace,
		FirstTrace:    nets[0].Trace,
		Options:       panel.Options,
		Mixed:         mixed,
		RUR:           pRUR,
		URU:           pURU,
		R:             pR,
		U:             pU,
		DuringR:       duringR,
		ToR:           toR,
		DuringU:       duringU,
		ToU:           toU,
		Primary:       primary,
		BeatsAllFixed: beatsAllFixed,
	}

	if logOut != nil {
		fmt.Fprintf(logOut, "Primary criteria passed %v beats all fixed %v\n", rep.Primary, rep.BeatsAllFixed)
		fmt.Fprintf(logOut, "Mixed accuracy differences in points %v\n", rep.Mixed.Change)
		fmt.Fprintf(logOut, "To R %+v\n", rep.ToR)
		fmt.Fprintf(logOut, "To U %+v\n", rep.ToU)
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
