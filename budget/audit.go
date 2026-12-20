package budget

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha3"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/budget/internal/policy"
)

var (
	Worlds  = []string{"stable", "silent", "abrupt", "gradual"}
	Methods = []string{"cycle", "random", "decline", "qwen", "risk", "valueFlat", "value"}
)

const ExpectedCuriosityPolicySHA = "3db4e6ecd618fdccb71b6371ed308200c2baf220a16c9bb0edb58b0f4b0ed588"

type Arm struct {
	K      int
	Method string
}

func (a Arm) Name() string {
	return fmt.Sprintf("%d-%s", a.K, a.Method)
}

func AllArms() []Arm {
	out := make([]Arm, 0, 1+2*len(Methods))
	out = append(out, Arm{K: 0, Method: "none"})
	for _, k := range []int{1, 2} {
		for _, m := range Methods {
			out = append(out, Arm{K: k, Method: m})
		}
	}
	return out
}

type Cell [2][3]int

type Env struct {
	Onset    int
	Pair     [2]int
	Roles    [8][4]int
	Schedule [96][2]int
	Draws    [5120]uint32
}

func Environment(split string, i int) Env {
	h := sha3.NewSHAKE256()
	fmt.Fprintf(h, "memoria-budget-%s-v1/%d", split, i)
	raw := make([]byte, 24576)
	_, _ = h.Read(raw)

	pos := 0
	draw := func(n int) int {
		limit := (256 / n) * n
		for {
			x := int(raw[pos])
			pos++
			if x < limit {
				return x % n
			}
		}
	}
	perm := func(n int) []int {
		left := make([]int, n)
		for idx := 0; idx < n; idx++ {
			left[idx] = idx
		}
		out := make([]int, n)
		for size := n; size > 0; size-- {
			idx := draw(size)
			out[n-size] = left[idx]
			left = append(left[:idx], left[idx+1:]...)
		}
		return out
	}

	var env Env
	env.Onset = 80 + draw(24)
	p := perm(8)
	env.Pair = [2]int{p[0], p[1]}
	for d := 0; d < 8; d++ {
		rp := perm(4)
		for s := 0; s < 4; s++ {
			env.Roles[d][s] = rp[s]
		}
	}
	for t := 0; t < 96; t++ {
		a := draw(8)
		env.Schedule[t] = [2]int{a, (a + 1 + draw(7)) % 8}
	}
	for k := 0; k < 5120; k++ {
		env.Draws[k] = binary.BigEndian.Uint32(raw[4096+k*4 : 4096+k*4+4])
	}
	return env
}

type VoteKey struct {
	A, B, Age int
}

func QwenVotes(curiosityBuildDir, curiosityPolicyLog string) (map[VoteKey]int, error) {
	raw, err := os.ReadFile(filepath.Join(curiosityBuildDir, "policy.in"))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != ExpectedCuriosityPolicySHA {
		return nil, fmt.Errorf("curiosity policy.in sha mismatch")
	}
	keysBytes, err := os.ReadFile(filepath.Join(curiosityBuildDir, "keys.json"))
	if err != nil {
		return nil, err
	}
	var keys map[string]string
	if err := json.Unmarshal(keysBytes, &keys); err != nil {
		return nil, err
	}
	logBytes, err := os.ReadFile(curiosityPolicyLog)
	if err != nil {
		return nil, err
	}
	replies := make(map[string]string)
	for _, line := range bytes.Split(bytes.TrimRight(logBytes, "\r\n"), []byte{'\n'}) {
		var row []json.RawMessage
		if err := json.Unmarshal(line, &row); err != nil || len(row) != 4 {
			return nil, fmt.Errorf("invalid policy.jsonl line")
		}
		var key, reply string
		if err := json.Unmarshal(row[0], &key); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(row[3], &reply); err != nil {
			return nil, err
		}
		if _, exists := replies[key]; exists || (reply != "A" && reply != "B") {
			return nil, fmt.Errorf("duplicate or invalid reply for %s: %q", key, reply)
		}
		replies[key] = reply
	}
	if len(replies) != 540 || len(keys) != 540 {
		return nil, fmt.Errorf("expected 540 replies and keys, got %d/%d", len(replies), len(keys))
	}
	for _, digest := range keys {
		if _, ok := replies[digest]; !ok {
			return nil, fmt.Errorf("missing reply for digest %s", digest)
		}
	}
	result := make(map[VoteKey]int)
	for key, digest := range keys {
		parts := strings.Split(key, "/")
		if len(parts) != 4 {
			return nil, fmt.Errorf("invalid key %s", key)
		}
		a, err := strconv.Atoi(parts[0])
		if err != nil {
			return nil, err
		}
		b, err := strconv.Atoi(parts[1])
		if err != nil {
			return nil, err
		}
		age, err := strconv.Atoi(parts[2])
		if err != nil {
			return nil, err
		}
		rev, err := strconv.Atoi(parts[3])
		if err != nil {
			return nil, err
		}
		want := "B"
		if rev == 1 {
			want = "A"
		}
		vk := VoteKey{A: a, B: b, Age: age}
		if replies[digest] == want {
			result[vk] += 500000
		} else {
			result[vk] += 0
		}
	}
	return result, nil
}

func Estimates(cells [72]Cell) ([72][3]float64, map[string][72]int, error) {
	pool := func(rows []Cell) Cell {
		var out Cell
		for _, row := range rows {
			for a := 0; a < 2; a++ {
				for j := 0; j < 3; j++ {
					out[a][j] += row[a][j]
				}
			}
		}
		return out
	}
	totals := pool(cells[:])
	if totals[0][0] != 7*89*2048 || totals[1][0] != 89*2048 {
		return [72][3]float64{}, nil, fmt.Errorf("unexpected training totals: %d, %d", totals[0][0], totals[1][0])
	}
	mean := func(rows Cell, a, j int) float64 {
		p := float64(totals[a][j]) / float64(totals[a][0])
		return (float64(rows[a][j]) + 64.0*p) / (float64(rows[a][0]) + 64.0)
	}
	score := func(rows Cell) (float64, float64) {
		return 1.0 - mean(rows, 0, 1), mean(rows, 1, 2) - mean(rows, 0, 2)
	}
	constant := 1.0 - float64(totals[0][1])/float64(totals[0][0])

	var est [72][3]float64
	ranks := map[string][72]int{
		"risk":      {},
		"value":     {},
		"valueFlat": {},
		"riskFlat":  {},
	}
	riskArr := [72]int{}
	valueArr := [72]int{}
	valueFlatArr := [72]int{}
	riskFlatArr := [72]int{}

	for i := 0; i < 72; i++ {
		start := i - i%3
		risk, val := score(cells[i])
		flatRisk, flatVal := score(pool(cells[start : start+3]))
		est[i] = [3]float64{constant, flatRisk, risk}
		riskArr[i] = int(math.Floor(risk*1_000_000.0 + 0.5))
		valueArr[i] = int(math.Floor(val*1_000_000.0 + 0.5))
		valueFlatArr[i] = int(math.Floor(flatVal*1_000_000.0 + 0.5))
		riskFlatArr[i] = int(math.Floor(flatRisk*1_000_000.0 + 0.5))
	}
	ranks["risk"] = riskArr
	ranks["value"] = valueArr
	ranks["valueFlat"] = valueFlatArr
	ranks["riskFlat"] = riskFlatArr
	return est, ranks, nil
}

type ReplayResult struct {
	Hits         int
	Focus        int
	Declining    int
	Latencies    []int
	Used         int
	PreFocus     int
	Before       int
	Early        int
}

type ReplayOpts struct {
	Training *[72]Cell
	Ranks    map[string][72]int
	Votes    map[VoteKey]int
	Stable   []byte
	Observed *[72][2]int
	Forecast *[72][3]float64
}

func Replay(log []byte, env Env, world string, k int, method string, opts ReplayOpts) (ReplayResult, error) {
	if len(log) != 1280 {
		return ReplayResult{}, fmt.Errorf("expected 1280-byte log, got %d", len(log))
	}
	var history [8][4]uint8
	var stamps [8][4]int
	last := [8]int{-1, -1, -1, -1, -1, -1, -1, -1}
	var cells [][8]int
	if opts.Training != nil || method == "rise" {
		cells = make([][8]int, 0, 96)
	}
	var res ReplayResult
	contact := false
	var targets [8]int
	for d := 0; d < 8; d++ {
		for s := 0; s < 4; s++ {
			if env.Roles[d][s] == 3 {
				targets[d] = s
				break
			}
		}
	}
	inPair := func(d int) bool { return d == env.Pair[0] || d == env.Pair[1] }

	type prioItem struct {
		negScore int
		last     int
		d        int
	}

	for t := 0; t < 160; t++ {
		offset := t * 8
		row := log[offset : offset+8]
		for _, b := range row {
			if b >= 16 {
				return ReplayResult{}, fmt.Errorf("t=%d: invalid log byte %d", t, b)
			}
		}
		var chosen [8]int
		var selectedMask [8]bool
		var group [8]int

		if t < 64 {
			for d := 0; d < 8; d++ {
				chosen[d] = t % 4
			}
		} else {
			var leaders, challengers [8]int
			var priority [8]prioItem
			for d := 0; d < 8; d++ {
				var wins [4]int
				for s := 0; s < 4; s++ {
					wins[s] = bits.OnesCount8(history[d][s])
				}
				a := 0
				for s := 1; s < 4; s++ {
					if wins[s] > wins[a] {
						a = s
					}
				}
				b := -1
				for s := 0; s < 4; s++ {
					if s == a {
						continue
					}
					if b < 0 || stamps[d][s] < stamps[d][b] {
						b = s
					}
				}
				leaders[d] = a
				challengers[d] = b
				w, v, age := wins[a], wins[b], t-stamps[d][b]
				recent := bits.OnesCount8(history[d][a] & 15)
				decline := w - 2*recent

				strength, err := policy.StrengthBucket(uint64(w))
				if err != nil {
					return ReplayResult{}, err
				}
				gap, err := policy.GapBucket(uint64(w - v))
				if err != nil {
					return ReplayResult{}, err
				}
				oldAge, err := policy.OldAge(uint64(age))
				if err != nil {
					return ReplayResult{}, err
				}
				trend, err := policy.TrendBucket(uint64(w), uint64(2*recent))
				if err != nil {
					return ReplayResult{}, err
				}
				ageBit := 0
				if oldAge {
					ageBit = 1
				}
				cell := int(strength)*18 + int(gap)*6 + 3*ageBit + int(trend)
				group[d] = cell

				sc := 0
				if t%4 != 0 {
					switch method {
					case "decline":
						sc = decline
					case "qwen":
						bucket, err := policy.QwenAgeBucket(uint64(age))
						if err != nil {
							return ReplayResult{}, err
						}
						sc = opts.Votes[VoteKey{A: w, B: v, Age: int(bucket)}]
					case "rise":
						prior := 0.0
						if len(cells) >= 4 {
							prior = opts.Forecast[cells[len(cells)-4][d]][2]
						}
						sc = int(math.Floor(1_000_000.0*(opts.Forecast[cell][2]-prior) + 0.5))
					case "optional":
						sc = opts.Ranks["value"][cell]
					default:
						if opts.Ranks != nil {
							if r, ok := opts.Ranks[method]; ok {
								sc = r[cell]
							}
						}
					}
				}
				priority[d] = prioItem{negScore: -sc, last: last[d], d: d}
			}
			if opts.Training != nil || method == "rise" {
				cells = append(cells, group)
			}

			var selected []int
			if method == "random" {
				selected = env.Schedule[t-64][:k]
			} else {
				sortedPrio := priority
				sort.Slice(sortedPrio[:], func(i, j int) bool {
					if sortedPrio[i].negScore != sortedPrio[j].negScore {
						return sortedPrio[i].negScore < sortedPrio[j].negScore
					}
					if sortedPrio[i].last != sortedPrio[j].last {
						return sortedPrio[i].last < sortedPrio[j].last
					}
					return sortedPrio[i].d < sortedPrio[j].d
				})
				selected = make([]int, k)
				for idx := 0; idx < k; idx++ {
					selected[idx] = sortedPrio[idx].d
				}
			}
			minNeg := priority[0].negScore
			for idx := 1; idx < 8; idx++ {
				if priority[idx].negScore < minNeg {
					minNeg = priority[idx].negScore
				}
			}
			skipOpt, err := policy.SkipOptionalProbe(t%4 == 0, method == "optional" || method == "sparse", minNeg < 0)
			if err != nil {
				return ReplayResult{}, err
			}
			if skipOpt {
				selected = nil
			} else {
				if len(selected) != k {
					return ReplayResult{}, fmt.Errorf("t=%d: selected len %d != %d", t, len(selected), k)
				}
			}
			for _, d := range selected {
				if selectedMask[d] {
					return ReplayResult{}, fmt.Errorf("t=%d: duplicate selected topic %d", t, d)
				}
				selectedMask[d] = true
			}
			res.Used += len(selected)
			for _, d := range selected {
				last[d] = t
				if env.Onset-16 <= t && t < env.Onset {
					res.Before++
					if inPair(d) {
						res.PreFocus++
					}
				}
				if env.Onset <= t && t < env.Onset+16 {
					res.Early++
					if inPair(d) {
						res.Focus++
					}
				}
				if group[d]%3 == 0 {
					res.Declining++
				}
			}
			for d := 0; d < 8; d++ {
				if selectedMask[d] {
					chosen[d] = challengers[d]
				} else {
					chosen[d] = leaders[d]
				}
			}
		}

		// Confirm the entire sealed batch before inspecting any current reward.
		for d, b := range row {
			probeBit := 0
			if selectedMask[d] {
				probeBit = 1
			}
			if int(b&3) != chosen[d] || int(b>>3) != probeBit {
				return ReplayResult{}, fmt.Errorf("t=%d d=%d: action/probe mismatch byte=%d chosen=%d probe=%d", t, d, b, chosen[d], probeBit)
			}
		}
		if opts.Stable != nil && !contact {
			ref := opts.Stable[offset : offset+8]
			for d := 0; d < 8; d++ {
				if (row[d] & 11) != (ref[d] & 11) {
					return ReplayResult{}, fmt.Errorf("t=%d d=%d: silent prefix action mismatch", t, d)
				}
			}
			if t >= env.Onset {
				for _, d := range env.Pair {
					if chosen[d] == targets[d] {
						contact = true
						break
					}
				}
			}
			if !contact && !bytes.Equal(row, ref) {
				return ReplayResult{}, fmt.Errorf("t=%d: silent prefix grade mismatch before contact", t)
			}
		}

		for d := 0; d < 8; d++ {
			s := chosen[d]
			role := env.Roles[d][s]
			baseU64, err := policy.BaseProbability(uint64(role))
			if err != nil {
				return ReplayResult{}, err
			}
			base := int(baseU64)
			change := 0
			if t >= env.Onset && inPair(d) && world != "stable" {
				delta := 0
				if role == 3 {
					delta = 94 - 38
				} else if role == 0 && world != "silent" {
					delta = 40 - 78
				}
				step := 16
				if world == "gradual" && t-env.Onset+1 < 16 {
					step = t - env.Onset + 1
				}
				change = delta * step
			}
			drawVal := uint64(env.Draws[offset*4+d*4+s])
			thresh := uint64(16*base+change) << 32
			hit := 0
			if drawVal*1600 < thresh {
				hit = 1
			}
			if int((row[d]>>2)&1) != hit {
				return ReplayResult{}, fmt.Errorf("t=%d d=%d: hit mismatch", t, d)
			}
			history[d][s] = uint8((int(history[d][s])*2 + hit) % 256)
			stamps[d][s] = t
			if t >= 64 {
				res.Hits += hit
				if opts.Observed != nil && !selectedMask[d] {
					opts.Observed[group[d]][1-hit]++
				}
			}
		}
	}

	if opts.Training != nil {
		for d := 0; d < 8; d++ {
			var outcomes [96]int
			for t := 0; t < 96; t++ {
				outcomes[t] = int((log[512+8*t+d] >> 2) & 1)
			}
			for t := 0; t < 89; t++ {
				a := int(log[512+8*t+d] >> 3)
				dest := &opts.Training[cells[t][d]][a]
				dest[0]++
				dest[1] += outcomes[t]
				sum8 := 0
				for u := t; u < t+8; u++ {
					sum8 += outcomes[u]
				}
				dest[2] += sum8
			}
		}
		return ReplayResult{}, nil
	}

	for _, d := range env.Pair {
		var visits [56]int
		for idx := 0; idx < 56; idx++ {
			if int(log[8*(env.Onset+idx)+d]&3) == targets[d] {
				visits[idx] = 1
			}
		}
		for t := 8; t <= 56; t++ {
			sum := 0
			for u := t - 8; u < t; u++ {
				sum += visits[u]
			}
			if sum >= 5 {
				res.Latencies = append(res.Latencies, t)
				break
			}
		}
	}
	return res, nil
}

type ModelJSON struct {
	Kind  string   `json:"kind"`
	Cells [72]Cell `json:"cells"`
}

func AuditTraining(root string) ([72]Cell, error) {
	var trained [72]Cell
	data, err := os.ReadFile(filepath.Join(root, "train.bin"))
	if err != nil {
		return trained, err
	}
	if len(data) != 2048*1280 {
		return trained, fmt.Errorf("train.bin size %d != %d", len(data), 2048*1280)
	}
	for i := 0; i < 2048; i++ {
		env := Environment("learn", i)
		if _, err := Replay(data[i*1280:(i+1)*1280], env, Worlds[i%4], 1, "random", ReplayOpts{Training: &trained}); err != nil {
			return trained, fmt.Errorf("train[%d]: %w", i, err)
		}
	}
	modelBytes, err := os.ReadFile(filepath.Join(root, "model.json"))
	if err != nil {
		return trained, err
	}
	var model ModelJSON
	if err := json.Unmarshal(modelBytes, &model); err != nil {
		return trained, err
	}
	if model.Kind != "memoria-budget-v1" || model.Cells != trained {
		return trained, fmt.Errorf("model.json does not match replayed training bank")
	}
	fmt.Println("All 1,458,176 complete training windows match the bank.")
	return trained, nil
}

func AuditTest(root, curiosityBuildDir, curiosityPolicyLog string, trained [72]Cell) (map[string]map[string][]ReplayResult, [72][3]float64, [72][2]int, error) {
	predictions, ranks, err := Estimates(trained)
	if err != nil {
		return nil, predictions, [72][2]int{}, err
	}
	votes, err := QwenVotes(curiosityBuildDir, curiosityPolicyLog)
	if err != nil {
		return nil, predictions, [72][2]int{}, err
	}
	var observed [72][2]int
	arms := AllArms()
	records := make(map[string]map[string][]ReplayResult, len(Worlds))
	for _, w := range Worlds {
		records[w] = make(map[string][]ReplayResult, len(arms))
		for _, arm := range arms {
			records[w][arm.Name()] = make([]ReplayResult, 0, 256)
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "eval.bin"))
	if err != nil {
		return nil, predictions, observed, err
	}
	expectedSize := 256 * len(Worlds) * len(arms) * 1280
	if len(data) != expectedSize {
		return nil, predictions, observed, fmt.Errorf("eval.bin size %d != %d", len(data), expectedSize)
	}
	pos := 0
	for i := 0; i < 256; i++ {
		env := Environment("eval", i)
		refs := make(map[string][]byte, len(arms))
		for _, world := range Worlds {
			for _, arm := range arms {
				name := arm.Name()
				log := data[pos : pos+1280]
				pos += 1280
				if world == "stable" {
					refs[name] = log
				}
				opts := ReplayOpts{
					Votes: votes,
					Ranks: ranks,
				}
				if world == "silent" {
					opts.Stable = refs[name]
				}
				if name == "1-random" {
					opts.Observed = &observed
				}
				res, err := Replay(log, env, world, arm.K, arm.Method, opts)
				if err != nil {
					return nil, predictions, observed, fmt.Errorf("eval[%d][%s][%s]: %w", i, world, name, err)
				}
				records[world][name] = append(records[world][name], res)
			}
		}
	}
	obsSum := 0
	for i := 0; i < 72; i++ {
		obsSum += observed[i][0] + observed[i][1]
	}
	if obsSum != 256*4*96*7 {
		return nil, predictions, observed, fmt.Errorf("observed sum %d != %d", obsSum, 256*4*96*7)
	}
	fmt.Println("All 15,360 held-out histories, budgets and silent prefixes match.")
	return records, predictions, observed, nil
}
