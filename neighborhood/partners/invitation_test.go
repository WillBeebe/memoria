package partners

import (
	"path/filepath"
	"testing"

	n "github.com/WillBeebe/memoria/neighborhood"
	"github.com/WillBeebe/memoria/neighborhood/partners/internal/policy"
)

func TestInvitationFari(t *testing.T) {
	flags := []bool{false, true}
	for a := range uint64(9) {
		if must(policy.Resolved(a)) != (a == 0 || a == 8) {
			t.Fatal(a)
		}
		if a <= 4 && must(policy.Returning(a)) != (a >= 2) {
			t.Fatal(a)
		}
		for b := range uint64(9) {
			for _, prior := range flags {
				for _, left := range flags {
					for _, right := range flags {
						if must(policy.Possible(prior, left, right)) != (prior && left && right) {
							t.Fatal("eligibility")
						}
						for _, probe := range flags {
							want := b > a || a == b && prior
							switch {
							case !left && !right:
								want = prior
							case left != right:
								want = left
							case probe:
								want = !want
							}
							if must(policy.Invite(a, b, prior, left, right, probe)) != want {
								t.Fatal(a, b, prior, left, right, probe)
							}
						}
					}
				}
			}
		}
	}
}

// Two established contacts, then a collapse of the most recent one. Both
// contacts have actual positive evidence, no pending grades and zero credit.
func decisionFixture(m *n.Model, mode Strategy) *Reader {
	r := must(New(m, 17, mode))
	h := &r.data.Rows[0]
	for _, id := range []uint8{16, 32} {
		h.remember(id)
		h.Edges[id] = Edge{12, 4}
	}
	h.Active = 32
	h.Balance = Balance{Last: 33, Previous: 17, Score: 3}
	r.data.Windows = 24
	r.data.Last = 24
	return r
}

func practiceGroup(r *Reader, peers ...int) {
	var late [n.Leaves]uint8
	late[0] = 16
	for _, p := range peers {
		late[p*n.Branch] = 16
	}
	must(r.Practice(r.Last()+1, late[:], nil))
}

func TestOneInvitePerPass(t *testing.T) {
	m := model(1)
	a, b := decisionFixture(m, LearnedCouncil), decisionFixture(m, LearnedCouncil)
	before := *a.data
	for range 3 {
		d, _, err := a.Advice(0)
		if err != nil || !d.Consult || !d.Opportunity || d.Cached {
			t.Fatal(d, err)
		}
		offer := must(a.Propose(0))
		if must(a.Agree(offer, offer.Counter())) != 16 || a.Routes()[0] != 16 || *a.data != before {
			t.Fatal("preview taught the gate")
		}
	}
	practiceGroup(a, 32)
	practiceGroup(b)
	if a.data.Rows[0] != b.data.Rows[0] {
		t.Fatal("unasked positive changed invitation")
	}
	d, g, _ := a.Advice(0)
	if d.Consult || !d.Cached || a.Routes()[0] != 32 || g.Returning.Council.Points != 1 || g.Returning.Solo != (Arm{}) {
		t.Fatal("order drift", d, g)
	}
	if _, err := a.Propose(0); err == nil {
		t.Fatal("duplicated discussion")
	}
	practiceGroup(a)
	_, g, _ = a.Advice(0)
	if x, c := g.Totals(); x != 1 || c != 1 || g.Rotated {
		t.Fatal(g)
	}
}

func TestPendingEvidenceSurvivesReload(t *testing.T) {
	m := model(1)
	for _, success := range []bool{true, false} {
		r := decisionFixture(m, ConfirmedCouncil)
		practiceGroup(r, 16)
		_, g, _ := r.Advice(0)
		if x, c := g.Totals(); x != 1 || c != 1 || !g.Pending || g.Returning.Council != (Arm{}) {
			t.Fatal("premature grade", g)
		}
		path := filepath.Join(t.TempDir(), "room.json")
		pin := must(r.Save(path))
		if _, err := Load(m, path, pin, LearnedCouncil); err == nil {
			t.Fatal("mixed reward semantics")
		}
		resumed := must(Load(m, path, pin, ConfirmedCouncil))
		for _, v := range []*Reader{r, resumed} {
			if success {
				for range 3 {
					practiceGroup(v, 16)
				}
			} else {
				practiceGroup(v)
				practiceGroup(v)
			}
		}
		if *resumed.data != *r.data {
			t.Fatal("lost pending evidence")
		}
		_, g, _ = r.Advice(0)
		a := g.Returning.Council
		if g.Pending || a.Replies.Questions != 1 || (a.Replies.Matches == 1) != success || g.Rotated == success || g.Returning.Solo != (Arm{}) {
			t.Fatal(g)
		}
		r.data.Rows[0].Invitations.Pending = true
		if _, err := r.Save(path); err == nil {
			t.Fatal("impossible pending state")
		}
	}
}

func TestGateChangesFromEvidence(t *testing.T) {
	r := decisionFixture(model(1), LearnedCouncil)
	h := &r.data.Rows[0]
	for _, v := range []struct{ call, match bool }{{true, false}, {false, true}, {false, false}, {false, false}, {false, false}, {true, true}, {true, true}, {false, true}} {
		d, _, _ := r.Advice(0)
		if d.Consult != v.call {
			t.Fatal("wrong invitation", d, h.Invitations)
		}
		h.grade(d, v.match)
		h.Invitations.Rotated = false
	}
	h.Balance.Score = 0
	if d, _, _ := r.Advice(0); d.Consult {
		t.Fatal("leaked into low recurrence context")
	}
	if _, _, err := r.Advice(Groups); err == nil {
		t.Fatal("bad group")
	}
}
