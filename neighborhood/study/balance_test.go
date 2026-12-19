package study

import (
	"encoding/json"
	"os"
	"testing"

	p "github.com/WillBeebe/memoria/neighborhood/partners"
)

func TestReversalAndBudgets(t *testing.T) {
	for _, panel := range []string{"balance", "challenge"} {
		data, err := os.ReadFile("../partners/results/" + panel + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var methods BalanceStudy
		if err := json.Unmarshal(data, &methods); err != nil {
			t.Fatal(err)
		}
		if len(methods) == 0 {
			t.Fatal("no controls")
		}
		first := methods[0]
		for _, v := range methods {
			total := v.Repeating
			total.add(v.Shuffled)
			var worlds PanelCount
			for _, w := range v.Worlds {
				if w.Trials != 1600 {
					t.Fatal(v.Name, "missing paired trials")
				}
				worlds.add(w)
			}
			if v.All != total || v.All != worlds || total.Trials != 12800 || v.Early.Trials != 3200 || v.Late.Trials != 6400 || total.Raw-total.New != total.Ordinary-total.Lost {
				t.Fatal(v.Name, "probe denominator")
			}
			if v.PracticeQuestions != first.PracticeQuestions || total.QuietQuestions != first.All.QuietQuestions || total.Questions != first.All.Questions {
				t.Fatal(v.Name, "unmatched questions")
			}
			if v.Pins[0] == "" {
				continue
			}
			for z, c := range v.Shift {
				if c.Expected+c.Same+c.Opposite != networks*p.Groups/2 {
					t.Fatal("omitted groups")
				}
				for _, b := range v.Trace {
					sum := 0
					for _, n := range b.Scores[z] {
						sum += n
					}
					if sum != networks*p.Groups/2 || b.Revisits[z] > b.Searches[z] {
						t.Fatal("incorrect search denominator")
					}
				}
			}
		}
	}
}

func TestOppositeRegimes(t *testing.T) {
	for i := range networks {
		seq := mixed(i, 95000)
		initial := worlds(i)[0]
		for k, a := range seq {
			for j, cohort := range a {
				recurring := j/8 == (i+k/5)%2
				if (cohort == initial[j]) != (recurring && k%5%2 == 1) {
					t.Fatal(i, k, j)
				}
				if k%5 >= 2 && (cohort == seq[k-2][j]) != recurring {
					t.Fatal("wrong switch", i, k, j)
				}
			}
		}
	}
}
