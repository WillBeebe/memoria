package domains

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/domains/internal/rules"
)

type pyFloat float64

func (f pyFloat) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if v == 0 {
		return []byte("0.0"), nil
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return []byte(s), nil
}

func pyRound(x float64, digits int) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	r := new(big.Rat).SetFloat64(x)
	if r == nil {
		return x
	}
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil)
	scaled := new(big.Rat).Mul(r, new(big.Rat).SetInt(pow))
	num := new(big.Int).Set(scaled.Num())
	den := scaled.Denom()
	neg := num.Sign() < 0
	if neg {
		num.Neg(num)
	}
	q, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	cmp := new(big.Int).Lsh(rem, 1).Cmp(den)
	if cmp > 0 || (cmp == 0 && q.Bit(0) == 1) {
		q.Add(q, big.NewInt(1))
	}
	if neg {
		q.Neg(q)
	}
	out := new(big.Rat).SetFrac(q, pow)
	f, _ := out.Float64()
	return f
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func sha256File(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return sha256Hex(b), nil
}

func loadJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

type historyEvent struct {
	Outcome int            `json:"outcome"`
	Reports map[string]int `json:"reports"`
}

type requestRow struct {
	World    int      `json:"world"`
	Question string   `json:"question"`
	Rows     []string `json:"rows"`
	Label    []string `json:"label"`
	Offset   int      `json:"offset"`
}

type heldRow struct {
	Topic      string         `json:"topic"`
	Specialist string         `json:"specialist"`
	Generalist string         `json:"generalist"`
	Outcome    int            `json:"outcome"`
	Reports    map[string]int `json:"reports"`
}

type choiceRow struct {
	Choices map[string]*string `json:"choices"`
	ByTopic map[string]string  `json:"byTopic"`
	Global  string             `json:"global"`
	Hybrid  *string            `json:"hybrid"`
}

type keyItem struct {
	ID      string   `json:"id"`
	Options []string `json:"options"`
}

type bankSnapshot struct {
	Kind   string  `json:"kind"`
	Rows   [][]any `json:"rows"`
	Digest string  `json:"digest"`
}

func equalStrSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func countHits(events []historyEvent, source string) int {
	n := 0
	for _, e := range events {
		if e.Outcome == e.Reports[source] {
			n++
		}
	}
	return n
}

func bestSource(events []historyEvent, sortedSources []string) string {
	best := sortedSources[0]
	bestHits := countHits(events, best)
	for _, s := range sortedSources[1:] {
		h := countHits(events, s)
		if h > bestHits {
			best = s
			bestHits = h
		}
	}
	return best
}

func parseAnswerChoice(options []string, rawAnswer string) *string {
	if len(rawAnswer) != 1 {
		return nil
	}
	idx := int(rawAnswer[0] - 'A')
	if idx < 0 || idx >= len(options) {
		return nil
	}
	val := options[idx]
	return &val
}

func readAnswersLog(inPath, logPath string) (map[string]string, error) {
	inBytes, err := os.ReadFile(inPath)
	if err != nil {
		return nil, err
	}
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		return nil, err
	}
	inLines := strings.Split(strings.TrimRight(string(inBytes), "\n"), "\n")
	logLines := strings.Split(strings.TrimRight(string(logBytes), "\n"), "\n")
	if len(inLines) != len(logLines) {
		return nil, fmt.Errorf("domains: line count mismatch %d != %d", len(inLines), len(logLines))
	}
	answers := make(map[string]string, len(inLines))
	for i := range inLines {
		var p [2]string
		if err := json.Unmarshal([]byte(inLines[i]), &p); err != nil {
			return nil, err
		}
		var row []json.RawMessage
		if err := json.Unmarshal([]byte(logLines[i]), &row); err != nil || len(row) != 4 {
			return nil, fmt.Errorf("domains: malformed response line %d", i)
		}
		var digest, raw string
		var length int
		var tokens []int
		if err := json.Unmarshal(row[0], &digest); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(row[1], &length); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(row[2], &tokens); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(row[3], &raw); err != nil {
			return nil, err
		}
		key, prompt := p[0], p[1]
		if key != digest || key != sha256Hex([]byte(prompt)) {
			return nil, fmt.Errorf("domains: digest mismatch on line %d", i)
		}
		if _, dup := answers[key]; dup {
			return nil, fmt.Errorf("domains: duplicate prompt key %s", key)
		}
		okResp, err := rules.ValidResponse(uint64(length), uint64(len(tokens)))
		if length < 0 || err != nil || !okResp {
			return nil, fmt.Errorf("domains: invalid response bounds on line %d (len=%d toks=%d)", i, length, len(tokens))
		}
		answers[key] = strings.TrimSpace(raw)
	}
	return answers, nil
}

func expectedArmOptions(base []string, isRenamed bool) ([]string, error) {
	if !isRenamed {
		return base, nil
	}
	out := make([]string, len(base))
	for pos := range base {
		idx, err := rules.RotatedOptionIndex(true, uint64(pos))
		if err != nil {
			return nil, err
		}
		out[pos] = base[idx]
	}
	return out, nil
}

type scoredCase struct {
	world    int
	topic    string
	actual   string
	guess    *string
	picks    map[string]*string
	results  map[string][2]bool
	majority bool
	random   float64
}

func ptrEqual(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func permutations3(items []string) [][]string {
	return [][]string{
		{items[0], items[1], items[2]},
		{items[0], items[2], items[1]},
		{items[1], items[0], items[2]},
		{items[1], items[2], items[0]},
		{items[2], items[0], items[1]},
		{items[2], items[1], items[0]},
	}
}

// Score audits sealed domain choices and joins them to held-out signals,
// writing build/domains/score.json (or build/domains-new/score.json if confirm)
// and returning the serialized JSON.
func Score(repoRoot string, confirm bool, w io.Writer) ([]byte, error) {
	sub := "domains"
	logDir := filepath.Join(repoRoot, "domains", "results")
	expectedHash := "71ea00c4615c08a78b5188eba9649942fdc8cfb7b08ffe638b6e458ea832cd27"
	if confirm {
		sub = "domains-new"
		logDir = filepath.Join(repoRoot, "domains", "results", "new")
		expectedHash = "f837df43e5f7803778713c8e2dca01911bea7c14f8728c02546d2673d580c9cb"
	}
	root := filepath.Join(repoRoot, "build", sub)
	logPath := filepath.Join(logDir, "qwen.jsonl")

	var history []map[string][]historyEvent
	var requests []requestRow
	var rawRequests []map[string]json.RawMessage
	var held []heldRow
	var choices []choiceRow
	var keys []map[string]keyItem
	if err := loadJSON(filepath.Join(root, "history.json"), &history); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "requests.json"), &requests); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "requests.json"), &rawRequests); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "held.json"), &held); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "choices.json"), &choices); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "keys.json"), &keys); err != nil {
		return nil, err
	}

	// Preserve exact topic order from history[0] JSON object.
	topics := make([]string, 0, len(history[0]))
	for t := range history[0] {
		topics = append(topics, t)
	}
	sort.Strings(topics)
	sources := make([]string, 0, len(history[0][topics[0]][0].Reports))
	for s := range history[0][topics[0]][0].Reports {
		sources = append(sources, s)
	}
	sort.Strings(sources)

	if len(history) != 12 || len(topics) != 3 || len(sources) != 4 {
		return nil, fmt.Errorf("domains: unexpected shape history=%d topics=%d sources=%d", len(history), len(topics), len(sources))
	}
	if len(requests) != 288 || len(held) != 288 || len(choices) != 288 || len(keys) != 288 {
		return nil, fmt.Errorf("domains: expected 288 rows")
	}
	qSet := make(map[string]struct{}, 288)
	for _, q := range requests {
		qSet[q.Question] = struct{}{}
	}
	if len(qSet) != 288 {
		return nil, fmt.Errorf("domains: duplicate questions")
	}

	localInPath := filepath.Join(root, "local.in")
	promptsHash, err := sha256File(localInPath)
	if err != nil {
		return nil, err
	}
	if promptsHash != expectedHash {
		return nil, fmt.Errorf("domains: local.in hash %s != %s", promptsHash, expectedHash)
	}
	answers, err := readAnswersLog(localInPath, logPath)
	if err != nil {
		return nil, err
	}
	if len(answers) != 2016 {
		return nil, fmt.Errorf("domains: expected 2016 answers, got %d", len(answers))
	}
	keyIDs := make(map[string]struct{}, 2016)
	for _, k := range keys {
		for _, job := range k {
			keyIDs[job.ID] = struct{}{}
		}
	}
	if len(keyIDs) != len(answers) {
		return nil, fmt.Errorf("domains: answer key set size mismatch")
	}
	for id := range keyIDs {
		if _, ok := answers[id]; !ok {
			return nil, fmt.Errorf("domains: missing answer for %s", id)
		}
	}

	// Verify frozen trust banks for n in (4, 16, 64).
	for _, n := range []int{4, 16, 64} {
		var banks []bankSnapshot
		if err := loadJSON(filepath.Join(root, fmt.Sprintf("banks%d.json", n)), &banks); err != nil {
			return nil, err
		}
		if len(banks) != len(history) {
			return nil, fmt.Errorf("domains: banks%d len mismatch", n)
		}
		for wIdx, world := range history {
			bank := banks[wIdx]
			var expectedRows [][]any
			for _, topic := range topics {
				events := world[topic]
				if len(events) != 64 {
					return nil, fmt.Errorf("domains: world %d topic %s len %d != 64", wIdx, topic, len(events))
				}
				for _, s := range sources {
					hits := countHits(events[:n], s)
					expectedRows = append(expectedRows, []any{"domain." + topic, s, float64(hits), float64(n - hits)})
				}
			}
			sort.Slice(expectedRows, func(i, j int) bool {
				a0, b0 := expectedRows[i][0].(string), expectedRows[j][0].(string)
				if a0 != b0 {
					return a0 < b0
				}
				return expectedRows[i][1].(string) < expectedRows[j][1].(string)
			})
			if !reflect.DeepEqual(bank.Rows, expectedRows) {
				return nil, fmt.Errorf("domains: banks%d[%d] rows mismatch", n, wIdx)
			}
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			if err := enc.Encode([]any{bank.Kind, bank.Rows}); err != nil {
				return nil, err
			}
			compact := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
			if sha256Hex(compact) != bank.Digest {
				return nil, fmt.Errorf("domains: banks%d[%d] digest mismatch", n, wIdx)
			}
		}
	}

	// Verify requests, choices, and construct scored cases.
	expectedReqKeys := map[string]bool{"world": true, "question": true, "rows": true, "label": true, "offset": true}
	cases := make([]scoredCase, 0, 288)
	for i := 0; i < 288; i++ {
		q := requests[i]
		truth := held[i]
		row := choices[i]
		job := keys[i]
		topic := truth.Topic
		world := history[q.World]
		if len(rawRequests[i]) != len(expectedReqKeys) {
			return nil, fmt.Errorf("domains: unexpected request keys at %d", i)
		}
		for k := range rawRequests[i] {
			if !expectedReqKeys[k] {
				return nil, fmt.Errorf("domains: unexpected request key %q", k)
			}
		}
		sortedLabel := append([]string(nil), q.Label...)
		sort.Strings(sortedLabel)
		sortedRows := append([]string(nil), q.Rows...)
		sort.Strings(sortedRows)
		if !equalStrSlice(sortedLabel, sources) || !equalStrSlice(sortedRows, topics) {
			return nil, fmt.Errorf("domains: request %d label/rows mismatch", i)
		}
		if q.World != i/24 || (q.Offset != 1 && q.Offset != 2) {
			return nil, fmt.Errorf("domains: request %d world/offset mismatch", i)
		}
		wantByTopic := make(map[string]string, len(topics))
		var allEvents []historyEvent
		for _, t := range topics {
			wantByTopic[t] = bestSource(world[t], sources)
			allEvents = append(allEvents, world[t]...)
		}
		if !reflect.DeepEqual(row.ByTopic, wantByTopic) {
			return nil, fmt.Errorf("domains: choice %d byTopic mismatch", i)
		}
		if row.Global != bestSource(allEvents, sources) {
			return nil, fmt.Errorf("domains: choice %d global mismatch", i)
		}
		direct := make(map[string]*string, len(job))
		for arm, item := range job {
			base := q.Label
			if arm == "topic" {
				base = q.Rows
			}
			opts, err := expectedArmOptions(base, arm == "renamed")
			if err != nil {
				return nil, err
			}
			if !equalStrSlice(opts, item.Options) {
				return nil, fmt.Errorf("domains: choice %d arm %s options mismatch", i, arm)
			}
			direct[arm] = parseAnswerChoice(opts, answers[item.ID])
		}
		if len(direct) != len(row.Choices) {
			return nil, fmt.Errorf("domains: choice %d direct len mismatch", i)
		}
		for arm, val := range direct {
			if !ptrEqual(val, row.Choices[arm]) {
				return nil, fmt.Errorf("domains: choice %d arm %s mismatch", i, arm)
			}
		}
		predicted := direct["topic"]
		delete(direct, "topic")
		var wantHybrid *string
		if predicted != nil {
			if v, ok := row.ByTopic[*predicted]; ok {
				vv := v
				wantHybrid = &vv
			}
		}
		if !ptrEqual(row.Hybrid, wantHybrid) {
			return nil, fmt.Errorf("domains: choice %d hybrid mismatch", i)
		}

		supplied := row.ByTopic[topic]
		globalBank := row.Global
		generalist := truth.Generalist
		picks := make(map[string]*string, len(direct)+4)
		for k, v := range direct {
			picks[k] = v
		}
		picks["hybrid"] = row.Hybrid
		picks["supplied"] = &supplied
		picks["globalBank"] = &globalBank
		picks["generalist"] = &generalist

		results := make(map[string][2]bool, len(picks))
		for name, src := range picks {
			isSpec := src != nil && *src == truth.Specialist
			isCorr := false
			if src != nil {
				if v, ok := truth.Reports[*src]; ok && v == truth.Outcome {
					isCorr = true
				}
			}
			results[name] = [2]bool{isSpec, isCorr}
		}
		voteSum := 0
		randHits := 0
		for _, v := range truth.Reports {
			voteSum += v
			if v == truth.Outcome {
				randHits++
			}
		}
		majBool, err := rules.MajorityOutcome(uint64(voteSum))
		if err != nil {
			return nil, err
		}
		majInt := 0
		if majBool {
			majInt = 1
		}
		cases = append(cases, scoredCase{
			world:    q.World,
			topic:    topic,
			actual:   truth.Specialist,
			guess:    predicted,
			picks:    picks,
			results:  results,
			majority: majInt == truth.Outcome,
			random:   float64(randHits) / 4.0,
		})
	}

	worlds := make([][]scoredCase, 12)
	for _, c := range cases {
		worlds[c.world] = append(worlds[c.world], c)
	}
	for wIdx, network := range worlds {
		gens := make(map[string]struct{})
		roles := make(map[string]struct{})
		for _, c := range network {
			gens[*c.picks["generalist"]] = struct{}{}
			roles[c.actual] = struct{}{}
		}
		for g := range gens {
			roles[g] = struct{}{}
		}
		if len(gens) != 1 || len(roles) != 4 {
			return nil, fmt.Errorf("domains: world %d role balance violation", wIdx)
		}
	}
	for _, t := range topics {
		counts := make(map[string]int)
		for _, c := range cases {
			if c.topic == t {
				counts[c.actual]++
			}
		}
		for _, s := range sources {
			if counts[s] != 24 {
				return nil, fmt.Errorf("domains: topic %s source %s count %d != 24", t, s, counts[s])
			}
		}
		for wIdx := 0; wIdx < 12; wIdx++ {
			posCounts := make(map[int]int)
			for i, c := range cases {
				if c.world == wIdx && c.topic == t {
					for pos, lbl := range requests[i].Label {
						if lbl == c.actual {
							posCounts[pos]++
						}
					}
				}
			}
			for pos := 0; pos < 4; pos++ {
				if posCounts[pos] != 2 {
					return nil, fmt.Errorf("domains: topic %s world %d pos %d count %d != 2", t, wIdx, pos, posCounts[pos])
				}
			}
		}
	}

	scoreRows := func(rows []scoredCase) map[string]any {
		arms := make(map[string]map[string]int)
		for arm := range rows[0].picks {
			spec, corr, inv := 0, 0, 0
			for _, c := range rows {
				if c.results[arm][0] {
					spec++
				}
				if c.results[arm][1] {
					corr++
				}
				if c.picks[arm] == nil {
					inv++
				}
			}
			arms[arm] = map[string]int{"specialist": spec, "correct": corr, "invalid": inv}
		}
		topicHits, voteHits, sameSrc := 0, 0, 0
		randSum := 0.0
		for _, c := range rows {
			if c.guess != nil && *c.guess == c.topic {
				topicHits++
			}
			if c.majority {
				voteHits++
			}
			randSum += c.random
			if c.picks["full"] != nil && c.picks["renamed"] != nil && *c.picks["full"] == *c.picks["renamed"] {
				sameSrc++
			}
		}
		return map[string]any{
			"n":          len(rows),
			"arms":       arms,
			"topic":      topicHits,
			"vote":       voteHits,
			"random":     pyFloat(randSum),
			"sameSource": sameSrc,
		}
	}

	contrast := func(metric int) map[string]any {
		diff := func(c scoredCase) int {
			a, b := 0, 0
			if c.results["full"][metric] {
				a = 1
			}
			if c.results["pooled"][metric] {
				b = 1
			}
			return a - b
		}
		delta := make([]int, 12)
		gained, lost := 0, 0
		for wIdx, network := range worlds {
			sum := 0
			for _, c := range network {
				d := diff(c)
				sum += d
				if d == 1 {
					gained++
				} else if d == -1 {
					lost++
				}
			}
			delta[wIdx] = sum
		}
		rng := newPyRandom(407816)
		bootstrap := make([]int, 10000)
		for i := range bootstrap {
			bootstrap[i] = rng.ChoicesSumInt(delta, 12)
		}
		sort.Ints(bootstrap)
		return map[string]any{
			"gained":     gained,
			"lost":       lost,
			"perNetwork": delta,
			"intervalPP": []pyFloat{
				pyFloat(pyRound(100.0*float64(bootstrap[249])/float64(len(cases)), 2)),
				pyFloat(pyRound(100.0*float64(bootstrap[9749])/float64(len(cases)), 2)),
			},
		}
	}

	// Preserve exact topic iteration order of Python's list(history[0]).
	rawHistTopics, err := orderedJSONKeys(filepath.Join(root, "history.json"))
	if err != nil {
		return nil, err
	}
	perms := permutations3(rawHistTopics)
	nullScores := make([][]int, 12)
	for wIdx, network := range worlds {
		scores := make([]int, 0, 6)
		for _, order := range perms {
			remap := map[string]string{
				rawHistTopics[0]: order[0],
				rawHistTopics[1]: order[1],
				rawHistTopics[2]: order[2],
			}
			hits := 0
			for _, c := range network {
				if c.guess != nil && bestSource(history[c.world][remap[*c.guess]], sources) == c.actual {
					hits++
				}
			}
			scores = append(scores, hits)
		}
		nullScores[wIdx] = scores
	}
	rngNull := newPyRandom(230469)
	samples := make([]int, 10000)
	for i := range samples {
		s := 0
		for _, row := range nullScores {
			s += rngNull.ChoiceInt(row)
		}
		samples[i] = s
	}
	sort.Ints(samples)

	domainSummaries := make(map[string]any, len(topics))
	for _, t := range topics {
		var subset []scoredCase
		for _, c := range cases {
			if c.topic == t {
				subset = append(subset, c)
			}
		}
		domainSummaries[t] = scoreRows(subset)
	}

	letters := make(map[string]map[string]int, len(keys[0]))
	for arm := range keys[0] {
		cnt := make(map[string]int)
		for _, j := range keys {
			cnt[answers[j[arm].ID]]++
		}
		letters[arm] = cnt
	}

	respHash, err := sha256File(logPath)
	if err != nil {
		return nil, err
	}
	sealedHash, err := sha256File(filepath.Join(root, "choices.json"))
	if err != nil {
		return nil, err
	}

	summary := map[string]any{
		"total":          scoreRows(cases),
		"domains":        domainSummaries,
		"paired":         map[string]any{"specialist": contrast(0), "correct": contrast(1)},
		"hybridPermuted": []int{samples[249], samples[4999], samples[9749]},
		"prompts":        promptsHash,
		"responses":      respHash,
		"sealed":         sealedHash,
		"letters":        letters,
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(summary); err != nil {
		return nil, err
	}
	outBytes := buf.Bytes()
	if err := os.WriteFile(filepath.Join(root, "score.json"), outBytes, 0o644); err != nil {
		return nil, err
	}
	if w != nil {
		fmt.Fprintf(w, "Cold reader n=288 topic=%v\n", summary["total"].(map[string]any)["topic"])
	}
	return outBytes, nil
}

// orderedJSONKeys returns the top-level keys of the first object in a JSON array
// in their original file order (matching Python dict insertion order).
func orderedJSONKeys(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, fmt.Errorf("domains: expected JSON array in %s", path)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("domains: expected JSON object in %s", path)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("domains: expected string key")
		}
		keys = append(keys, k)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, err
		}
	}
	return keys, nil
}
