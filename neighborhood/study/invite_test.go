package study

import (
	"encoding/json"
	"os"
	"testing"
)

func TestInvitationAccounting(t *testing.T) {
	for _, name := range []string{"invite", "confirmation"} {
		data, err := os.ReadFile("../partners/results/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var panels []InvitationStudy
		if err := json.Unmarshal(data, &panels); err != nil || len(panels) != 2 {
			t.Fatal(err)
		}
		for _, panel := range panels {
			arms := panel.Arms
			primary := arms[len(arms)-1]
			if arms[1].Worlds != arms[2].Worlds || arms[1].Paired != arms[2].Paired || arms[1].Cost.Searches != arms[2].Cost.Searches {
				t.Fatal("caching changed outcomes")
			}
			if arms[1].Cost.Calls != arms[1].Cost.Searches || arms[2].Cost.Calls != arms[2].Cost.Opportunities {
				t.Fatal("wrong call units")
			}
			for j, a := range arms {
				d := a.Paired
				if d.LearnedOnly+d.Both != primary.All.New || d.OtherOnly+d.Both != a.All.New || d.Both+d.Neither+d.OtherOnly+d.LearnedOnly != 12800 {
					t.Fatal(panel.Panel, a.Name, "unpaired cases")
				}
				total := a.AlternatingZone
				total.add(a.OtherZone)
				if total != a.All || total.Trials != 12800 || a.PracticeQuestions != primary.PracticeQuestions || total.Questions != primary.All.Questions || total.QuietQuestions != primary.All.QuietQuestions {
					t.Fatal(a.Name, "budget")
				}
				if j < 2 {
					continue
				}
				c := a.Cost
				graded, calls := 0, 0
				for k := range 2 {
					graded += int(c.Solo[k].Questions + c.Council[k].Questions)
					calls += int(c.Council[k].Questions)
				}
				if graded+a.Pending != c.Opportunities || c.Calls < calls || c.Calls > calls+a.Pending || c.Calls > c.Opportunities || c.Opportunities > c.Searches {
					t.Fatal(a.Name, "censored feedback")
				}
			}
		}
	}
}
