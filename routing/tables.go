// Package routing chooses sources from independently resolved evidence.
// A Ledger uses matched outcomes. A Reader uses only its selected grades.
package routing

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
)

// Tables are shared, immutable training statistics. Each reader updates only
// its private state. These four table versions define the benchmark.
type Tables struct {
	risk                     [72]int
	life                     [192]int64
	rank                     [108]int64
	recurring, unpredictable [120]int64
	evidence                 [12]int
	ready                    bool
}

func load(fsRoot fs.FS, name, digest string, v any) error {
	raw, err := fs.ReadFile(fsRoot, name)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != digest {
		return fmt.Errorf("routing: changed training table %s", name)
	}
	return json.Unmarshal(raw, v)
}

// Scale by one million, rounding halves toward positive infinity as in Fari.
func priority(row [3]float64) int64 {
	n, h, q := row[0], row[1], row[2]
	if n < 64 {
		return 0
	}
	return int64(math.Floor(1e6*(h-math.Sqrt((n*q-h*h)/(n-1)))/(n+128) + .5))
}

// LoadTables reads only the four pinned training files relative to the Memoria
// repository. No evaluation row, outcome, calendar or hidden role is loaded.
func LoadTables(root fs.FS) (*Tables, error) {
	var b struct{ Cells [72][2][3]float64 }
	var life struct{ Cells [192][3]float64 }
	var target struct{ Cells [108][2]float64 }
	type table struct {
		Cells  [120][3]float64
		Events [12]int
	}
	var mix struct{ R, U table }
	for _, f := range []struct {
		name, digest string
		dest         any
	}{
		{"budget/results/model.json", "073b99cb031786f4a053dad43c5c5604fdc2191c4504ea64a95b4141205b103e", &b},
		{"intrinsic/results/longer.json", "51231de390a4933c43222c5c3404da588e4f4eed84b92210650ca16afbf99b09", &life},
		{"targeting/results/model.json", "ff5ae3a40a3ab862af03149ada75ec24a00789b92dcb1e7ea5a8d57b5b57f9f6", &target},
		{"adaptive/results/model.json", "a4773ad3d65f7002cd7ebb3ce5ae3be6c2f53e45e539b5154b5b4a4b8c400d0c", &mix},
	} {
		if err := load(root, f.name, f.digest, f.dest); err != nil {
			return nil, err
		}
	}
	var totals, hits float64
	for _, arms := range b.Cells {
		totals += arms[0][0]
		hits += arms[0][1]
	}
	m := new(Tables)
	for i, arms := range b.Cells {
		n, h := arms[0][0], arms[0][1]
		m.risk[i] = int(math.Floor(1e6*(1-(h+64*(hits/totals))/(n+64)) + .5))
	}
	for i, v := range life.Cells {
		m.life[i] = priority(v)
	}
	for i, v := range target.Cells {
		m.rank[i] = int64(math.Floor(1e6*v[1]/(v[0]+64) + .5))
	}
	for i, v := range mix.R.Cells {
		m.recurring[i] = priority(v)
		m.unpredictable[i] = priority(mix.U.Cells[i])
	}
	freq := func(t *table) [12]float64 {
		var f [12]float64
		total := 0
		for _, n := range t.Events {
			total += n + 8
		}
		for i, n := range t.Events {
			f[i] = float64(n+8) / float64(total)
		}
		return f
	}
	r, u := freq(&mix.R), freq(&mix.U)
	for i := range m.evidence {
		m.evidence[i] = int(math.Floor(1000*math.Log(r[i]/u[i]) + .5))
	}
	m.ready = true
	return m, nil
}
