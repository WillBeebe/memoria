package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/bank"
)

const (
	rooms     = 32
	questions = 256
	suffixes  = 9
)

var sizes = [...]int{1, 4, 16, 64, 128, 512, 2048, 4096}

type study struct {
	name, prefix                    string
	split, rule, train, test, noise rng
}

// The original experiments used independent Park–Miller streams.
var pilot = study{"pilot", "room", 11903, 563993, 8731, 774117, 188921}
var confirm = study{"confirm", "second", 639081, 829121, 879253, 318011, 901213}

type rng int64

func (r *rng) pick(n int) int {
	*r = *r * 16807 % 2147483647
	return int(*r * rng(n) / 2147483647)
}

func (r *rng) outcome(mode int) int {
	if r.pick(4) != 0 {
		return mode
	}
	return (mode + 1 + r.pick(2)) % 3
}

type question struct {
	Room   string `json:"room"`
	Prefix string `json:"prefix"`
}

type truth struct {
	Natural int `json:"natural"`
	Shift   int `json:"shift"`
	Noise   int `json:"noise"`
}

type probability = [3]float64

type forecast struct {
	Counts [3]int      `json:"counts"`
	Probs  probability `json:"probs"`
	Pick   int         `json:"pick"`
}

type row struct {
	room, history                    int
	evidence                         [len(sizes)]forecast
	plain, raw, rates, advice, large string
}

type panel struct {
	name           string
	queries        [questions]question
	rows           [questions]row
	answers        [questions]truth
	versions, tree map[string]object
}

// Full histories, including both rooms in each pair, remain out of sample.
// Only suffixes may overlap. The follow-up grows the original 128-writer
// snapshots from a separate sampling stream and retains its answer key.
func simulate(dir string, s study) (*panel, error) {
	p := &panel{name: s.name, versions: make(map[string]object), tree: make(map[string]object)}
	var held [729]bool
	for i := 0; i < questions; i += 2 {
		h := s.split.pick(len(held))
		for held[h] {
			h = s.split.pick(len(held))
		}
		held[h] = true
		for side := 0; side < 2; side++ {
			j := i + side
			p.rows[j] = row{room: j % rooms, history: h}
			p.queries[j] = question{fmt.Sprintf("%s%02d", s.prefix, j%rooms), fmt.Sprintf("%06s", strconv.FormatInt(int64(h), 3))}
		}
	}

	var modes [rooms][suffixes]int
	extended := rng(3178823)
	for room := range rooms {
		for i := range suffixes {
			modes[room][i] = s.rule.pick(3)
		}
		name := p.queries[room].Room
		base := ""
		start := 0
		var totals [suffixes][3]int
		for level, n := range sizes {
			stream := &s.train
			if n > 128 {
				if s.name == "pilot" {
					break
				}
				stream = &extended
			}
			batches := make([]bank.Batch, n-start)
			for j := range batches {
				b := &batches[j]
				b.ID = fmt.Sprintf("%s_%d", name, start+j)
				for i := range b.Events {
					h := stream.pick(len(held))
					for held[h] {
						h = stream.pick(len(held))
					}
					k := h % suffixes
					y := stream.outcome(modes[room][k])
					b.Events[i] = bank.Event{A: k / 3, B: k % 3, Outcome: y}
					totals[k][y]++
				}
			}
			version, err := bank.Publish(dir, name, base, batches)
			if err != nil {
				return nil, err
			}
			r, err := bank.Open(os.DirFS(dir), name, version)
			if err != nil {
				return nil, err
			}
			// Recount independently of serialization and query all cells,
			// including those without a held-out question at this level.
			var table [suffixes]forecast
			for k, counts := range totals {
				f, err := r.Query(k/3, k%3)
				if err != nil {
					return nil, err
				}
				if f.Writers != n || f.Counts != counts {
					return nil, fmt.Errorf("%s/%d: wrong counts at %d", name, n, k)
				}
				for c, x := range counts {
					if f.Probabilities[c] != float64(x+1)/float64(counts[0]+counts[1]+counts[2]+3) {
						return nil, fmt.Errorf("%s/%d: probability mismatch", name, n)
					}
				}
				table[k] = forecast{counts, f.Probabilities, best(f.Probabilities)}
			}
			for i := room; i < questions; i += rooms {
				x := &p.rows[i]
				x.evidence[level] = table[x.history%suffixes]
			}
			field := entry{strconv.Itoa(n), version}
			if n <= 128 {
				p.versions[name] = append(p.versions[name], field)
			}
			if n >= 128 {
				p.tree[name] = append(p.tree[name], field)
			}
			base, start = version, n
		}
	}
	for i, x := range p.rows {
		m := modes[x.room][x.history%suffixes]
		p.answers[i] = truth{s.test.outcome(m), s.test.outcome((m + 1) % 3), s.noise.pick(3)}
	}
	return p, nil
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

type prompts map[string]string

func (p *panel) promptKeys() (prompts, prompts, error) {
	jobs := make(prompts)
	var large prompts
	if p.name == "confirm" {
		large = make(prompts)
	}
	for i, q := range p.queries {
		if err := prepare(q, &p.rows[i], jobs, large); err != nil {
			return nil, nil, err
		}
		if i%2 == 1 && (p.rows[i].plain != p.rows[i-1].plain || q.Room == p.queries[i-1].Room) {
			return nil, nil, fmt.Errorf("invalid matched prompt pair %d", i/2)
		}
	}
	return jobs, large, nil
}

func (jobs prompts) key(prompt string) string {
	k := digest([]byte(prompt))
	jobs[k] = prompt
	return k
}

// The prompt digest binds the recorded logits to the exact reader input.
// There is no room name, seed or correct answer in any prompt.
func prepare(q question, x *row, jobs, large prompts) error {
	history := strings.NewReplacer("0", "A", "1", "B", "2", "C").Replace(q.Prefix)
	symbols := strings.Join(strings.Split(history, ""), " ")
	stem := "Predict the next symbol. Last six: " + symbols + "."
	end := " Answer A, B or C only."
	x.plain = jobs.key(stem + end)
	f := x.evidence[4]
	c := f.Counts
	x.raw = jobs.key(stem + fmt.Sprintf(" Previous outcomes following the same last two symbols: A=%d, B=%d, C=%d.", c[0], c[1], c[2]) + end)
	if large == nil {
		return nil
	}
	x.advice = jobs.key(fmt.Sprintf("Last six: %s. The learned Fari forecast for this pattern is %c. Predict the most likely next symbol using that evidence.", symbols, "ABC"[f.Pick]) + end)
	for _, req := range []struct {
		f    forecast
		jobs prompts
		key  *string
	}{
		{f, jobs, &x.rates}, {x.evidence[7], large, &x.large},
	} {
		prompt, _, err := bank.Prompt(history, req.f.Counts, 0)
		if err != nil {
			return err
		}
		if prompt == nil {
			return fmt.Errorf("missing frequencies for %q", q.Prefix)
		}
		*req.key = req.jobs.key(*prompt)
	}
	return nil
}

func (p *panel) manifest() ([]byte, error) {
	q, err := json.Marshal(p.queries)
	if err != nil {
		return nil, err
	}
	a, err := json.Marshal(p.answers)
	if err != nil {
		return nil, err
	}
	return json.Marshal(object{
		{"schema", bank.Schema}, {"writers", rooms * 128}, {"observations", rooms * 128 * 12},
		{"versions", p.versions}, {"queries", digest(q)}, {"answers", digest(a)},
	})
}
