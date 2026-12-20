package targeting

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/targeting/internal/policy"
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

type methodResult struct {
	Hits   int      `json:"hits"`
	Probes int      `json:"probes"`
	Cases  [][3]int `json:"cases"`
}

type rankingTotals struct {
	Starts          int     `json:"starts"`
	Available       int     `json:"available"`
	UnseenAvailable int     `json:"unseenAvailable"`
	Picks           int     `json:"picks"`
	Oldest          int     `json:"oldest"`
	Uniform         float64 `json:"uniform"`
	UnseenPicks     int     `json:"unseenPicks"`
	UnseenOldest    int     `json:"unseenOldest"`
	UnseenUniform   float64 `json:"unseenUniform"`
}

type auditNetwork struct {
	Seed    int                     `json:"seed"`
	Trace   string                  `json:"trace"`
	Ranking rankingTotals           `json:"ranking"`
	Silent  map[string]methodResult `json:"silent"`
	Abrupt  map[string]methodResult `json:"abrupt"`
	Gradual map[string]methodResult `json:"gradual"`
	Stable  map[string]methodResult `json:"stable"`
}

func (n auditNetwork) World(w string) map[string]methodResult {
	switch w {
	case "silent":
		return n.Silent
	case "abrupt":
		return n.Abrupt
	case "gradual":
		return n.Gradual
	case "stable":
		return n.Stable
	default:
		return nil
	}
}

type auditPanel struct {
	Trace    string          `json:"trace"`
	Spec     json.RawMessage `json:"spec"`
	Methods  []string        `json:"methods"`
	Worlds   []string        `json:"worlds"`
	Networks []auditNetwork  `json:"networks"`
}

type transferNetwork struct {
	Seed     int          `json:"seed"`
	Trace    string       `json:"trace"`
	Alarm    methodResult `json:"alarm"`
	Lifelong methodResult `json:"lifelong"`
	Targeted methodResult `json:"targeted"`
}

func (t transferNetwork) Method(m string) methodResult {
	switch m {
	case "alarm":
		return t.Alarm
	case "lifelong":
		return t.Lifelong
	case "targeted":
		return t.Targeted
	default:
		return methodResult{}
	}
}

type AccuracyMetric struct {
	Hits   int `json:"hits"`
	Probes int `json:"probes"`
}

type AccuracyReport struct {
	Rounds  int           `json:"rounds"`
	Metrics orderedObject `json:"metrics"`
	Change  [3]PyFloat    `json:"change"`
}

type DiscoveryMetric struct {
	Contacts      int     `json:"contacts"`
	Adopted       [3]int  `json:"adopted"`
	ContactDelay  PyFloat `json:"contactDelay"`
	AdoptionDelay PyFloat `json:"adoptionDelay"`
}

type DiscoveryChanges struct {
	Adoption      [3]PyFloat `json:"adoption"`
	ContactDelay  [3]PyFloat `json:"contactDelay"`
	AdoptionDelay [3]PyFloat `json:"adoptionDelay"`
}

type DiscoveryReport struct {
	Cases   int              `json:"cases"`
	Metrics orderedObject    `json:"metrics"`
	Rescued int              `json:"rescued"`
	Lost    int              `json:"lost"`
	Change  DiscoveryChanges `json:"change"`
}

type RankingReport struct {
	Starts                     int        `json:"starts"`
	Available                  int        `json:"available"`
	UnseenAvailable            int        `json:"unseenAvailable"`
	Picks                      int        `json:"picks"`
	Oldest                     int        `json:"oldest"`
	Uniform                    PyFloat    `json:"uniform"`
	UnseenPicks                int        `json:"unseenPicks"`
	UnseenOldest               int        `json:"unseenOldest"`
	UnseenUniform              PyFloat    `json:"unseenUniform"`
	PicksVsUniform             [3]PyFloat `json:"picksVsUniform"`
	PicksVsOldest              [3]PyFloat `json:"picksVsOldest"`
	UnseenPicksVsUnseenUniform [3]PyFloat `json:"unseenPicksVsUnseenUniform"`
}

type TransferReport struct {
	Trace      string          `json:"trace"`
	FirstTrace string          `json:"firstTrace"`
	Discarded  DiscoveryReport `json:"discarded"`
	Accuracy   AccuracyReport  `json:"accuracy"`
}

func digestTraces(traces []string) string {
	var sb strings.Builder
	for _, t := range traces {
		sb.WriteString(t)
	}
	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

func RunScore(root string) ([]byte, error) {
	panelBytes, err := os.ReadFile(filepath.Join(root, "audit.json"))
	if err != nil {
		return nil, err
	}
	var panel auditPanel
	if err := json.Unmarshal(panelBytes, &panel); err != nil {
		return nil, err
	}
	transferBytes, err := os.ReadFile(filepath.Join(root, "transfer.json"))
	if err != nil {
		return nil, err
	}
	var transfer []transferNetwork
	if err := json.Unmarshal(transferBytes, &transfer); err != nil {
		return nil, err
	}
	if len(panel.Networks) != 256 || len(transfer) != 256 {
		return nil, fmt.Errorf("expected 256 networks and 256 transfer networks")
	}
	netTraces := make([]string, 256)
	trTraces := make([]string, 256)
	for i := 0; i < 256; i++ {
		if panel.Networks[i].Seed != 60000+i {
			return nil, fmt.Errorf("network[%d] seed %d != %d", i, panel.Networks[i].Seed, 60000+i)
		}
		if transfer[i].Seed != 70000+i {
			return nil, fmt.Errorf("transfer[%d] seed %d != %d", i, transfer[i].Seed, 70000+i)
		}
		netTraces[i] = panel.Networks[i].Trace
		trTraces[i] = transfer[i].Trace
	}
	if panel.Trace != digestTraces(netTraces) {
		return nil, fmt.Errorf("panel trace mismatch")
	}

	samples := bootstrapSamples("memoria-targeting-paired-v1", 10000)
	denomCache := make(map[[256]int][]int)

	intervalFloat := func(delta [256]float64, counts [256]int, scale float64) [3]PyFloat {
		denoms, ok := denomCache[counts]
		if !ok {
			denoms = make([]int, len(samples))
			for sIdx, s := range samples {
				cSum := 0
				for j := 0; j < 256; j++ {
					cSum += counts[s[j]]
				}
				denoms[sIdx] = cSum
			}
			denomCache[counts] = denoms
		}
		draws := make([]float64, len(samples))
		for sIdx, s := range samples {
			dSum := 0.0
			for j := 0; j < 256; j++ {
				dSum += delta[s[j]]
			}
			draws[sIdx] = scale * dSum / float64(denoms[sIdx])
		}
		sort.Float64s(draws)
		totalDelta := 0.0
		totalCount := 0
		for i := 0; i < 256; i++ {
			totalDelta += delta[i]
			totalCount += counts[i]
		}
		return [3]PyFloat{
			pyRound(scale*totalDelta/float64(totalCount), 6),
			pyRound(draws[249], 6),
			pyRound(draws[9749], 6),
		}
	}

	intervalInt := func(delta, counts [256]int, scale float64) [3]PyFloat {
		var fDelta [256]float64
		for i := 0; i < 256; i++ {
			fDelta[i] = float64(delta[i])
		}
		return intervalFloat(fDelta, counts, scale)
	}

	accuracy := func(worldMaps []map[string]map[string]methodResult, group, names []string) AccuracyReport {
		metricsObj := make(orderedObject, 0, len(names))
		hits := make(map[string][256]int, len(names))
		for _, m := range names {
			var mh [256]int
			totalHits, totalProbes := 0, 0
			for i, r := range worldMaps {
				nh := 0
				for _, w := range group {
					mr := r[w][m]
					nh += mr.Hits
					totalProbes += mr.Probes
				}
				mh[i] = nh
				totalHits += nh
			}
			hits[m] = mh
			metricsObj = append(metricsObj, kv{Key: m, Val: AccuracyMetric{
				Hits:   totalHits,
				Probes: totalProbes,
			}})
		}
		var diff, counts [256]int
		for i := 0; i < 256; i++ {
			diff[i] = hits["targeted"][i] - hits["lifelong"][i]
			counts[i] = 80000 * len(group)
		}
		return AccuracyReport{
			Rounds:  10000 * len(group) * 256,
			Metrics: metricsObj,
			Change:  intervalInt(diff, counts, 100.0),
		}
	}

	discovery := func(rows []map[string]methodResult, discarded bool, names []string) (DiscoveryReport, error) {
		type caseMap map[string][2]int
		pairs := make([][]caseMap, 256)
		var counts [256]int
		var flat []caseMap

		for netIdx, net := range rows {
			refLen := len(net[names[0]].Cases)
			for _, m := range names[1:] {
				if len(net[m].Cases) != refLen {
					return DiscoveryReport{}, fmt.Errorf("net %d: mismatched cases len for %s", netIdx, m)
				}
			}
			var records []caseMap
			for cIdx := 0; cIdx < refLen; cIdx++ {
				dropped := net[names[0]].Cases[cIdx][0]
				for _, m := range names {
					c := net[m].Cases[cIdx]
					if c[0] != dropped {
						return DiscoveryReport{}, fmt.Errorf("net %d case %d: dropped flag mismatch", netIdx, cIdx)
					}
					if c[1] < 0 || c[1] > c[2] || c[2] > 128 {
						return DiscoveryReport{}, fmt.Errorf("net %d case %d: invalid delays %v", netIdx, cIdx, c)
					}
				}
				inc, err := policy.IncludeCase(discarded, dropped != 0)
				if err != nil {
					return DiscoveryReport{}, err
				}
				if inc {
					rec := make(caseMap, len(names))
					for _, m := range names {
						c := net[m].Cases[cIdx]
						rec[m] = [2]int{c[1], c[2]}
					}
					records = append(records, rec)
				}
			}
			pairs[netIdx] = records
			counts[netIdx] = len(records)
			flat = append(flat, records...)
		}

		metricsObj := make(orderedObject, 0, len(names))
		adoptedByMethod := make(map[string]int, len(names))
		horizons := [3]uint64{32, 64, 128}
		for _, m := range names {
			var contacts, sumFirst, sumAdopt int
			var adopted [3]int
			for _, x := range flat {
				r := x[m]
				cOk, err := policy.AdoptedWithin(uint64(r[0]), 128)
				if err != nil {
					return DiscoveryReport{}, err
				}
				if cOk {
					contacts++
				}
				for hi, h := range horizons {
					aOk, err := policy.AdoptedWithin(uint64(r[1]), h)
					if err != nil {
						return DiscoveryReport{}, err
					}
					if aOk {
						adopted[hi]++
					}
				}
				sumFirst += r[0]
				sumAdopt += r[1]
			}
			adoptedByMethod[m] = adopted[2]
			metricsObj = append(metricsObj, kv{Key: m, Val: DiscoveryMetric{
				Contacts:      contacts,
				Adopted:       adopted,
				ContactDelay:  pyRound(float64(sumFirst)/float64(len(flat)), 6),
				AdoptionDelay: pyRound(float64(sumAdopt)/float64(len(flat)), 6),
			}})
		}

		var adoptDiff, contactDiff, adoptDelayDiff [256]int
		for i, g := range pairs {
			var ad, cd, dd int
			for _, x := range g {
				t, l := x["targeted"], x["lifelong"]
				tA, _ := policy.AdoptedWithin(uint64(t[1]), 128)
				lA, _ := policy.AdoptedWithin(uint64(l[1]), 128)
				if tA {
					ad++
				}
				if lA {
					ad--
				}
				cd += t[0] - l[0]
				dd += t[1] - l[1]
			}
			adoptDiff[i] = ad
			contactDiff[i] = cd
			adoptDelayDiff[i] = dd
		}

		rescued, lost := 0, 0
		for _, x := range flat {
			t, l := x["targeted"], x["lifelong"]
			r, err := policy.IsRescued(uint64(l[1]), uint64(t[1]))
			if err != nil {
				return DiscoveryReport{}, err
			}
			if r {
				rescued++
			}
			lo, err := policy.IsLost(uint64(l[1]), uint64(t[1]))
			if err != nil {
				return DiscoveryReport{}, err
			}
			if lo {
				lost++
			}
		}
		if rescued-lost != adoptedByMethod["targeted"]-adoptedByMethod["lifelong"] {
			return DiscoveryReport{}, fmt.Errorf("rescued-lost identity failed")
		}
		return DiscoveryReport{
			Cases:   len(flat),
			Metrics: metricsObj,
			Rescued: rescued,
			Lost:    lost,
			Change: DiscoveryChanges{
				Adoption:      intervalInt(adoptDiff, counts, 100.0),
				ContactDelay:  intervalInt(contactDiff, counts, 1.0),
				AdoptionDelay: intervalInt(adoptDelayDiff, counts, 1.0),
			},
		}, nil
	}

	buildRanking := func() RankingReport {
		var starts, available, unseenAvailable, picks, oldest, unseenPicks, unseenOldest int
		var uniform, unseenUniform float64
		var startsArr [256]int
		var pVsU, pVsO, upVsUU [256]float64
		for i, n := range panel.Networks {
			r := n.Ranking
			starts += r.Starts
			available += r.Available
			unseenAvailable += r.UnseenAvailable
			picks += r.Picks
			oldest += r.Oldest
			uniform += r.Uniform
			unseenPicks += r.UnseenPicks
			unseenOldest += r.UnseenOldest
			unseenUniform += r.UnseenUniform
			startsArr[i] = r.Starts
			pVsU[i] = float64(r.Picks) - r.Uniform
			pVsO[i] = float64(r.Picks - r.Oldest)
			upVsUU[i] = float64(r.UnseenPicks) - r.UnseenUniform
		}
		return RankingReport{
			Starts:                     starts,
			Available:                  available,
			UnseenAvailable:            unseenAvailable,
			Picks:                      picks,
			Oldest:                     oldest,
			Uniform:                    pyRound(uniform, 6),
			UnseenPicks:                unseenPicks,
			UnseenOldest:               unseenOldest,
			UnseenUniform:              pyRound(unseenUniform, 6),
			PicksVsUniform:             intervalFloat(pVsU, startsArr, 100.0),
			PicksVsOldest:              intervalFloat(pVsO, startsArr, 100.0),
			UnseenPicksVsUnseenUniform: intervalFloat(upVsUU, startsArr, 100.0),
		}
	}

	silentRows := make([]map[string]methodResult, 256)
	netWorldMaps := make([]map[string]map[string]methodResult, 256)
	for i, n := range panel.Networks {
		silentRows[i] = n.Silent
		netWorldMaps[i] = map[string]map[string]methodResult{
			"silent":  n.Silent,
			"abrupt":  n.Abrupt,
			"gradual": n.Gradual,
			"stable":  n.Stable,
		}
	}
	control := []string{"alarm", "lifelong", "targeted"}
	trRows := make([]map[string]methodResult, 256)
	trWorldMaps := make([]map[string]map[string]methodResult, 256)
	for i, t := range transfer {
		m := map[string]methodResult{
			"alarm":    t.Alarm,
			"lifelong": t.Lifelong,
			"targeted": t.Targeted,
		}
		trRows[i] = m
		trWorldMaps[i] = map[string]map[string]methodResult{"rotating": m}
	}

	disc, err := discovery(silentRows, true, panel.Methods)
	if err != nil {
		return nil, err
	}
	allProm, err := discovery(silentRows, false, panel.Methods)
	if err != nil {
		return nil, err
	}
	rankRep := buildRanking()
	changing := accuracy(netWorldMaps, panel.Worlds[:3], panel.Methods)
	trDisc, err := discovery(trRows, true, control)
	if err != nil {
		return nil, err
	}
	trAcc := accuracy(trWorldMaps, []string{"rotating"}, control)
	transferRep := TransferReport{
		Trace:      digestTraces(trTraces),
		FirstTrace: transfer[0].Trace,
		Discarded:  trDisc,
		Accuracy:   trAcc,
	}

	passed, err := policy.StudyPassed(
		disc.Change.Adoption[1] > 0,
		disc.Change.ContactDelay[2] < 0,
		changing.Change[1] >= 0,
		rankRep.PicksVsUniform[1] > 0,
	)
	if err != nil {
		return nil, err
	}

	report := make(orderedObject, 0, 9+len(panel.Worlds))
	report = append(report,
		kv{Key: "trace", Val: panel.Trace},
		kv{Key: "firstTrace", Val: panel.Networks[0].Trace},
		kv{Key: "spec", Val: panel.Spec},
		kv{Key: "discarded", Val: disc},
		kv{Key: "allPromotions", Val: allProm},
		kv{Key: "ranking", Val: rankRep},
		kv{Key: "changing", Val: changing},
	)
	for _, w := range panel.Worlds {
		report = append(report, kv{Key: w, Val: accuracy(netWorldMaps, []string{w}, panel.Methods)})
	}
	report = append(report,
		kv{Key: "transfer", Val: transferRep},
		kv{Key: "passed", Val: passed},
	)

	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(filepath.Join(root, "score.json"), encoded, 0o644); err != nil {
		return nil, err
	}
	fmt.Println("Paired bootstrap over 256 networks. Primary criteria passed", passed)
	fmt.Println("Adoption (points), contact delay (ticks), pooled accuracy (points), ranking vs uniform (points)")
	fmt.Println(disc.Change.Adoption, disc.Change.ContactDelay, changing.Change, rankRep.PicksVsUniform)
	return encoded, nil
}
