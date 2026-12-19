package neighborhood

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/neighborhood/internal/policy"
)

func check[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestTrainingBoundaryAndPin(t *testing.T) {
	source := check(os.ReadFile("policy.fari"))
	if fmt.Sprintf("%x", sha256.Sum256(source)) != policy.SourceSHA256 {
		t.Fatal("regenerate policy")
	}
	r := NewRoom()
	if _, err := r.Freeze(); err == nil {
		t.Fatal("accepted empty model")
	}
	good := Observation{Complete: true, Training: true, Resolved: true, Subject: Address{0, 0}, Count: 3}
	for mask := range 16 {
		o := good
		o.Complete, o.Training, o.Resolved, o.Forecast = mask&1 != 0, mask&2 != 0, mask&4 != 0, mask&8 != 0
		if (r.Observe(o) == nil) != (mask == 7) {
			t.Fatal("provenance", mask)
		}
	}
	if r.Counts[0][0][3] != 1 {
		t.Fatal("unverified evidence")
	}
	for _, a := range []Address{{-1, 0}, {4, 0}, {0, -1}, {2, 16}, {3, 2}} {
		o := good
		o.Subject = a
		if r.Observe(o) == nil || a.Observer().Valid() {
			t.Fatal(a)
		}
	}
	var h histogram
	h[2], h[3], h[7] = 197, 2, 1
	if check(upper(h, 8)) != 3 {
		t.Fatal("nearest rank")
	}
	for i := range r.Counts {
		r.Counts[i] = [2]histogram{h, h}
	}
	p := filepath.Join(t.TempDir(), "snapshot.json")
	pin := check(r.Save(p))
	m := check(Load(p, pin))
	if m.limits[0] != (Bounds{3, 3}) {
		t.Fatal("bounds")
	}
	if _, err := Load(p, "changed"); err == nil {
		t.Fatal("pin ignored")
	}
	r.Counts[start[1]][0][9] = 1
	if _, err := r.Save(p); err == nil {
		t.Fatal("accepted impossible count")
	}
	if _, err := Load(p, pin); err != nil {
		t.Fatal("invalid save overwrote published data")
	}
}

// Direct Go oracle for every allowable gate input. Check downstream effects
// including when to ask, the authority of a reply and what gets sent.
func TestFariAgainstReference(t *testing.T) {
	for _, l := range []int{0, 1, 2, 3} {
		cap := capacity(l)
		a := Address{l, 0}
		for low := 0; low <= cap; low++ {
			for high := 0; high <= cap; high++ {
				for value := 0; value <= cap; value++ {
					b := Bounds{low, high}
					for reply := range 4 {
						for mode := Selective; mode <= NoContext; mode++ {
							calls := 0
							read := func(tick uint64, subject Address) (bool, bool) {
								calls++
								if tick != 42 || subject != a {
									t.Fatal("wrong query")
								}
								return reply&1 != 0, reply&2 != 0
							}
							e := check(b.Assess(42, a, value, mode, read))
							unusual := value > low && (l == 0 || value >= 2)
							ask := mode == AlwaysAsk || mode == Selective && unusual && value <= high
							explain := unusual && value <= high && ask && reply == 3
							if e.Asked != ask || (calls == 1) != ask || calls > 1 || e.Explained != explain || e.Forwarded != (unusual && !explain) {
								t.Fatalf("level %d mode %d %#v", l, mode, e)
							}
						}
					}
				}
			}
		}
	}
	for i := range 9 {
		for j := range 9 {
			if check(policy.Corroborate(uint64(i), uint64(j))) != (i == 1 && j == 1) {
				t.Fatal(i, j)
			}
		}
	}
}

func example() *Model {
	m := &Model{ready: true}
	for i := range m.limits {
		m.limits[i] = Bounds{1, 7}
	}
	return m
}

func TestWindowAndIsolation(t *testing.T) {
	m := example()
	e := check(NewWithPeers(m, Selective, Spread))
	var late [Leaves]uint8
	if _, err := e.Step(1, late[1:], nil, nil); err == nil {
		t.Fatal("partial window")
	}
	late[Leaves-1] = 17
	if _, err := e.Step(1, late[:], nil, nil); err == nil {
		t.Fatal("invalid late count")
	}
	late[Leaves-1] = 0
	late[0] = 16
	var seen Event
	a := check(e.Step(1, late[:], nil, func(x Event) {
		if x.AskedPeer {
			seen = x
		}
	}))
	if a.Root() || a.PeerQuestions != 1 || a.Promotions != 0 || a.ByLevel[2].Checks != 0 || !seen.AskedPeer || seen.PeerGroup != 32 || seen.Corroborated {
		t.Fatal("unmatched alarm")
	}
	if _, err := e.Step(1, late[:], nil, nil); err == nil {
		t.Fatal("duplicate window")
	}
	late[0] = 0
	late[32*8] = 16
	if b := check(e.Step(2, late[:], nil, nil)); b.Promotions != 0 {
		t.Fatal("mixed windows")
	}
	late[0] = 16
	c := check(e.Step(3, late[:], nil, nil))
	if c.Promotions != 2 || c.ByLevel[1].Sent != 2 || c.ByLevel[2].Sent != 0 || c.Root() {
		t.Fatal("copied sibling evidence")
	}
	late = [Leaves]uint8{}
	d := check(e.Step(4, late[:], nil, nil))
	if d.ByLevel[1].Checks != 0 || d.PeerQuestions != 0 || d.Root() {
		t.Fatal("idle group woke")
	}
	if _, err := e.Step(3, late[:], nil, nil); err == nil {
		t.Fatal("stale tick")
	}
}

func TestSpreadAndAddressing(t *testing.T) {
	for l := range Levels {
		for i := range Size(l) {
			a := Address{l, i}
			o := a.Observer()
			if !o.Valid() || a == o || i/Branch != o.Index/Branch {
				t.Fatal("wrong observer", a, o)
			}
		}
	}
	m := example()
	e := check(NewWithPeers(m, Selective, Spread))
	for d := range Size(2) {
		distinct := map[int]bool{}
		for member := range Branch {
			i := d*Branch + member
			j := int(e.peers[i])
			if i/8 == j/8 || i/64 != j/64 || int(e.peers[j]) != i {
				t.Fatal("peer routing", i, j)
			}
			distinct[j/Branch] = true
		}
		if len(distinct) != 4 {
			t.Fatal("no district diversity")
		}
	}
	var late [Leaves]uint8
	for i := range 64 {
		late[i*Branch] = 16
	}
	for _, p := range []Pairing{Isolated, WithinZone, AcrossZones, Spread} {
		e := check(NewWithPeers(m, Selective, p))
		out := check(e.Step(1, late[:], nil, nil))
		want := p == WithinZone || p == Spread
		if out.Root() != want || out.Sent(Address{3, 1}) {
			t.Fatal(p)
		}
	}
}

func TestSharedModelIndependentReaders(t *testing.T) {
	m := example()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			var late [Leaves]uint8
			x := check(NewWithPeers(m, Selective, Spread))
			y := check(NewWithPeers(m, AlwaysAsk, Spread))
			lookup := func(t uint64, a Address) (bool, bool) { return a.Index%5 == 0, true }
			for tick := uint64(1); tick <= 25; tick++ {
				for j := range late {
					late[j] = uint8((i + j*3 + int(tick)) % 17)
				}
				a := check(x.Step(tick, late[:], lookup, nil))
				b := check(y.Step(tick, late[:], lookup, nil))
				if !a.SameDecisions(&b) {
					t.Error("selective and exhaustive decisions differ")
					return
				}
			}
		})
	}
	wg.Wait()
}
