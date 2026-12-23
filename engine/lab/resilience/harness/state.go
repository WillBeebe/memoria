package harness

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/links"
	"github.com/WillBeebe/memoria/engine/recall"
)

const (
	// Schema identifies the canonical JSON encoding stored in an engine scope.
	Schema = "memoria-resilience-v1"

	// DefaultStaleTTL is the default staleness time-to-live (in rounds/ticks)
	// assigned to a new WaveHost state when no override is configured.
	DefaultStaleTTL = 12

	// MaxStaleTTL bounds configurable staleness TTL values.
	MaxStaleTTL = 10000
)

var (
	// ErrState indicates a corrupt, noncanonical, or internally inconsistent host state.
	ErrState = errors.New("harness: invalid state")

	// ErrFixedState indicates an attempt to mutate a fixed-baseline state.
	ErrFixedState = errors.New("harness: fixed state rejects mutations")

	checkIdent = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/-]{0,127}$`)
	validKinds = map[string]bool{
		"phrase": true,
		"name":   true,
		"term":   true,
		"direct": true,
		"manual": true,
	}
	linkWeights = map[string]int{
		"phrase": 90,
		"name":   65,
		"term":   35,
		"direct": 100,
		"manual": 100,
	}
)

// Link extends links.Edge with confirmation, route-boost, and optional TTL metadata.
type Link struct {
	links.Edge
	Confirmed bool `json:"confirmed"`
	Boost     bool `json:"boost"`
	TTL       int  `json:"ttl,omitempty"`
}

// CheckRoute represents a directed verification or invitation route between
// rooms, domains, or note endpoints.
type CheckRoute struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
	TTL    int    `json:"ttl,omitempty"`
}

// State is the canonical, answer-key-free memory topology stored in an engine scope.
type State struct {
	Schema   string          `json:"schema"`
	Fixed    bool            `json:"fixed"`
	StaleTTL int             `json:"stale_ttl"`
	Notes    []catalog.Note  `json:"notes"`
	Rooms    []catalog.Group `json:"rooms"`
	Links    []Link          `json:"links"`
	Checks   []CheckRoute    `json:"checks"`
}

// Clone returns an independent deep copy of State.
func (s State) Clone() State {
	out := State{
		Schema:   s.Schema,
		Fixed:    s.Fixed,
		StaleTTL: s.StaleTTL,
		Notes:    slices.Clone(s.Notes),
		Rooms:    make([]catalog.Group, len(s.Rooms)),
		Links:    slices.Clone(s.Links),
		Checks:   slices.Clone(s.Checks),
	}
	for i, g := range s.Rooms {
		out.Rooms[i] = catalog.Group{
			Name: g.Name,
			IDs:  slices.Clone(g.IDs),
		}
	}
	return out
}

func validCheckIdent(s string) bool {
	return checkIdent.MatchString(s) && !strings.HasSuffix(s, "/") && !strings.Contains(s, "//") && !strings.Contains(s, "..")
}

func normalizeLink(l Link) (Link, error) {
	if l.A == "" || l.B == "" || l.A == l.B {
		return Link{}, ErrState
	}
	if l.B < l.A {
		l.A, l.B = l.B, l.A
	}
	if l.Kind == "" {
		l.Kind = "direct"
	}
	if !validKinds[l.Kind] {
		return Link{}, ErrState
	}
	if l.DF == 0 {
		l.DF = 2
	}
	if l.DF < 2 || l.DF > links.MaxDF {
		return Link{}, ErrState
	}
	if l.TTL < 0 || l.TTL > MaxStaleTTL {
		return Link{}, ErrState
	}
	return l, nil
}

func normalizeCheck(c CheckRoute) (CheckRoute, error) {
	if !validCheckIdent(c.Source) || !validCheckIdent(c.Target) || c.Source == c.Target {
		return CheckRoute{}, ErrState
	}
	if c.Kind == "" {
		c.Kind = "probe"
	}
	if !validCheckIdent(c.Kind) {
		return CheckRoute{}, ErrState
	}
	if c.TTL < 0 || c.TTL > MaxStaleTTL {
		return CheckRoute{}, ErrState
	}
	return c, nil
}

func canonicalizeState(s State) (State, error) {
	if s.Schema == "" {
		s.Schema = Schema
	}
	if s.Schema != Schema {
		return State{}, ErrState
	}
	if s.StaleTTL <= 0 || s.StaleTTL > MaxStaleTTL {
		return State{}, ErrState
	}
	c := s.Clone()
	if c.Links == nil {
		c.Links = []Link{}
	}
	if c.Checks == nil {
		c.Checks = []CheckRoute{}
	}
	if _, err := catalog.Publish(engine.New(), "validate", 0, c.Notes, c.Rooms); err != nil {
		return State{}, err
	}

	noteSet := make(map[string]bool, len(c.Notes))
	for _, n := range c.Notes {
		noteSet[n.ID] = true
	}
	slices.SortFunc(c.Notes, func(a, b catalog.Note) int {
		return cmp.Compare(a.ID, b.ID)
	})
	for i := range c.Rooms {
		slices.Sort(c.Rooms[i].IDs)
	}
	slices.SortFunc(c.Rooms, func(a, b catalog.Group) int {
		return cmp.Compare(a.Name, b.Name)
	})

	seenLinks := make(map[[2]string]bool, len(c.Links))
	for i, l := range c.Links {
		norm, err := normalizeLink(l)
		if err != nil {
			return State{}, err
		}
		if !noteSet[norm.A] || !noteSet[norm.B] {
			return State{}, ErrState
		}
		pair := [2]string{norm.A, norm.B}
		if seenLinks[pair] {
			return State{}, ErrState
		}
		seenLinks[pair] = true
		c.Links[i] = norm
	}
	slices.SortFunc(c.Links, func(a, b Link) int {
		if a.A != b.A {
			return cmp.Compare(a.A, b.A)
		}
		return cmp.Compare(a.B, b.B)
	})

	seenChecks := make(map[[3]string]bool, len(c.Checks))
	for i, ch := range c.Checks {
		norm, err := normalizeCheck(ch)
		if err != nil {
			return State{}, err
		}
		key := [3]string{norm.Kind, norm.Source, norm.Target}
		if seenChecks[key] {
			return State{}, ErrState
		}
		seenChecks[key] = true
		c.Checks[i] = norm
	}
	slices.SortFunc(c.Checks, func(a, b CheckRoute) int {
		if a.Kind != b.Kind {
			return cmp.Compare(a.Kind, b.Kind)
		}
		if a.Source != b.Source {
			return cmp.Compare(a.Source, b.Source)
		}
		return cmp.Compare(a.Target, b.Target)
	})
	return c, nil
}

func serializeState(s State) ([]byte, State, error) {
	norm, err := canonicalizeState(s)
	if err != nil {
		return nil, State{}, err
	}
	raw, err := json.Marshal(norm)
	if err != nil || len(raw) > catalog.MaxCatalogBytes {
		return nil, State{}, ErrState
	}
	return raw, norm, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Reader is an immutable, concurrency-safe view of one pinned memory version.
type Reader struct {
	state    State
	version  uint64
	digest   string
	lexical  *recall.Reader
	ids      []string
	notes    map[string]catalog.Note
	roomOf   map[string]string
	adjacent map[string][]Link
}

// Open verifies and opens an immutable Reader from a pinned engine.View for one
// explicitly granted scope. Ungranted scopes return engine.ErrDenied.
func Open(v engine.View, scope string) (*Reader, error) {
	raw, version, err := v.Read(scope)
	if err != nil {
		return nil, err
	}
	if len(raw) > catalog.MaxCatalogBytes {
		return nil, ErrState
	}
	var s State
	if json.Unmarshal(raw, &s) != nil {
		return nil, ErrState
	}
	canonical, norm, err := serializeState(s)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, ErrState
	}
	c := engine.New()
	if _, err := catalog.Publish(c, scope, 0, norm.Notes, norm.Rooms); err != nil {
		return nil, err
	}
	snap, err := c.View(scope)
	if err != nil {
		return nil, err
	}
	lex, err := recall.Open(snap, scope)
	if err != nil {
		return nil, err
	}
	r := &Reader{
		state:    norm,
		version:  version,
		digest:   sha256Hex(canonical),
		lexical:  lex,
		ids:      make([]string, 0, len(norm.Notes)),
		notes:    make(map[string]catalog.Note, len(norm.Notes)),
		roomOf:   make(map[string]string, len(norm.Notes)),
		adjacent: make(map[string][]Link),
	}
	for _, n := range norm.Notes {
		r.ids = append(r.ids, n.ID)
		r.notes[n.ID] = n
	}
	for _, g := range norm.Rooms {
		for _, id := range g.IDs {
			r.roomOf[id] = g.Name
		}
	}
	for _, l := range norm.Links {
		r.adjacent[l.A] = append(r.adjacent[l.A], l)
		r.adjacent[l.B] = append(r.adjacent[l.B], l)
	}
	return r, nil
}

// Version returns the pinned scope version.
func (r *Reader) Version() uint64 { return r.version }

// Digest returns the 64-hex SHA-256 digest of the canonical pinned state.
func (r *Reader) Digest() string { return r.digest }

// Fixed reports whether the pinned state is an immutable fixed-links control.
func (r *Reader) Fixed() bool { return r.state.Fixed }

// StaleTTL returns the configured staleness TTL of the pinned state.
func (r *Reader) StaleTTL() int { return r.state.StaleTTL }

// AllIDs returns a sorted private copy of all note IDs inside this scope.
func (r *Reader) AllIDs() []string { return slices.Clone(r.ids) }

// Inventory returns a private copy of room partitions and the pinned version.
func (r *Reader) Inventory() ([]catalog.Group, uint64) {
	groups, _ := r.lexical.Inventory()
	return groups, r.version
}

// RoomAssignments returns a copy of noteID -> roomName.
func (r *Reader) RoomAssignments() map[string]string {
	return maps.Clone(r.roomOf)
}

// Links returns a deep copy of active links in canonical order.
func (r *Reader) Links() []Link {
	return slices.Clone(r.state.Links)
}

// Checks returns a deep copy of active check routes in canonical order.
func (r *Reader) Checks() []CheckRoute {
	return slices.Clone(r.state.Checks)
}

// State returns a deep copy of the canonical state.
func (r *Reader) State() State {
	return r.state.Clone()
}

// Search preserves the top lexical hit and promotes an eligible neighbor along
// an active link in slot two. Links never expand access beyond ids.
func (r *Reader) Search(question string, ids []string, limit int) ([]catalog.Note, error) {
	return r.SearchWithAge(question, ids, limit, nil)
}

// SearchWithAge behaves like Search, ignoring links whose reported age exceeds
// their effective TTL (l.TTL when positive, otherwise r.state.StaleTTL).
func (r *Reader) SearchWithAge(question string, ids []string, limit int, ageOf func(Link) int) ([]catalog.Note, error) {
	if r == nil || limit < 1 || limit > 16 {
		return nil, recall.ErrQuery
	}
	if strings.TrimSpace(question) == "" {
		return nil, recall.ErrQuery
	}
	ranked, err := r.lexical.Rank(question, ids)
	if err != nil {
		return nil, err
	}
	out := []catalog.Note{}
	if len(ranked) == 0 {
		return out, nil
	}
	anchor := ranked[0]
	out = append(out, r.notes[anchor.ID])
	if limit == 1 {
		return out, nil
	}
	eligible := make(map[string]int, len(ids))
	for _, id := range ids {
		eligible[id] = 0
	}
	best, score := "", int64(0)
	for _, m := range ranked[1:] {
		eligible[m.ID] = m.Score
		if best == "" {
			best, score = m.ID, 100*int64(m.Score)
		}
	}
	for _, e := range r.adjacent[anchor.ID] {
		if ageOf != nil {
			ttl := r.state.StaleTTL
			if e.TTL > 0 {
				ttl = e.TTL
			}
			if ageOf(e) > ttl {
				continue
			}
		}
		other := e.A
		if other == anchor.ID {
			other = e.B
		}
		lex, allowed := eligible[other]
		if !allowed {
			continue
		}
		weight := linkWeights[e.Kind]
		if e.Confirmed {
			weight += 50
		}
		if e.Boost {
			weight += 25
		}
		denom := max(1, e.DF-1)
		scaled := 100*int64(lex) + int64(weight)*int64(anchor.Score)/int64(denom)
		if scaled > score || scaled == score && other < best {
			best, score = other, scaled
		}
	}
	if best != "" {
		out = append(out, r.notes[best])
	}
	for _, m := range ranked[1:] {
		if len(out) >= limit {
			break
		}
		if m.ID != best {
			out = append(out, r.notes[m.ID])
		}
	}
	return out, nil
}
