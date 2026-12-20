package efficiency

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/efficiency/internal/policy"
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

// PyNum preserves Python's int vs float distinction through median, subtraction, rounding, and stable sort.
type PyNum struct {
	Int     int64
	Float   float64
	IsFloat bool
}

func (n PyNum) Val() float64 {
	if n.IsFloat {
		return n.Float
	}
	return float64(n.Int)
}

func (n PyNum) MarshalJSON() ([]byte, error) {
	if n.IsFloat {
		return PyFloat(n.Float).MarshalJSON()
	}
	return []byte(strconv.FormatInt(n.Int, 10)), nil
}

func subPyNum(a, b PyNum) PyNum {
	if a.IsFloat || b.IsFloat {
		return PyNum{Float: a.Val() - b.Val(), IsFloat: true}
	}
	return PyNum{Int: a.Int - b.Int, IsFloat: false}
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

func pyRoundNum(n PyNum, ndigits int) PyNum {
	if !n.IsFloat {
		return n
	}
	return PyNum{Float: float64(pyRound(n.Float, ndigits)), IsFloat: true}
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

// mt19937 matches CPython's random.Random(int) and randrange(n).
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

func newPyRandomInt(seed uint32) *mt19937 {
	m := &mt19937{}
	m.initByArray([]uint32{seed})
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

func (m *mt19937) randBelow(n int) int {
	k := bits.Len(uint(n))
	shift := uint(32 - k)
	for {
		r := int(m.uint32() >> shift)
		if r < n {
			return r
		}
	}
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

func decodeObjectKeys(raw []byte) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("expected JSON object")
	}
	var keys []string
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, ok := kt.(string)
		if !ok {
			return nil, fmt.Errorf("expected string key")
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// Audit input structures matching build/efficiency/audit.json.
type BurstConfig struct {
	Peak    int64 `json:"peak"`
	Opening int64 `json:"opening"`
}

type PolicyConfig struct {
	Peers int64        `json:"peers"`
	Burst *BurstConfig `json:"burst"`
}

type AuditFile struct {
	Policies json.RawMessage   `json:"policies"`
	Names    []string          `json:"names"`
	Rows     []json.RawMessage `json:"rows"`
}

type MetricObj struct {
	Keys     []string
	Ints     map[string]int64
	Delay    []*int
	Withdraw []*int
}

func decodeMetricObj(raw json.RawMessage) (MetricObj, error) {
	keys, err := decodeObjectKeys(raw)
	if err != nil {
		return MetricObj{}, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return MetricObj{}, err
	}
	obj := MetricObj{
		Keys: keys,
		Ints: make(map[string]int64, len(keys)),
	}
	for _, k := range keys {
		switch k {
		case "delay":
			if err := json.Unmarshal(m[k], &obj.Delay); err != nil {
				return MetricObj{}, err
			}
		case "withdraw":
			if err := json.Unmarshal(m[k], &obj.Withdraw); err != nil {
				return MetricObj{}, err
			}
		default:
			var v int64
			if err := json.Unmarshal(m[k], &v); err != nil {
				return MetricObj{}, fmt.Errorf("field %s: %w", k, err)
			}
			obj.Ints[k] = v
		}
	}
	return obj, nil
}

type Row struct {
	Seed     int
	Trace    string
	Policies map[string]map[string]MetricObj
}

func decodeRow(raw json.RawMessage, policyIDs []string, names []string) (Row, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return Row{}, err
	}
	var row Row
	if err := json.Unmarshal(top["seed"], &row.Seed); err != nil {
		return Row{}, err
	}
	if err := json.Unmarshal(top["trace"], &row.Trace); err != nil {
		return Row{}, err
	}
	row.Policies = make(map[string]map[string]MetricObj, len(policyIDs))
	for _, id := range policyIDs {
		var byEnding map[string]json.RawMessage
		if err := json.Unmarshal(top[id], &byEnding); err != nil {
			return Row{}, fmt.Errorf("policy %s: %w", id, err)
		}
		row.Policies[id] = make(map[string]MetricObj, len(names))
		for _, e := range names {
			mo, err := decodeMetricObj(byEnding[e])
			if err != nil {
				return Row{}, fmt.Errorf("policy %s ending %s: %w", id, e, err)
			}
			row.Policies[id][e] = mo
		}
	}
	return row, nil
}

type DelayOut struct {
	N         int    `json:"n"`
	Missed    int    `json:"missed"`
	Median    *PyNum `json:"median"`
	Confirmed *PyNum `json:"confirmed"`
}

func endingEnum(name string) (policy.Ending, error) {
	switch name {
	case "return":
		return policy.EndingReturn, nil
	case "stay":
		return policy.EndingStay, nil
	case "partial":
		return policy.EndingPartial, nil
	case "echo":
		return policy.EndingEcho, nil
	case "quiet":
		return policy.EndingQuiet, nil
	default:
		return 0, fmt.Errorf("unknown ending %q", name)
	}
}

type summaryState struct {
	ordered orderedMap
	totals  map[string]int64
	delay   *DelayOut
}

type drawPair struct {
	med    PyNum
	strict float64
}

// Score parses audit.json bytes, validates invariants, applies Fari rules, and returns JSON bytes.
func Score(raw []byte, logOut io.Writer) ([]byte, error) {
	var audit AuditFile
	if err := json.Unmarshal(raw, &audit); err != nil {
		return nil, fmt.Errorf("decode audit: %w", err)
	}
	wantNames := []string{"return", "stay", "partial", "echo", "quiet"}
	if len(audit.Names) != len(wantNames) {
		return nil, fmt.Errorf("unexpected names: %v", audit.Names)
	}
	for i, nm := range wantNames {
		if audit.Names[i] != nm {
			return nil, fmt.Errorf("unexpected names: %v", audit.Names)
		}
	}
	policyIDs, err := decodeObjectKeys(audit.Policies)
	if err != nil {
		return nil, fmt.Errorf("decode policies keys: %w", err)
	}
	var policyConfigs map[string]PolicyConfig
	if err := json.Unmarshal(audit.Policies, &policyConfigs); err != nil {
		return nil, fmt.Errorf("decode policies: %w", err)
	}

	n := len(audit.Rows)
	if n != 128 {
		return nil, fmt.Errorf("expected 128 rows, got %d", n)
	}
	rows := make([]Row, n)
	h := sha256.New()
	for i, rawRow := range audit.Rows {
		r, err := decodeRow(rawRow, policyIDs, audit.Names)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", i, err)
		}
		if r.Seed != 190000+i {
			return nil, fmt.Errorf("seed[%d]=%d want %d", i, r.Seed, 190000+i)
		}
		h.Write([]byte(r.Trace))
		rows[i] = r
	}
	traceHex := hex.EncodeToString(h.Sum(nil))

	rng := newPyRandomInt(2027)
	samples := make([][]int, 4000)
	for s := range samples {
		rowIdx := make([]int, n)
		for j := 0; j < n; j++ {
			rowIdx[j] = rng.randBelow(n)
		}
		samples[s] = rowIdx
	}

	summarize := func(id, ending string) (*summaryState, error) {
		en, err := endingEnum(ending)
		if err != nil {
			return nil, err
		}
		expU64, err := policy.ExpectedTargets(en)
		if err != nil {
			return nil, err
		}
		expected := int64(expU64)
		tk, err := policy.ClassifyTiming(en)
		if err != nil {
			return nil, err
		}

		first := rows[0].Policies[id][ending]
		res := make(orderedMap, 0, len(first.Keys)+12)
		totals := make(map[string]int64, len(first.Keys))
		for _, k := range first.Keys {
			if k == "delay" || k == "withdraw" || k == "max" {
				continue
			}
			var sum int64
			for i := range rows {
				sum += rows[i].Policies[id][ending].Ints[k]
			}
			totals[k] = sum
			res = append(res, orderedKV{Key: k, Val: sum})
		}
		if totals["possible"] != expected*int64(n) || totals["stale"] != (8-expected)*int64(n) {
			return nil, fmt.Errorf("%s/%s: possible=%d stale=%d", id, ending, totals["possible"], totals["stale"])
		}
		minDA := totals["direct"]
		if totals["apart"] < minDA {
			minDA = totals["apart"]
		}
		if totals["strict"] > minDA {
			return nil, fmt.Errorf("%s/%s: strict=%d > min(direct,apart)=%d", id, ending, totals["strict"], minDA)
		}
		var maxVal int64
		for i := range rows {
			x := rows[i].Policies[id][ending].Ints
			if !(x["stale20"] <= x["staleEver"] && x["staleEver"] <= x["stale"]) {
				return nil, fmt.Errorf("%s/%s row %d: stale ordering violated", id, ending, i)
			}
			if i == 0 || x["max"] > maxVal {
				maxVal = x["max"]
			}
		}
		p := policyConfigs[id]
		capVal := p.Peers
		if p.Burst != nil {
			capVal = p.Burst.Peak
		}
		if maxVal > capVal {
			return nil, fmt.Errorf("%s/%s: max=%d > cap=%d", id, ending, maxVal, capVal)
		}
		if totals["tasks"] != int64(n)*10000*p.Peers+totals["boosted"]*(capVal-p.Peers) {
			return nil, fmt.Errorf("%s/%s: tasks mismatch", id, ending)
		}
		res = append(res,
			orderedKV{Key: "max", Val: maxVal},
			orderedKV{Key: "mean", Val: pyRound(float64(totals["tasks"])/float64(10000*n), 6)},
			orderedKV{Key: "early", Val: pyRound(float64(totals["earlyTasks"])/float64(19*n), 6)},
			orderedKV{Key: "other", Val: pyRound(float64(totals["tasks"]-totals["earlyTasks"])/float64(9981*n), 6)},
			orderedKV{Key: "accuracy", Val: pyRound(float64(totals["hits"])/float64(800*n), 6)},
		)

		var delayOut *DelayOut
		if tk != policy.TimingKindNoTiming {
			key := "delay"
			if tk == policy.TimingKindWithdraw {
				key = "withdraw"
			}
			var ds []*int
			var retDirect int64
			for i := range rows {
				mo := rows[i].Policies[id][ending]
				if tk == policy.TimingKindWithdraw {
					ds = append(ds, mo.Withdraw...)
					retDirect += rows[i].Policies[id]["return"].Ints["direct"]
				} else {
					if len(mo.Delay) != len(rows[i].Policies["fixed128"][ending].Delay) {
						return nil, fmt.Errorf("%s/%s row %d: delay length mismatch", id, ending, i)
					}
					ds = append(ds, mo.Delay...)
				}
			}
			if tk == policy.TimingKindWithdraw {
				if totals["direct"] != int64(len(ds)) || totals["direct"] != retDirect {
					return nil, fmt.Errorf("%s/echo: direct=%d len=%d retDirect=%d", id, totals["direct"], len(ds), retDirect)
				}
			}
			onset := make([]int, len(ds))
			confirm := make([]int, len(ds))
			var missed int
			for i, d := range ds {
				if d == nil {
					missed++
					onset[i] = 1000
					confirm[i] = 1000
				} else {
					onset[i] = *d - 63
					confirm[i] = *d
				}
			}
			do := DelayOut{N: len(ds), Missed: missed}
			if len(ds) > 0 {
				m1 := pyMedianInts(onset)
				m2 := pyMedianInts(confirm)
				do.Median = &m1
				do.Confirmed = &m2
			}
			delayOut = &do
			res = append(res, orderedKV{Key: key, Val: do})
		}
		return &summaryState{ordered: res, totals: totals, delay: delayOut}, nil
	}

	draws := func(id string) []drawPair {
		times := make([][]int, n)
		strict := make([]int64, n)
		for i := range rows {
			ds := rows[i].Policies[id]["return"].Delay
			ts := make([]int, len(ds))
			for j, d := range ds {
				if d == nil {
					ts[j] = 1000
				} else {
					ts[j] = *d - 63
				}
			}
			times[i] = ts
			strict[i] = rows[i].Policies[id]["return"].Ints["strict"]
		}
		out := make([]drawPair, len(samples))
		buf := make([]int, 0, n*8)
		for s, indices := range samples {
			buf = buf[:0]
			var stSum int64
			for _, idx := range indices {
				buf = append(buf, times[idx]...)
				stSum += strict[idx]
			}
			out[s] = drawPair{
				med:    pyMedianInts(buf),
				strict: 100.0 * float64(stSum) / float64(n*8),
			}
		}
		return out
	}

	base := draws("fixed128")

	summaries := make(map[string]map[string]*summaryState, len(audit.Names))
	for _, ending := range audit.Names {
		summaries[ending] = make(map[string]*summaryState, len(policyIDs))
		for _, id := range policyIDs {
			st, err := summarize(id, ending)
			if err != nil {
				return nil, err
			}
			summaries[ending][id] = st
		}
	}

	ref := summaries["return"]["fixed128"]
	for _, id := range policyIDs {
		r := summaries["return"][id]
		paired := base
		if id != "fixed128" {
			paired = draws(id)
		}
		var tasks3 int64
		for _, e := range audit.Names[:3] {
			tasks3 += summaries[e][id].totals["tasks"]
		}
		cost3 := pyRound(float64(tasks3)/float64(n*30000), 6)

		medDiffs := make([]PyNum, len(samples))
		strictDiffs := make([]float64, len(samples))
		for s := range samples {
			medDiffs[s] = subPyNum(paired[s].med, base[s].med)
			strictDiffs[s] = paired[s].strict - base[s].strict
		}
		sort.SliceStable(medDiffs, func(i, j int) bool {
			return medDiffs[i].Val() < medDiffs[j].Val()
		})
		sort.Float64s(strictDiffs)

		medianGap := [3]PyNum{
			subPyNum(*r.delay.Median, *ref.delay.Median),
			pyRoundNum(medDiffs[99], 6),
			pyRoundNum(medDiffs[3899], 6),
		}
		strictGap := [3]PyFloat{
			pyRound(100.0*float64(r.totals["strict"]-ref.totals["strict"])/float64(8*n), 6),
			pyRound(strictDiffs[99], 6),
			pyRound(strictDiffs[3899], 6),
		}
		stay := summaries["stay"][id].totals
		partial := summaries["partial"][id].totals
		isSafe, err := policy.Safe(
			stay["staleEver"]*20 <= stay["stale"],
			partial["staleEver"]*20 <= partial["stale"],
		)
		if err != nil {
			return nil, err
		}
		target, err := policy.TargetPassed(
			isSafe,
			2*r.totals["strict"] >= r.totals["possible"],
			r.delay.Median.Val() <= 20,
		)
		if err != nil {
			return nil, err
		}
		near, err := policy.NearReference(medianGap[2].Val() <= 2)
		if err != nil {
			return nil, err
		}
		if _, err := policy.ClassifyVerdict(isSafe, target, near); err != nil {
			return nil, err
		}

		r.ordered = append(r.ordered,
			orderedKV{Key: "cost3", Val: cost3},
			orderedKV{Key: "medianGap", Val: medianGap},
			orderedKV{Key: "strictGap", Val: strictGap},
			orderedKV{Key: "safe", Val: isSafe},
			orderedKV{Key: "target", Val: target},
			orderedKV{Key: "near", Val: near},
		)
		if logOut != nil {
			fmt.Fprintf(logOut, "%s %v %v %v %d %d %d %v %v\n",
				id, cost3, r.delay.Median, medianGap, r.totals["strict"], stay["staleEver"], partial["staleEver"], target, near)
		}
	}

	report := orderedMap{
		{Key: "networks", Val: n},
		{Key: "first", Val: rows[0].Trace},
		{Key: "policies", Val: audit.Policies},
		{Key: "trace", Val: traceHex},
	}
	for _, ending := range audit.Names {
		byID := make(orderedMap, 0, len(policyIDs))
		for _, id := range policyIDs {
			byID = append(byID, orderedKV{Key: id, Val: summaries[ending][id].ordered})
		}
		report = append(report, orderedKV{Key: ending, Val: byID})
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
