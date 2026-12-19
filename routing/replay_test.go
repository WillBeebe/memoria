package routing_test

import (
	"crypto/sha256"
	"crypto/sha3"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/routing"
)

const turns = 10064

var full = flag.Bool("full-panel", false, "replay all 256 held-out adaptive networks")

// The calendar, role permutation and unrealized grades live only in the
// test simulator. A reader sees eight selected outcomes per sealed batch.
type network struct {
	raw, pattern []byte
	roles        [8][4]int
	switches     [2]int
	changes      [16]struct {
		turn   int
		topics [2]int
	}
}

func calendar(seed int) network {
	var n network
	n.raw = sha3.SumSHAKE256(fmt.Appendf(nil, "memoria-renew-v1/%d", seed), 4096+128*turns)
	n.pattern = sha3.SumSHAKE256(fmt.Appendf(nil, "memoria-pattern-v1/%d", seed), 256)
	i := 0
	draw := func(size int) int {
		for {
			x := uint64(binary.BigEndian.Uint32(n.raw[i:]))
			i += 4
			if x < (1<<32)/uint64(size)*uint64(size) {
				return int(x % uint64(size))
			}
		}
	}
	for d := range n.roles {
		roles := []int{0, 1, 2, 3}
		for j := range n.roles[d] {
			k := draw(len(roles))
			n.roles[d][j] = roles[k]
			roles = slices.Delete(roles, k, k+1)
		}
	}
	first := 80 + draw(24)
	var offsets [16]int
	for j := 1; j < 16; j++ {
		offsets[j] = draw(turns - first - 4096 + 1)
	}
	slices.Sort(offsets[:])
	for j := range n.changes {
		a := draw(8)
		n.changes[j].turn = first + 256*j + offsets[j]
		n.changes[j].topics = [2]int{a, (a + draw(7) + 1) % 8}
	}
	p := 32
	for j, base := range [2]int{2864, 6464} {
		for {
			v := int(binary.BigEndian.Uint16(n.pattern[p:]))
			p += 2
			if v < 64800 {
				n.switches[j] = base + v%800
				break
			}
		}
	}
	return n
}

func (n *network) grades(path string) [][8][4]bool {
	var active [8]int
	for i := range active {
		active[i] = -1
	}
	panel := make([][8][4]bool, turns)
	next := 0
	for t := range panel {
		if next < len(n.changes) && t == n.changes[next].turn {
			regime := 0
			if len(path) > 1 {
				if t >= n.switches[0] {
					regime++
				}
				if t >= n.switches[1] {
					regime++
				}
			}
			for k, d := range n.changes[next].topics {
				switch {
				case active[d] >= 0:
					active[d] = -1
				case path[regime] == 'R':
					active[d] = slices.Index(n.roles[d][:], 3)
				default:
					active[d] = int(n.pattern[next*2+k] % 4)
				}
			}
			next++
		}
		for d := range n.roles {
			for i, role := range n.roles[d] {
				rate := [4]uint64{78, 55, 58, 38}[role]
				if i == active[d] {
					rate = 94
				}
				u := binary.BigEndian.Uint32(n.raw[4096+128*t+16*d+4*i:])
				panel[t][d][i] = uint64(u)*100 < rate<<32
			}
		}
	}
	return panel
}

func trace(seed int, model *routing.Tables) (string, error) {
	n := calendar(seed)
	h := sha256.New()
	log := make([]byte, 8*turns)
	weights := make([]byte, 2*turns)
	for _, path := range []string{"RUR", "URU", "R", "U"} {
		panel := n.grades(path)
		for _, mode := range []routing.Mode{routing.Alarm, routing.Lifelong, routing.Targeted, routing.FixedRecurring, routing.FixedRandom, routing.FixedHalf, routing.Adaptive} {
			r, err := model.NewReader(mode)
			if err != nil {
				return "", err
			}
			weighted := false
			for t := range panel {
				b, err := r.Open()
				if err != nil {
					return "", err
				}
				var hits [8]bool
				if b.Weight >= 0 {
					weighted = true
					binary.LittleEndian.PutUint16(weights[t*2:], uint16(b.Weight))
				}
				for d, id := range b.Sources {
					hits[d] = panel[t][d][id]
					sample := byte(id)
					if hits[d] {
						sample += 4
					}
					if b.Probe == d {
						sample += 8
					}
					log[8*t+d] = sample
				}
				if err := r.Resolve(b, hits); err != nil {
					return "", err
				}
			}
			h.Write(log)
			if weighted {
				h.Write(weights)
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func TestAdaptivePanel(t *testing.T) {
	tables, err := routing.LoadTables(os.DirFS(".."))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../adaptive/results/score.json")
	if err != nil {
		t.Fatal(err)
	}
	var frozen struct{ Trace, FirstTrace string }
	if err = json.Unmarshal(raw, &frozen); err != nil {
		t.Fatal(err)
	}
	hashes := make([]string, 256)
	hashes[0], err = trace(100000, tables)
	if err != nil || hashes[0] != frozen.FirstTrace {
		t.Fatalf("first network %s, expected %s: %v", hashes[0], frozen.FirstTrace, err)
	}
	if !*full {
		return
	}
	var jobs sync.WaitGroup
	workers := min(runtime.GOMAXPROCS(0), 6)
	for i := range workers {
		jobs.Go(func() {
			for index := 1 + i; index < len(hashes); index += workers {
				h, err := trace(100000+index, tables)
				if err != nil {
					t.Error(err)
					return
				}
				hashes[index] = h
			}
		})
	}
	jobs.Wait()
	got := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(hashes, ""))))
	if got != frozen.Trace {
		t.Fatalf("panel hash %s, expected %s", got, frozen.Trace)
	}
	t.Logf("Matched all %d networks, 7,168 histories and 573,440,000 post-warmup decisions: %s", len(hashes), got)
}
