package localtrust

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

	"github.com/WillBeebe/memoria/localtrust/internal/policy"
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

// Audit input structures matching build/localtrust/audit.json.
type AuditFile struct {
	Trace    string            `json:"trace"`
	Methods  []string          `json:"methods"`
	Panels   []string          `json:"panels"`
	Options  json.RawMessage   `json:"options"`
	Networks []json.RawMessage `json:"networks"`
}

type SwitchEvent struct {
	BeforeUp   float64 `json:"beforeUp"`
	BeforeDown float64 `json:"beforeDown"`
	Up         float64 `json:"up"`
	Down       float64 `json:"down"`
	Stable     float64 `json:"stable"`
	Random     float64 `json:"random"`
	Joint      int64   `json:"joint"`
	Strong     int64   `json:"strong"`
	All        int64   `json:"all"`
}

type MethodMetric struct {
	Hits         int64         `json:"hits"`
	Probes       int64         `json:"probes"`
	Cases        int64         `json:"cases"`
	Contacts     int64         `json:"contacts"`
	Adopted      int64         `json:"adopted"`
	Switches     []SwitchEvent `json:"switches"`
	EndWeights   [][]float64   `json:"endWeights"`
	DomainHits   []int64       `json:"domainHits"`
	DomainProbes []int64       `json:"domainProbes"`
}

type PanelRow struct {
	Regimes []string                `json:"regimes"`
	Metrics map[string]MethodMetric `json:"metrics"`
}

type NetworkRow struct {
	Seed   int
	Trace  string
	Panels map[string]PanelRow
}

func decodeNetworkRow(raw json.RawMessage, panelNames []string) (NetworkRow, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return NetworkRow{}, err
	}
	var nr NetworkRow
	if err := json.Unmarshal(top["seed"], &nr.Seed); err != nil {
		return NetworkRow{}, err
	}
	if err := json.Unmarshal(top["trace"], &nr.Trace); err != nil {
		return NetworkRow{}, err
	}
	nr.Panels = make(map[string]PanelRow, len(panelNames))
	for _, p := range panelNames {
		var pr PanelRow
		if err := json.Unmarshal(top[p], &pr); err != nil {
			return NetworkRow{}, fmt.Errorf("panel %s: %w", p, err)
		}
		nr.Panels[p] = pr
	}
	return nr, nil
}

// Output structures matching localtrust/results/score.json field order.
type CountsOut struct {
	Hits     int64 `json:"hits"`
	Probes   int64 `json:"probes"`
	Cases    int64 `json:"cases"`
	Contacts int64 `json:"contacts"`
	Adopted  int64 `json:"adopted"`
}

type MethodSepOut struct {
	Joint         int64    `json:"joint"`
	Strong        int64    `json:"strong"`
	All           int64    `json:"all"`
	Prior         int      `json:"prior"`
	Reversed      int64    `json:"reversed"`
	JointByChange [2]int64 `json:"jointByChange"`
	PostGap       PyFloat  `json:"postGap"`
}

type SeparationOut struct {
	Switches    int        `json:"switches"`
	ByMethod    orderedMap `json:"byMethod"`
	Differences orderedMap `json:"differences"`
}

type DomainMetricOut struct {
	Hits    int64     `json:"hits"`
	Probes  int64     `json:"probes"`
	Weights []PyFloat `json:"weights"`
}

type DomainPathOut struct {
	Metrics  orderedMap `json:"metrics"`
	Change   [3]PyFloat `json:"change"`
	VsPooled [3]PyFloat `json:"vsPooled"`
}

type PanelOut struct {
	Rounds         int64          `json:"rounds"`
	Counts         orderedMap     `json:"counts"`
	AccuracyDelta  orderedMap     `json:"accuracyDelta"`
	WinsTiesLosses orderedMap     `json:"winsTiesLosses"`
	Trust          *SeparationOut `json:"trust,omitempty"`
	Domains        orderedMap     `json:"domains,omitempty"`
}

type bootstrapper struct {
	samples [][256]byte
}

func newBootstrapper(seed string) *bootstrapper {
	rng := newPyRandomString(seed)
	samples := make([][256]byte, 10000)
	for i := range samples {
		for j := 0; j < 256; j++ {
			samples[i][j] = byte(int(rng.random() * 256.0))
		}
	}
	return &bootstrapper{samples: samples}
}

func (b *bootstrapper) interval(deltas []float64) ([3]PyFloat, error) {
	if len(deltas) != 256 {
		return [3]PyFloat{}, fmt.Errorf("expected 256 deltas, got %d", len(deltas))
	}
	values := make([]float64, len(b.samples))
	for i := range b.samples {
		var s float64
		for _, idx := range b.samples[i] {
			s += deltas[idx]
		}
		values[i] = s
	}
	sort.Float64s(values)
	var sum float64
	for _, d := range deltas {
		sum += d
	}
	return [3]PyFloat{
		pyRound(sum*100.0/256.0, 6),
		pyRound(values[249]*100.0/256.0, 6),
		pyRound(values[9749]*100.0/256.0, 6),
	}, nil
}

func (b *bootstrapper) compare(a, c []float64, units float64) ([3]PyFloat, error) {
	deltas := make([]float64, len(a))
	for i := range a {
		deltas[i] = (a[i] - c[i]) / units
	}
	return b.interval(deltas)
}

func meanFloat(xs []float64) float64 {
	var s float64
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

// Score parses audit.json bytes, validates invariants, applies Fari rules, and returns JSON bytes.
func Score(raw []byte, logOut io.Writer) ([]byte, error) {
	var audit AuditFile
	if err := json.Unmarshal(raw, &audit); err != nil {
		return nil, fmt.Errorf("decode audit: %w", err)
	}
	methods := audit.Methods
	if len(audit.Networks) != 256 {
		return nil, fmt.Errorf("expected 256 networks, got %d", len(audit.Networks))
	}
	nets := make([]NetworkRow, len(audit.Networks))
	h := sha256.New()
	for i, rawNet := range audit.Networks {
		nr, err := decodeNetworkRow(rawNet, audit.Panels)
		if err != nil {
			return nil, fmt.Errorf("network %d: %w", i, err)
		}
		if nr.Seed != 120000+i {
			return nil, fmt.Errorf("seed[%d]=%d want %d", i, nr.Seed, 120000+i)
		}
		h.Write([]byte(nr.Trace))
		nets[i] = nr
	}
	gotTrace := hex.EncodeToString(h.Sum(nil))
	if audit.Trace != gotTrace {
		return nil, fmt.Errorf("trace mismatch: audit=%s computed=%s", audit.Trace, gotTrace)
	}

	boot := newBootstrapper("memoria-domain-switches-v1")

	rates := func(rows []PanelRow) (*PanelOut, map[string]CountsOut, map[string][3]PyFloat, error) {
		counts := make(orderedMap, 0, len(methods))
		countsMap := make(map[string]CountsOut, len(methods))
		hits := make(map[string][]float64, len(methods))
		for _, m := range methods {
			var c CountsOut
			hs := make([]float64, len(rows))
			for i, r := range rows {
				x := r.Metrics[m]
				c.Hits += x.Hits
				c.Probes += x.Probes
				c.Cases += x.Cases
				c.Contacts += x.Contacts
				c.Adopted += x.Adopted
				hs[i] = float64(x.Hits)
			}
			counts = append(counts, orderedKV{Key: m, Val: c})
			countsMap[m] = c
			hits[m] = hs
		}
		changes := make(orderedMap, 0, len(methods)-2)
		changeMap := make(map[string][3]PyFloat, len(methods)-2)
		wins := make(orderedMap, 0, len(methods)-2)
		for _, m := range methods[1 : len(methods)-1] {
			ch, err := boot.compare(hits["local"], hits[m], 80000.0)
			if err != nil {
				return nil, nil, nil, err
			}
			changes = append(changes, orderedKV{Key: m, Val: ch})
			changeMap[m] = ch
			var wtl [3]int
			for i := range rows {
				lh := rows[i].Metrics["local"].Hits
				mh := rows[i].Metrics[m].Hits
				out, err := policy.CompareHits(lh > mh, lh < mh)
				if err != nil {
					return nil, nil, nil, err
				}
				switch out {
				case policy.OutcomeWin:
					wtl[0]++
				case policy.OutcomeTie:
					wtl[1]++
				case policy.OutcomeLoss:
					wtl[2]++
				}
			}
			wins = append(wins, orderedKV{Key: m, Val: wtl})
		}
		return &PanelOut{
			Rounds:         2560000,
			Counts:         counts,
			AccuracyDelta:  changes,
			WinsTiesLosses: wins,
		}, countsMap, changeMap, nil
	}

	separation := func(rows []PanelRow) (*SeparationOut, map[string][3]PyFloat, error) {
		byMethod := make(orderedMap, 0, len(methods)-1)
		gaps := make(map[string][]float64, len(methods)-1)
		joint := make(map[string][]float64, len(methods)-1)

		for _, m := range methods[1:] {
			var allEvents []SwitchEvent
			joint[m] = make([]float64, len(rows))
			gaps[m] = make([]float64, len(rows))
			var j0, j1 int64
			for i, r := range rows {
				p := r.Metrics[m].Switches
				allEvents = append(allEvents, p...)
				var jsum float64
				var gsum float64
				for _, e := range p {
					jsum += float64(e.Joint)
					gsum += e.Up - e.Down
				}
				joint[m][i] = jsum
				gaps[m][i] = gsum / float64(len(p))
				j0 += p[0].Joint
				j1 += p[1].Joint
			}
			if len(allEvents) != 512 {
				return nil, nil, fmt.Errorf("method %s: expected 512 switch events, got %d", m, len(allEvents))
			}
			var totJoint, totStrong, totAll, reversed int64
			var priorCount int
			for _, e := range allEvents {
				totJoint += e.Joint
				totStrong += e.Strong
				totAll += e.All
				isPrior, err := policy.IsPriorReversed(e.BeforeUp < 0.5, e.BeforeDown > 0.5)
				if err != nil {
					return nil, nil, err
				}
				if isPrior {
					priorCount++
					reversed += e.Joint
				}
			}
			byMethod = append(byMethod, orderedKV{
				Key: m,
				Val: MethodSepOut{
					Joint:         totJoint,
					Strong:        totStrong,
					All:           totAll,
					Prior:         priorCount,
					Reversed:      reversed,
					JointByChange: [2]int64{j0, j1},
					PostGap:       pyRound(100.0*meanFloat(gaps[m]), 6),
				},
			})
		}

		for _, m := range []string{"adaptive", "pooled"} {
			for i, g := range gaps[m] {
				if g != 0 {
					return nil, nil, fmt.Errorf("expected zero gap for %s[%d], got %v", m, i, g)
				}
			}
		}

		calcMeasure := func(fn func(SwitchEvent) float64) ([3]PyFloat, error) {
			ds := make([]float64, len(rows))
			for i, r := range rows {
				pair := r.Metrics["local"].Switches
				var s float64
				for _, e := range pair {
					s += fn(e)
				}
				ds[i] = s / float64(len(pair))
			}
			return boot.interval(ds)
		}

		upIV, err := calcMeasure(func(e SwitchEvent) float64 { return e.Up - e.BeforeUp })
		if err != nil {
			return nil, nil, err
		}
		downIV, err := calcMeasure(func(e SwitchEvent) float64 { return e.BeforeDown - e.Down })
		if err != nil {
			return nil, nil, err
		}
		anchorIV, err := calcMeasure(func(e SwitchEvent) float64 { return e.Stable - e.Random })
		if err != nil {
			return nil, nil, err
		}
		gapIV, err := boot.interval(gaps["local"])
		if err != nil {
			return nil, nil, err
		}
		gapOverCrossedIV, err := boot.compare(gaps["local"], gaps["crossed"], 1.0)
		if err != nil {
			return nil, nil, err
		}
		jointOverCrossedIV, err := boot.compare(joint["local"], joint["crossed"], 2.0)
		if err != nil {
			return nil, nil, err
		}

		diffs := orderedMap{
			{Key: "up", Val: upIV},
			{Key: "down", Val: downIV},
			{Key: "anchorGap", Val: anchorIV},
			{Key: "gap", Val: gapIV},
			{Key: "gapOverCrossed", Val: gapOverCrossedIV},
			{Key: "jointOverCrossed", Val: jointOverCrossedIV},
		}
		diffMap := map[string][3]PyFloat{
			"up":               upIV,
			"down":             downIV,
			"anchorGap":        anchorIV,
			"gap":              gapIV,
			"gapOverCrossed":   gapOverCrossedIV,
			"jointOverCrossed": jointOverCrossedIV,
		}
		return &SeparationOut{
			Switches:    512,
			ByMethod:    byMethod,
			Differences: diffs,
		}, diffMap, nil
	}

	trajectories := func(rows []PanelRow) (orderedMap, map[string]int64, error) {
		paths := []string{"RUR", "URU", "RRR", "UUU"}
		res := make(orderedMap, 0, len(paths))
		sumDomainHits := make(map[string]int64, len(methods))

		for _, path := range paths {
			idx := make([]int, len(rows))
			for i, r := range rows {
				found := -1
				for j, reg := range r.Regimes {
					if reg == path {
						found = j
						break
					}
				}
				if found < 0 {
					return nil, nil, fmt.Errorf("regime %s not found in row %d", path, i)
				}
				idx[i] = found
			}
			metrics := make(orderedMap, 0, len(methods)-1)
			hits := make(map[string][]float64, len(methods)-1)
			for _, method := range methods[1:] {
				nCols := len(rows[0].Metrics[method].EndWeights[idx[0]])
				colSums := make([]float64, nCols)
				var totHits, totProbes int64
				hs := make([]float64, len(rows))
				for i, r := range rows {
					x := r.Metrics[method]
					d := idx[i]
					for c := 0; c < nCols; c++ {
						colSums[c] += x.EndWeights[d][c]
					}
					hVal := x.DomainHits[d]
					totHits += hVal
					totProbes += x.DomainProbes[d]
					hs[i] = float64(hVal)
				}
				hits[method] = hs
				sumDomainHits[method] += totHits
				weights := make([]PyFloat, nCols)
				for c := 0; c < nCols; c++ {
					weights[c] = pyRound((colSums[c]/float64(len(rows)))*100.0, 6)
				}
				metrics = append(metrics, orderedKV{
					Key: method,
					Val: DomainMetricOut{
						Hits:    totHits,
						Probes:  totProbes,
						Weights: weights,
					},
				})
			}
			ch, err := boot.compare(hits["local"], hits["adaptive"], 20000.0)
			if err != nil {
				return nil, nil, err
			}
			vp, err := boot.compare(hits["local"], hits["pooled"], 20000.0)
			if err != nil {
				return nil, nil, err
			}
			res = append(res, orderedKV{
				Key: path,
				Val: DomainPathOut{
					Metrics:  metrics,
					Change:   ch,
					VsPooled: vp,
				},
			})
		}
		return res, sumDomainHits, nil
	}

	report := orderedMap{
		{Key: "trace", Val: audit.Trace},
		{Key: "firstTrace", Val: nets[0].Trace},
		{Key: "options", Val: audit.Options},
	}

	var mainDiffs map[string][3]PyFloat
	var mainChanges map[string][3]PyFloat
	var mainOut *PanelOut

	for _, name := range audit.Panels {
		group := make([]PanelRow, len(nets))
		for i := range nets {
			group[i] = nets[i].Panels[name]
		}
		panelOut, countsMap, changeMap, err := rates(group)
		if err != nil {
			return nil, err
		}
		incDom, err := policy.IncludeDomainAnalysis(name == "shared")
		if err != nil {
			return nil, err
		}
		if incDom {
			sep, diffMap, err := separation(group)
			if err != nil {
				return nil, err
			}
			doms, sumHits, err := trajectories(group)
			if err != nil {
				return nil, err
			}
			for _, m := range methods[1:] {
				if sumHits[m] != countsMap[m].Hits {
					return nil, fmt.Errorf("panel %s method %s: domain hits %d != total hits %d", name, m, sumHits[m], countsMap[m].Hits)
				}
			}
			panelOut.Trust = sep
			panelOut.Domains = doms
			if name == "simultaneous" {
				mainDiffs = diffMap
			}
		}
		if name == "simultaneous" {
			mainChanges = changeMap
			mainOut = panelOut
		}
		report = append(report, orderedKV{Key: name, Val: panelOut})
	}

	sepPassed, err := policy.SeparationPassed(
		float64(mainDiffs["up"][1]) > 0,
		float64(mainDiffs["down"][1]) > 0,
		float64(mainDiffs["anchorGap"][1]) > 0,
		float64(mainDiffs["gap"][1]) > 0,
		float64(mainDiffs["gapOverCrossed"][1]) > 0,
		float64(mainDiffs["jointOverCrossed"][1]) > 0,
	)
	if err != nil {
		return nil, err
	}
	accPassed, err := policy.AccuracyPassed(float64(mainChanges["adaptive"][1]) >= 0)
	if err != nil {
		return nil, err
	}
	report = append(report,
		orderedKV{Key: "separationPassed", Val: sepPassed},
		orderedKV{Key: "accuracyPassed", Val: accPassed},
	)

	if logOut != nil && mainOut != nil {
		fmt.Fprintf(logOut, "Separation %v accuracy %v\n", sepPassed, accPassed)
		fmt.Fprintf(logOut, "Differences in points %v\n", mainOut.Trust.Differences)
		fmt.Fprintf(logOut, "Accuracy vs controls %v\n", mainOut.AccuracyDelta)
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ScoreDir reads <dir>/audit.json and writes <dir>/score.json.
func ScoreDir(dir string, logOut io.Writer) error {
	raw, err := os.ReadFile(filepath.Join(dir, "audit.json"))
	if err != nil {
		return err
	}
	out, err := Score(raw, logOut)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "score.json"), out, 0o644)
}
