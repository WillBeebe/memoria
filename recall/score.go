package recall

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

	"github.com/WillBeebe/memoria/recall/internal/policy"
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
	half := 1.96 * stdevFloat(xs, m) / math.Sqrt(float64(len(xs)))
	return [3]PyFloat{pyRound(m, 6), pyRound(m-half, 6), pyRound(m+half, 6)}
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

// decodeObjectKeys extracts JSON object keys in their original source order.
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

// Audit input structures matching build/recall/audit.json and veto-audit.json.
type AuditFile struct {
	Methods json.RawMessage   `json:"methods"`
	Endings []string          `json:"endings"`
	Rows    []json.RawMessage `json:"rows"`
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
	Seed    int
	Trace   string
	Endings map[string]map[string]MetricObj
}

func decodeRow(raw json.RawMessage, endings []string, methodNames []string) (Row, error) {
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
	row.Endings = make(map[string]map[string]MetricObj, len(endings))
	for _, e := range endings {
		var byMethod map[string]json.RawMessage
		if err := json.Unmarshal(top[e], &byMethod); err != nil {
			return Row{}, fmt.Errorf("ending %s: %w", e, err)
		}
		row.Endings[e] = make(map[string]MetricObj, len(methodNames))
		for _, m := range methodNames {
			mo, err := decodeMetricObj(byMethod[m])
			if err != nil {
				return Row{}, fmt.Errorf("ending %s method %s: %w", e, m, err)
			}
			row.Endings[e][m] = mo
		}
	}
	return row, nil
}

type LagOut struct {
	N         int     `json:"n"`
	Missed    int     `json:"missed"`
	Onset     PyNum   `json:"onset"`
	MeanOnset PyFloat `json:"meanOnset"`
	Confirmed PyNum   `json:"confirmed"`
}

func computeLag(ds []*int) (*LagOut, error) {
	if len(ds) == 0 {
		return nil, nil
	}
	onset := make([]int, len(ds))
	confirm := make([]int, len(ds))
	var missed int
	var sumOnset float64
	for i, d := range ds {
		isMissed := d == nil
		var raw uint64
		if !isMissed {
			if *d < 0 || *d > 2000 {
				return nil, fmt.Errorf("delay out of range: %d", *d)
			}
			raw = uint64(*d)
		} else {
			missed++
		}
		ok, err := policy.ValidDelay(isMissed, raw)
		if err != nil || !ok {
			return nil, fmt.Errorf("invalid delay: missed=%v val=%d err=%v", isMissed, raw, err)
		}
		if isMissed {
			onset[i] = 1000
			confirm[i] = 1000
		} else {
			onset[i] = *d - 63
			confirm[i] = *d
		}
		sumOnset += float64(onset[i])
	}
	return &LagOut{
		N:         len(ds),
		Missed:    missed,
		Onset:     pyMedianInts(onset),
		MeanOnset: pyRound(sumOnset/float64(len(ds)), 3),
		Confirmed: pyMedianInts(confirm),
	}, nil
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
	default:
		return 0, fmt.Errorf("unknown ending %q", name)
	}
}

type summaryState struct {
	ordered orderedMap
	totals  map[string]int64
	delay   *LagOut
}

// Score parses audit.json (or veto-audit.json when follow=true), applies Fari rules, and returns JSON bytes.
func Score(raw []byte, follow bool, logOut io.Writer) ([]byte, error) {
	var audit AuditFile
	if err := json.Unmarshal(raw, &audit); err != nil {
		return nil, fmt.Errorf("decode audit: %w", err)
	}
	start, size := 160000, 256
	if follow {
		start, size = 170000, 128
	}
	wantEndings := []string{"return", "stay", "partial", "echo"}
	if len(audit.Endings) != len(wantEndings) {
		return nil, fmt.Errorf("unexpected endings: %v", audit.Endings)
	}
	for i, e := range wantEndings {
		if audit.Endings[i] != e {
			return nil, fmt.Errorf("unexpected endings: %v", audit.Endings)
		}
	}
	methodNames, err := decodeObjectKeys(audit.Methods)
	if err != nil {
		return nil, fmt.Errorf("decode methods keys: %w", err)
	}
	if len(audit.Rows) != size {
		return nil, fmt.Errorf("expected %d rows, got %d", size, len(audit.Rows))
	}
	rows := make([]Row, size)
	h := sha256.New()
	for i, rawRow := range audit.Rows {
		row, err := decodeRow(rawRow, audit.Endings, methodNames)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", i, err)
		}
		if row.Seed != start+i {
			return nil, fmt.Errorf("seed[%d]=%d want %d", i, row.Seed, start+i)
		}
		h.Write([]byte(row.Trace))
		rows[i] = row
	}
	traceHex := hex.EncodeToString(h.Sum(nil))

	summarize := func(ending, method string) (*summaryState, error) {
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

		first := rows[0].Endings[ending][method]
		res := make(orderedMap, 0, len(first.Keys)+6)
		totals := make(map[string]int64, len(first.Keys))
		for _, k := range first.Keys {
			if k == "delay" || k == "withdraw" {
				continue
			}
			var sum int64
			for i := range rows {
				sum += rows[i].Endings[ending][method].Ints[k]
			}
			totals[k] = sum
			res = append(res, orderedKV{Key: k, Val: sum})
		}
		if totals["possible"] != expected*int64(size) || totals["stale"] != (8-expected)*int64(size) {
			return nil, fmt.Errorf("%s/%s: possible=%d stale=%d", ending, method, totals["possible"], totals["stale"])
		}

		var delayOut *LagOut
		switch tk {
		case policy.TimingKindWithdraw:
			var ds []*int
			var retDirect int64
			for i := range rows {
				ds = append(ds, rows[i].Endings[ending][method].Withdraw...)
				retDirect += rows[i].Endings["return"][method].Ints["direct"]
			}
			lagRes, err := computeLag(ds)
			if err != nil {
				return nil, err
			}
			res = append(res, orderedKV{Key: "withdraw", Val: lagRes})
			if totals["direct"] != retDirect || totals["direct"] != int64(len(ds)) {
				return nil, fmt.Errorf("echo/%s: direct=%d retDirect=%d len=%d", method, totals["direct"], retDirect, len(ds))
			}
		case policy.TimingKindDelay:
			var ds []*int
			strictVals := make([]float64, size)
			for i := range rows {
				mObj := rows[i].Endings[ending][method]
				origObj := rows[i].Endings[ending]["original"]
				if len(mObj.Delay) != len(origObj.Delay) {
					return nil, fmt.Errorf("%s/%s row %d: delay length mismatch", ending, method, i)
				}
				ds = append(ds, mObj.Delay...)
				strictVals[i] = 100.0 * float64(mObj.Ints["strict"]) / float64(expected)
			}
			lagRes, err := computeLag(ds)
			if err != nil {
				return nil, err
			}
			delayOut = lagRes
			res = append(res, orderedKV{Key: "delay", Val: lagRes})
			res = append(res, orderedKV{Key: "strictCI", Val: interval(strictVals)})
			minDA := totals["direct"]
			if totals["apart"] < minDA {
				minDA = totals["apart"]
			}
			if totals["strict"] > minDA {
				return nil, fmt.Errorf("%s/%s: strict=%d > min(direct,apart)=%d", ending, method, totals["strict"], minDA)
			}
		}

		comparisons := []string{"original"}
		if strings.HasPrefix(method, "memory") {
			comparisons = append(comparisons, strings.Replace(method, "memory", "any", 1))
		}
		if method == "veto" {
			comparisons = append(comparisons, "add", "fresh")
		}
		for _, ref := range comparisons {
			delta := make(orderedMap, 0, 6)
			for _, spec := range []struct {
				key string
				den float64
			}{
				{"hits", 80000},
				{"afterHits", 8000},
				{"unrelatedOn", 0},
			} {
				xs := make([]float64, size)
				for i := range rows {
					a := rows[i].Endings[ending][method].Ints
					b := rows[i].Endings[ending][ref].Ints
					den := spec.den
					if den == 0 {
						den = float64(a["unrelated"])
					}
					xs[i] = 100.0 * float64(a[spec.key]-b[spec.key]) / den
				}
				delta = append(delta, orderedKV{Key: spec.key, Val: interval(xs)})
			}
			if expected > 0 && ending != "echo" {
				xs := make([]float64, size)
				for i := range rows {
					a := rows[i].Endings[ending][method].Ints
					b := rows[i].Endings[ending][ref].Ints
					xs[i] = 100.0 * float64(a["strict"]-b["strict"]) / float64(expected)
				}
				delta = append(delta, orderedKV{Key: "strict", Val: interval(xs)})
			}
			if expected < 8 {
				if follow {
					xs := make([]float64, size)
					for i := range rows {
						a := rows[i].Endings[ending][method].Ints
						b := rows[i].Endings[ending][ref].Ints
						xs[i] = 100.0 * float64(a["staleEver"]-b["staleEver"]) / float64(8-expected)
					}
					delta = append(delta, orderedKV{Key: "staleEver", Val: interval(xs)})
				}
				xs := make([]float64, size)
				for i := range rows {
					a := rows[i].Endings[ending][method].Ints
					b := rows[i].Endings[ending][ref].Ints
					xs[i] = 100.0 * float64(a["staleRounds"]-b["staleRounds"]) / float64(1000*a["stale"])
				}
				delta = append(delta, orderedKV{Key: "staleRounds", Val: interval(xs)})
			}
			res = append(res, orderedKV{Key: "vs" + ref, Val: delta})
		}

		return &summaryState{ordered: res, totals: totals, delay: delayOut}, nil
	}

	summaries := make(map[string]map[string]*summaryState, len(audit.Endings))
	for _, ending := range audit.Endings {
		summaries[ending] = make(map[string]*summaryState, len(methodNames))
		for _, m := range methodNames {
			st, err := summarize(ending, m)
			if err != nil {
				return nil, err
			}
			summaries[ending][m] = st
		}
	}

	for _, m := range methodNames {
		r := summaries["return"][m]
		stay := summaries["stay"][m].totals
		part := summaries["partial"][m].totals
		staySafe, err := policy.ControlSafe(
			20*stay["stale20"] <= stay["stale"],
			20*stay["staleRounds"] <= 1000*stay["stale"],
			follow,
			20*stay["staleEver"] <= stay["stale"],
		)
		if err != nil {
			return nil, err
		}
		partSafe, err := policy.ControlSafe(
			20*part["stale20"] <= part["stale"],
			20*part["staleRounds"] <= 1000*part["stale"],
			follow,
			20*part["staleEver"] <= part["stale"],
		)
		if err != nil {
			return nil, err
		}
		passed, err := policy.Passed(2*r.totals["strict"] >= r.totals["possible"], staySafe, partSafe)
		if err != nil {
			return nil, err
		}
		r.ordered = append(r.ordered, orderedKV{Key: "passed", Val: passed})
		if logOut != nil {
			fmt.Fprintf(logOut, "%s %d %d %+v %v\n", m, r.totals["direct"], r.totals["strict"], r.delay, passed)
		}
	}

	report := orderedMap{
		{Key: "first", Val: rows[0].Trace},
		{Key: "networks", Val: size},
		{Key: "methods", Val: audit.Methods},
		{Key: "trace", Val: traceHex},
	}
	for _, ending := range audit.Endings {
		byM := make(orderedMap, 0, len(methodNames))
		for _, m := range methodNames {
			byM = append(byM, orderedKV{Key: m, Val: summaries[ending][m].ordered})
		}
		report = append(report, orderedKV{Key: ending, Val: byM})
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

// ScoreDir reads audit.json (or veto-audit.json) and writes score.json (or veto.json).
func ScoreDir(dir string, follow bool, logOut io.Writer) error {
	inName, outName := "audit.json", "score.json"
	if follow {
		inName, outName = "veto-audit.json", "veto.json"
	}
	raw, err := os.ReadFile(filepath.Join(dir, inName))
	if err != nil {
		return err
	}
	out, err := Score(raw, follow, logOut)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, outName), out, 0o644)
}
