package curiosity

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/curiosity/internal/policy"
)

const ExpectedPolicySHA = "3db4e6ecd618fdccb71b6371ed308200c2baf220a16c9bb0edb58b0f4b0ed588"

var (
	Branches = []string{"stable", "silent", "replacement"}
	Arms     = []string{"greedy", "revisit8", "trial8", "trial16", "refresh8", "qwen", "noAge"}
)

type Series struct {
	Before      string `json:"before"`
	Stable      string `json:"stable"`
	Silent      string `json:"silent"`
	Replacement string `json:"replacement"`
}

func (s Series) Branch(name string) string {
	switch name {
	case "stable":
		return s.Stable
	case "silent":
		return s.Silent
	case "replacement":
		return s.Replacement
	default:
		return ""
	}
}

type Measured struct {
	Preferred  bool
	First      *int
	Adoption   *int
	Dormant    bool
	End        bool
	Leader     bool
	Picks      int
	Hits       int
	Invalid    int
	Explore    int
	Trajectory []int
}

type LagStats struct {
	Median  *int `json:"median"`
	N       int  `json:"n"`
	Reached int  `json:"reached"`
}

type ArmSummary struct {
	Adoption   LagStats  `json:"adoption"`
	Delta      int       `json:"delta"`
	Dormant    LagStats  `json:"dormant"`
	End        int       `json:"end"`
	Explore    int       `json:"explore"`
	First      LagStats  `json:"first"`
	Hits       int       `json:"hits"`
	Invalid    int       `json:"invalid"`
	Leader     int       `json:"leader"`
	PairedPP   []PyFloat `json:"pairedPP"`
	Preferred  int       `json:"preferred"`
	Trajectory []int     `json:"trajectory"`
}

type Output struct {
	Branches map[string]map[string]ArmSummary `json:"branches"`
	Replies  string                           `json:"replies"`
	Trace    string                           `json:"trace"`
}

func draw(seed string, parts ...string) [32]byte {
	var sb strings.Builder
	sb.WriteString(seed)
	for _, p := range parts {
		sb.WriteByte('/')
		sb.WriteString(p)
	}
	return sha256.Sum256([]byte(sb.String()))
}

func roles(seed string, i int) [4]int {
	r := [4]int{0, 1, 2, 3}
	var keys [4][32]byte
	for s := 0; s < 4; s++ {
		keys[s] = draw(seed, "role", strconv.Itoa(i), "s"+strconv.Itoa(s))
	}
	sort.SliceStable(r[:], func(a, b int) bool {
		return bytes.Compare(keys[r[a]][:], keys[r[b]][:]) < 0
	})
	return r
}

func armKind(arm string) policy.ArmKind {
	switch arm {
	case "greedy":
		return policy.ArmKindGreedy
	case "revisit8":
		return policy.ArmKindRevisit8
	case "trial8":
		return policy.ArmKindTrial8
	case "trial16":
		return policy.ArmKindTrial16
	case "refresh8":
		return policy.ArmKindRefresh8
	case "qwen":
		return policy.ArmKindQwen
	case "noAge":
		return policy.ArmKindNoAge
	default:
		return 0
	}
}

func decodePolicy(arm string, a, b, age, flip int, keys map[string]string, answers map[string]string) (bool, bool, error) {
	group := -1
	if arm != "noAge" {
		g, err := policy.AgeGroup(uint64(age))
		if err != nil {
			return false, false, err
		}
		group = int(g)
	}
	code := fmt.Sprintf("%d/%d/%d/%d", a, b, group, flip)
	key, ok := keys[code]
	if !ok {
		return false, false, fmt.Errorf("missing policy key %s", code)
	}
	letter := answers[key]
	dec, err := policy.DecodeProbe(flip == 1, letter == "A", letter == "B")
	if err != nil {
		return false, false, err
	}
	return dec == policy.ProbeDecisionProbe, dec == policy.ProbeDecisionInvalid, nil
}

func hexNibble(b byte) (int, error) {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0'), nil
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10, nil
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10, nil
	default:
		return 0, fmt.Errorf("invalid hex char %q", b)
	}
}

func sumLast8(xs []int) int {
	start := 0
	if len(xs) > 8 {
		start = len(xs) - 8
	}
	total := 0
	for _, x := range xs[start:] {
		total += x
	}
	return total
}

func auditRun(seed string, repeat bool, i int, series Series, arm, branch string, role [4]int, keys, answers map[string]string) ([]int, int, error) {
	change := 88
	if repeat {
		change += i % 16
	}
	branchStr := series.Branch(branch)
	if len(series.Before) != change || len(branchStr) != 96 {
		return nil, 0, fmt.Errorf("run %d %s %s: len mismatch before=%d branch=%d", i, arm, branch, len(series.Before), len(branchStr))
	}
	var last [4]int
	var evidence [4][]int
	remaining := 0
	previous := 0
	trace := series.Before + branchStr
	leads := make([]int, 0, 96)
	ak := armKind(arm)
	periodU64, err := policy.SchedulePeriod(ak)
	if err != nil {
		return nil, 0, err
	}
	lengthU64, err := policy.ScheduleLength(ak)
	if err != nil {
		return nil, 0, err
	}
	period := int(periodU64)
	length := int(lengthU64)

	roleIdx := [4]int{}
	for idx, s := range role {
		roleIdx[s] = idx
	}

	for t := 0; t < len(trace); t++ {
		invalid := false
		var selected int
		if t < 64 {
			selected = t % 4
		} else {
			var hits [4]int
			for s := 0; s < 4; s++ {
				hits[s] = sumLast8(evidence[s])
			}
			best := 0
			for s := 1; s < 4; s++ {
				if hits[s] > hits[best] {
					best = s
				}
			}
			if t >= change {
				leads = append(leads, best)
			}
			selected = best
			if remaining > 0 {
				selected = previous
				remaining--
			} else if ak != policy.ArmKindGreedy {
				other := -1
				for s := 0; s < 4; s++ {
					if s == best {
						continue
					}
					if other < 0 || last[s] < last[other] {
						other = s
					}
				}
				if period > 0 {
					if t%period == 0 {
						selected = other
						remaining = length - 1
					}
				} else {
					flip := int(draw(seed, "order", strconv.Itoa(i), strconv.Itoa(t))[0] % 2)
					probe, inv, err := decodePolicy(arm, hits[best], hits[other], t-last[other], flip, keys, answers)
					if err != nil {
						return nil, 0, err
					}
					invalid = inv
					if probe {
						selected = other
					} else {
						selected = best
					}
				}
			}
		}

		entry, err := hexNibble(trace[t])
		if err != nil {
			return nil, 0, err
		}
		if entry%4 != selected || ((entry&8) != 0) != invalid {
			return nil, 0, fmt.Errorf("run %d %s %s t=%d: action/invalid mismatch entry=%x selected=%d invalid=%v", i, arm, branch, t, entry, selected, invalid)
		}

		probU64, err := policy.RoleProbability(uint64(roleIdx[selected]), t >= change, branch == "stable", branch == "replacement")
		if err != nil {
			return nil, 0, err
		}
		evHash := draw(seed, "event", strconv.Itoa(i), strconv.Itoa(t), "s"+strconv.Itoa(selected))
		number := uint64(binary.BigEndian.Uint32(evHash[:4]))
		hit := 0
		if 100*number < (uint64(1)<<32)*probU64 {
			hit = 1
		}
		if (entry>>2)%2 != hit {
			return nil, 0, fmt.Errorf("run %d %s %s t=%d: hit mismatch", i, arm, branch, t)
		}
		evidence[selected] = append(evidence[selected], hit)
		last[selected] = t
		previous = selected
		if hit == 0 {
			remaining = 0
		}
	}

	finalBest := 0
	finalHits := sumLast8(evidence[0])
	for s := 1; s < 4; s++ {
		if h := sumLast8(evidence[s]); h > finalHits {
			finalHits = h
			finalBest = s
		}
	}
	return leads, finalBest, nil
}

func measure(series Series, branch string, target int, leads []int, final int) (Measured, error) {
	bStr := series.Branch(branch)
	xs := make([]int, len(bStr))
	picks := make([]bool, len(bStr))
	for i := 0; i < len(bStr); i++ {
		v, err := hexNibble(bStr[i])
		if err != nil {
			return Measured{}, err
		}
		xs[i] = v
		picks[i] = (v % 4) == target
	}
	use := make([]bool, 0, 89)
	for t := 7; t < 96; t++ {
		c := 0
		for k := t - 7; k <= t; k++ {
			if picks[k] {
				c++
			}
		}
		ok, err := policy.AdoptedWindow(uint64(c))
		if err != nil {
			return Measured{}, err
		}
		use = append(use, ok)
	}
	beforeLen := len(series.Before)
	dormant := true
	start := beforeLen - 12
	if start < 0 {
		start = 0
	}
	for i := start; i < beforeLen; i++ {
		v, err := hexNibble(series.Before[i])
		if err != nil {
			return Measured{}, err
		}
		if v%4 == target {
			dormant = false
			break
		}
	}
	prefCount := 0
	for k := 0; k < 8; k++ {
		if picks[len(picks)-8+k] && leads[len(leads)-8+k] == target {
			prefCount++
		}
	}
	preferred, err := policy.AdoptedWindow(uint64(prefCount))
	if err != nil {
		return Measured{}, err
	}

	var first *int
	for t, p := range picks {
		if p {
			v := t
			first = &v
			break
		}
	}
	var adoption *int
	for idx, u := range use {
		if u {
			v := idx + 7
			adoption = &v
			break
		}
	}
	pickSum, hitSum, invalidSum, exploreSum := 0, 0, 0, 0
	for i, x := range xs {
		if picks[i] {
			pickSum++
		}
		if (x & 4) != 0 {
			hitSum++
		}
		invalidSum += x >> 3
		if x%4 != leads[i] {
			exploreSum++
		}
	}
	traj := make([]int, 12)
	for j := 0; j < 96; j += 8 {
		c := 0
		for k := j; k < j+8; k++ {
			if picks[k] {
				c++
			}
		}
		traj[j/8] = c
	}
	return Measured{
		Preferred:  preferred,
		First:      first,
		Adoption:   adoption,
		Dormant:    dormant,
		End:        use[len(use)-1],
		Leader:     final == target,
		Picks:      pickSum,
		Hits:       hitSum,
		Invalid:    invalidSum,
		Explore:    exploreSum,
		Trajectory: traj,
	}, nil
}

func lagStats(rows []Measured, pickField func(Measured) *int) LagStats {
	var reached []int
	for _, r := range rows {
		if v := pickField(r); v != nil {
			reached = append(reached, *v)
		}
	}
	sort.Ints(reached)
	n := len(rows)
	idx := (n+1)/2 - 1
	var med *int
	if idx >= 0 && idx < len(reached) {
		v := reached[idx]
		med = &v
	}
	return LagStats{
		Median:  med,
		N:       n,
		Reached: len(reached),
	}
}

func summarize(rows []Measured, ref []Measured) ArmSummary {
	var dormant []Measured
	for _, r := range rows {
		if r.Dormant {
			dormant = append(dormant, r)
		}
	}
	diff := make([]int, len(rows))
	deltaSum := 0
	for i := range rows {
		d := rows[i].Hits - ref[i].Hits
		diff[i] = d
		deltaSum += d
	}
	rng := NewPyRandomInt(755926)
	boot := make([]int, 2000)
	n := len(diff)
	for b := 0; b < 2000; b++ {
		s := 0
		for k := 0; k < n; k++ {
			s += diff[rng.ChoiceIndex(n)]
		}
		boot[b] = s
	}
	sort.Ints(boot)

	var preferred, endCount, leader, explore, hits, invalid int
	traj := make([]int, 12)
	for _, r := range rows {
		if r.Preferred {
			preferred++
		}
		if r.End {
			endCount++
		}
		if r.Leader {
			leader++
		}
		explore += r.Explore
		hits += r.Hits
		invalid += r.Invalid
		for k := 0; k < 12; k++ {
			traj[k] += r.Trajectory[k]
		}
	}
	denom := float64(96 * len(rows))
	return ArmSummary{
		Adoption: lagStats(rows, func(m Measured) *int { return m.Adoption }),
		Delta:    deltaSum,
		Dormant:  lagStats(dormant, func(m Measured) *int { return m.Adoption }),
		End:      endCount,
		Explore:  explore,
		First:    lagStats(rows, func(m Measured) *int { return m.First }),
		Hits:     hits,
		Invalid:  invalid,
		Leader:   leader,
		PairedPP: []PyFloat{
			PyRound(100.0*float64(boot[49])/denom, 2),
			PyRound(100.0*float64(boot[1949])/denom, 2),
		},
		Preferred:  preferred,
		Trajectory: traj,
	}
}

func splitLines(data []byte) [][]byte {
	var out [][]byte
	for len(data) > 0 {
		idx := bytes.IndexByte(data, '\n')
		var line []byte
		if idx < 0 {
			line = data
			data = nil
		} else {
			line = data[:idx]
			data = data[idx+1:]
		}
		line = bytes.TrimSuffix(line, []byte{'\r'})
		out = append(out, line)
	}
	return out
}

func RunScore(root, logPath string, repeat bool) (*Output, []byte, error) {
	seed := "memoria-select-1912-v1"
	traceName := "traces.json"
	outName := "score.json"
	if repeat {
		seed = "memoria-select-repeat-v1"
		traceName = "repeat-traces.json"
		outName = "repeat.json"
	}
	tracePath := filepath.Join(root, traceName)
	traceBytes, err := os.ReadFile(tracePath)
	if err != nil {
		return nil, nil, err
	}
	var traces []map[string]Series
	if err := json.Unmarshal(traceBytes, &traces); err != nil {
		return nil, nil, err
	}
	keysBytes, err := os.ReadFile(filepath.Join(root, "keys.json"))
	if err != nil {
		return nil, nil, err
	}
	var keys map[string]string
	if err := json.Unmarshal(keysBytes, &keys); err != nil {
		return nil, nil, err
	}
	promptsBytes, err := os.ReadFile(filepath.Join(root, "policy.in"))
	if err != nil {
		return nil, nil, err
	}
	pSum := sha256.Sum256(promptsBytes)
	if hex.EncodeToString(pSum[:]) != ExpectedPolicySHA {
		return nil, nil, fmt.Errorf("policy.in sha mismatch")
	}
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		return nil, nil, err
	}
	promptLines := splitLines(promptsBytes)
	logLines := splitLines(logBytes)
	if len(promptLines) != len(logLines) {
		return nil, nil, fmt.Errorf("policy.in lines %d != policy.jsonl lines %d", len(promptLines), len(logLines))
	}
	answers := make(map[string]string, len(promptLines))
	for i := range promptLines {
		var job [2]string
		if err := json.Unmarshal(promptLines[i], &job); err != nil {
			return nil, nil, err
		}
		var row []json.RawMessage
		if err := json.Unmarshal(logLines[i], &row); err != nil || len(row) != 4 {
			return nil, nil, fmt.Errorf("invalid log line %d", i)
		}
		var digest, answer string
		if err := json.Unmarshal(row[0], &digest); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal(row[3], &answer); err != nil {
			return nil, nil, err
		}
		tSum := sha256.Sum256([]byte(job[1]))
		if job[0] != digest || job[0] != hex.EncodeToString(tSum[:]) {
			return nil, nil, fmt.Errorf("prompt/log key mismatch at %d", i)
		}
		answers[job[0]] = strings.TrimSpace(answer)
	}
	if len(answers) != 540 || len(traces) != 256 {
		return nil, nil, fmt.Errorf("expected 540 answers and 256 traces, got %d and %d", len(answers), len(traces))
	}

	// Verify silent prefix invariant before any contact with target.
	for i, run := range traces {
		target := roles(seed, i)[3]
		for _, arm := range Arms {
			st := run[arm].Stable
			si := run[arm].Silent
			if len(st) != len(si) {
				return nil, nil, fmt.Errorf("run %d %s: stable/silent len mismatch", i, arm)
			}
			for k := 0; k < len(st); k++ {
				a, err := hexNibble(st[k])
				if err != nil {
					return nil, nil, err
				}
				b, err := hexNibble(si[k])
				if err != nil {
					return nil, nil, err
				}
				if a%4 != b%4 {
					return nil, nil, fmt.Errorf("run %d %s k=%d: stable/silent action mismatch before contact", i, arm, k)
				}
				if a%4 == target {
					break
				}
				if st[k] != si[k] {
					return nil, nil, fmt.Errorf("run %d %s k=%d: stable/silent grade mismatch before contact", i, arm, k)
				}
			}
		}
	}

	outBranches := make(map[string]map[string]ArmSummary, len(Branches))
	for _, b := range Branches {
		panel := make(map[string][]Measured, len(Arms))
		for _, a := range Arms {
			rows := make([]Measured, 0, len(traces))
			for i, run := range traces {
				role := roles(seed, i)
				leads, final, err := auditRun(seed, repeat, i, run[a], a, b, role, keys, answers)
				if err != nil {
					return nil, nil, err
				}
				m, err := measure(run[a], b, role[3], leads, final)
				if err != nil {
					return nil, nil, err
				}
				rows = append(rows, m)
			}
			panel[a] = rows
		}
		branchOut := make(map[string]ArmSummary, len(Arms))
		for _, a := range Arms {
			branchOut[a] = summarize(panel[a], panel["greedy"])
		}
		outBranches[b] = branchOut
	}

	rSum := sha256.Sum256(logBytes)
	tSum := sha256.Sum256(traceBytes)
	res := &Output{
		Branches: outBranches,
		Replies:  hex.EncodeToString(rSum[:]),
		Trace:    hex.EncodeToString(tSum[:]),
	}
	encoded, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(filepath.Join(root, outName), encoded, 0o644); err != nil {
		return nil, nil, err
	}
	return res, encoded, nil
}
