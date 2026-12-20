package flash

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/WillBeebe/memoria/flash/internal/policy"
	retrieve "github.com/WillBeebe/memoria/retrieve/study"
)

func tidy(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

func solve(turns []int, start int) []int {
	states := make([]int, len(turns))
	cur := start
	for i, x := range turns {
		cur = (cur + x) % 3
		states[i] = cur
	}
	return states
}

func intSlicesEqual(a, b []int) bool {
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

func loadJSONFile(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func shaFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return retrieve.Digest(raw), nil
}

type keyJob struct {
	ID   string          `json:"id"`
	Kind string          `json:"kind"`
	Key  json.RawMessage `json:"key"`
	Text string          `json:"text"`
}

type panelRow struct {
	Path         []int   `json:"path"`
	Alternatives [][]int `json:"alternatives"`
}

type modelDataDoc struct {
	Digest string                           `json:"digest"`
	Routes map[string][]int                 `json:"routes"`
	Panels map[string]map[string][]panelRow `json:"panels"`
}

type beamQuery struct {
	Description [][]string `json:"description"`
	Goal        string     `json:"goal"`
	Hints       []int      `json:"hints"`
}

type beamIndex struct {
	Axes  [][]string `json:"axes"`
	Graph []struct {
		Lane int `json:"lane"`
	} `json:"graph"`
}

var (
	dirPrefixRe = regexp.MustCompile(`^[ab]\b`)
	arrowFullRe = [3]*regexp.Regexp{
		regexp.MustCompile(`^\b1\s*(?:->|→)\s*([PQR])\s*(?:->|→)\s*([XYZ])\s*(?:->|→)\s*([ABC])\b$`),
		regexp.MustCompile(`^\b2\s*(?:->|→)\s*([PQR])\s*(?:->|→)\s*([XYZ])\s*(?:->|→)\s*([ABC])\b$`),
		regexp.MustCompile(`^\b3\s*(?:->|→)\s*([PQR])\s*(?:->|→)\s*([XYZ])\s*(?:->|→)\s*([ABC])\b$`),
	}
	arrowSearchRe = [3]*regexp.Regexp{
		regexp.MustCompile(`\b1\s*(?:->|→)\s*([PQR])\s*(?:->|→)\s*([XYZ])\s*(?:->|→)\s*([ABC])\b`),
		regexp.MustCompile(`\b2\s*(?:->|→)\s*([PQR])\s*(?:->|→)\s*([XYZ])\s*(?:->|→)\s*([ABC])\b`),
		regexp.MustCompile(`\b3\s*(?:->|→)\s*([PQR])\s*(?:->|→)\s*([XYZ])\s*(?:->|→)\s*([ABC])\b`),
	}
)

func readJSONLines(path string) ([][]json.RawMessage, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out [][]json.RawMessage
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var arr []json.RawMessage
		if err := json.Unmarshal([]byte(line), &arr); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		out = append(out, arr)
	}
	return out, nil
}

// Score rescores sealed reader choices and writes build/flash/score.json.
func Score(dir string, stdout io.Writer) error {
	if stdout == nil {
		stdout = os.Stdout
	}
	var lib retrieve.LibraryDoc
	if err := loadJSONFile(filepath.Join(dir, "..", "retrieve", "library.json"), &lib); err != nil {
		return err
	}
	cards := lib.Cards
	labels := map[string]string{}
	for _, card := range cards {
		for _, ref := range card.Refs {
			for k, w := range ref.Names {
				labels[w] = ref.Clues[k]
			}
		}
	}
	alternate := map[string]string{}
	if err := loadJSONFile(filepath.Join(dir, "..", "..", "retrieve", "paraphrase.json"), &alternate); err != nil {
		return err
	}
	vocab := map[string]string{}
	for k, v := range labels {
		vocab[v] = k
	}
	for k, v := range alternate {
		vocab[v] = k
	}
	if len(vocab) != 96 {
		return fmt.Errorf("expected 96 vocab entries, got %d", len(vocab))
	}

	var targets [][]int
	if err := loadJSONFile(filepath.Join(dir, "..", "beam", "targets.json"), &targets); err != nil {
		return err
	}
	if len(targets) != 128 {
		return errors.New("expected 128 targets")
	}

	var keys []keyJob
	if err := loadJSONFile(filepath.Join(dir, "keys.json"), &keys); err != nil {
		return err
	}
	kindCounts := map[string]int{}
	uniqueIDs := map[string]bool{}
	for _, q := range keys {
		kindCounts[q.Kind]++
		uniqueIDs[q.ID] = true
	}
	if kindCounts["single"] != 96 || kindCounts["rank"] != 96 || kindCounts["direction"] != 4 || kindCounts["arrow"] != 81 || len(uniqueIDs) != 277 {
		return errors.New("unexpected keys.json composition")
	}
	if h, err := shaFile(filepath.Join(dir, "plain.in")); err != nil || h != FrozenPlainSHA {
		return errors.New("plain.in digest mismatch")
	}
	if h, err := shaFile(filepath.Join(dir, "local.in")); err != nil || h != FrozenLocalSHA {
		return errors.New("local.in digest mismatch")
	}

	resFolder := filepath.Join(dir, "..", "..", "flash", "results")
	moreRows, err := readJSONLines(filepath.Join(resFolder, "extended.jsonl"))
	if err != nil {
		return err
	}
	qwenRows, err := readJSONLines(filepath.Join(resFolder, "qwen.jsonl"))
	if err != nil {
		return err
	}
	var expectedMoreIDs []string
	for _, r := range qwenRows {
		var id string
		var toks []int
		if err := json.Unmarshal(r[0], &id); err != nil {
			return err
		}
		if err := json.Unmarshal(r[2], &toks); err != nil {
			return err
		}
		if len(toks) == 20 {
			expectedMoreIDs = append(expectedMoreIDs, id)
		}
	}
	longAns := map[string]string{}
	if len(moreRows) != len(expectedMoreIDs) || len(moreRows) != 28 {
		return errors.New("extended.jsonl row count mismatch")
	}
	for i, r := range moreRows {
		var id, ans string
		var toks []int
		if err := json.Unmarshal(r[0], &id); err != nil {
			return err
		}
		if err := json.Unmarshal(r[2], &toks); err != nil {
			return err
		}
		if err := json.Unmarshal(r[3], &ans); err != nil {
			return err
		}
		if id != expectedMoreIDs[i] || len(toks) > 256 {
			return errors.New("extended.jsonl entry invalid")
		}
		longAns[id] = ans
	}

	var queries []beamQuery
	if err := loadJSONFile(filepath.Join(dir, "..", "beam", "queries.json"), &queries); err != nil {
		return err
	}
	var bIdx beamIndex
	if err := loadJSONFile(filepath.Join(dir, "..", "beam", "index.json"), &bIdx); err != nil {
		return err
	}
	loadAxes := bIdx.Axes
	graph := bIdx.Graph

	noise := make([]int, len(targets))
	totalNoise := 0
	for i, t := range targets {
		for j, cardIdx := range t {
			if graph[cardIdx].Lane != queries[i].Hints[j] {
				noise[i]++
				totalNoise++
			}
		}
	}
	if totalNoise != 43 {
		return fmt.Errorf("expected 43 total noise, got %d", totalNoise)
	}

	letters := [3]string{"PQR", "XYZ", "ABC"}
	results := map[string]any{}
	type pairedRec struct {
		exact []bool
		joint []bool
	}
	paired := map[string]pairedRec{}

	scoreOne := func(name string, extended bool) error {
		tag := name
		if extended {
			tag += "-extended"
		}
		var data modelDataDoc
		if err := loadJSONFile(filepath.Join(dir, tag+".json"), &data); err != nil {
			return err
		}
		resPath := filepath.Join(resFolder, name+".jsonl")
		fileDigest, err := shaFile(resPath)
		if err != nil || fileDigest != data.Digest {
			return fmt.Errorf("%s digest mismatch", name)
		}
		rawRows, err := readJSONLines(resPath)
		if err != nil {
			return err
		}
		if len(rawRows) != len(keys) {
			return fmt.Errorf("%s row count %d != %d", name, len(rawRows), len(keys))
		}

		metrics := map[string]int{}
		direction := map[[2]string]string{}
		ranked := map[[2]string][]string{}
		routes := map[[4]int][]int{}

		for i, job := range keys {
			row := rawRows[i]
			var rowID, ansStr string
			if err := json.Unmarshal(row[0], &rowID); err != nil {
				return err
			}
			if err := json.Unmarshal(row[3], &ansStr); err != nil {
				return err
			}
			if job.ID != rowID || job.ID != retrieve.Digest([]byte(job.Text)) {
				return fmt.Errorf("job %d id mismatch", i)
			}
			answer := ansStr
			if extended && name == "qwen" {
				if extAns, ok := longAns[rowID]; ok {
					answer = extAns
				}
			}
			if name == "deepseek" {
				var modelName, finishReason string
				var usage struct {
					ReasoningTokens int `json:"reasoning_tokens"`
				}
				if err := json.Unmarshal(row[1], &modelName); err != nil {
					return err
				}
				if err := json.Unmarshal(row[2], &finishReason); err != nil {
					return err
				}
				if err := json.Unmarshal(row[4], &usage); err != nil {
					return err
				}
				if modelName != AdaModel || finishReason != "stop" || usage.ReasoningTokens != 0 {
					return fmt.Errorf("deepseek metadata invalid at row %d", i)
				}
			}

			switch job.Kind {
			case "direction":
				var k [2]string
				if err := json.Unmarshal(job.Key, &k); err != nil {
					return err
				}
				label := tidy(answer)
				if extended && dirPrefixRe.MatchString(label) {
					label = label[:1]
				}
				opt := [2]string{"sent", "received"}
				if strings.HasPrefix(k[1], "received") {
					opt = [2]string{"received", "sent"}
				}
				picked := ""
				if label == "a" {
					picked = opt[0]
				} else if label == "b" {
					picked = opt[1]
				}
				direction[k] = picked
				wantDir := "sent"
				if strings.Contains(k[0], "upstream") {
					wantDir = "received"
				}
				if picked == wantDir {
					metrics["directions"]++
				} else {
					metrics["directions"] += 0
				}
				if picked != "" {
					metrics["validDirections"]++
				} else {
					metrics["validDirections"] += 0
				}
			case "arrow":
				var k [4]int
				if err := json.Unmarshal(job.Key, &k); err != nil {
					return err
				}
				re := arrowFullRe[k[3]]
				if extended {
					re = arrowSearchRe[k[3]]
				}
				m := re.FindStringSubmatch(strings.TrimSpace(answer))
				var val []int
				if len(m) == 4 {
					val = []int{
						strings.IndexByte(letters[0], m[1][0]),
						strings.IndexByte(letters[1], m[2][0]),
						strings.IndexByte(letters[2], m[3][0]),
					}
				}
				routeKey := fmt.Sprintf("%d,%d,%d,%d", k[0], k[1], k[2], k[3])
				wantRoute := data.Routes[routeKey]
				if (val == nil) != (wantRoute == nil) || (val != nil && !intSlicesEqual(val, wantRoute)) {
					return fmt.Errorf("route mismatch for %s key %s", tag, routeKey)
				}
				routes[k] = val
				if m != nil {
					metrics["validArrow"]++
				} else {
					metrics["validArrow"] += 0
				}
				if val != nil && intSlicesEqual(val, solve(k[:3], k[3])) {
					metrics["correctArrow"]++
				} else {
					metrics["correctArrow"] += 0
				}
			default:
				var k string
				if err := json.Unmarshal(job.Key, &k); err != nil {
					return err
				}
				var choices []string
				if job.Kind == "single" {
					choices = []string{tidy(answer)}
				} else {
					parts := strings.Split(tidy(answer), ",")
					if len(parts) > 3 {
						parts = parts[:3]
					}
					for _, p := range parts {
						choices = append(choices, strings.TrimSpace(p))
					}
				}
				ranked[[2]string{job.Kind, k}] = choices
				wantWord := vocab[k]
				if len(choices) > 0 && wantWord == choices[0] {
					metrics[job.Kind+"Top1"]++
				} else {
					metrics[job.Kind+"Top1"] += 0
				}
				inAny := false
				for _, c := range choices {
					if c == wantWord {
						inAny = true
						break
					}
				}
				if inAny {
					metrics[job.Kind+"Any"]++
				} else {
					metrics[job.Kind+"Any"] += 0
				}
				_, afterOpt, _ := strings.Cut(job.Text, "Options: ")
				optLine, _, _ := strings.Cut(afterOpt, "\n")
				allowedSet := map[string]bool{}
				for _, w := range strings.Split(optLine, ", ") {
					allowedSet[w] = true
				}
				uniq := map[string]bool{}
				allAllowed := true
				for _, t := range choices {
					uniq[t] = true
					if !allowedSet[t] {
						allAllowed = false
					}
				}
				wantUniq := 3
				if job.Kind == "single" {
					wantUniq = 1
				}
				if len(uniq) == wantUniq && allAllowed {
					metrics[job.Kind+"Complete"]++
				} else {
					metrics[job.Kind+"Complete"] += 0
				}
			}
		}
		if len(routes) != 81 {
			return errors.New("expected 81 routes")
		}
		sealedDigest, err := shaFile(filepath.Join(dir, tag+".json"))
		if err != nil {
			return err
		}

		oracle := 0
		for _, t := range targets {
			turns := [3]int{cards[t[0]].Turn, cards[t[1]].Turn, cards[t[2]].Turn}
			for s := 0; s < 3; s++ {
				if r := routes[[4]int{turns[0], turns[1], turns[2], s}]; r != nil && intSlicesEqual(r, solve(turns[:], s)) {
					oracle++
				}
			}
		}

		tagObj := map[string]any{
			"isolated": metrics,
			"digest":   data.Digest,
			"sealed":   sealedDigest,
			"oracle":   oracle,
		}

		for d, panel := range []string{"original", "reworded"} {
			panelObj := map[string]any{}
			for mode, rows := range data.Panels[panel] {
				counts := map[string]int{
					"exact":      0,
					"clean":      0,
					"cleanHits":  0,
					"missOneBad": 0,
					"missTwoBad": 0,
					"covered":    0,
					"completed":  0,
					"joint":      0,
					"endpoint":   0,
					"valid":      0,
				}
				if mode == "twelve" {
					counts["recovered"] = 0
					counts["lost"] = 0
				}
				exact := make([]bool, len(rows))
				joint := make([]bool, 0, len(rows)*3)

				for i, row := range rows {
					t := targets[i]
					path := row.Path
					paths := row.Alternatives
					if !((path == nil && len(paths) == 0) || (len(paths) > 0 && intSlicesEqual(path, paths[0]))) {
						return fmt.Errorf("%s/%s/%s[%d] path != alternatives[0]", tag, panel, mode, i)
					}
					seenAlt := map[[3]int]bool{}
					for _, p := range paths {
						if len(p) != 3 {
							return errors.New("alternative path len != 3")
						}
						key3 := [3]int{p[0], p[1], p[2]}
						if seenAlt[key3] {
							return errors.New("duplicate alternative path")
						}
						seenAlt[key3] = true

						clues := queries[i].Description[d]
						rankKind := "rank"
						if mode == "single" {
							rankKind = "single"
						}
						for j, idx := range p {
							if idx < 0 || idx >= 4096 {
								return errors.New("card index out of bounds")
							}
							for a, clue := range clues {
								term := loadAxes[a][(idx>>(8-4*a))&15]
								allowedTerms := ranked[[2]string{rankKind, clue}]
								found := false
								for _, cand := range allowedTerms {
									if cand == term {
										found = true
										break
									}
								}
								if !found {
									return fmt.Errorf("term %s not in model choices", term)
								}
							}
							if j < 2 {
								refs := cards[idx].Refs
								pick := direction[[2]string{queries[i].Goal, refs[0].Relation}]
								if pick == "" {
									return errors.New("missing direction pick")
								}
								var chosen *retrieve.CardRef
								for rIdx := range refs {
									if strings.HasPrefix(refs[rIdx].Relation, pick) {
										chosen = &refs[rIdx]
									}
								}
								if chosen == nil {
									return errors.New("no ref matching picked direction")
								}
								nextClues := make([]string, len(chosen.Names))
								for k, w := range chosen.Names {
									if d == 1 {
										nextClues[k] = alternate[w]
									} else {
										nextClues[k] = labels[w]
									}
								}
								clues = nextClues
							}
						}
					}

					hit := path != nil && intSlicesEqual(path, t)
					exact[i] = hit
					if hit {
						counts["exact"]++
					}
					noiseOutcome, err := policy.ClassifyNoise(hit, noise[i] == 0, noise[i] == 1, noise[i] == 2)
					if err != nil {
						return err
					}
					switch noiseOutcome {
					case policy.NoiseOutcomeNoiseCleanHit:
						counts["clean"]++
						counts["cleanHits"]++
					case policy.NoiseOutcomeNoiseCleanMiss:
						counts["clean"]++
					case policy.NoiseOutcomeNoiseMissOneBad:
						counts["missOneBad"]++
					case policy.NoiseOutcomeNoiseMissTwoBad:
						counts["missTwoBad"]++
					}
					if mode == "twelve" {
						blankPath := data.Panels[panel]["blank"][i].Path
						without := blankPath != nil && intSlicesEqual(blankPath, t)
						recOut, err := policy.ClassifyRecovery(hit, without)
						if err != nil {
							return err
						}
						if recOut == policy.RecoveryOutcomeRecRecovered {
							counts["recovered"]++
						} else if recOut == policy.RecoveryOutcomeRecLost {
							counts["lost"]++
						}
					}
					for _, p := range paths {
						if intSlicesEqual(p, t) {
							counts["covered"]++
							break
						}
					}
					if path != nil {
						counts["completed"]++
					}
					targetTurns := []int{cards[t[0]].Turn, cards[t[1]].Turn, cards[t[2]].Turn}
					for s := 0; s < 3; s++ {
						var guess []int
						if path != nil {
							guess = routes[[4]int{cards[path[0]].Turn, cards[path[1]].Turn, cards[path[2]].Turn, s}]
						}
						expected := solve(targetTurns, s)
						jHit := hit && guess != nil && intSlicesEqual(guess, expected)
						joint = append(joint, jHit)
						if jHit {
							counts["joint"]++
						}
						if guess != nil {
							counts["valid"]++
							if guess[len(guess)-1] == expected[len(expected)-1] {
								counts["endpoint"]++
							}
						}
					}
				}
				pairsSum := 0
				for i := 0; i < len(exact); i += 2 {
					if exact[i] && exact[i+1] {
						pairsSum++
					}
				}
				counts["pairs"] = pairsSum
				panelObj[mode] = counts
				if mode == "twelve" {
					paired[tag+"|"+panel] = pairedRec{exact: exact, joint: joint}
				}
			}
			tagObj[panel] = panelObj
		}
		results[tag] = tagObj
		fmt.Fprintf(stdout, "%s oracle %d\n", tag, oracle)
		return nil
	}

	for _, model := range []string{"qwen", "deepseek"} {
		for _, ext := range []bool{false, true} {
			if err := scoreOne(model, ext); err != nil {
				return err
			}
		}
	}

	for _, suffix := range []string{"", "-extended"} {
		for _, panel := range []string{"original", "reworded"} {
			qRec := paired["qwen"+suffix+"|"+panel]
			dRec := paired["deepseek"+suffix+"|"+panel]
			for _, spec := range []struct {
				label string
				a, b  []bool
			}{
				{"paths", qRec.exact, dRec.exact},
				{"joint", qRec.joint, dRec.joint},
			} {
				both, qOnly, fOnly, neither := 0, 0, 0, 0
				for i := range spec.a {
					po, err := policy.ClassifyPaired(spec.a[i], spec.b[i])
					if err != nil {
						return err
					}
					switch po {
					case policy.PairedOutcomePairBoth:
						both++
					case policy.PairedOutcomePairQwenOnly:
						qOnly++
					case policy.PairedOutcomePairFlashOnly:
						fOnly++
					case policy.PairedOutcomePairNeither:
						neither++
					}
				}
				results[panel+suffix+"-"+spec.label] = map[string]int{
					"both":      both,
					"qwenOnly":  qOnly,
					"flashOnly": fOnly,
					"neither":   neither,
				}
			}
		}
	}

	extDigest, err := shaFile(filepath.Join(resFolder, "extended.jsonl"))
	if err != nil {
		return err
	}
	results["extendedDigest"] = extDigest

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(results); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "score.json"), buf.Bytes(), 0o644)
}
