package local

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

	"github.com/WillBeebe/memoria/local/internal/policy"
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

// PyNum preserves Python's int vs float distinction through median, subtraction, and stable sort.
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

// Audit input structures matching build/local/audit.json.
type BurstConfig struct {
	Peak    int64 `json:"peak"`
	Opening int64 `json:"opening"`
}

type PolicyConfig struct {
	Low   *int64       `json:"low"`
	Peak  int64        `json:"peak"`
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
	case "isolated":
		return policy.EndingIsolated, nil
	case "apart":
		return policy.EndingApart, nil
	default:
		return 0, fmt.Errorf("unknown ending %q", name)
	}
}

type summaryState struct {
	ordered orderedMap
	totals  map[string]int64
	delay   *DelayOut
}

// Score parses audit.json bytes, validates invariants, applies Fari rules, and returns JSON bytes.
func Score(raw []byte, logOut io.Writer) ([]byte, error) {
	var audit AuditFile
	if err := json.Unmarshal(raw, &audit); err != nil {
		return nil, fmt.Errorf("decode audit: %w", err)
	}
	wantNames := []string{"return", "stay", "partial", "echo", "quiet", "isolated", "apart"}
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
		if r.Seed != 210000+i {
			return nil, fmt.Errorf("seed[%d]=%d want %d", i, r.Seed, 210000+i)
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

	ticks := int64(10000 * n)
	mainEndings := []string{"return", "stay", "partial"}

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
		dk, err := policy.ClassifyDelay(en)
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
		res = append(res, orderedKV{Key: "max", Val: maxVal})

		p := policyConfigs[id]
		pk, err := policy.ClassifyPolicy(p.Low != nil, p.Burst != nil)
		if err != nil {
			return nil, err
		}
		switch pk {
		case policy.PolicyKindSparse:
			if maxVal > p.Peak {
				return nil, fmt.Errorf("%s/%s: max=%d > peak=%d", id, ending, maxVal, p.Peak)
			}
			if totals["endpoints"] > 2*totals["alerts"] {
				return nil, fmt.Errorf("%s/%s: endpoints=%d > 2*alerts=%d", id, ending, totals["endpoints"], 2*totals["alerts"])
			}
			res = append(res, orderedKV{Key: "late", Val: pyRound(float64(totals["lateTasks"])/float64(1000*n), 6)})
		default:
			capVal := p.Peers
			if pk == policy.PolicyKindBurst {
				capVal = p.Burst.Peak
			}
			if maxVal > capVal {
				return nil, fmt.Errorf("%s/%s: max=%d > cap=%d", id, ending, maxVal, capVal)
			}
			if totals["tasks"] != ticks*p.Peers+totals["boosted"]*(capVal-p.Peers) {
				return nil, fmt.Errorf("%s/%s: tasks mismatch", id, ending)
			}
		}

		if !(totals["all"] <= totals["any"] && totals["any"] <= ticks && 2*totals["any"] <= totals["endpoints"] && totals["endpoints"] <= 8*totals["any"]) {
			return nil, fmt.Errorf("%s/%s: endpoint bounds violated", id, ending)
		}
		if !(2*totals["tasks"] <= totals["signs"] && totals["signs"] <= 8*totals["tasks"]) {
			return nil, fmt.Errorf("%s/%s: signs bounds violated", id, ending)
		}

		res = append(res,
			orderedKV{Key: "mean", Val: pyRound(float64(totals["tasks"])/float64(ticks), 6)},
			orderedKV{Key: "equiv", Val: pyRound(float64(totals["signs"])/float64(8*ticks), 6)},
			orderedKV{Key: "early", Val: pyRound(float64(totals["earlyTasks"])/float64(19*n), 6)},
			orderedKV{Key: "earlyEquiv", Val: pyRound(float64(totals["earlySigns"])/float64(19*n*8), 6)},
			orderedKV{Key: "accuracy", Val: pyRound(100.0*float64(totals["hits"])/float64(8*ticks), 6)},
		)

		var delayOut *DelayOut
		if dk != policy.DelayKindNoDelay {
			key := "delay"
			if dk == policy.DelayKindWithdraw {
				key = "withdraw"
			}
			var ds []*int
			var retDirect int64
			for i := range rows {
				mo := rows[i].Policies[id][ending]
				if dk == policy.DelayKindWithdraw {
					ds = append(ds, mo.Withdraw...)
					retDirect += rows[i].Policies[id]["return"].Ints["direct"]
				} else {
					if len(mo.Delay) != len(rows[i].Policies["fixed128"][ending].Delay) {
						return nil, fmt.Errorf("%s/%s row %d: delay length mismatch", id, ending, i)
					}
					ds = append(ds, mo.Delay...)
				}
			}
			if dk == policy.DelayKindWithdraw {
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

	draws := func(id, ending string) []PyNum {
		times := make([][]int, n)
		for i := range rows {
			ds := rows[i].Policies[id][ending].Delay
			ts := make([]int, len(ds))
			for j, d := range ds {
				if d == nil {
					ts[j] = 1000
				} else {
					ts[j] = *d - 63
				}
			}
			times[i] = ts
		}
		out := make([]PyNum, len(samples))
		buf := make([]int, 0, n*8)
		for s, indices := range samples {
			buf = buf[:0]
			for _, idx := range indices {
				buf = append(buf, times[idx]...)
			}
			out[s] = pyMedianInts(buf)
		}
		return out
	}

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

	for _, ending := range []string{"return", "quiet", "isolated"} {
		paired := make(map[string][]PyNum, len(policyIDs))
		for _, id := range policyIDs {
			paired[id] = draws(id, ending)
		}
		for _, id := range policyIDs {
			s := summaries[ending][id]
			gap := make(orderedMap, 0, 2)
			for _, ref := range []string{"global", "fixed128"} {
				diff := make([]PyNum, len(samples))
				for k := range samples {
					diff[k] = subPyNum(paired[id][k], paired[ref][k])
				}
				sort.SliceStable(diff, func(i, j int) bool {
					return diff[i].Val() < diff[j].Val()
				})
				gap = append(gap, orderedKV{
					Key: ref,
					Val: [3]PyNum{
						subPyNum(*s.delay.Median, *summaries[ending][ref].delay.Median),
						diff[99],
						diff[3899],
					},
				})
			}
			s.ordered = append(s.ordered, orderedKV{Key: "gap", Val: gap})
		}
	}

	if logOut != nil {
		fmt.Fprintln(logOut, "policy   tasks  equivalents   median full/quiet/isolated   strict   stale stay/partial/quiet   safe   target")
	}
	for _, id := range policyIDs {
		r := summaries["return"][id]
		q := summaries["quiet"][id]
		solo := summaries["isolated"][id]
		stay := summaries["stay"][id]
		partial := summaries["partial"][id]

		pooled := make(orderedMap, 0, 8)
		var pooledTasks, pooledSigns int64
		for _, k := range []string{"tasks", "signs", "any", "all", "endpoints"} {
			var sum int64
			for _, e := range mainEndings {
				sum += summaries[e][id].totals[k]
			}
			if k == "tasks" {
				pooledTasks = sum
			} else if k == "signs" {
				pooledSigns = sum
			}
			pooled = append(pooled, orderedKV{Key: k, Val: sum})
		}
		p := policyConfigs[id]
		pk, err := policy.ClassifyPolicy(p.Low != nil, p.Burst != nil)
		if err != nil {
			return nil, err
		}
		if pk == policy.PolicyKindSparse {
			var lateSum int64
			for _, e := range mainEndings {
				lateSum += summaries[e][id].totals["lateTasks"]
			}
			pooled = append(pooled, orderedKV{Key: "late", Val: pyRound(float64(lateSum)/float64(3000*n), 6)})
		}
		cost := pyRound(float64(pooledTasks)/float64(3*ticks), 6)
		equiv := pyRound(float64(pooledSigns)/float64(24*ticks), 6)
		pooled = append(pooled,
			orderedKV{Key: "cost", Val: cost},
			orderedKV{Key: "equiv", Val: equiv},
		)

		safe, err := policy.SafeControls(
			stay.totals["staleEver"]*20 <= stay.totals["stale"],
			partial.totals["staleEver"]*20 <= partial.totals["stale"],
			q.totals["staleEver"]*20 <= q.totals["stale"],
		)
		if err != nil {
			return nil, err
		}
		target, err := policy.TargetPassed(
			safe,
			pooledTasks < 16*3*ticks,
			2*r.totals["strict"] >= r.totals["possible"],
			r.delay.Median.Val() <= 17,
			2*q.totals["strict"] >= q.totals["possible"],
			q.delay.Median.Val() <= 17,
		)
		if err != nil {
			return nil, err
		}
		r.ordered = append(r.ordered,
			orderedKV{Key: "pooled", Val: pooled},
			orderedKV{Key: "safe", Val: safe},
			orderedKV{Key: "target", Val: target},
		)
		if logOut != nil {
			fmt.Fprintf(logOut, "%s %v %v [%v %v %v] [%d %d %d] [%d %d %d] %v %v\n",
				id, cost, equiv,
				r.delay.Median, q.delay.Median, solo.delay.Median,
				r.totals["strict"], q.totals["strict"], solo.totals["strict"],
				stay.totals["staleEver"], partial.totals["staleEver"], q.totals["staleEver"],
				safe, target)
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
