// Package speculate builds an immutable transition graph from resolved events
// and walks it without allowing proposed paths to train the graph.
package speculate

//go:generate sh -c "faric go -package rules policy.fari >rules/policy_gen.go"

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/WillBeebe/memoria/speculate/rules"
)

const (
	Depth   = 12
	Nodes   = 1 << Depth
	Horizon = 1000
	Roots   = 1000
	Every   = 25
	Last    = 750
	K       = 12
	format  = "memoria/relay-ring/v1"
)

type Counts [3]uint32
type Bank struct {
	Format string
	Total  uint64
	Counts [Nodes]Counts
}

func NewBank() *Bank { return &Bank{Format: format} }

// Observations use forward displacements, including a hold and a two-edge skip.
type Observation struct {
	Node, Step                   int
	Resolved, Proposed, Training bool
}

func (b *Bank) Observe(o Observation) error {
	if o.Node < 0 || o.Node >= Nodes || o.Step < 0 || o.Step > 2 || b.Total >= math.MaxUint32 ||
		!must(rules.Learn(o.Resolved, o.Proposed, o.Training)) {
		return errors.New("invalid or ineligible transition")
	}
	b.Counts[o.Node][o.Step]++
	b.Total++
	return nil
}
func (b *Bank) valid() bool {
	var total uint64
	for _, row := range b.Counts {
		for _, x := range row {
			total += uint64(x)
		}
	}
	return b.Format == format && total == b.Total && total > 0 && total <= math.MaxUint32
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func save(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0644)
}
func load(path string, v any) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err = d.Decode(v); err != nil {
		return "", err
	}
	if d.Decode(new(any)) != io.EOF {
		return "", errors.New("trailing snapshot data")
	}
	// Canonical form detects short, oversized or duplicated JSON arrays/fields
	// that encoding/json would otherwise silently accept.
	canonical, err := json.Marshal(v)
	if err != nil || !bytes.Equal(append(canonical, '\n'), b) {
		return "", errors.New("noncanonical snapshot")
	}
	return digest(b), nil
}
func (b *Bank) Save(path string) error {
	if !b.valid() {
		return errors.New("invalid bank")
	}
	return save(path, b)
}
func LoadBank(path string) (*Bank, string, error) {
	b := new(Bank)
	id, err := load(path, b)
	if err != nil {
		return nil, "", err
	}
	if !b.valid() {
		return nil, "", errors.New("invalid graph or count total")
	}
	return b, id, nil
}

type View int

const (
	Shared View = iota
	Pooled
	Flat
	Rotated
)

type Graph struct {
	transitions [Nodes][3]float64
	levels      [Depth + 1]int
}

func (g *Graph) Levels() [Depth + 1]int { return g.levels }

// Graph compiles the binary prefix tree to one row per relay. There is no
// recursive allocation on a walk. All paths at the same node and time have
// the same future law, which permits exact recombination.
func (b *Bank) Graph(v View) (*Graph, error) {
	if !b.valid() || v < Shared || v > Rotated {
		return nil, errors.New("invalid graph input")
	}
	var tree [Nodes * 2]Counts
	copy(tree[Nodes:], b.Counts[:])
	for i := Nodes - 1; i > 0; i-- {
		for j := range 3 {
			tree[i][j] = tree[2*i][j] + tree[2*i+1][j]
		}
	}
	g := new(Graph)
	for i := range Nodes {
		k, level := i+Nodes, Depth
		if v == Rotated {
			k = Nodes + (i+Nodes/2)%Nodes
		}
		if v == Pooled {
			k, level = 1, 0
		}
		for {
			row := tree[k]
			n := uint64(row[0]) + uint64(row[1]) + uint64(row[2])
			if v == Flat || must(rules.UseHistory(uint64(level), n)) {
				for j, x := range row {
					g.transitions[i][j] = (float64(x) + 1) / float64(n+3)
				}
				g.levels[level]++
				break
			}
			k /= 2
			level--
		}
	}
	return g, nil
}
