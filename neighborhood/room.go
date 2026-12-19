// Package neighborhood predicts a peer group's behavior and routes unexplained
// observations to the next scale. A published Model is safe to share.
package neighborhood

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/neighborhood/internal/policy"
)

const (
	Levels   = 4
	Leaves   = 1024
	Nodes    = 16
	Branch   = 8
	Subjects = Leaves + 128 + 16 + 2
	RoomName = "neighbor-lateness-v1"
)

var start = [...]int{0, Leaves, Leaves + 128, Leaves + 128 + 16, Subjects}

func Size(level int) int {
	if level < 0 || level >= Levels {
		return 0
	}
	return start[level+1] - start[level]
}

// Address names the subject being watched. Each sibling watches the next in
// its own ring. The last two zones form a ring of two.
type Address struct{ Level, Index int }

func (a Address) Valid() bool { return a.Index >= 0 && a.Index < Size(a.Level) }
func (a Address) id() int     { return start[a.Level] + a.Index }
func (a Address) Observer() Address {
	if !a.Valid() {
		return Address{-1, -1}
	}
	n := min(Branch, Size(a.Level))
	return Address{a.Level, a.Index/n*n + (a.Index+n-1)%n}
}
func capacity(level int) int {
	if level == 0 {
		return Nodes
	}
	return Branch
}

type Observation struct {
	Subject                                           Address
	Count                                             int
	Scheduled, Training, Complete, Resolved, Forecast bool
}

type histogram [Nodes + 1]uint32
type Room struct {
	Name   string
	Counts [Subjects][2]histogram
}

func NewRoom() *Room { return &Room{Name: RoomName} }

// Observe records a resolved measurement from a calibration window.
// The caller owns provenance. Never pass a predicted or held-out count.
func (r *Room) Observe(o Observation) error {
	ok, err := policy.Learn(o.Training, o.Resolved, o.Complete, o.Forecast)
	if err != nil || !ok || r.Name != RoomName || !o.Subject.Valid() || o.Count < 0 || o.Count > capacity(o.Subject.Level) {
		return errors.New("neighborhood: ineligible observation")
	}
	c := 0
	if o.Scheduled {
		c = 1
	}
	v := &r.Counts[o.Subject.id()][c][o.Count]
	if *v == ^uint32(0) {
		return errors.New("neighborhood: counter exhausted")
	}
	*v++
	return nil
}

func upper(h histogram, maxValue int) (int, error) {
	var total uint64
	for i, n := range h {
		if i > maxValue && n > 0 {
			return 0, errors.New("count exceeds address capacity")
		}
		total += uint64(n)
	}
	if total < 100 {
		return 0, errors.New("insufficient calibration history")
	}
	rank := (99*total + 99) / 100
	var seen uint64
	for i, n := range h {
		seen += uint64(n)
		if seen >= rank {
			return i, nil
		}
	}
	return 0, errors.New("missing percentile")
}

type Bounds struct{ Routine, Scheduled int }

func (r *Room) Bounds(a Address) (Bounds, error) {
	if !a.Valid() || r.Name != RoomName {
		return Bounds{}, errors.New("invalid room or subject")
	}
	h := &r.Counts[a.id()]
	q, err := upper(h[0], capacity(a.Level))
	if err != nil {
		return Bounds{}, err
	}
	s, err := upper(h[1], capacity(a.Level))
	if err != nil {
		return Bounds{}, err
	}
	return Bounds{q, s}, nil
}

type Model struct {
	limits [Subjects]Bounds
	ready  bool
}

func (r *Room) Freeze() (*Model, error) {
	m := new(Model)
	for level := range Levels {
		for i := range Size(level) {
			a := Address{level, i}
			b, err := r.Bounds(a)
			if err != nil {
				return nil, fmt.Errorf("subject %v: %w", a, err)
			}
			m.limits[a.id()] = b
		}
	}
	m.ready = true
	return m, nil
}

// Save returns the digest to pin in another process. The bank holds only
// histograms. Per-window alerts and test scores live outside this file.
func (r *Room) Save(path string) (string, error) {
	if _, err := r.Freeze(); err != nil {
		return "", err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	data = append(data, '\n')
	if err = os.WriteFile(path, data, 0644); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func Load(path, pin string) (*Model, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != pin {
		return nil, errors.New("neighborhood: changed room")
	}
	r := new(Room)
	if err = json.Unmarshal(data, r); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(r)
	if err != nil || !bytes.Equal(append(encoded, '\n'), data) {
		return nil, errors.New("neighborhood: invalid room encoding")
	}
	return r.Freeze()
}

// Fingerprint identifies the address-specific forecast limits. Relationship
// checkpoints must not silently load against a different calibration.
func (m *Model) Fingerprint() string {
	if m == nil || !m.ready {
		return ""
	}
	data, err := json.Marshal(m.limits)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
