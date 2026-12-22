// Package engine coordinates trusted local workers over explicitly scoped,
// versioned memory. Workers receive a pinned View, never the publisher.
package engine

import (
	"bytes"
	"errors"
	"math"
	"regexp"
	"strings"
	"sync"
)

var (
	ErrScope   = errors.New("engine: invalid scope")
	ErrDenied  = errors.New("engine: scope outside view")
	ErrMissing = errors.New("engine: no published value")
	ErrStale   = errors.New("engine: stale version")
)

// Each segment follows Memoria's room naming convention.
var segment = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func validScope(name string) bool {
	if len(name) == 0 || len(name) > 255 {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if !segment.MatchString(part) {
			return false
		}
	}
	return true
}

type entry struct {
	version uint64
	data    []byte
}

// Coordinator owns the current versions. A zero Coordinator is ready for use.
// Do not copy a Coordinator after first use.
type Coordinator struct {
	mu      sync.RWMutex
	entries map[string]entry
}

func New() *Coordinator { return &Coordinator{} }

// Publish replaces a single scope if its current version equals expected.
// Use zero for a new scope. The first successful publication returns one.
func (c *Coordinator) Publish(scope string, expected uint64, data []byte) (uint64, error) {
	if !validScope(scope) {
		return 0, ErrScope
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries[scope].version != expected {
		return 0, ErrStale
	}
	if expected == math.MaxUint64 {
		return 0, errors.New("engine: version exhausted")
	}
	if c.entries == nil {
		c.entries = make(map[string]entry)
	}
	c.entries[scope] = entry{version: expected + 1, data: bytes.Clone(data)}
	return expected + 1, nil
}

// View is an immutable set of explicit grants. Its zero value grants nothing.
type View struct {
	grants map[string]entry
}

// View captures all named scopes at one instant, including their absence.
// Grants never expand to parents or children.
func (c *Coordinator) View(scopes ...string) (View, error) {
	for _, name := range scopes {
		if !validScope(name) {
			return View{}, ErrScope
		}
	}
	grants := make(map[string]entry, len(scopes))
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, name := range scopes {
		grants[name] = c.entries[name]
	}
	return View{grants: grants}, nil
}

// Read returns a private copy and its pinned version. ErrDenied reveals
// nothing about whether an ungranted scope has ever been published.
func (v View) Read(scope string) ([]byte, uint64, error) {
	e, ok := v.grants[scope]
	if !ok {
		return nil, 0, ErrDenied
	}
	if e.version == 0 {
		return nil, 0, ErrMissing
	}
	return bytes.Clone(e.data), e.version, nil
}
