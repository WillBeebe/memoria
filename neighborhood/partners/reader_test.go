package partners

import (
	"os"
	"path/filepath"
	"testing"

	n "github.com/WillBeebe/memoria/neighborhood"
	"github.com/WillBeebe/memoria/neighborhood/partners/internal/policy"
)

func model(limit int) *n.Model {
	room := n.NewRoom()
	for i := range room.Counts {
		room.Counts[i][0][limit] = 200
		room.Counts[i][1][6] = 200
	}
	return must(room.Freeze())
}

func TestFariParity(t *testing.T) {
	if pin(must(os.ReadFile("policy.fari"))) != policy.SourceSHA256 {
		t.Fatal("regenerate policy")
	}
	for credit := range uint64(9) {
		for _, match := range []bool{false, true} {
			expected := max(1, credit) - 1
			if match {
				expected = min(credit+2, 8)
			}
			if must(policy.Revise(credit, match)) != expected || must(policy.Archive(credit)) != (credit == 8) {
				t.Fatal("confidence", credit, match)
			}
			for phase := range uint64(4) {
				want := policy.SelectionExplore
				if credit > 0 {
					want = policy.SelectionKeep
				} else if phase == 3 && match {
					want = policy.SelectionRecall
				}
				if must(policy.Choose(credit, phase, match)) != want {
					t.Fatal("periodic")
				}
				if credit == 0 && match {
					want = policy.SelectionRecall
				}
				if must(policy.Bounded(credit, match)) != want {
					t.Fatal("bounded")
				}
			}
		}
		for searched := range uint64(17) {
			if must(policy.Restore(credit, searched)) != (searched == 16 || credit == 8) {
				t.Fatal("refill")
			}
		}
	}
}

func TestPermutationAndBindings(t *testing.T) {
	m := model(1)
	r := must(New(m, 22, Periodic))
	for i, row := range r.order {
		seen := [Groups]bool{}
		for _, j := range row {
			if i/n.Branch == int(j)/n.Branch || seen[j] {
				t.Fatal("invalid candidate", i, j)
			}
			seen[j] = true
		}
	}
	fixed := r.Routes()
	original := *r.data
	var late [n.Leaves]uint8
	late[0] = 4
	chosen := int(fixed[0])
	late[n.Branch*chosen] = 16
	// Also include another positive peer. It cannot be credited for group 0.
	other := int(r.order[0][1])
	late[n.Branch*other] = 16
	queried := false
	test := must(r.Practice(1, late[:], func(tick uint64, a n.Address) (bool, bool) {
		queried = true
		if r.Routes() != fixed || *r.data != original {
			t.Fatal("answer visible inside window")
		}
		if _, err := r.Practice(2, late[:], nil); err == nil {
			t.Fatal("reentrant window")
		}
		return false, true
	}))
	if !queried || test.PeerQuestions != 3 || r.data.Rows[0].Edges[chosen] != (Edge{1, 1}) || r.data.Rows[0].Edges[other] != (Edge{}) {
		t.Fatal("off-policy credit")
	}
	if r.data.Rows[0].Credit != 2 {
		t.Fatal("wrong credit")
	}
	before := *r.data
	if _, err := r.Practice(1, late[:], nil); err == nil {
		t.Fatal("duplicate window")
	}
	if _, err := r.Practice(2, late[:9], nil); err == nil {
		t.Fatal("partial window")
	}
	late[0] = 17
	if _, err := r.Practice(2, late[:], nil); err == nil {
		t.Fatal("invalid receipt")
	}
	if *r.data != before {
		t.Fatal("bad frame changed history")
	}
	late[0] = 0
	standalone := must(n.New(m, n.Selective))
	if err := standalone.SetRoutes(r.Routes()); err != nil {
		t.Fatal(err)
	}
	for i := range 50 {
		must(standalone.Step(uint64(i+1), late[:], nil, nil))
	}
	if *r.data != before {
		t.Fatal("probe changed practice history")
	}
}

func TestBoundedRevival(t *testing.T) {
	r := must(New(model(1), 42, Bounded))
	h := &r.data.Rows[0]
	// Two archived contacts cannot restore their old credit by being picked.
	h.remember(16)
	h.remember(32)
	for _, peer := range []int{16, 32} {
		c := must(r.Next(0))
		if !c.Revisit || c.Peer != peer || c.Confidence != 0 {
			t.Fatal(c)
		}
		q, a := r.next(0)
		h.resolve(q, a, false, Bounded)
	}
	for range 16 {
		q, a := r.next(0)
		if a != policy.SelectionExplore {
			t.Fatal("premature retry")
		}
		h.resolve(q, a, false, Bounded)
	}
	q, a := r.next(0)
	if a != policy.SelectionRecall {
		t.Fatal("archive abandoned")
	}
	h.resolve(q, a, true, Bounded)
	if c := must(r.Next(0)); c.Peer != int(q) || c.Confidence != 2 || c.Revisit {
		t.Fatal("recalled without fresh credit", c)
	}
}

func TestRestartAfterDrift(t *testing.T) {
	m := model(1)
	r := must(New(m, 17, Bounded))
	path := filepath.Join(t.TempDir(), "room.json")
	var late [n.Leaves]uint8
	for tick := 1; tick <= 18; tick++ {
		late = [n.Leaves]uint8{}
		late[0] = 16
		if tick <= 6 {
			late[int(r.Routes()[0])*n.Branch] = 16
		}
		must(r.Practice(uint64(tick), late[:], nil))
	}
	digest := must(r.Save(path))
	s := must(Load(m, path, digest, Bounded))
	if s.Last() != 18 || !s.Compatible(m) || s.Compatible(model(2)) {
		t.Fatal("bad binding")
	}
	if _, err := Load(model(2), path, digest, Bounded); err == nil {
		t.Fatal("wrong calibration")
	}
	if _, err := Load(m, path, "changed", Bounded); err == nil {
		t.Fatal("wrong digest")
	}
	for tick := 19; tick < 100; tick++ {
		if s.Routes() != r.Routes() {
			t.Fatal("restart diverged", tick)
		}
		must(r.Practice(uint64(tick), late[:], nil))
		must(s.Practice(uint64(tick), late[:], nil))
	}
	if *s.data != *r.data {
		t.Fatal("counts or cursors changed")
	}
	s.data.Rows[0].Edges[0] = Edge{1, 1}
	if _, err := s.Save(path); err == nil {
		t.Fatal("ineligible peer persisted")
	}
	must(Load(m, path, digest, Bounded))
}

func TestPlanIsSealed(t *testing.T) {
	m := model(1)
	e := must(n.NewWithPeers(m, n.Selective, n.Spread))
	plan, _ := e.Routes()
	bad := plan
	bad[8] = 9
	if e.SetRoutes(bad) == nil {
		t.Fatal("allowed own district")
	}
	if actual, _ := e.Routes(); plan != actual {
		t.Fatal("partial update")
	}
	var late [n.Leaves]uint8
	late[0] = 3
	late[int(plan[0])*n.Branch] = 16
	out := must(e.Step(1, late[:], func(uint64, n.Address) (bool, bool) {
		later := plan
		later[0] = 64
		if err := e.SetRoutes(later); err != nil {
			t.Fatal(err)
		}
		return false, true
	}, nil))
	if out.Promotions != 2 {
		t.Fatal("same-frame rerouting")
	}
}
