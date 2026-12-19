package partners

import (
	"path/filepath"
	"testing"

	n "github.com/WillBeebe/memoria/neighborhood"
	"github.com/WillBeebe/memoria/neighborhood/partners/internal/policy"
)

func TestBalanceParity(t *testing.T) {
	flags := []bool{false, true}
	for s := range uint64(5) {
		if must(policy.Interval(s)) != [5]uint64{32, 32, 8, 2, 2}[s] || must(policy.Backoff(s)) != [5]uint64{24, 16, 8, 6, 4}[s] {
			t.Fatal(s)
		}
		for _, known := range flags {
			single, double := max(1, s)-1, max(1, s)-1
			if known {
				single, double = min(4, s+1), min(4, s+2)
			}
			if must(policy.Adapt(s, known)) != single || must(policy.Reconsider(s, known)) != double {
				t.Fatal(s, known)
			}
		}
	}
	for _, open := range flags {
		for _, same := range flags {
			if must(policy.Challenge(open, same)) != (open && same) {
				t.Fatal("challenge")
			}
			for _, alt := range flags {
				if must(policy.Negotiate(open, same, alt)) != (open && same && alt) {
					t.Fatal("negotiation")
				}
			}
			for credit := range uint64(9) {
				for gap := range uint64(33) {
					for wait := range uint64(33) {
						want := policy.SelectionExplore
						if credit > 0 {
							want = policy.SelectionKeep
						} else if same && (open || gap >= wait) {
							want = policy.SelectionRecall
						}
						if must(policy.Search(credit, open, gap, wait, same)) != want {
							t.Fatal(credit, open, gap, wait, same)
						}
					}
				}
			}
		}
	}
}

func selected(r *Reader, match bool) {
	peer, act := r.next(0)
	r.record(0, peer, act, match)
}

func TestExhaustionAndRecovery(t *testing.T) {
	for _, mode := range []Strategy{Responsive, ResponsiveCouncil} {
		r := must(New(model(1), 17, mode))
		if must(r.Preference(0)).Score != 2 {
			t.Fatal("prior")
		}
		first := must(r.Next(0)).Peer
		for range 4 {
			selected(r, true)
		}
		for range 8 {
			selected(r, false)
		}
		c := must(r.Next(0))
		if c.Peer != first || !c.Revisit || c.Confidence != 0 {
			t.Fatal(c)
		}
		selected(r, false)
		for k := range 16 {
			if c := must(r.Next(0)); c.Revisit || c.Peer == first {
				t.Fatal(k, c)
			}
			selected(r, false)
			if must(r.Preference(0)).Score != 1 {
				t.Fatal("failed pass must count once")
			}
		}
		if !must(r.Next(0)).Revisit {
			t.Fatal("permanently lost archive")
		}
		for range 3 {
			selected(r, true)
		}
		if must(r.Preference(0)).Score != 1 {
			t.Fatal("provisional match rewarded")
		}
		for range 12 {
			selected(r, true)
		}
		b := must(r.Preference(0))
		if b.Score != 3 || b.FamiliarWins != 1 || b.Revisits != 2 || b.Searches != 19 {
			t.Fatal(b)
		}
		if must(r.Preference(1)).Score != 2 {
			t.Fatal("updated quiet neighbor")
		}
	}
}

func TestDialogueIsolation(t *testing.T) {
	m := model(1)
	r := must(New(m, 21, ResponsiveCouncil))
	h := &r.data.Rows[0]
	h.remember(16)
	h.remember(32)
	h.Balance = Balance{Score: 3, Last: 33, Previous: 17}
	p := must(r.Propose(0))
	before := *r.data
	if p.Standard != 32 || must(r.Agree(p, p.Counter())) != 16 || r.Routes()[0] != 16 {
		t.Fatal(p)
	}
	bad := p.Counter()
	bad.Challenge = false
	if _, err := r.Agree(p, bad); err == nil {
		t.Fatal("ignored stale recommendation")
	}
	stale := p
	stale.Tick++
	if _, err := r.Agree(stale, stale.Counter()); err == nil || *r.data != before {
		t.Fatal("stale offer")
	}
	var counts [n.Leaves]uint8
	counts[0], counts[32*n.Branch] = 16, 16
	must(r.Practice(1, counts[:], nil))
	if h.Edges[16] != (Edge{Questions: 1}) || h.Edges[32] != (Edge{}) || h.Credit != 0 || must(r.Next(0)).Peer != 32 {
		t.Fatal("counterfactual credit or duplicate retry")
	}
	if _, err := r.Agree(p, p.Counter()); err == nil {
		t.Fatal("replayed dialogue")
	}
}

func TestBalanceRestartAndIsolation(t *testing.T) {
	m := model(1)
	for _, mode := range []Strategy{Pooled, Adaptive, Consilium, Responsive, ResponsiveCouncil} {
		r := must(New(m, 53, mode))
		var late [n.Leaves]uint8
		late[0] = 16
		for tick := 1; tick <= 19; tick++ {
			if tick <= 4 {
				late[int(r.Routes()[0])*n.Branch] = 16
			} else {
				clear(late[1:])
			}
			must(r.Practice(uint64(tick), late[:], nil))
		}
		path := filepath.Join(t.TempDir(), "snapshot.json")
		pin := must(r.Save(path))
		restored := must(Load(m, path, pin, mode))
		probe := must(n.New(m, n.Selective))
		if err := probe.SetRoutes(r.Routes()); err != nil {
			t.Fatal(err)
		}
		must(probe.Step(1, late[:], nil, nil))
		if *restored.data != *r.data {
			t.Fatal("probe contamination")
		}
		for tick := 20; tick < 80; tick++ {
			if restored.Routes() != r.Routes() {
				t.Fatal("restart", mode, tick)
			}
			must(r.Practice(uint64(tick), late[:], nil))
			must(restored.Practice(uint64(tick), late[:], nil))
		}
		if *restored.data != *r.data {
			t.Fatal("drift")
		}
		restored.data.Rows[0].Balance.Score = 5
		if _, err := restored.Save(path); err == nil {
			t.Fatal("accepted invalid tendency")
		}
	}
}
