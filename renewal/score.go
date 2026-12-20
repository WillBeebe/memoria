package renewal

import (
	"bytes"
	"crypto/sha512"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/renewal/internal/policy"
)

type pyRandom struct {
	mt    [624]uint32
	index int
}

func newPyRandomString(seed string) *pyRandom {
	b := []byte(seed)
	h := sha512.Sum512(b)
	full := make([]byte, len(b)+len(h))
	copy(full, b)
	copy(full[len(b):], h[:])
	i := 0
	for i < len(full) && full[i] == 0 {
		i++
	}
	full = full[i:]
	var key []uint32
	if len(full) == 0 {
		key = []uint32{0}
	} else {
		words := (len(full) + 3) / 4
		key = make([]uint32, words)
		for w := 0; w < words; w++ {
			end := len(full) - w*4
			start := end - 4
			var buf [4]byte
			if start < 0 {
				copy(buf[4-end:], full[:end])
			} else {
				copy(buf[:], full[start:end])
			}
			key[w] = binary.BigEndian.Uint32(buf[:])
		}
	}
	r := &pyRandom{}
	r.initByArray(key)
	return r
}

func (r *pyRandom) initGenrand(s uint32) {
	r.mt[0] = s
	for i := 1; i < 624; i++ {
		r.mt[i] = 1812433253*(r.mt[i-1]^(r.mt[i-1]>>30)) + uint32(i)
	}
	r.index = 624
}

func (r *pyRandom) initByArray(initKey []uint32) {
	r.initGenrand(19650218)
	i, j := 1, 0
	k := 624
	if len(initKey) > k {
		k = len(initKey)
	}
	for ; k > 0; k-- {
		r.mt[i] = (r.mt[i] ^ ((r.mt[i-1] ^ (r.mt[i-1] >> 30)) * 1664525)) + initKey[j] + uint32(j)
		i++
		j++
		if i >= 624 {
			r.mt[0] = r.mt[623]
			i = 1
		}
		if j >= len(initKey) {
			j = 0
		}
	}
	for k = 623; k > 0; k-- {
		r.mt[i] = (r.mt[i] ^ ((r.mt[i-1] ^ (r.mt[i-1] >> 30)) * 1566083941)) - uint32(i)
		i++
		if i >= 624 {
			r.mt[0] = r.mt[623]
			i = 1
		}
	}
	r.mt[0] = 0x80000000
}

func (r *pyRandom) genrandUint32() uint32 {
	const (
		n         = 624
		m         = 397
		matrixA   = uint32(0x9908b0df)
		upperMask = uint32(0x80000000)
		lowerMask = uint32(0x7fffffff)
	)
	var y uint32
	if r.index >= n {
		mag01 := [2]uint32{0, matrixA}
		var kk int
		for kk = 0; kk < n-m; kk++ {
			y = (r.mt[kk] & upperMask) | (r.mt[kk+1] & lowerMask)
			r.mt[kk] = r.mt[kk+m] ^ (y >> 1) ^ mag01[y&1]
		}
		for ; kk < n-1; kk++ {
			y = (r.mt[kk] & upperMask) | (r.mt[kk+1] & lowerMask)
			r.mt[kk] = r.mt[kk+(m-n)] ^ (y >> 1) ^ mag01[y&1]
		}
		y = (r.mt[n-1] & upperMask) | (r.mt[0] & lowerMask)
		r.mt[n-1] = r.mt[m-1] ^ (y >> 1) ^ mag01[y&1]
		r.index = 0
	}
	y = r.mt[r.index]
	r.index++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	y ^= y >> 18
	return y
}

func (r *pyRandom) random() float64 {
	a := r.genrandUint32() >> 5
	b := r.genrandUint32() >> 6
	return (float64(a)*67108864.0 + float64(b)) * (1.0 / 9007199254740992.0)
}

func bootstrapSamples(seed string, count int) [][256]byte {
	rng := newPyRandomString(seed)
	samples := make([][256]byte, count)
	for i := 0; i < count; i++ {
		for j := 0; j < 256; j++ {
			samples[i][j] = byte(int(rng.random() * 256.0))
		}
	}
	return samples
}

type PyFloat float64

func (f PyFloat) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if v == 0 {
		if math.Signbit(v) {
			return []byte("-0.0"), nil
		}
		return []byte("0.0"), nil
	}
	abs := math.Abs(v)
	if abs < 1e-4 || abs >= 1e16 {
		return []byte(strconv.FormatFloat(v, 'g', -1, 64)), nil
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return []byte(s), nil
}

func pyRound(x float64, digits int) PyFloat {
	p := math.Pow10(digits)
	return PyFloat(math.RoundToEven(x*p) / p)
}

type PyMedian struct {
	Valid  bool
	IsInt  bool
	IntVal int
	FltVal PyFloat
}

func computePyMedian(xs []int) PyMedian {
	if len(xs) == 0 {
		return PyMedian{}
	}
	cp := append([]int(nil), xs...)
	sort.Ints(cp)
	n := len(cp)
	if n%2 == 1 {
		return PyMedian{Valid: true, IsInt: true, IntVal: cp[n/2]}
	}
	return PyMedian{Valid: true, IsInt: false, FltVal: PyFloat(float64(cp[n/2-1]+cp[n/2]) / 2.0)}
}

func (m PyMedian) MarshalJSON() ([]byte, error) {
	if !m.Valid {
		return []byte("null"), nil
	}
	if m.IsInt {
		return []byte(strconv.Itoa(m.IntVal)), nil
	}
	return m.FltVal.MarshalJSON()
}

type kv struct {
	Key string
	Val any
}

type orderedObject []kv

func (o orderedObject) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, item := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(item.Key)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(item.Val)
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

type auditWindow struct {
	Unaffected int
	Topics     [][15]int
}

func (w *auditWindow) UnmarshalJSON(data []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw) < 1 {
		return fmt.Errorf("empty window")
	}
	if err := json.Unmarshal(raw[0], &w.Unaffected); err != nil {
		return err
	}
	w.Topics = make([][15]int, len(raw)-1)
	for i := 1; i < len(raw); i++ {
		if err := json.Unmarshal(raw[i], &w.Topics[i-1]); err != nil {
			return err
		}
	}
	return nil
}

type auditSlot struct {
	Hits    int           `json:"hits"`
	Probes  int           `json:"probes"`
	Bursts  int           `json:"bursts"`
	Windows []auditWindow `json:"windows"`
}

type auditFile struct {
	Trace    string        `json:"trace"`
	Worlds   []string      `json:"worlds"`
	Methods  []string      `json:"methods"`
	Networks [][]auditSlot `json:"networks"`
}

type EventSummary struct {
	Topics        int      `json:"topics"`
	Before        int      `json:"before"`
	Early         int      `json:"early"`
	LagIfDetected PyMedian `json:"lagIfDetected"`
	Hits128       int      `json:"hits128"`
	Adopted       int      `json:"adopted"`
	ProbesBy32    [10]int  `json:"probesBy32"`
}

func summarizeEvents(rows [][15]int) EventSummary {
	var lags []int
	var bins [10]int
	var before, hits128, adopted int
	for _, r := range rows {
		before += r[1]
		if r[2] >= 0 {
			lags = append(lags, r[2])
		}
		hits128 += r[3]
		adopted += r[4]
		for i := 0; i < 10; i++ {
			bins[i] += r[5+i]
		}
	}
	return EventSummary{
		Topics:        len(rows),
		Before:        before,
		Early:         len(lags),
		LagIfDetected: computePyMedian(lags),
		Hits128:       hits128,
		Adopted:       adopted,
		ProbesBy32:    bins,
	}
}

type MethodMetric struct {
	Hits            int           `json:"hits"`
	Probes          int           `json:"probes"`
	Bursts          int           `json:"bursts"`
	UnaffectedEarly int           `json:"unaffectedEarly"`
	DetectedEvents  int           `json:"detectedEvents"`
	Multiple        int           `json:"multiple"`
	Aligned         EventSummary  `json:"aligned"`
	Improved        *EventSummary `json:"improved,omitempty"`
	Reverted        *EventSummary `json:"reverted,omitempty"`
}

type WorldSummary struct {
	Runs         int           `json:"runs"`
	Metrics      orderedObject `json:"metrics"`
	PairedPoints orderedObject `json:"pairedPoints"`
}

func methodKind(m string) policy.MethodKind {
	switch m {
	case "none":
		return policy.MethodKindNoneMethod
	case "stop96":
		return policy.MethodKindStop96
	case "periodic":
		return policy.MethodKindPeriodic
	case "risk":
		return policy.MethodKindRisk
	case "alarm":
		return policy.MethodKindAlarm
	case "shifted":
		return policy.MethodKindShifted
	case "hybrid":
		return policy.MethodKindHybrid
	default:
		return 0
	}
}

func RunScore(baseDir string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(baseDir, "audit.json"))
	if err != nil {
		return nil, err
	}
	var data auditFile
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	traceBytes, err := os.ReadFile(filepath.Join(baseDir, "trace.txt"))
	if err != nil {
		return nil, err
	}
	if data.Trace != strings.TrimSpace(string(traceBytes)) {
		return nil, fmt.Errorf("trace.txt mismatch")
	}
	if len(data.Networks) != 256 {
		return nil, fmt.Errorf("expected 256 networks, got %d", len(data.Networks))
	}

	samples := bootstrapSamples("memoria-renew-bootstrap-v1", 10000)
	contrast := func(a, b [256]int, denom int) [3]PyFloat {
		var diff [256]int
		total := 0
		for i := 0; i < 256; i++ {
			d := a[i] - b[i]
			diff[i] = d
			total += d
		}
		draws := make([]int, len(samples))
		for sIdx, indices := range samples {
			s := 0
			for j := 0; j < 256; j++ {
				s += diff[indices[j]]
			}
			draws[sIdx] = s
		}
		sort.Ints(draws)
		den := float64(denom)
		return [3]PyFloat{
			pyRound(100.0*float64(total)/den, 6),
			pyRound(100.0*float64(draws[249])/den, 6),
			pyRound(100.0*float64(draws[9749])/den, 6),
		}
	}

	summarize := func(selected []string) (WorldSummary, [3]PyFloat, error) {
		count := len(selected)
		runs := 256 * count
		metricsObj := make(orderedObject, 0, len(data.Methods))
		metricMap := make(map[string]MethodMetric, len(data.Methods))
		hitsMap := make(map[string][256]int, len(data.Methods))

		splitSilent, err := policy.SplitSilent(len(selected) == 1, len(selected) == 1 && selected[0] == "silent")
		if err != nil {
			return WorldSummary{}, [3]PyFloat{}, err
		}

		for mIdx, m := range data.Methods {
			slots := make([]int, len(selected))
			for idx, w := range selected {
				wIdx := slices.Index(data.Worlds, w)
				if wIdx < 0 {
					return WorldSummary{}, [3]PyFloat{}, fmt.Errorf("unknown world %s", w)
				}
				slots[idx] = wIdx*len(data.Methods) + mIdx
			}
			var methodHits [256]int
			var totalHits, totalProbes, totalBursts, unaffectedEarly, detectedEvents, multiple int
			topics := make([][15]int, 0, runs*30)
			wsCount := 0
			for netIdx, net := range data.Networks {
				netHits := 0
				for _, s := range slots {
					r := net[s]
					netHits += r.Hits
					totalProbes += r.Probes
					totalBursts += r.Bursts
					runDetected := 0
					for _, w := range r.Windows {
						wsCount++
						unaffectedEarly += w.Unaffected
						anyDet := false
						for _, t := range w.Topics {
							topics = append(topics, t)
							if t[2] >= 0 {
								anyDet = true
							}
						}
						if anyDet {
							runDetected++
						}
					}
					detectedEvents += runDetected
					isMult, err := policy.MultipleEvents(uint64(runDetected))
					if err != nil {
						return WorldSummary{}, [3]PyFloat{}, err
					}
					if isMult {
						multiple++
					}
				}
				methodHits[netIdx] = netHits
				totalHits += netHits
			}
			if wsCount != runs*15 || len(topics) != runs*30 {
				return WorldSummary{}, [3]PyFloat{}, fmt.Errorf("window/topic count mismatch: ws=%d topics=%d", wsCount, len(topics))
			}
			hitsMap[m] = methodHits
			mm := MethodMetric{
				Hits:            totalHits,
				Probes:          totalProbes,
				Bursts:          totalBursts,
				UnaffectedEarly: unaffectedEarly,
				DetectedEvents:  detectedEvents,
				Multiple:        multiple,
				Aligned:         summarizeEvents(topics),
			}
			if splitSilent {
				var imp, rev [][15]int
				for _, t := range topics {
					if t[0] != 0 {
						imp = append(imp, t)
					} else {
						rev = append(rev, t)
					}
				}
				impSum := summarizeEvents(imp)
				revSum := summarizeEvents(rev)
				mm.Improved = &impSum
				mm.Reverted = &revSum
			}
			metricMap[m] = mm
			metricsObj = append(metricsObj, kv{Key: m, Val: mm})
		}

		for _, m := range data.Methods {
			rule, err := policy.ProbeBudgetRule(methodKind(m))
			if err != nil {
				return WorldSummary{}, [3]PyFloat{}, err
			}
			p := metricMap[m].Probes
			switch rule {
			case policy.BudgetRuleZero:
				if p != 0 {
					return WorldSummary{}, [3]PyFloat{}, fmt.Errorf("%s probes %d != 0", m, p)
				}
			case policy.BudgetRuleCap96:
				if p != 96*runs {
					return WorldSummary{}, [3]PyFloat{}, fmt.Errorf("%s probes %d != %d", m, p, 96*runs)
				}
			case policy.BudgetRulePeriodic251:
				if p != 251*runs {
					return WorldSummary{}, [3]PyFloat{}, fmt.Errorf("%s probes %d != %d", m, p, 251*runs)
				}
			case policy.BudgetRuleFull10000:
				if p != 10000*runs {
					return WorldSummary{}, [3]PyFloat{}, fmt.Errorf("%s probes %d != %d", m, p, 10000*runs)
				}
			case policy.BudgetRuleMatchAlarm:
				if p != metricMap["alarm"].Probes {
					return WorldSummary{}, [3]PyFloat{}, fmt.Errorf("shifted probes %d != alarm %d", p, metricMap["alarm"].Probes)
				}
			}
		}

		pairs := [][2]string{
			{"alarm", "stop96"},
			{"alarm", "shifted"},
			{"alarm", "risk"},
			{"alarm", "none"},
			{"hybrid", "alarm"},
			{"periodic", "stop96"},
		}
		comparisons := make(orderedObject, 0, len(pairs)+1)
		var alarmVsStop [3]PyFloat
		for _, pair := range pairs {
			c := contrast(hitsMap[pair[0]], hitsMap[pair[1]], runs*80000)
			if pair[0] == "alarm" && pair[1] == "stop96" {
				alarmVsStop = c
			}
			comparisons = append(comparisons, kv{Key: pair[0] + "-" + pair[1], Val: c})
		}

		alarmIdx := slices.Index(data.Methods, "alarm")
		var earlyArr, beforeArr [256]int
		for netIdx, net := range data.Networks {
			earlyCnt, beforeCnt := 0, 0
			for _, w := range selected {
				wIdx := slices.Index(data.Worlds, w)
				row := net[wIdx*len(data.Methods)+alarmIdx]
				for _, win := range row.Windows {
					for _, q := range win.Topics {
						if q[2] >= 0 {
							earlyCnt++
						}
						beforeCnt += q[1]
					}
				}
			}
			earlyArr[netIdx] = earlyCnt
			beforeArr[netIdx] = beforeCnt
		}
		comparisons = append(comparisons, kv{Key: "alarmAfterMinusBefore", Val: contrast(earlyArr, beforeArr, runs*30)})

		return WorldSummary{
			Runs:         runs,
			Metrics:      metricsObj,
			PairedPoints: comparisons,
		}, alarmVsStop, nil
	}

	out := make(orderedObject, 0, 2+len(data.Worlds))
	out = append(out, kv{Key: "trace", Val: data.Trace})
	changing, primary, err := summarize(data.Worlds[1:])
	if err != nil {
		return nil, err
	}
	out = append(out, kv{Key: "changing", Val: changing})
	for _, w := range data.Worlds {
		ws, avs, err := summarize([]string{w})
		if err != nil {
			return nil, err
		}
		out = append(out, kv{Key: w, Val: ws})
		fmt.Println(w, "alarm vs stop in points", avs)
	}
	fmt.Println("primary", primary)

	encoded, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(filepath.Join(baseDir, "score.json"), encoded, 0o644); err != nil {
		return nil, err
	}
	return encoded, nil
}
