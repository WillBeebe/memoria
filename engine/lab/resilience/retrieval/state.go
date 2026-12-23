// Package retrieval implements the memory-only retrieval-edge learner arm
// for Memoria resilience experiments. It maintains a versioned, reversible
// link overlay and room-split state over an authorized catalog scope while
// keeping consultation fixed and enforcing exact view grants.
package retrieval

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/links"
)

const (
	// Schema identifies the canonical persisted JSON envelope format.
	Schema = "memoria-retrieval-overlay-v1"

	// DefaultCooldownWaves is the default number of waves a recently reversed
	// canonical edge or room split remains ineligible for opposing re-edits.
	DefaultCooldownWaves = 3

	// DefaultLinkWeight is the ranking bonus weight assigned to learned overlay links.
	DefaultLinkWeight = 150

	// MaxLinkWeight caps overlay link weight to prevent overflow in score ranking.
	MaxLinkWeight = 1 << 30
)

var (
	ErrState    = errors.New("retrieval: invalid state or digest")
	ErrEdit     = errors.New("retrieval: invalid edit or rollback")
	ErrFeedback = errors.New("retrieval: invalid practice review")
)

// EditKind identifies a reversible room-link or room-split edit.
type EditKind string

const (
	EditAddLink       EditKind = "add_link"
	EditDeleteLink    EditKind = "delete_link"
	EditRedirectLink  EditKind = "redirect_link"
	EditSplitConfused EditKind = "split_confused"
	// EditMergeRoom is the exact inverse of EditSplitConfused for lossless rollback.
	EditMergeRoom EditKind = "merge_room"
	EditNoop      EditKind = "noop"
)

// CanonicalEdge orders a pair of distinct note IDs in ASCII lexical order.
type CanonicalEdge struct {
	A string `json:"a"`
	B string `json:"b"`
}

// CanonicalizeEdge returns the canonical undirected edge key for (a, b).
func CanonicalizeEdge(a, b string) CanonicalEdge {
	if b < a {
		return CanonicalEdge{A: b, B: a}
	}
	return CanonicalEdge{A: a, B: b}
}

// OverlayLink represents an active bridge between two distinct authorized notes.
type OverlayLink struct {
	A      string `json:"a"`
	B      string `json:"b"`
	Anchor string `json:"anchor"`
	Target string `json:"target"`
	Term   string `json:"term"`
	Kind   string `json:"kind"`
	DF     int    `json:"df"`
	Weight int    `json:"weight"`
}

func (l OverlayLink) canonicalEdge() CanonicalEdge {
	return CanonicalizeEdge(l.A, l.B)
}

func (l OverlayLink) clone() OverlayLink { return l }

// EdgeCooldown tracks the recent edit direction and reversal cooldown for one
// canonical edge so learners skip oscillating flips.
type EdgeCooldown struct {
	A             string `json:"a"`
	B             string `json:"b"`
	LastOp        string `json:"last_op"`
	LastWave      uint64 `json:"last_wave"`
	CooldownUntil uint64 `json:"cooldown_until"`
	Reversals     uint64 `json:"reversals"`
}

// SplitCooldown tracks reversed room splits to avoid immediate re-splitting.
type SplitCooldown struct {
	Room          string `json:"room"`
	ID            string `json:"id"`
	CooldownUntil uint64 `json:"cooldown_until"`
	Reversals     uint64 `json:"reversals"`
}

// LinkOverlay stores active links alongside anti-oscillation cooldown state.
type LinkOverlay struct {
	Links          []OverlayLink   `json:"links"`
	Reversals      []EdgeCooldown  `json:"reversals"`
	SplitReversals []SplitCooldown `json:"split_reversals"`
	Wave           uint64          `json:"wave"`
}

// Clone returns an independent deep copy of the overlay.
func (o LinkOverlay) Clone() LinkOverlay {
	return LinkOverlay{
		Links:          nonNilClone(o.Links),
		Reversals:      nonNilClone(o.Reversals),
		SplitReversals: nonNilClone(o.SplitReversals),
		Wave:           o.Wave,
	}
}

// Digest computes the SHA-256 hex digest of the canonical active links.
func (o LinkOverlay) Digest() (string, error) {
	if len(o.Links) > links.MaxPairs {
		return "", ErrState
	}
	sorted := nonNilClone(o.Links)
	seen := make(map[CanonicalEdge]bool, len(sorted))
	for i := range sorted {
		c, err := normalizeLink(sorted[i], nil)
		if err != nil {
			return "", err
		}
		edge := c.canonicalEdge()
		if seen[edge] {
			return "", ErrState
		}
		seen[edge] = true
		sorted[i] = c
	}
	slices.SortFunc(sorted, compareLinks)
	raw, err := json.Marshal(sorted)
	if err != nil {
		return "", ErrState
	}
	return sha256Hex(raw), nil
}

// RoomSplit describes moving confused note IDs from one room into another.
type RoomSplit struct {
	FromRoom string   `json:"from_room"`
	ToRoom   string   `json:"to_room"`
	MovedIDs []string `json:"moved_ids"`
}

func (rs *RoomSplit) clone() *RoomSplit {
	if rs == nil {
		return nil
	}
	return &RoomSplit{
		FromRoom: rs.FromRoom,
		ToRoom:   rs.ToRoom,
		MovedIDs: slices.Clone(rs.MovedIDs),
	}
}

// Edit represents a single reversible overlay or room-split mutation.
type Edit struct {
	Kind    EditKind     `json:"kind"`
	Link    *OverlayLink `json:"link,omitempty"`
	OldLink *OverlayLink `json:"old_link,omitempty"`
	NewLink *OverlayLink `json:"new_link,omitempty"`
	Split   *RoomSplit   `json:"split,omitempty"`
	IsUndo  bool         `json:"is_undo,omitempty"`
	Reason  string       `json:"reason,omitempty"`
	Undo    *Edit        `json:"undo,omitempty"`
}

// State holds the complete versioned catalog, room partition, and link overlay.
// No practice questions, transcripts, or answer keys ever enter State.
type State struct {
	Notes   []catalog.Note  `json:"notes"`
	Base    []catalog.Group `json:"base"`
	Rooms   []catalog.Group `json:"rooms"`
	Overlay LinkOverlay     `json:"overlay"`
}

// Clone returns an independent deep copy of State.
func (s State) Clone() State {
	out := State{
		Notes:   slices.Clone(s.Notes),
		Base:    cloneGroups(s.Base),
		Rooms:   cloneGroups(s.Rooms),
		Overlay: s.Overlay.Clone(),
	}
	return out
}

type topologySnapshot struct {
	Notes []catalog.Note  `json:"notes"`
	Rooms []catalog.Group `json:"rooms"`
	Links []OverlayLink   `json:"links"`
}

// TopologyDigest returns the SHA-256 hex digest over canonical notes, active
// rooms, and active overlay links (independent of wave and cooldown counters).
func (s State) TopologyDigest() (string, error) {
	canon, _, err := canonicalizeState(s)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(topologySnapshot{
		Notes: canon.Notes,
		Rooms: canon.Rooms,
		Links: canon.Overlay.Links,
	})
	if err != nil {
		return "", ErrState
	}
	return sha256Hex(raw), nil
}

// Digest returns the SHA-256 hex digest of the full canonical State JSON.
func (s State) Digest() (string, error) {
	_, raw, err := canonicalizeState(s)
	if err != nil {
		return "", err
	}
	return sha256Hex(raw), nil
}

// Revision describes a published version and its SHA-256 integrity digests.
type Revision struct {
	Version        uint64 `json:"version"`
	StateDigest    string `json:"state_digest"`
	TopologyDigest string `json:"topology_digest"`
	DocDigest      string `json:"doc_digest"`
}

type document struct {
	Format string `json:"format"`
	Digest string `json:"digest"`
	State  State  `json:"state"`
}

// Start initializes a new versioned retrieval overlay scope at version 1.
// Returns engine.ErrStale if the scope already exists.
func Start(c *engine.Coordinator, scope string, notes []catalog.Note, base []catalog.Group, initialLinks []OverlayLink) (Revision, error) {
	if c == nil {
		return Revision{}, ErrState
	}
	st := State{
		Notes: slices.Clone(notes),
		Base:  cloneGroups(base),
		Rooms: cloneGroups(base),
		Overlay: LinkOverlay{
			Links:          nonNilClone(initialLinks),
			Reversals:      []EdgeCooldown{},
			SplitReversals: []SplitCooldown{},
			Wave:           0,
		},
	}
	canon, docBytes, rev, err := marshalDocument(st)
	if err != nil {
		return Revision{}, err
	}
	_ = canon
	ver, err := c.Publish(scope, 0, docBytes)
	if err != nil {
		return Revision{}, err
	}
	rev.Version = ver
	return rev, nil
}

// Apply validates and applies edit to s using DefaultCooldownWaves, returning
// the updated canonical State without mutating s.
func (s State) Apply(edit Edit) (State, error) {
	return s.ApplyWithCooldown(edit, DefaultCooldownWaves)
}

// ApplyWithCooldown validates and applies edit to s with an explicit cooldown
// window for reversed edges and undone room splits.
func (s State) ApplyWithCooldown(edit Edit, cooldownWaves int) (State, error) {
	if cooldownWaves < 1 {
		return State{}, ErrEdit
	}
	canon, _, err := canonicalizeState(s)
	if err != nil {
		return State{}, err
	}
	notesMap := make(map[string]catalog.Note, len(canon.Notes))
	for _, n := range canon.Notes {
		notesMap[n.ID] = n
	}

	validated, err := applyCoreEdit(canon, notesMap, edit, cooldownWaves)
	if err != nil {
		return State{}, err
	}
	if edit.Undo != nil {
		if err := validateEditInverse(canon, validated, notesMap, edit, cooldownWaves); err != nil {
			return State{}, err
		}
	}
	return validated, nil
}

func validEditShape(e Edit) bool {
	switch e.Kind {
	case EditNoop:
		return e.Link == nil && e.OldLink == nil && e.NewLink == nil && e.Split == nil
	case EditAddLink, EditDeleteLink:
		return e.Link != nil && e.OldLink == nil && e.NewLink == nil && e.Split == nil
	case EditRedirectLink:
		return e.Link == nil && e.OldLink != nil && e.NewLink != nil && e.Split == nil
	case EditSplitConfused, EditMergeRoom:
		return e.Link == nil && e.OldLink == nil && e.NewLink == nil && e.Split != nil
	default:
		return false
	}
}

func applyCoreEdit(canon State, notesMap map[string]catalog.Note, edit Edit, cooldownWaves int) (State, error) {
	if !validEditShape(edit) {
		return State{}, ErrEdit
	}
	next := canon.Clone()
	next.Overlay.Wave++
	wave := next.Overlay.Wave
	until := wave + uint64(cooldownWaves)

	switch edit.Kind {
	case EditNoop:
		// Advances wave monotonically while leaving rooms and links intact.

	case EditAddLink:
		lnk, err := normalizeLink(*edit.Link, notesMap)
		if err != nil {
			return State{}, ErrEdit
		}
		if findLinkIndex(next.Overlay.Links, lnk.canonicalEdge()) >= 0 {
			return State{}, ErrEdit
		}
		next.Overlay.Links = append(next.Overlay.Links, lnk)
		recordEdgeOp(&next.Overlay.Reversals, lnk.canonicalEdge(), "added", wave, until, edit.IsUndo)

	case EditDeleteLink:
		lnk, err := normalizeLink(*edit.Link, notesMap)
		if err != nil {
			return State{}, ErrEdit
		}
		idx := findLinkIndex(next.Overlay.Links, lnk.canonicalEdge())
		if idx < 0 || next.Overlay.Links[idx] != lnk {
			return State{}, ErrEdit
		}
		next.Overlay.Links = slices.Delete(next.Overlay.Links, idx, idx+1)
		recordEdgeOp(&next.Overlay.Reversals, lnk.canonicalEdge(), "removed", wave, until, edit.IsUndo)

	case EditRedirectLink:
		oldLnk, err := normalizeLink(*edit.OldLink, notesMap)
		if err != nil {
			return State{}, ErrEdit
		}
		newLnk, err := normalizeLink(*edit.NewLink, notesMap)
		if err != nil {
			return State{}, ErrEdit
		}
		oldEdge := oldLnk.canonicalEdge()
		newEdge := newLnk.canonicalEdge()
		if oldEdge == newEdge {
			return State{}, ErrEdit
		}
		oldIdx := findLinkIndex(next.Overlay.Links, oldEdge)
		if oldIdx < 0 || next.Overlay.Links[oldIdx] != oldLnk {
			return State{}, ErrEdit
		}
		if findLinkIndex(next.Overlay.Links, newEdge) >= 0 {
			return State{}, ErrEdit
		}
		next.Overlay.Links[oldIdx] = newLnk
		recordEdgeOp(&next.Overlay.Reversals, oldEdge, "removed", wave, until, edit.IsUndo)
		recordEdgeOp(&next.Overlay.Reversals, newEdge, "added", wave, until, edit.IsUndo)

	case EditSplitConfused:
		rooms, err := applySplit(next.Rooms, *edit.Split)
		if err != nil {
			return State{}, err
		}
		next.Rooms = rooms

	case EditMergeRoom:
		rooms, err := applyMerge(next.Rooms, *edit.Split)
		if err != nil {
			return State{}, err
		}
		next.Rooms = rooms
		if edit.IsUndo {
			for _, id := range edit.Split.MovedIDs {
				recordSplitUndo(&next.Overlay.SplitReversals, edit.Split.ToRoom, id, until)
			}
		}
	}

	validated, _, err := canonicalizeState(next)
	if err != nil {
		return State{}, fmt.Errorf("%w: %v", ErrEdit, err)
	}
	return validated, nil
}

func linksEqualNormalized(a, b OverlayLink, notesMap map[string]catalog.Note) bool {
	na, err := normalizeLink(a, notesMap)
	if err != nil {
		return false
	}
	nb, err := normalizeLink(b, notesMap)
	if err != nil {
		return false
	}
	return na == nb
}

func validateInversePair(edit Edit, notesMap map[string]catalog.Note) error {
	if !validEditShape(edit) || edit.Undo == nil || edit.Undo.Undo != nil || !validEditShape(*edit.Undo) {
		return ErrEdit
	}
	inv := edit.Undo
	switch edit.Kind {
	case EditNoop:
		if inv.Kind != EditNoop {
			return ErrEdit
		}
	case EditAddLink:
		if inv.Kind != EditDeleteLink || !linksEqualNormalized(*edit.Link, *inv.Link, notesMap) {
			return ErrEdit
		}
	case EditDeleteLink:
		if inv.Kind != EditAddLink || !linksEqualNormalized(*edit.Link, *inv.Link, notesMap) {
			return ErrEdit
		}
	case EditRedirectLink:
		if inv.Kind != EditRedirectLink ||
			!linksEqualNormalized(*edit.NewLink, *inv.OldLink, notesMap) ||
			!linksEqualNormalized(*edit.OldLink, *inv.NewLink, notesMap) {
			return ErrEdit
		}
	case EditSplitConfused:
		if inv.Kind != EditMergeRoom || !sameInverseSplit(*edit.Split, *inv.Split) {
			return ErrEdit
		}
	case EditMergeRoom:
		if inv.Kind != EditSplitConfused || !sameInverseSplit(*edit.Split, *inv.Split) {
			return ErrEdit
		}
	default:
		return ErrEdit
	}
	return nil
}

func sameInverseSplit(fwd, inv RoomSplit) bool {
	if fwd.FromRoom != inv.ToRoom || fwd.ToRoom != inv.FromRoom || len(fwd.MovedIDs) != len(inv.MovedIDs) || len(fwd.MovedIDs) == 0 {
		return false
	}
	a := slices.Clone(fwd.MovedIDs)
	b := slices.Clone(inv.MovedIDs)
	slices.Sort(a)
	slices.Sort(b)
	for i := range a {
		if a[i] != b[i] || (i > 0 && a[i] == a[i-1]) {
			return false
		}
	}
	return true
}

func validateEditInverse(preimage, postimage State, notesMap map[string]catalog.Note, edit Edit, cooldownWaves int) error {
	if err := validateInversePair(edit, notesMap); err != nil {
		return err
	}
	undo := cloneEdit(*edit.Undo)
	undo.IsUndo = true
	reverted, err := applyCoreEdit(postimage, notesMap, undo, cooldownWaves)
	if err != nil {
		return ErrEdit
	}
	if !topologyEqual(preimage, reverted) {
		return ErrEdit
	}
	return nil
}

func topologyEqual(a, b State) bool {
	if !slices.Equal(a.Notes, b.Notes) || !slices.Equal(a.Overlay.Links, b.Overlay.Links) {
		return false
	}
	if len(a.Rooms) != len(b.Rooms) {
		return false
	}
	for i := range a.Rooms {
		if a.Rooms[i].Name != b.Rooms[i].Name || !slices.Equal(a.Rooms[i].IDs, b.Rooms[i].IDs) {
			return false
		}
	}
	return true
}

// ApplyEdit atomically validates and applies edit to the persisted scope if its
// current Coordinator version equals expected. Returns engine.ErrStale on mismatch.
func ApplyEdit(ctx context.Context, c *engine.Coordinator, scope string, expected uint64, edit Edit) (Revision, error) {
	return applyEditWithCooldown(ctx, c, scope, expected, edit, DefaultCooldownWaves)
}

func applyEditWithCooldown(ctx context.Context, c *engine.Coordinator, scope string, expected uint64, edit Edit, cooldownWaves int) (Revision, error) {
	if c == nil {
		return Revision{}, ErrState
	}
	if err := ctx.Err(); err != nil {
		return Revision{}, err
	}
	v, err := c.View(scope)
	if err != nil {
		return Revision{}, err
	}
	r, err := OpenReader(v, scope)
	if err != nil {
		return Revision{}, err
	}
	if r.version != expected {
		return Revision{}, engine.ErrStale
	}
	nextState, err := r.state.ApplyWithCooldown(edit, cooldownWaves)
	if err != nil {
		return Revision{}, err
	}
	_, docBytes, rev, err := marshalDocument(nextState)
	if err != nil {
		return Revision{}, err
	}
	if err := ctx.Err(); err != nil {
		return Revision{}, err
	}
	ver, err := c.Publish(scope, expected, docBytes)
	if err != nil {
		return Revision{}, err
	}
	rev.Version = ver
	return rev, nil
}

func marshalDocument(s State) (State, []byte, Revision, error) {
	canon, stateBytes, err := canonicalizeState(s)
	if err != nil {
		return State{}, nil, Revision{}, err
	}
	stateDigest := sha256Hex(stateBytes)
	topoBytes, err := json.Marshal(topologySnapshot{
		Notes: canon.Notes,
		Rooms: canon.Rooms,
		Links: canon.Overlay.Links,
	})
	if err != nil {
		return State{}, nil, Revision{}, ErrState
	}
	topoDigest := sha256Hex(topoBytes)
	doc := document{
		Format: Schema,
		Digest: stateDigest,
		State:  canon,
	}
	docBytes, err := json.Marshal(doc)
	if err != nil || len(docBytes) > catalog.MaxCatalogBytes {
		return State{}, nil, Revision{}, ErrState
	}
	rev := Revision{
		StateDigest:    stateDigest,
		TopologyDigest: topoDigest,
		DocDigest:      sha256Hex(docBytes),
	}
	return canon, docBytes, rev, nil
}

func canonicalizeState(s State) (State, []byte, error) {
	if err := catalog.Validate(s.Notes); err != nil {
		return State{}, nil, fmt.Errorf("%w: %v", ErrState, err)
	}
	notes := slices.Clone(s.Notes)
	slices.SortFunc(notes, func(a, b catalog.Note) int { return cmp.Compare(a.ID, b.ID) })
	notesMap := make(map[string]catalog.Note, len(notes))
	for _, n := range notes {
		notesMap[n.ID] = n
	}

	base, err := canonicalizeGroups(notes, s.Base)
	if err != nil {
		return State{}, nil, err
	}
	rooms, err := canonicalizeGroups(notes, s.Rooms)
	if err != nil {
		return State{}, nil, err
	}

	if len(s.Overlay.Links) > links.MaxPairs {
		return State{}, nil, ErrState
	}
	normLinks := make([]OverlayLink, 0, len(s.Overlay.Links))
	seenEdges := make(map[CanonicalEdge]bool, len(s.Overlay.Links))
	for _, rawLink := range s.Overlay.Links {
		lnk, err := normalizeLink(rawLink, notesMap)
		if err != nil {
			return State{}, nil, err
		}
		edge := lnk.canonicalEdge()
		if seenEdges[edge] {
			return State{}, nil, ErrState
		}
		seenEdges[edge] = true
		normLinks = append(normLinks, lnk)
	}
	slices.SortFunc(normLinks, compareLinks)

	reversals := make([]EdgeCooldown, 0, len(s.Overlay.Reversals))
	seenRev := make(map[CanonicalEdge]bool, len(s.Overlay.Reversals))
	for _, r := range s.Overlay.Reversals {
		if _, ok := notesMap[r.A]; !ok {
			return State{}, nil, ErrState
		}
		if _, ok := notesMap[r.B]; !ok {
			return State{}, nil, ErrState
		}
		if r.A >= r.B || r.LastWave == 0 || r.LastWave > s.Overlay.Wave || (r.LastOp != "added" && r.LastOp != "removed") {
			return State{}, nil, ErrState
		}
		edge := CanonicalEdge{A: r.A, B: r.B}
		if seenRev[edge] {
			return State{}, nil, ErrState
		}
		seenRev[edge] = true
		reversals = append(reversals, r)
	}
	slices.SortFunc(reversals, func(x, y EdgeCooldown) int {
		if c := cmp.Compare(x.A, y.A); c != 0 {
			return c
		}
		return cmp.Compare(x.B, y.B)
	})

	splitRev := make([]SplitCooldown, 0, len(s.Overlay.SplitReversals))
	seenSplit := make(map[[2]string]bool, len(s.Overlay.SplitReversals))
	for _, sr := range s.Overlay.SplitReversals {
		if !catalog.ValidName(sr.Room) || sr.Reversals == 0 || sr.CooldownUntil == 0 {
			return State{}, nil, ErrState
		}
		if _, ok := notesMap[sr.ID]; !ok {
			return State{}, nil, ErrState
		}
		k := [2]string{sr.Room, sr.ID}
		if seenSplit[k] {
			return State{}, nil, ErrState
		}
		seenSplit[k] = true
		splitRev = append(splitRev, sr)
	}
	slices.SortFunc(splitRev, func(x, y SplitCooldown) int {
		if c := cmp.Compare(x.Room, y.Room); c != 0 {
			return c
		}
		return cmp.Compare(x.ID, y.ID)
	})

	canon := State{
		Notes: notes,
		Base:  base,
		Rooms: rooms,
		Overlay: LinkOverlay{
			Links:          normLinks,
			Reversals:      reversals,
			SplitReversals: splitRev,
			Wave:           s.Overlay.Wave,
		},
	}
	raw, err := json.Marshal(canon)
	if err != nil || len(raw) > catalog.MaxCatalogBytes {
		return State{}, nil, ErrState
	}
	return canon, raw, nil
}

func canonicalizeGroups(notes []catalog.Note, groups []catalog.Group) ([]catalog.Group, error) {
	if _, err := catalog.Publish(engine.New(), "validate", 0, notes, groups); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrState, err)
	}
	out := cloneGroups(groups)
	for i := range out {
		slices.Sort(out[i].IDs)
	}
	slices.SortFunc(out, func(a, b catalog.Group) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func normalizeLink(l OverlayLink, notesMap map[string]catalog.Note) (OverlayLink, error) {
	if l.Anchor == "" && l.A != "" && l.B != "" {
		l.Anchor, l.Target = l.A, l.B
	}
	if l.Anchor == "" || l.Target == "" || l.Anchor == l.Target {
		return OverlayLink{}, ErrState
	}
	if notesMap != nil {
		if _, ok := notesMap[l.Anchor]; !ok {
			return OverlayLink{}, ErrState
		}
		if _, ok := notesMap[l.Target]; !ok {
			return OverlayLink{}, ErrState
		}
	}
	edge := CanonicalizeEdge(l.Anchor, l.Target)
	if (l.A != "" || l.B != "") && (l.A != edge.A || l.B != edge.B) {
		return OverlayLink{}, ErrState
	}
	l.A, l.B = edge.A, edge.B
	switch l.Kind {
	case "":
		l.Kind = "direct"
	case "direct", "phrase", "name", "term":
	default:
		return OverlayLink{}, ErrState
	}
	if l.DF == 0 {
		l.DF = 2
	}
	if l.DF < 2 || l.DF > catalog.MaxNotes {
		return OverlayLink{}, ErrState
	}
	if l.Weight == 0 {
		l.Weight = DefaultLinkWeight
	}
	if l.Weight < 0 || l.Weight > MaxLinkWeight || !utf8.ValidString(l.Term) {
		return OverlayLink{}, ErrState
	}
	return l, nil
}

func findLinkIndex(list []OverlayLink, edge CanonicalEdge) int {
	for i, l := range list {
		if l.A == edge.A && l.B == edge.B {
			return i
		}
	}
	return -1
}

func recordEdgeOp(reversals *[]EdgeCooldown, edge CanonicalEdge, op string, wave, until uint64, isUndo bool) {
	for i := range *reversals {
		r := &(*reversals)[i]
		if r.A == edge.A && r.B == edge.B {
			reversed := isUndo || (r.LastOp != "" && r.LastOp != op)
			r.LastOp = op
			r.LastWave = wave
			if reversed {
				r.CooldownUntil = max(r.CooldownUntil, until)
				r.Reversals++
			}
			return
		}
	}
	entry := EdgeCooldown{
		A:        edge.A,
		B:        edge.B,
		LastOp:   op,
		LastWave: wave,
	}
	if isUndo {
		entry.CooldownUntil = until
		entry.Reversals = 1
	}
	*reversals = append(*reversals, entry)
}

func recordSplitUndo(reversals *[]SplitCooldown, room, id string, until uint64) {
	for i := range *reversals {
		r := &(*reversals)[i]
		if r.Room == room && r.ID == id {
			r.CooldownUntil = max(r.CooldownUntil, until)
			r.Reversals++
			return
		}
	}
	*reversals = append(*reversals, SplitCooldown{
		Room:          room,
		ID:            id,
		CooldownUntil: until,
		Reversals:     1,
	})
}

func applySplit(groups []catalog.Group, sp RoomSplit) ([]catalog.Group, error) {
	if !catalog.ValidName(sp.FromRoom) || !catalog.ValidName(sp.ToRoom) || sp.FromRoom == sp.ToRoom || len(sp.MovedIDs) == 0 {
		return nil, ErrEdit
	}
	byName := make(map[string][]string, len(groups))
	for _, g := range groups {
		byName[g.Name] = slices.Clone(g.IDs)
	}
	src, ok := byName[sp.FromRoom]
	if !ok {
		return nil, ErrEdit
	}
	if _, exists := byName[sp.ToRoom]; exists {
		return nil, ErrEdit
	}
	srcSet := make(map[string]bool, len(src))
	for _, id := range src {
		srcSet[id] = true
	}
	moveSet := make(map[string]bool, len(sp.MovedIDs))
	for _, id := range sp.MovedIDs {
		if moveSet[id] || !srcSet[id] {
			return nil, ErrEdit
		}
		moveSet[id] = true
	}
	if len(moveSet) >= len(src) {
		return nil, ErrEdit
	}
	kept := make([]string, 0, len(src)-len(moveSet))
	moved := make([]string, 0, len(moveSet))
	for _, id := range src {
		if moveSet[id] {
			moved = append(moved, id)
		} else {
			kept = append(kept, id)
		}
	}
	byName[sp.FromRoom] = kept
	byName[sp.ToRoom] = moved
	return groupsFromMap(byName), nil
}

func applyMerge(groups []catalog.Group, sp RoomSplit) ([]catalog.Group, error) {
	if !catalog.ValidName(sp.FromRoom) || !catalog.ValidName(sp.ToRoom) || sp.FromRoom == sp.ToRoom || len(sp.MovedIDs) == 0 {
		return nil, ErrEdit
	}
	byName := make(map[string][]string, len(groups))
	for _, g := range groups {
		byName[g.Name] = slices.Clone(g.IDs)
	}
	src, ok := byName[sp.FromRoom]
	if !ok {
		return nil, ErrEdit
	}
	dst, ok := byName[sp.ToRoom]
	if !ok {
		return nil, ErrEdit
	}
	srcSet := make(map[string]bool, len(src))
	for _, id := range src {
		srcSet[id] = true
	}
	moveSet := make(map[string]bool, len(sp.MovedIDs))
	for _, id := range sp.MovedIDs {
		if moveSet[id] || !srcSet[id] {
			return nil, ErrEdit
		}
		moveSet[id] = true
	}
	kept := make([]string, 0, len(src)-len(moveSet))
	for _, id := range src {
		if moveSet[id] {
			dst = append(dst, id)
		} else {
			kept = append(kept, id)
		}
	}
	if len(kept) == 0 {
		delete(byName, sp.FromRoom)
	} else {
		byName[sp.FromRoom] = kept
	}
	byName[sp.ToRoom] = dst
	return groupsFromMap(byName), nil
}

func groupsFromMap(byName map[string][]string) []catalog.Group {
	out := make([]catalog.Group, 0, len(byName))
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		ids := byName[name]
		slices.Sort(ids)
		out = append(out, catalog.Group{Name: name, IDs: ids})
	}
	return out
}

func nextSplitRoomName(fromRoom string, rooms []catalog.Group, base []catalog.Group) string {
	used := make(map[string]bool, len(rooms)+len(base))
	for _, g := range rooms {
		used[g.Name] = true
	}
	for _, g := range base {
		used[g.Name] = true
	}
	prefix := strings.TrimRight(fromRoom, "-")
	const suffixTag = "-split"
	if len(prefix)+len(suffixTag) > 50 {
		prefix = strings.TrimRight(prefix[:50-len(suffixTag)], "-")
	}
	if prefix == "" {
		prefix = "room"
	}
	stem := prefix + suffixTag
	for i := 1; ; i++ {
		cand := stem + "-" + strconv.Itoa(i)
		if !used[cand] && catalog.ValidName(cand) {
			return cand
		}
	}
}

func compareLinks(a, b OverlayLink) int {
	if c := cmp.Compare(a.A, b.A); c != 0 {
		return c
	}
	return cmp.Compare(a.B, b.B)
}

func cloneGroups(in []catalog.Group) []catalog.Group {
	out := make([]catalog.Group, len(in))
	for i, g := range in {
		out[i] = catalog.Group{Name: g.Name, IDs: slices.Clone(g.IDs)}
	}
	return out
}

func nonNilClone[T any](in []T) []T {
	if len(in) == 0 {
		return []T{}
	}
	return slices.Clone(in)
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%x", sum)
}

// verifyCanonicalDocument unmarshals and verifies canonical JSON + SHA-256 digest.
func verifyCanonicalDocument(raw []byte) (State, Revision, error) {
	if len(raw) > catalog.MaxCatalogBytes {
		return State{}, Revision{}, ErrState
	}
	var doc document
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Format != Schema {
		return State{}, Revision{}, ErrState
	}
	canon, docBytes, rev, err := marshalDocument(doc.State)
	if err != nil {
		return State{}, Revision{}, err
	}
	if doc.Digest != rev.StateDigest || !bytes.Equal(raw, docBytes) {
		return State{}, Revision{}, ErrState
	}
	return canon, rev, nil
}
