package shift

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/shift/internal/policy"
)

var Sources = []string{"s0", "s1", "s2", "s3"}

const (
	ExpectedTopicSHA = "c838964d8d3da5e9edcbd721855f8dad5d74c2522557695f41f9495fe833d39b"
	ExpectedPickSHA  = "e6e643ee30e2cb237897169810af4b7b819d20ed3f111a4bed9a9ca145f2c2b7"
)

type Event struct {
	Best    string   `json:"best"`
	Outcome int      `json:"outcome"`
	Reports []int    `json:"reports"`
}

type World struct {
	History [][]Event `json:"history"`
	Before  [][]Event `json:"before"`
	Stable  [][]Event `json:"stable"`
	Rotate  [][]Event `json:"rotate"`
	Fail    [][]Event `json:"fail"`
	Recover [][]Event `json:"recover"`
}

func (w World) PhaseEvents(phase string) [][]Event {
	switch phase {
	case "before":
		return w.Before
	case "stable":
		return w.Stable
	case "rotate":
		return w.Rotate
	case "fail":
		return w.Fail
	case "recover":
		return w.Recover
	default:
		return nil
	}
}

type Job struct {
	ID      string   `json:"id"`
	Options []string `json:"options"`
}

type Question struct {
	Q   string `json:"q"`
	Job Job    `json:"job"`
}

type LayoutRecord struct {
	Questions []Question `json:"questions"`
	Labels    [][]string `json:"labels"`
}

type RequestRow struct {
	Topic    *string            `json:"topic"`
	Bank     map[string]*string `json:"bank"`
	Window   *Job               `json:"window"`
	Lifetime *Job               `json:"lifetime"`
}

type RequestWorld map[string][][]RequestRow

type StartBase struct {
	Rows [][]json.RawMessage `json:"rows"`
}

type StartSnap struct {
	Base  StartBase `json:"base"`
	Tails []string  `json:"tails"`
}

type SelectionWorld map[string][][]map[string]*string

type Context struct {
	Root        string
	Logs        string
	Topics      []string
	Held        []World
	Layout      [][]LayoutRecord
	Requests    []RequestWorld
	Start       []StartSnap
	TopicText   map[string]string
	TopicAnswer map[string]string
	PickText    map[string]string
	PickAnswer  map[string]string
}

func LoadContext(root, logs, questionsPath string) (*Context, error) {
	topics, err := readTopLevelKeys(questionsPath)
	if err != nil {
		return nil, fmt.Errorf("read topics: %w", err)
	}
	ctx := &Context{
		Root:   root,
		Logs:   logs,
		Topics: topics,
	}
	if err := loadJSON(filepath.Join(root, "held.json"), &ctx.Held); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "layout.json"), &ctx.Layout); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "requests.json"), &ctx.Requests); err != nil {
		return nil, err
	}
	if err := loadJSON(filepath.Join(root, "start.json"), &ctx.Start); err != nil {
		return nil, err
	}
	if len(ctx.Held) != 12 || len(ctx.Layout) != 12 || len(ctx.Requests) != 12 || len(ctx.Start) != 12 {
		return nil, fmt.Errorf("expected 12 worlds across held/layout/requests/start, got %d/%d/%d/%d",
			len(ctx.Held), len(ctx.Layout), len(ctx.Requests), len(ctx.Start))
	}
	ctx.TopicText, ctx.TopicAnswer, err = collect(root, logs, "topic", ExpectedTopicSHA)
	if err != nil {
		return nil, err
	}
	ctx.PickText, ctx.PickAnswer, err = collect(root, logs, "pick", ExpectedPickSHA)
	if err != nil {
		return nil, err
	}
	return ctx, nil
}

func readTopLevelKeys(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("expected JSON object")
	}
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, err
		}
		ks, ok := k.(string)
		if !ok {
			return nil, errors.New("expected string key")
		}
		keys = append(keys, ks)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

func loadJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func FileSHA256(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func collect(root, logs, name, expected string) (map[string]string, map[string]string, error) {
	inPath := filepath.Join(root, name+".in")
	gotSHA, err := FileSHA256(inPath)
	if err != nil {
		return nil, nil, err
	}
	if gotSHA != expected {
		return nil, nil, fmt.Errorf("%s digest mismatch: got %s want %s", inPath, gotSHA, expected)
	}
	inBytes, err := os.ReadFile(inPath)
	if err != nil {
		return nil, nil, err
	}
	prompts := make(map[string]string)
	var promptOrder []string
	for _, line := range splitLines(inBytes) {
		var pair [2]string
		if err := json.Unmarshal(line, &pair); err != nil {
			return nil, nil, fmt.Errorf("parse %s.in line: %w", name, err)
		}
		key, text := pair[0], pair[1]
		sum := sha256.Sum256([]byte(text))
		if hex.EncodeToString(sum[:]) != key {
			return nil, nil, fmt.Errorf("prompt key hash mismatch for %s", key)
		}
		if _, exists := prompts[key]; exists {
			return nil, nil, fmt.Errorf("duplicate prompt key %s", key)
		}
		parts := strings.Split(text, "<|im_start|>user\n")
		if len(parts) < 2 {
			return nil, nil, fmt.Errorf("missing user delimiter in %s", key)
		}
		userPart := strings.Split(parts[1], "<|im_end|>")[0]
		prompts[key] = userPart
		promptOrder = append(promptOrder, key)
	}

	logBytes, err := os.ReadFile(filepath.Join(logs, name+".jsonl"))
	if err != nil {
		return nil, nil, err
	}
	answers := make(map[string]string)
	var answerOrder []string
	for _, line := range splitLines(logBytes) {
		var row []json.RawMessage
		if err := json.Unmarshal(line, &row); err != nil || len(row) != 4 {
			return nil, nil, fmt.Errorf("parse %s.jsonl line", name)
		}
		var key string
		var length int
		var tokens []json.RawMessage
		var answer string
		if err := json.Unmarshal(row[0], &key); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal(row[1], &length); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal(row[2], &tokens); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal(row[3], &answer); err != nil {
			return nil, nil, err
		}
		if length <= 0 || length > 224 || len(tokens) > 20 {
			return nil, nil, fmt.Errorf("invalid reply bounds for %s: len=%d tokens=%d", key, length, len(tokens))
		}
		if _, exists := answers[key]; exists {
			return nil, nil, fmt.Errorf("duplicate answer key %s", key)
		}
		answers[key] = strings.TrimSpace(answer)
		answerOrder = append(answerOrder, key)
	}
	if !slices.Equal(answerOrder, promptOrder) {
		return nil, nil, fmt.Errorf("%s answer key order does not match prompts", name)
	}
	return prompts, answers, nil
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

func Decode(answers map[string]string, job Job) *string {
	ans := answers[job.ID]
	const letters = "ABCD"
	for i := 0; i < len(letters) && i < len(job.Options); i++ {
		if ans == letters[i:i+1] {
			val := job.Options[i]
			return &val
		}
	}
	return nil
}

func sumLast(bits []int, n int) int {
	start := 0
	if n > 0 && len(bits) > n {
		start = len(bits) - n
	}
	total := 0
	for _, b := range bits[start:] {
		total += b
	}
	return total
}

func winner(group map[string][]int, n int) string {
	best := Sources[0]
	bestVal := sumLast(group[best], n)
	for _, s := range Sources[1:] {
		v := sumLast(group[s], n)
		if v > bestVal {
			bestVal = v
			best = s
		}
	}
	return best
}

func updateHistory(topics []string, history map[string]map[string][]int, tick []Event) error {
	if len(tick) != 3 {
		return fmt.Errorf("expected 3 events in tick, got %d", len(tick))
	}
	for i, topic := range topics {
		ev := tick[i]
		if len(ev.Reports) != 4 {
			return fmt.Errorf("expected 4 reports, got %d", len(ev.Reports))
		}
		for j, s := range Sources {
			hit := 0
			if ev.Reports[j] == ev.Outcome {
				hit = 1
			}
			history[topic][s] = append(history[topic][s], hit)
		}
	}
	return nil
}

func strPtr(s string) *string { return &s }

func equalStrMap(a, b map[string]*string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			return false
		}
		if (va == nil) != (vb == nil) {
			return false
		}
		if va != nil && *va != *vb {
			return false
		}
	}
	return true
}

func equalStrPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func parsePhase(name string) policy.Phase {
	switch name {
	case "before":
		return policy.PhaseBefore
	case "stable":
		return policy.PhaseStable
	case "rotate":
		return policy.PhaseRotate
	case "fail":
		return policy.PhaseFail
	case "recover":
		return policy.PhaseRecover
	default:
		return 0
	}
}

func (ctx *Context) Audit() ([]SelectionWorld, error) {
	var sealed []SelectionWorld
	if err := loadJSON(filepath.Join(ctx.Root, "selections.json"), &sealed); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	phaseNames := []string{"before", "stable", "rotate", "fail", "recover"}

	for i, world := range ctx.Held {
		oldBest := make([]string, 3)
		newBest := make([]string, 3)
		oldSet := make(map[string]struct{})
		for d := 0; d < 3; d++ {
			oldBest[d] = world.History[0][d].Best
			newBest[d] = world.Rotate[0][d].Best
			oldSet[oldBest[d]] = struct{}{}
		}
		if len(oldSet) != 3 {
			return nil, fmt.Errorf("world %d: expected 3 distinct old best sources", i)
		}
		if newBest[0] != oldBest[1] || newBest[1] != oldBest[2] || newBest[2] != oldBest[0] {
			return nil, fmt.Errorf("world %d: rotate best does not match cyclic shift", i)
		}
		var generalist string
		for _, s := range Sources {
			if _, ok := oldSet[s]; !ok {
				generalist = s
			}
		}
		if generalist == "" || len(world.History) != 64 {
			return nil, fmt.Errorf("world %d: invalid generalist or history len %d", i, len(world.History))
		}
		if len(world.Stable) != len(world.Rotate) || len(world.Stable) != len(world.Fail) {
			return nil, fmt.Errorf("world %d: mismatched fork lengths", i)
		}
		for k := range world.Stable {
			a, b, c := world.Stable[k], world.Rotate[k], world.Fail[k]
			for d := 0; d < 3; d++ {
				if a[d].Outcome != b[d].Outcome || a[d].Outcome != c[d].Outcome {
					return nil, fmt.Errorf("world %d tick %d topic %d: outcome mismatch", i, k, d)
				}
				for j, s := range Sources {
					if s != oldBest[d] && a[d].Reports[j] != c[d].Reports[j] {
						return nil, fmt.Errorf("world %d tick %d topic %d: fail mismatch", i, k, d)
					}
					if s != oldBest[d] && s != newBest[d] && a[d].Reports[j] != b[d].Reports[j] {
						return nil, fmt.Errorf("world %d tick %d topic %d: rotate mismatch", i, k, d)
					}
				}
			}
		}

		h := make(map[string]map[string][]int, len(ctx.Topics))
		for _, topic := range ctx.Topics {
			h[topic] = make(map[string][]int, len(Sources))
			for _, s := range Sources {
				h[topic][s] = make([]int, 0, 128)
			}
		}
		for _, tick := range world.History {
			if err := updateHistory(ctx.Topics, h, tick); err != nil {
				return nil, err
			}
		}

		snap := ctx.Start[i]
		if len(snap.Base.Rows) != len(snap.Tails) {
			return nil, fmt.Errorf("world %d: start rows/tails len mismatch", i)
		}
		for idx, rawRow := range snap.Base.Rows {
			if len(rawRow) != 4 {
				return nil, fmt.Errorf("world %d: start row len %d", i, len(rawRow))
			}
			var scope, s string
			var won, lost int
			if err := json.Unmarshal(rawRow[0], &scope); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(rawRow[1], &s); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(rawRow[2], &won); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(rawRow[3], &lost); err != nil {
				return nil, err
			}
			bits := h[strings.TrimPrefix(scope, "domain.")][s]
			if sumLast(bits, 0) != won || len(bits) != won+lost {
				return nil, fmt.Errorf("world %d: snapshot count mismatch", i)
			}
			tailBits := bits
			if len(tailBits) > 32 {
				tailBits = tailBits[len(tailBits)-32:]
			}
			var sb strings.Builder
			for _, b := range tailBits {
				if b == 1 {
					sb.WriteByte('1')
				} else {
					sb.WriteByte('0')
				}
			}
			if snap.Tails[idx] != sb.String() {
				return nil, fmt.Errorf("world %d: snapshot tail mismatch", i)
			}
		}

		frozen := make(map[string]string, len(ctx.Topics))
		guard := make(map[string]string, len(ctx.Topics))
		for _, t := range ctx.Topics {
			w := winner(h[t], 0)
			frozen[t] = w
			guard[t] = w
		}
		var fork map[string]map[string][]int
		var incumbents map[string]string

		for _, phaseName := range phaseNames {
			ph := parsePhase(phaseName)
			forks, err := policy.ForksFromBefore(ph)
			if err != nil {
				return nil, err
			}
			if forks {
				h = make(map[string]map[string][]int, len(ctx.Topics))
				for t, grp := range fork {
					h[t] = make(map[string][]int, len(Sources))
					for s, v := range grp {
						cp := make([]int, len(v))
						copy(cp, v)
						h[t][s] = cp
					}
				}
				guard = make(map[string]string, len(incumbents))
				for k, v := range incumbents {
					guard[k] = v
				}
			}
			phaseTicks := world.PhaseEvents(phaseName)
			expectedLen, err := policy.PhaseLength(ph)
			if err != nil {
				return nil, err
			}
			if uint64(len(phaseTicks)) != expectedLen {
				return nil, fmt.Errorf("world %d phase %s: len=%d want %d", i, phaseName, len(phaseTicks), expectedLen)
			}
			offsetU64, err := policy.PhaseOffset(ph)
			if err != nil {
				return nil, err
			}
			offset := int(offsetU64)
			targetRole, err := policy.ExpectedTarget(ph)
			if err != nil {
				return nil, err
			}

			for j, tick := range phaseTicks {
				t := offset + j
				for d, topic := range ctx.Topics {
					var expected string
					switch targetRole {
					case policy.TargetRoleGeneralist:
						expected = generalist
					case policy.TargetRoleNew:
						expected = newBest[d]
					default:
						expected = oldBest[d]
					}
					if tick[d].Best != expected {
						return nil, fmt.Errorf("world %d %s[%d][%d]: best=%s want %s", i, phaseName, j, d, tick[d].Best, expected)
					}
					row := ctx.Requests[i][phaseName][j][d]
					record := ctx.Layout[i][d]
					q := record.Questions[t%8]
					order := record.Labels[t]
					sortedOrder := append([]string(nil), order...)
					slices.Sort(sortedOrder)
					if !slices.Equal(sortedOrder, Sources) {
						return nil, fmt.Errorf("world %d %s[%d][%d]: invalid label order", i, phaseName, j, d)
					}
					if t%4 == 0 {
						for col := 0; col < 4; col++ {
							colSet := make(map[string]struct{}, 4)
							for r := 0; r < 4; r++ {
								colSet[record.Labels[t+r][col]] = struct{}{}
							}
							if len(colSet) != 4 {
								return nil, fmt.Errorf("world %d %s[%d][%d]: latin square check failed", i, phaseName, j, d)
							}
						}
					}
					if !strings.Contains(ctx.TopicText[q.Job.ID], q.Q) {
						return nil, fmt.Errorf("world %d %s[%d][%d]: question text missing", i, phaseName, j, d)
					}
					selected := Decode(ctx.TopicAnswer, q.Job)
					if !equalStrPtr(selected, row.Topic) {
						return nil, fmt.Errorf("world %d %s[%d][%d]: decoded topic mismatch", i, phaseName, j, d)
					}

					result := map[string]*string{
						"supplied": strPtr(winner(h[topic], 16)),
					}
					if selected != nil {
						group := h[*selected]
						result["guard"] = strPtr(guard[*selected])
						result["frozen"] = strPtr(frozen[*selected])
						result["all"] = strPtr(winner(group, 0))
						for _, n := range []int{4, 8, 16, 32} {
							result[fmt.Sprintf("w%d", n)] = strPtr(winner(group, n))
						}
					} else {
						for _, k := range []string{"guard", "frozen", "all", "w4", "w8", "w16", "w32"} {
							result[k] = nil
						}
					}
					if !equalStrMap(result, row.Bank) {
						return nil, fmt.Errorf("world %d %s[%d][%d]: bank mismatch", i, phaseName, j, d)
					}

					for _, armSpec := range []struct {
						name  string
						width int
						job   *Job
					}{
						{"window", 16, row.Window},
						{"lifetime", 64 + t, row.Lifetime},
					} {
						if selected == nil {
							if armSpec.job != nil {
								return nil, fmt.Errorf("world %d %s[%d][%d]: expected nil job for %s", i, phaseName, j, d, armSpec.name)
							}
							result[armSpec.name] = nil
							continue
						}
						group := h[*selected]
						if armSpec.job == nil || !slices.Equal(armSpec.job.Options, order) || len(group["s0"]) != 64+t {
							return nil, fmt.Errorf("world %d %s[%d][%d]: job options/len mismatch", i, phaseName, j, d)
						}
						var countParts []string
						const letters = "ABCD"
						for ci, s := range order {
							countParts = append(countParts, fmt.Sprintf("%c=%d", letters[ci], sumLast(group[s], armSpec.width)))
						}
						text := fmt.Sprintf("Which forecaster should we consult for this question?\n%s\nPast correct predictions out of %d per forecaster per row:\n%s: %s\nChoose the forecaster with the best record for the relevant topic. Reply with one letter only: A, B, C or D.",
							q.Q, armSpec.width, *selected, strings.Join(countParts, ", "))
						if text != ctx.PickText[armSpec.job.ID] {
							return nil, fmt.Errorf("world %d %s[%d][%d]: prompt text mismatch for %s", i, phaseName, j, d, armSpec.job.ID)
						}
						seen[armSpec.job.ID] = struct{}{}
						result[armSpec.name] = Decode(ctx.PickAnswer, *armSpec.job)
					}
					if !equalStrMap(result, sealed[i][phaseName][j][d]) {
						return nil, fmt.Errorf("world %d %s[%d][%d]: sealed selection mismatch", i, phaseName, j, d)
					}
				}
				if err := updateHistory(ctx.Topics, h, tick); err != nil {
					return nil, err
				}
				nextGuard := make(map[string]string, len(guard))
				for k, v := range guard {
					nextGuard[k] = v
				}
				for topic, group := range h {
					top := winner(group, 8)
					topWins := sumLast(group[top], 8)
					guardWins := sumLast(group[guard[topic]], 8)
					topAhead := topWins >= guardWins
					lead := uint64(0)
					if topAhead {
						lead = uint64(topWins - guardWins)
					}
					sw, err := policy.GuardSwitch(topAhead, lead)
					if err != nil {
						return nil, err
					}
					if sw {
						nextGuard[topic] = top
					}
				}
				guard = nextGuard
			}
			if phaseName == "before" {
				fork = h
				incumbents = guard
				frozen = make(map[string]string, len(ctx.Topics))
				for _, t := range ctx.Topics {
					frozen[t] = winner(h[t], 0)
				}
			}
		}
	}
	if len(seen) != len(ctx.PickText) {
		return nil, fmt.Errorf("seen pick prompts %d != total %d", len(seen), len(ctx.PickText))
	}
	for k := range ctx.PickText {
		if _, ok := seen[k]; !ok {
			return nil, fmt.Errorf("unseen pick prompt %s", k)
		}
	}
	return sealed, nil
}
