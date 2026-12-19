package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
)

// Preserve the original object field order, including numeric keys. Go maps
// alone would sort "128" ahead of "4", changing the recorded manifest digest.
type entry struct {
	key   string
	value any
}
type object []entry

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o {
		if i != 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(e.key)
		value, err := json.Marshal(e.value)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// The frozen study scores the first maximum on ties. The public
// prediction API can separately abstain on tied counts.
func best(p probability) int {
	pick := 0
	for i, x := range p {
		if x > p[pick] {
			pick = i
		}
	}
	return pick
}

type outputs map[string]probability

func decodeLogits(raw []byte, jobs prompts) (outputs, error) {
	out := make(outputs, len(jobs))
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		var rec []json.RawMessage
		var key string
		var tokens int
		var z []*float64 // null must not be accepted as a zero logit
		if json.Unmarshal(scanner.Bytes(), &rec) != nil || len(rec) != 3 ||
			json.Unmarshal(rec[0], &key) != nil || jobs[key] == "" ||
			json.Unmarshal(rec[1], &tokens) != nil || tokens <= 0 ||
			json.Unmarshal(rec[2], &z) != nil || len(z) != 3 || z[0] == nil || z[1] == nil || z[2] == nil {
			return nil, fmt.Errorf("invalid logit record %d or unknown prompt", len(out)+1)
		}
		if _, exists := out[key]; exists {
			return nil, errors.New("duplicate logits")
		}
		peak := max(*z[0], *z[1], *z[2])
		var p probability
		var total float64
		for j, v := range z {
			p[j] = math.Exp(*v - peak)
			total += p[j]
		}
		for j := range p {
			p[j] /= total
			if p[j] <= 0 {
				return nil, errors.New("logit underflow")
			}
		}
		out[key] = p
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(out) != len(jobs) {
		return nil, errors.New("incomplete recorded logits")
	}
	return out, nil
}

func hit(a, b int) int {
	if a == b {
		return 1
	}
	return 0
}

func mean(x float64) float64 {
	return math.Round(x/questions*1e5) / 1e5
}

type method struct {
	name    string
	predict func(i int) probability
}

type metric struct {
	Correct  int     `json:"correct"`
	Ties     int     `json:"ties"`
	Accuracy float64 `json:"accuracy"`
	Loss     float64 `json:"logLoss"`
}

// Evaluate all three environments against exactly the same choices.
func (p *panel) evaluate(m method) ([3]metric, int) {
	var scores [3]metric
	agreement := 0
	for i, t := range p.answers {
		f := m.predict(i)
		pick := best(f)
		tie := f[pick] == f[(pick+1)%3] || f[pick] == f[(pick+2)%3]
		agreement += hit(pick, p.rows[i].evidence[7].Pick)
		for j, y := range [...]int{t.Natural, t.Shift, t.Noise} {
			v := &scores[j]
			v.Correct += hit(pick, y)
			if tie {
				v.Ties++
			}
			v.Loss -= math.Log(f[y])
		}
	}
	for j := range scores {
		scores[j].Loss = mean(scores[j].Loss)
		scores[j].Accuracy = mean(float64(scores[j].Correct))
	}
	return scores, agreement
}

type check struct {
	Correct int            `json:"correct"`
	Swapped int            `json:"swapped"`
	Agrees  int            `json:"agrees_fari"`
	Delta   int            `json:"paired_difference"`
	P       float64        `json:"cluster_sign_flip"`
	Margins [rooms / 2]int `json:"cluster_margins"`
}

type pair struct {
	Index  int `json:"pair"`
	Base   int `json:"base"`
	Shared int `json:"shared"`
}

// All observations for one pair of rooms move together. Enumerate the
// complete two-sided null distribution instead of sampling random flips.
func paired(d [rooms / 2]int) (int, float64) {
	var delta, tail int
	for _, x := range d {
		delta += x
	}
	const patterns = 1 << (rooms / 2)
	for signs := range patterns {
		sum := delta
		for i, v := range d {
			if signs&(1<<i) != 0 {
				sum -= 2 * v
			}
		}
		if sum*sum >= delta*delta {
			tail++
		}
	}
	return delta, float64(tail) / patterns
}

func (p *panel) compare(base, arm method) (check, []pair) {
	var c check
	proof := make([]pair, questions)
	for i, t := range p.answers {
		pick := best(arm.predict(i))
		g := pair{p.rows[i].room / 2, hit(best(base.predict(i)), t.Natural), hit(pick, t.Natural)}
		c.Margins[g.Index] += g.Shared - g.Base
		c.Correct += g.Shared
		c.Swapped += hit(best(arm.predict(i^1)), t.Natural)
		c.Agrees += hit(pick, p.rows[i].evidence[4].Pick)
		proof[i] = g
	}
	c.Delta, c.P = paired(c.Margins)
	return c, proof
}

func (p *panel) counter(level int) method {
	return method{"fari" + strconv.Itoa(sizes[level]), func(i int) probability { return p.rows[i].evidence[level].Probs }}
}

func (p *panel) score(out outputs, manifestHash, logitsHash string) (object, object, []pair) {
	plain := method{"qwen", func(i int) probability { return out[p.rows[i].plain] }}
	raw := method{"qwenShared", func(i int) probability { return out[p.rows[i].raw] }}
	methods := []method{plain, raw,
		{"swapped", func(i int) probability { return raw.predict(i ^ 1) }},
		{"uniform", func(i int) probability { return probability{1.0 / 3, 1.0 / 3, 1.0 / 3} }},
	}
	base, proof := p.compare(plain, raw)
	checks := object{{"informed", base}}
	if p.name == "confirm" {
		advice := method{"advice", func(i int) probability { return out[p.rows[i].advice] }}
		rates := method{"rates", func(i int) probability { return out[p.rows[i].rates] }}
		for _, m := range []method{advice, rates} {
			methods = append(methods, m, method{m.name + "Swapped", func(i int) probability { return m.predict(i ^ 1) }})
		}
		for _, m := range []method{rates, advice} {
			c, _ := p.compare(plain, m)
			checks = append(checks, entry{m.name, c})
		}
	}
	for level := range 5 {
		methods = append(methods, p.counter(level))
	}
	var scores [3]object
	for _, m := range methods {
		s, _ := p.evaluate(m)
		for j, x := range s {
			scores[j] = append(scores[j], entry{m.name, x})
		}
	}
	report := object{{"n", questions}, {"prompts", len(out)}, {"manifest", manifestHash}, {"logits", logitsHash},
		{"change", base.Delta}, {"p", base.P}, {"byPair", base.Margins},
		{"natural", scores[0]}, {"shift", scores[1]}, {"noise", scores[2]}}
	return report, checks, proof
}

func (p *panel) scaleRows() [questions]object {
	var rows [questions]object
	for i, x := range p.rows {
		var stages object
		for j := 4; j < len(sizes); j++ {
			stages = append(stages, entry{strconv.Itoa(sizes[j]), x.evidence[j]})
		}
		rows[i] = object{{"key", x.large}, {"bySize", stages}}
	}
	return rows
}

func (p *panel) scale(out outputs) (object, error) {
	data, err := json.Marshal(p.scaleRows())
	if err != nil {
		return nil, err
	}
	report := object{{"contributors", rooms * 4096}, {"perRoom", 4096}, {"examples", rooms * 4096 * 12},
		{"n", questions}, {"prompts", len(out)}, {"dataSHA", digest(append(data, '\n'))}}
	methods := []method{
		{"qwen4096", func(i int) probability { return out[p.rows[i].large] }},
		{"swapped4096", func(i int) probability { return out[p.rows[i^1].large] }},
	}
	for j := 4; j < len(sizes); j++ {
		methods = append(methods, p.counter(j))
	}
	for _, m := range methods {
		s, agreement := p.evaluate(m)
		report = append(report, entry{m.name, object{{"natural", s[0].Correct}, {"shift", s[1].Correct}, {"noise", s[2].Correct}, {"loss", s[0].Loss}, {"agreement", agreement}}})
	}
	return report, nil
}
