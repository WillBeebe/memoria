package routing

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
)

func TestForecastBoundaries(t *testing.T) {
	v := TeacherVotes{3, 1, 0}
	for _, offset := range []float64{0, 1000} {
		p, err := v.Posterior([3]float64{offset, offset + math.Log(3), offset}, 1)
		if err != nil || math.Abs(p[1]-6.0/11) > 1e-12 {
			t.Fatal(p, err)
		}
	}
	if _, err := v.Posterior([3]float64{}, 0); err == nil {
		t.Fatal("zero temperature")
	}
	if _, err := v.Posterior([3]float64{math.NaN()}, 1); err == nil {
		t.Fatal("invalid logit")
	}
	if _, err := (TeacherVotes{1_000_000, 1, 0}).Posterior([3]float64{}, 1); err == nil {
		t.Fatal("excess votes")
	}
	if LanePenalty(Counts{42, 342}, 1) != 0 || LanePenalty(Counts{339, 45}, 0) != 0 || LanePenalty(Counts{339, 45}, .5) != int(math.Round(5e5*math.Log(7*340.0/52))) {
		t.Fatal("report penalty")
	}
}

// Historical generator from handoff/panel.cjs. Only the held-out histories
// are needed. Rule and answer streams are reconstructed after predictions.
func stream(seed int64) func(int) int {
	return func(n int) int { seed = seed * 16807 % 2147483647; return int(seed * int64(n) / 2147483647) }
}

func TestHandoff(t *testing.T) {
	for _, tt := range []struct {
		dir            string
		rules, answers int64
	}{
		{"../handoff/results/", 453313, 372707}, {"../handoff/results/validation/", 613021, 52213},
	} {
		t.Run(tt.dir, func(t *testing.T) {
			var bank struct{ Counts []TeacherVotes }
			read(t, tt.dir+"votes-16.json", &bank)
			if len(bank.Counts) != 288 {
				t.Fatal("missing cells")
			}
			file, err := os.Open(tt.dir + "bare.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			logits := map[string][3]float64{}
			lines := bufio.NewScanner(file)
			for lines.Scan() {
				var key string
				var scores [3]float64
				row := []any{&key, new(int), &scores}
				if err := json.Unmarshal(lines.Bytes(), &row); err != nil {
					t.Fatal(err)
				}
				logits[key] = scores
			}
			if lines.Err() != nil || len(logits) != 288 {
				t.Fatal("missing recorded student logits", lines.Err())
			}
			split := stream(817321)
			var pool [9][81]string
			for suffix := range pool {
				for i := range pool[suffix] {
					key := []byte("bAAAAAA")
					x := 9*i + suffix
					for j := 6; j >= 1; j-- {
						key[j] += byte(x % 3)
						x /= 3
					}
					pool[suffix][i] = string(key)
				}
				for i := 80; i > 0; i-- {
					j := split(i + 1)
					pool[suffix][i], pool[suffix][j] = pool[suffix][j], pool[suffix][i]
				}
			}

			all := map[string][][3]float64{}
			predict := func(mode string, v TeacherVotes, s [3]float64, temp float64) {
				p, err := v.Posterior(s, temp)
				if err != nil {
					t.Fatal(err)
				}
				all[mode] = append(all[mode], p)
			}
			for cell, v := range bank.Counts {
				if v[0]+v[1]+v[2] != 16 {
					t.Fatal("wrong vote support", cell)
				}
				room := cell / 9
				other := bank.Counts[9*(room^1)+cell%9]
				for j := 0; j < 4; j++ {
					key := pool[cell%9][(4*(room/2)+j)%32]
					s, ok := logits[key]
					if !ok {
						t.Fatal("missing student", key)
					}
					predict("bare", TeacherVotes{}, s, 1)
					predict("teacher16", v, [3]float64{}, 1)
					predict("numeric16", v, s, 1)
					predict("soft16", v, s, 8)
					predict("swap16", other, s, 1)
					predict("mismatch16", other, s, 8)
				}
			}
			type score struct {
				Correct, Shift, Ties int
				Loss                 float64
			}
			var frozen struct {
				Answers string
				Methods map[string]score
			}
			read(t, tt.dir+"score.json", &frozen)
			rules, draw := stream(tt.rules), stream(tt.answers)
			sample := func(k int) int {
				if draw(4) > 0 {
					return k
				}
				return (k + 1 + draw(2)) % 3
			}
			var answers [][2]int
			for range 288 {
				k := rules(3)
				for range 4 {
					answers = append(answers, [2]int{sample(k), sample((k + 1) % 3)})
				}
			}
			raw, err := json.Marshal(answers)
			if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != frozen.Answers {
				t.Fatal("answer digest mismatch", err)
			}
			for mode, predictions := range all {
				var got score
				for i, p := range predictions {
					best, n := 0, 0
					for k, x := range p {
						if x > p[best] {
							best = k
							n = 0
						}
						if x == p[best] {
							n++
						}
					}
					if best == answers[i][0] {
						got.Correct++
					}
					if best == answers[i][1] {
						got.Shift++
					}
					if n > 1 {
						got.Ties++
					}
					got.Loss -= math.Log(p[answers[i][0]])
				}
				got.Loss = math.Round(1e6*got.Loss/float64(len(answers))) / 1e6
				if got != frozen.Methods[mode] {
					t.Errorf("%s got %+v want %+v", mode, got, frozen.Methods[mode])
				}
			}
		})
	}
}
