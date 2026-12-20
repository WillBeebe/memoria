package trust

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

	"github.com/WillBeebe/memoria/trust/internal/rules"
)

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

func loadJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

type graphRef struct {
	Relation    string     `json:"relation"`
	Description [][]string `json:"description"`
}

type graphNode struct {
	Lane int        `json:"lane"`
	Refs []graphRef `json:"refs"`
}

type beamIndex struct {
	Graph []graphNode `json:"graph"`
	Axes  [][]string  `json:"axes"`
}

type cardRef struct {
	Relation string   `json:"relation"`
	Names    []string `json:"names"`
	Clues    []string `json:"clues"`
}

type card struct {
	Turn int       `json:"turn"`
	Refs []cardRef `json:"refs"`
}

type retrieveLibrary struct {
	Cards []card `json:"cards"`
}

type beamQuery struct {
	Goal  string `json:"goal"`
	Hints []int  `json:"hints"`
}

type panelQuery struct {
	Description [][]string `json:"description"`
	Goal        string     `json:"goal"`
	Reports     [][]int    `json:"reports"`
}

type ledgerSnapshot struct {
	Kind   string  `json:"kind"`
	Rows   [][]any `json:"rows"`
	Digest string  `json:"digest"`
}

type flashKey struct {
	Kind string          `json:"kind"`
	Key  json.RawMessage `json:"key"`
}

type sealedPaths struct {
	Paths map[string]map[string][][]int      `json:"paths"`
	Votes map[string]map[string]map[string]string `json:"votes"`
}

type archivePanelRow struct {
	Path []int `json:"path"`
}

type flashArchive struct {
	Panels map[string]map[string][]archivePanelRow `json:"panels"`
	Routes map[string][]int                        `json:"routes"`
}

type countKey struct {
	scope  string
	source string
}

type countPair struct {
	wins   int
	losses int
}

func equalIntSlice(a, b []int) bool {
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

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func parseConsultMode(mode string) (rules.ConsultMode, error) {
	switch mode {
	case "alone":
		return rules.ConsultModeAlone, nil
	case "unconditional":
		return rules.ConsultModeUnconditional, nil
	case "half":
		return rules.ConsultModeHalf, nil
	case "shared":
		return rules.ConsultModeShared, nil
	default:
		return 0, fmt.Errorf("trust: unknown consult mode %q", mode)
	}
}

// Score audits the frozen trust policy and scores the sealed evaluation paths,
// writing build/trust/score.json under root and returning the serialized JSON.
func Score(root string, w io.Writer) ([]byte, error) {
	buildPath := func(name string) string {
		return filepath.Join(root, "build", name+".json")
	}
	dataPath := func(name string) string {
		return buildPath(filepath.Join("trust", name))
	}

	var bIdx beamIndex
	if err := loadJSON(buildPath("beam/index"), &bIdx); err != nil {
		return nil, err
	}
	var lib retrieveLibrary
	if err := loadJSON(buildPath("retrieve/library"), &lib); err != nil {
		return nil, err
	}
	var past []beamQuery
	if err := loadJSON(buildPath("beam/queries"), &past); err != nil {
		return nil, err
	}

	used := make(map[int]struct{})
	for _, name := range []string{"targets", "extra-targets", "fresh-targets", "last-targets"} {
		var rows [][]int
		if err := loadJSON(buildPath("retrieve/"+name), &rows); err != nil {
			return nil, err
		}
		for _, row := range rows {
			for _, id := range row {
				used[id] = struct{}{}
			}
		}
	}

	names := make([][]string, 4096)
	for i := 0; i < 4096; i++ {
		row := make([]string, len(bIdx.Axes))
		for j, axis := range bIdx.Axes {
			row[j] = axis[(i>>(8-4*j))&15]
		}
		names[i] = row
	}
	original := make(map[string]string)
	for _, c := range lib.Cards {
		for _, ref := range c.Refs {
			for k := range ref.Names {
				original[ref.Names[k]] = ref.Clues[k]
			}
		}
	}
	var alternate map[string]string
	if err := loadJSON(filepath.Join(root, "retrieve", "paraphrase.json"), &alternate); err != nil {
		return nil, err
	}
	descriptions := make([][][]string, 4096)
	for i, key := range names {
		origDesc := make([]string, len(key))
		altDesc := make([]string, len(key))
		for k, word := range key {
			origDesc[k] = original[word]
			altDesc[k] = alternate[word]
		}
		descriptions[i] = [][]string{origDesc, altDesc}
	}

	targets := make(map[string][][]int)
	var prevTargets [][]int
	if err := loadJSON(buildPath("beam/targets"), &prevTargets); err != nil {
		return nil, err
	}
	targets["previous"] = prevTargets

	panelsData := make(map[string][]panelQuery)
	for _, split := range []string{"previous", "history", "tune", "test"} {
		if split != "previous" {
			var t [][]int
			if err := loadJSON(dataPath(split+"-targets"), &t); err != nil {
				return nil, err
			}
			targets[split] = t
		}
		var panel []panelQuery
		if err := loadJSON(dataPath(split), &panel); err != nil {
			return nil, err
		}
		panelsData[split] = panel
		paths := targets[split]
		if len(panel) != 128 || len(paths) != 128 {
			return nil, fmt.Errorf("trust: split %s len mismatch", split)
		}
		for i, q := range panel {
			path := paths[i]
			if len(path) != 3 || !reflect.DeepEqual(q.Description, descriptions[path[0]]) {
				return nil, fmt.Errorf("trust: split %s[%d] description mismatch", split, i)
			}
			if q.Goal != past[i%2].Goal {
				return nil, fmt.Errorf("trust: split %s[%d] goal mismatch", split, i)
			}
			if len(q.Reports) != 3 {
				return nil, fmt.Errorf("trust: split %s[%d] reports len != 3", split, i)
			}
			for _, row := range q.Reports {
				if len(row) != 3 {
					return nil, fmt.Errorf("trust: split %s[%d] report row len != 3", split, i)
				}
				for _, z := range row {
					okLane, err := rules.ValidLane(uint64(z))
					if z < 0 || err != nil || !okLane {
						return nil, fmt.Errorf("trust: invalid lane %d", z)
					}
				}
			}
			if split == "previous" && !equalIntSlice(q.Reports[0], past[i].Hints) {
				return nil, fmt.Errorf("trust: previous[%d] hints mismatch", i)
			}
			relPrefix := "received"
			if i%2 == 1 {
				relPrefix = "sent"
			}
			for step := 0; step < len(path)-1; step++ {
				a, b := path[step], path[step+1]
				var matched []cardRef
				for _, r := range lib.Cards[a].Refs {
					if strings.HasPrefix(r.Relation, relPrefix) {
						matched = append(matched, r)
					}
				}
				if len(matched) != 1 || !equalStrSlice(names[b], matched[0].Names) {
					return nil, fmt.Errorf("trust: path step mismatch in %s[%d]", split, i)
				}
			}
			if i%2 == 1 {
				group := make(map[int]struct{})
				for _, id := range path {
					group[id] = struct{}{}
				}
				for _, id := range paths[i-1] {
					group[id] = struct{}{}
				}
				if len(group) != 5 || path[0] != paths[i-1][0] {
					return nil, fmt.Errorf("trust: pair overlap violation in %s[%d]", split, i)
				}
				for id := range group {
					if _, exists := used[id]; exists {
						return nil, fmt.Errorf("trust: reused node %d in %s[%d]", id, split, i)
					}
					used[id] = struct{}{}
				}
			}
		}
	}

	var ledger ledgerSnapshot
	if err := loadJSON(dataPath("ledger"), &ledger); err != nil {
		return nil, err
	}
	var compactBuf bytes.Buffer
	enc := json.NewEncoder(&compactBuf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode([]any{ledger.Kind, ledger.Rows}); err != nil {
		return nil, err
	}
	compact := bytes.TrimSuffix(compactBuf.Bytes(), []byte("\n"))
	if sha256Hex(compact) != ledger.Digest {
		return nil, fmt.Errorf("trust: ledger digest mismatch")
	}
	counts := make(map[countKey]countPair, len(ledger.Rows))
	for _, row := range ledger.Rows {
		if len(row) != 4 {
			return nil, fmt.Errorf("trust: malformed ledger row")
		}
		sc, ok1 := row[0].(string)
		src, ok2 := row[1].(string)
		wf, ok3 := row[2].(float64)
		lf, ok4 := row[3].(float64)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return nil, fmt.Errorf("trust: malformed ledger row types")
		}
		counts[countKey{sc, src}] = countPair{int(wf), int(lf)}
	}
	if len(counts) != 21 || len(ledger.Rows) != 21 {
		return nil, fmt.Errorf("trust: expected 21 ledger rows, got %d", len(ledger.Rows))
	}

	laneRates := make(map[string]float64, 3)
	for i, source := range []string{"north", "west", "east"} {
		wins := 0
		for j, q := range panelsData["history"] {
			for k, x := range targets["history"][j] {
				if bIdx.Graph[x].Lane == q.Reports[i][k] {
					wins++
				}
			}
		}
		if counts[countKey{"lanes", source}] != (countPair{wins, 384 - wins}) {
			return nil, fmt.Errorf("trust: lane count mismatch for %s", source)
		}
		laneRates[source] = pyRound(float64(wins+1)/392.0, 6)
	}

	var known, unseen map[string]string
	if err := loadJSON(dataPath("known"), &known); err != nil {
		return nil, err
	}
	if err := loadJSON(dataPath("unseen"), &unseen); err != nil {
		return nil, err
	}
	merged := make(map[string]string, len(known)+len(unseen))
	for k, v := range known {
		merged[k] = v
	}
	for k, v := range unseen {
		merged[k] = v
	}
	expectedMerged := make(map[string]string)
	for _, tbl := range []map[string]string{original, alternate} {
		for k, v := range tbl {
			expectedMerged[v] = k
		}
	}
	if !reflect.DeepEqual(merged, expectedMerged) {
		return nil, fmt.Errorf("trust: known|unseen vocabulary mismatch")
	}
	knownVals := make(map[string]struct{})
	for _, v := range known {
		knownVals[v] = struct{}{}
	}
	for _, v := range unseen {
		if _, dup := knownVals[v]; dup {
			return nil, fmt.Errorf("trust: known/unseen value overlap on %s", v)
		}
	}
	for _, axis := range bIdx.Axes {
		c := 0
		for _, word := range axis {
			if _, ok := knownVals[word]; ok {
				c++
			}
		}
		if c != 8 {
			return nil, fmt.Errorf("trust: expected 8 known words per axis, got %d", c)
		}
	}
	var availability []string
	if err := loadJSON(dataPath("availability"), &availability); err != nil {
		return nil, err
	}
	unseenKeys := make([]string, 0, len(unseen))
	for k := range unseen {
		unseenKeys = append(unseenKeys, k)
	}
	sort.Strings(unseenKeys)
	if !equalStrSlice(availability, unseenKeys) {
		return nil, fmt.Errorf("trust: availability list mismatch")
	}

	readers := []string{"qwen", "deepseek"}
	var sealed sealedPaths
	sealedBytes, err := os.ReadFile(dataPath("paths"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(sealedBytes, &sealed); err != nil {
		return nil, err
	}
	var trials map[string][][]int
	if err := loadJSON(dataPath("trials"), &trials); err != nil {
		return nil, err
	}

	var flashKeys []flashKey
	if err := loadJSON(buildPath("flash/keys"), &flashKeys); err != nil {
		return nil, err
	}
	ranked := make(map[string]map[string][]string, 2)
	for _, r := range readers {
		raw, err := os.ReadFile(filepath.Join(root, "flash", "results", r+".jsonl"))
		if err != nil {
			return nil, err
		}
		lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
		if len(lines) != len(flashKeys) {
			return nil, fmt.Errorf("trust: flash results len mismatch for %s", r)
		}
		m := make(map[string][]string)
		for i, job := range flashKeys {
			if job.Kind != "rank" {
				continue
			}
			var keyStr string
			if err := json.Unmarshal(job.Key, &keyStr); err != nil {
				return nil, err
			}
			var row []json.RawMessage
			if err := json.Unmarshal([]byte(lines[i]), &row); err != nil || len(row) < 4 {
				return nil, fmt.Errorf("trust: malformed flash result line %d", i)
			}
			var text string
			if err := json.Unmarshal(row[3], &text); err != nil {
				return nil, err
			}
			text = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(text)), ".")
			parts := strings.Split(text, ",")
			if len(parts) > 3 {
				parts = parts[:3]
			}
			for k := range parts {
				parts[k] = strings.TrimSpace(parts[k])
			}
			m[keyStr] = parts
		}
		ranked[r] = m
	}

	policy := make(map[string]map[string]any, 2)
	terms := make(map[string]map[string]map[string]int, 2)
	tuneDoubled := append(append([][]int(nil), targets["tune"]...), targets["tune"]...)
	levels := [4]float64{0, 0.25, 0.5, 1}

	for idx, r := range readers {
		other := readers[1-idx]
		wins, losses := 0, 0
		for c, word := range known {
			topOther := ranked[other][c][0]
			topOwn := ranked[r][c][0]
			if topOther == word && word != topOwn {
				wins++
			}
			if topOwn == word && word != topOther {
				losses++
			}
		}
		if counts[countKey{"term." + r, other}] != (countPair{wins, losses}) {
			return nil, fmt.Errorf("trust: term count mismatch for %s/%s", r, other)
		}
		allow, err := rules.PreferPeer(false, uint64(wins), uint64(2*losses))
		if err != nil {
			return nil, err
		}
		policy[r] = map[string]any{"preferPeer": allow}
		terms[r] = make(map[string]map[string]int)

		for mode, tbl := range sealed.Votes[r] {
			modeEnum, err := parseConsultMode(mode)
			if err != nil {
				return nil, err
			}
			for c := range merged {
				_, isUnseen := unseen[c]
				consult, err := rules.ConsultPeer(modeEnum, allow, isUnseen)
				if err != nil {
					return nil, err
				}
				vote := ranked[other][c][0]
				want := ranked[r][c][0]
				if consult && containsStr(ranked[r][c], vote) {
					want = vote
				}
				if tbl[c] != want {
					return nil, fmt.Errorf("trust: vote mismatch for %s mode=%s cue=%s", r, mode, c)
				}
			}
			correct, changed := 0, 0
			for c, word := range unseen {
				if tbl[c] == word {
					correct++
				}
				if tbl[c] != ranked[r][c][0] {
					changed++
				}
			}
			terms[r][mode] = map[string]int{"correct": correct, "changed": changed}
		}

		for _, group := range []string{"one", "three"} {
			scope := "path." + r + "." + group
			var hitsArr [4]uint64
			for n := 0; n < 4; n++ {
				level := "level" + strconv.Itoa(n)
				trialPaths := trials[scope+"."+level]
				if len(trialPaths) != len(tuneDoubled) {
					return nil, fmt.Errorf("trust: trials len mismatch for %s.%s", scope, level)
				}
				hits := 0
				for i := range trialPaths {
					if equalIntSlice(trialPaths[i], tuneDoubled[i]) {
						hits++
					}
				}
				if counts[countKey{scope, level}] != (countPair{hits, 256 - hits}) {
					return nil, fmt.Errorf("trust: trial count mismatch for %s.%s", scope, level)
				}
				hitsArr[n] = uint64(hits)
			}
			lvl, err := rules.RelianceLevel(hitsArr[0], hitsArr[1], hitsArr[2], hitsArr[3], true, true)
			if err != nil {
				return nil, err
			}
			policy[r][group] = levels[lvl]
		}
	}

	archives := make(map[string]flashArchive, 2)
	for _, r := range readers {
		var a flashArchive
		if err := loadJSON(buildPath("flash/"+r+"-extended"), &a); err != nil {
			return nil, err
		}
		archives[r] = a
	}

	joint := func(path, target []int, routes map[string][]int) int {
		total := 0
		for start := 0; start < 3; start++ {
			x := start
			expected := make([]int, len(target))
			for k, id := range target {
				x = (x + lib.Cards[id].Turn) % 3
				expected[k] = x
			}
			parts := make([]string, len(path)+1)
			for k, id := range path {
				parts[k] = strconv.Itoa(lib.Cards[id].Turn)
			}
			parts[len(path)] = strconv.Itoa(start)
			key := strings.Join(parts, ",")
			if equalIntSlice(path, target) && equalIntSlice(routes[key], expected) {
				total++
			}
		}
		return total
	}

	delta := func(hits, baseline []bool) [2]int {
		gained, lost := 0, 0
		for i := range hits {
			if hits[i] && !baseline[i] {
				gained++
			}
			if baseline[i] && !hits[i] {
				lost++
			}
		}
		return [2]int{gained, lost}
	}

	outPanels := make(map[string]map[string]map[string]any, len(sealed.Paths))
	for key, results := range sealed.Paths {
		parts := strings.Split(key, ".")
		if len(parts) != 3 {
			return nil, fmt.Errorf("trust: malformed panel key %q", key)
		}
		split, wording, r := parts[0], parts[1], parts[2]
		d := 0
		if wording == "reworded" {
			d = 1
		} else if wording != "original" {
			return nil, fmt.Errorf("trust: unknown wording %q", wording)
		}
		other := "deepseek"
		if r == "deepseek" {
			other = "qwen"
		}
		expected := targets[split]
		archive := archives[r]
		if split == "previous" {
			for _, pair := range [][2]string{{"alone", "blank"}, {"fixed", "twelve"}} {
				oldRows := archive.Panels[wording][pair[1]]
				wantPaths := make([][]int, len(oldRows))
				for i, row := range oldRows {
					wantPaths[i] = row.Path
				}
				if !reflect.DeepEqual(results[pair[0]], wantPaths) {
					return nil, fmt.Errorf("trust: previous panel %s/%s mismatch", key, pair[0])
				}
			}
		}
		for _, group := range []string{"one", "three"} {
			if policy[r][group].(float64) == 0 {
				if !reflect.DeepEqual(results[group], results["alone"]) {
					return nil, fmt.Errorf("trust: zero-reliance %s/%s != alone", key, group)
				}
			}
		}
		if !policy[r]["preferPeer"].(bool) {
			if !reflect.DeepEqual(results["shared"], results["alone"]) || !reflect.DeepEqual(results["half"], results["alone"]) {
				return nil, fmt.Errorf("trust: disallowed peer consultation changed %s", key)
			}
		}

		modes := make(map[string][][]int, len(results)+1)
		for m, v := range results {
			modes[m] = v
		}
		modes["peerOnly"] = sealed.Paths[split+"."+wording+"."+other]["alone"]

		exact := make(map[string][]bool, len(modes))
		for m, v := range modes {
			if len(v) != len(expected) {
				return nil, fmt.Errorf("trust: mode %s len mismatch", m)
			}
			hits := make([]bool, len(v))
			for i := range v {
				hits[i] = equalIntSlice(v[i], expected[i])
			}
			exact[m] = hits
		}

		scores := make(map[string]map[string]any, len(modes))
		for mode, modePaths := range modes {
			reader := r
			if mode == "peerOnly" {
				reader = other
			}
			routes := archives[reader].Routes
			for i, path := range modePaths {
				cues := descriptions[expected[i][0]][d]
				relPrefix := "received"
				if i%2 == 1 {
					relPrefix = "sent"
				}
				for _, idx := range path {
					for k, word := range names[idx] {
						if !containsStr(ranked[reader][cues[k]], word) {
							return nil, fmt.Errorf("trust: word %s not in ranked[%s][%s]", word, reader, cues[k])
						}
					}
					var matched []graphRef
					for _, ref := range bIdx.Graph[idx].Refs {
						if strings.HasPrefix(ref.Relation, relPrefix) {
							matched = append(matched, ref)
						}
					}
					if len(matched) != 1 {
						return nil, fmt.Errorf("trust: expected 1 ref on node %d", idx)
					}
					cues = matched[0].Description[d]
				}
			}
			hits := exact[mode]
			exactCount, pairCount, jointCount := 0, 0, 0
			for i, h := range hits {
				if h {
					exactCount++
				}
				if i%2 == 1 && hits[i-1] && h {
					pairCount++
				}
				jointCount += joint(modePaths[i], expected[i], routes)
			}
			scores[mode] = map[string]any{
				"exact":   exactCount,
				"pairs":   pairCount,
				"joint":   jointCount,
				"vsFixed": delta(hits, exact["fixed"]),
				"vsAlone": delta(hits, exact["alone"]),
			}
		}
		outPanels[key] = scores
	}
	if len(outPanels) != 8 {
		return nil, fmt.Errorf("trust: expected 8 panels, got %d", len(outPanels))
	}

	summary := map[string]any{
		"ledger": ledger.Digest,
		"sealed": sha256Hex(sealedBytes),
		"lanes":  laneRates,
		"policy": policy,
		"unseen": terms,
		"panels": outPanels,
	}
	var outBuf bytes.Buffer
	outEnc := json.NewEncoder(&outBuf)
	outEnc.SetEscapeHTML(false)
	outEnc.SetIndent("", "  ")
	if err := outEnc.Encode(summary); err != nil {
		return nil, err
	}
	outBytes := outBuf.Bytes()
	if err := os.WriteFile(dataPath("score"), outBytes, 0o644); err != nil {
		return nil, err
	}
	if w != nil {
		for _, r := range readers {
			v := outPanels["test.reworded."+r]
			fmt.Fprintf(w, "%s exact(alone=%v, three=%v, shared=%v) of 128\n", r, v["alone"]["exact"], v["three"]["exact"], v["shared"]["exact"])
		}
	}
	return outBytes, nil
}
