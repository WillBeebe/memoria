package study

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

	"github.com/WillBeebe/memoria/intrinsic/internal/policy"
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

type auditSlot struct {
	Hits       int      `json:"hits"`
	Probes     int      `json:"probes"`
	Tries      int      `json:"tries"`
	Visits     int      `json:"visits"`
	Promotions [][4]int `json:"promotions"`
}

type auditFile struct {
	Trace    string        `json:"trace"`
	Methods  []string      `json:"methods"`
	Worlds   []string      `json:"worlds"`
	Networks [][]auditSlot `json:"networks"`
}

type AccuracyMetric struct {
	Hits   int `json:"hits"`
	Probes int `json:"probes"`
	Tries  int `json:"tries"`
	Visits int `json:"visits"`
}

type AccuracyReport struct {
	Rounds       int           `json:"rounds"`
	Metrics      orderedObject `json:"metrics"`
	LearnedMinus orderedObject `json:"learnedMinus"`
}

type DiscoveryMetric struct {
	Contact         int      `json:"contact"`
	MedianIfContact PyMedian `json:"medianIfContact"`
	Adopted         int      `json:"adopted"`
	Late            int      `json:"late"`
}

type DiscoveryReport struct {
	Cases                int           `json:"cases"`
	Metrics              orderedObject `json:"metrics"`
	AdoptionLearnedMinus orderedObject `json:"adoptionLearnedMinus"`
}

func RunScore(root string, longer bool) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(root, "audit.json"))
	if err != nil {
		return nil, err
	}
	var data auditFile
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	if len(data.Networks) != 256 {
		return nil, fmt.Errorf("expected 256 networks, got %d", len(data.Networks))
	}
	for i, net := range data.Networks {
		if len(net) != 20 {
			return nil, fmt.Errorf("network %d: expected 20 slots, got %d", i, len(net))
		}
	}
	traceBytes, err := os.ReadFile(filepath.Join(root, "trace.txt"))
	if err != nil {
		return nil, err
	}
	if data.Trace != strings.TrimSpace(string(traceBytes)) {
		return nil, fmt.Errorf("trace.txt mismatch")
	}
	targetPolicy := "learned"
	seed := "memoria-interest-pairs-v1"
	if longer {
		targetPolicy = "lifelong"
		seed = "memoria-long-interest-pairs-v1"
	}
	if len(data.Methods) == 0 || data.Methods[len(data.Methods)-1] != targetPolicy {
		return nil, fmt.Errorf("expected last method %s", targetPolicy)
	}
	samples := bootstrapSamples(seed, 10000)

	interval := func(delta, counts [256]int) [3]PyFloat {
		draws := make([]float64, len(samples))
		for sIdx, s := range samples {
			var dSum, cSum int
			for j := 0; j < 256; j++ {
				idx := s[j]
				dSum += delta[idx]
				cSum += counts[idx]
			}
			draws[sIdx] = 100.0 * float64(dSum) / float64(cSum)
		}
		sort.Float64s(draws)
		var totalDelta, totalCount int
		for i := 0; i < 256; i++ {
			totalDelta += delta[i]
			totalCount += counts[i]
		}
		return [3]PyFloat{
			pyRound(100.0*float64(totalDelta)/float64(totalCount), 6),
			pyRound(draws[249], 6),
			pyRound(draws[9749], 6),
		}
	}

	accuracy := func(group []string) (AccuracyReport, [3]PyFloat) {
		metricsObj := make(orderedObject, 0, len(data.Methods))
		hits := make(map[string][256]int, len(data.Methods))
		for j, m := range data.Methods {
			ids := make([]int, len(group))
			for idx, w := range group {
				ids[idx] = 5*slices.Index(data.Worlds, w) + j
			}
			var mm AccuracyMetric
			var netHits [256]int
			for netIdx, net := range data.Networks {
				nh := 0
				for _, id := range ids {
					r := net[id]
					nh += r.Hits
					mm.Hits += r.Hits
					mm.Probes += r.Probes
					mm.Tries += r.Tries
					mm.Visits += r.Visits
				}
				netHits[netIdx] = nh
			}
			hits[m] = netHits
			metricsObj = append(metricsObj, kv{Key: m, Val: mm})
		}
		var counts [256]int
		for i := 0; i < 256; i++ {
			counts[i] = 80000 * len(group)
		}
		paired := make(orderedObject, 0, len(data.Methods)-1)
		var alarmDiff [3]PyFloat
		for _, b := range data.Methods[:len(data.Methods)-1] {
			var diff [256]int
			for i := 0; i < 256; i++ {
				diff[i] = hits[targetPolicy][i] - hits[b][i]
			}
			iv := interval(diff, counts)
			if b == "alarm" {
				alarmDiff = iv
			}
			paired = append(paired, kv{Key: b, Val: iv})
		}
		return AccuracyReport{
			Rounds:       10000 * len(group) * 256,
			Metrics:      metricsObj,
			LearnedMinus: paired,
		}, alarmDiff
	}

	discovery := func(discarded bool) (DiscoveryReport, [3]PyFloat, error) {
		var sizes [256]int
		totalCases := 0
		refFlags := make([][]int, 256)
		for netIdx, net := range data.Networks {
			promos := net[15].Promotions
			flags := make([]int, len(promos))
			cnt := 0
			for i, r := range promos {
				flags[i] = r[0]
				inc, err := policy.IncludePromotion(discarded, r[0] != 0)
				if err != nil {
					return DiscoveryReport{}, [3]PyFloat{}, err
				}
				if inc {
					cnt++
				}
			}
			refFlags[netIdx] = flags
			sizes[netIdx] = cnt
			totalCases += cnt
		}

		metricsObj := make(orderedObject, 0, len(data.Methods))
		byNet := make(map[string][256]int, len(data.Methods))
		for j, m := range data.Methods {
			var lags []int
			var netAdopted [256]int
			var totalAdopted, totalLate, flatCount int
			for netIdx, net := range data.Networks {
				promos := net[15+j].Promotions
				if len(promos) != len(refFlags[netIdx]) {
					return DiscoveryReport{}, [3]PyFloat{}, fmt.Errorf("promotion count mismatch for %s net %d", m, netIdx)
				}
				adopted := 0
				for i, r := range promos {
					if r[0] != refFlags[netIdx][i] {
						return DiscoveryReport{}, [3]PyFloat{}, fmt.Errorf("discarded flag mismatch for %s net %d", m, netIdx)
					}
					inc, err := policy.IncludePromotion(discarded, r[0] != 0)
					if err != nil {
						return DiscoveryReport{}, [3]PyFloat{}, err
					}
					if !inc {
						continue
					}
					flatCount++
					if r[1] >= 0 {
						lags = append(lags, r[1])
					}
					adopted += r[2]
					totalLate += r[3]
				}
				netAdopted[netIdx] = adopted
				totalAdopted += adopted
			}
			if flatCount != totalCases {
				return DiscoveryReport{}, [3]PyFloat{}, fmt.Errorf("flat count %d != %d", flatCount, totalCases)
			}
			byNet[m] = netAdopted
			metricsObj = append(metricsObj, kv{Key: m, Val: DiscoveryMetric{
				Contact:         len(lags),
				MedianIfContact: computePyMedian(lags),
				Adopted:         totalAdopted,
				Late:            totalLate,
			}})
		}

		paired := make(orderedObject, 0, len(data.Methods)-1)
		var alarmDiff [3]PyFloat
		for _, b := range data.Methods[:len(data.Methods)-1] {
			var diff [256]int
			for i := 0; i < 256; i++ {
				diff[i] = byNet[targetPolicy][i] - byNet[b][i]
			}
			iv := interval(diff, sizes)
			if b == "alarm" {
				alarmDiff = iv
			}
			paired = append(paired, kv{Key: b, Val: iv})
		}
		return DiscoveryReport{
			Cases:                totalCases,
			Metrics:              metricsObj,
			AdoptionLearnedMinus: paired,
		}, alarmDiff, nil
	}

	disc, discAlarm, err := discovery(true)
	if err != nil {
		return nil, err
	}
	allProm, _, err := discovery(false)
	if err != nil {
		return nil, err
	}
	changing, accAlarm := accuracy(data.Worlds[1:])
	bothGoals, err := policy.BothGoalsMet(discAlarm[0] > 0, discAlarm[1] >= 0, accAlarm[0] > 0, accAlarm[1] >= 0)
	if err != nil {
		return nil, err
	}

	report := make(orderedObject, 0, 5+len(data.Worlds))
	report = append(report,
		kv{Key: "trace", Val: data.Trace},
		kv{Key: "discarded", Val: disc},
		kv{Key: "allPromotions", Val: allProm},
		kv{Key: "changing", Val: changing},
	)
	for _, w := range data.Worlds {
		acc, _ := accuracy([]string{w})
		report = append(report, kv{Key: w, Val: acc})
	}
	report = append(report, kv{Key: "bothGoals", Val: bothGoals})

	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(filepath.Join(root, "score.json"), encoded, 0o644); err != nil {
		return nil, err
	}
	fmt.Println("Paired whole-network bootstrap (256 networks, 10000 resamples). Learned minus alarm in points.")
	fmt.Println("Discarded-source adoption", discAlarm, "changing accuracy", accAlarm, "both goals", bothGoals)
	return encoded, nil
}
