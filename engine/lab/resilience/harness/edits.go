package harness

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/links"
)

// EditOp identifies a reversible graph, room, check-route, or staleness edit.
type EditOp string

const (
	OpNoop          EditOp = "noop"
	OpAddLink       EditOp = "add_link"
	OpDeleteLink    EditOp = "delete_link"
	OpRedirectLink  EditOp = "redirect_link"
	OpSplitConfused EditOp = "split_confused"
	OpSetStaleTTL   EditOp = "set_stale_ttl"
	OpInviteCheck   EditOp = "invite_check"
	OpDropCheck     EditOp = "drop_check"
	OpRedirectCheck EditOp = "redirect_check"
)

// ErrInvalidEdit reports a malformed, redundant, or inapplicable edit proposal.
var ErrInvalidEdit = errors.New("harness: invalid edit proposal")

// EditProposal describes one reversible state mutation within the 9-op vocabulary.
type EditProposal struct {
	Op EditOp `json:"op"`

	// Link fields (add_link, delete_link, redirect_link).
	A         string `json:"a,omitempty"`
	B         string `json:"b,omitempty"`
	Anchor    string `json:"anchor,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	Term      string `json:"term,omitempty"`
	Kind      string `json:"kind,omitempty"`
	DF        int    `json:"df,omitempty"`
	Confirmed bool   `json:"confirmed,omitempty"`
	Boost     bool   `json:"boost,omitempty"`
	TTL       int    `json:"ttl,omitempty"`

	// Room split/merge fields (split_confused).
	SourceRoom string   `json:"source_room,omitempty"`
	TargetRoom string   `json:"target_room,omitempty"`
	MoveIDs    []string `json:"move_ids,omitempty"`

	// Staleness TTL field (set_stale_ttl) and optional metadata-clearing flags for redirects.
	StaleTTL  int  `json:"stale_ttl,omitempty"`
	ClearTTL  bool `json:"clear_ttl,omitempty"`
	ClearTerm bool `json:"clear_term,omitempty"`

	// Check route fields (invite_check, drop_check, redirect_check).
	Source    string `json:"source,omitempty"`
	Target    string `json:"target,omitempty"`
	CheckKind string `json:"check_kind,omitempty"`
	CheckTTL  int    `json:"check_ttl,omitempty"`

	Reason string `json:"reason,omitempty"`
}

// Transition records a single directional change on a canonical edge or route key.
type Transition struct {
	Key       string `json:"key"`
	Direction string `json:"direction"`
}

func orderedPair(a, b string) (string, string) {
	if b < a {
		return b, a
	}
	return a, b
}

// CanonicalEdgeKey returns the canonical undirected edge key for two note IDs.
func CanonicalEdgeKey(a, b string) string {
	lo, hi := orderedPair(a, b)
	return "edge:" + lo + "<->" + hi
}

// CanonicalRedirectEdgeKey returns the canonical route key for redirecting an edge on anchor.
func CanonicalRedirectEdgeKey(anchor, from, to string) string {
	lo, hi := orderedPair(from, to)
	return "redirect_edge:" + anchor + ":" + lo + "<->" + hi
}

// CanonicalCheckKey returns the canonical directed check route key.
func CanonicalCheckKey(kind, source, target string) string {
	if kind == "" {
		kind = "probe"
	}
	return "check:" + kind + ":" + source + "->" + target
}

// CanonicalRedirectCheckKey returns the canonical check-redirect route key.
func CanonicalRedirectCheckKey(kind, source, from, to string) string {
	if kind == "" {
		kind = "probe"
	}
	lo, hi := orderedPair(from, to)
	return "redirect_check:" + kind + ":" + source + ":" + lo + "<->" + hi
}

// CanonicalRoomPairKey returns the canonical unordered room-pair key.
func CanonicalRoomPairKey(r1, r2 string) string {
	lo, hi := orderedPair(r1, r2)
	return "room_pair:" + lo + "<->" + hi
}

// CanonicalSplitIDsKey returns a canonical key identifying the moved note ID subset.
func CanonicalSplitIDsKey(ids []string) string {
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	digest := sha256Hex([]byte(strings.Join(sorted, "\x00")))
	return "split_ids:" + digest[:16]
}

func redirectDir(from, to string) string {
	if from < to {
		return "fwd"
	}
	return "rev"
}

func undoReason(r string) string {
	if strings.TrimSpace(r) == "" {
		return "undo"
	}
	return "undo:" + r
}

func hasNote(s State, id string) bool {
	for _, n := range s.Notes {
		if n.ID == id {
			return true
		}
	}
	return false
}

func findLinkIndex(s State, a, b string) int {
	lo, hi := orderedPair(a, b)
	for i, l := range s.Links {
		if l.A == lo && l.B == hi {
			return i
		}
	}
	return -1
}

func findCheckIndex(s State, kind, source, target string) int {
	if kind == "" {
		kind = "probe"
	}
	for i, c := range s.Checks {
		if c.Kind == kind && c.Source == source && c.Target == target {
			return i
		}
	}
	return -1
}

// ApplyEdit validates prop against before, returning the updated canonical State,
// the exact inverse EditProposal within the 9-op model, and an error if invalid.
// ApplyEdit never mutates before in place.
func ApplyEdit(before State, prop EditProposal) (State, EditProposal, error) {
	if prop.Op == OpNoop {
		next, _, err := canonicalizeAndReturn(before)
		if err != nil {
			return State{}, EditProposal{}, err
		}
		return next, EditProposal{Op: OpNoop, Reason: undoReason(prop.Reason)}, nil
	}
	if before.Fixed {
		return State{}, EditProposal{}, ErrFixedState
	}

	next := before.Clone()
	var inverse EditProposal

	switch prop.Op {
	case OpAddLink:
		if prop.A == "" || prop.B == "" || prop.A == prop.B {
			return State{}, EditProposal{}, fmt.Errorf("%w: add_link requires distinct endpoints", ErrInvalidEdit)
		}
		if !hasNote(next, prop.A) || !hasNote(next, prop.B) {
			return State{}, EditProposal{}, fmt.Errorf("%w: unknown note endpoint in add_link", ErrInvalidEdit)
		}
		a, b := orderedPair(prop.A, prop.B)
		if findLinkIndex(next, a, b) >= 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: link %s<->%s already exists", ErrInvalidEdit, a, b)
		}
		kind := prop.Kind
		if kind == "" {
			kind = "direct"
		}
		df := prop.DF
		if df == 0 {
			df = 2
		}
		l, err := normalizeLink(Link{
			Edge:      links.Edge{A: a, B: b, Term: prop.Term, Kind: kind, DF: df},
			Confirmed: prop.Confirmed,
			Boost:     prop.Boost,
			TTL:       prop.TTL,
		})
		if err != nil {
			return State{}, EditProposal{}, fmt.Errorf("%w: %v", ErrInvalidEdit, err)
		}
		next.Links = append(next.Links, l)
		inverse = EditProposal{Op: OpDeleteLink, A: a, B: b, Reason: undoReason(prop.Reason)}

	case OpDeleteLink:
		if prop.A == "" || prop.B == "" || prop.A == prop.B {
			return State{}, EditProposal{}, fmt.Errorf("%w: delete_link requires distinct endpoints", ErrInvalidEdit)
		}
		idx := findLinkIndex(next, prop.A, prop.B)
		if idx < 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: link %s<->%s not found", ErrInvalidEdit, prop.A, prop.B)
		}
		old := next.Links[idx]
		next.Links = slices.Delete(next.Links, idx, idx+1)
		inverse = EditProposal{
			Op:        OpAddLink,
			A:         old.A,
			B:         old.B,
			Term:      old.Term,
			Kind:      old.Kind,
			DF:        old.DF,
			Confirmed: old.Confirmed,
			Boost:     old.Boost,
			TTL:       old.TTL,
			Reason:    undoReason(prop.Reason),
		}

	case OpRedirectLink:
		anchor := prop.Anchor
		if anchor == "" {
			anchor = prop.A
		}
		if anchor == "" || prop.From == "" || prop.To == "" ||
			anchor == prop.From || anchor == prop.To || prop.From == prop.To {
			return State{}, EditProposal{}, fmt.Errorf("%w: redirect_link requires distinct anchor, from, and to", ErrInvalidEdit)
		}
		if prop.DF < 0 || prop.TTL < 0 || (prop.ClearTTL && prop.TTL > 0) || (prop.ClearTerm && prop.Term != "") {
			return State{}, EditProposal{}, fmt.Errorf("%w: invalid redirect_link metadata", ErrInvalidEdit)
		}
		if !hasNote(next, anchor) || !hasNote(next, prop.From) || !hasNote(next, prop.To) {
			return State{}, EditProposal{}, fmt.Errorf("%w: unknown note endpoint in redirect_link", ErrInvalidEdit)
		}
		oldIdx := findLinkIndex(next, anchor, prop.From)
		if oldIdx < 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: source link %s<->%s not found", ErrInvalidEdit, anchor, prop.From)
		}
		if findLinkIndex(next, anchor, prop.To) >= 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: target link %s<->%s already exists", ErrInvalidEdit, anchor, prop.To)
		}
		old := next.Links[oldIdx]
		newA, newB := orderedPair(anchor, prop.To)
		updated := old
		updated.A, updated.B = newA, newB
		if prop.Kind != "" {
			updated.Kind = prop.Kind
		}
		if prop.ClearTerm {
			updated.Term = ""
		} else if prop.Term != "" {
			updated.Term = prop.Term
		}
		if prop.DF > 0 {
			updated.DF = prop.DF
		}
		if prop.ClearTTL {
			updated.TTL = 0
		} else if prop.TTL > 0 {
			updated.TTL = prop.TTL
		}
		norm, err := normalizeLink(updated)
		if err != nil {
			return State{}, EditProposal{}, fmt.Errorf("%w: %v", ErrInvalidEdit, err)
		}
		next.Links[oldIdx] = norm
		inverse = EditProposal{
			Op:        OpRedirectLink,
			Anchor:    anchor,
			From:      prop.To,
			To:        prop.From,
			Term:      old.Term,
			Kind:      old.Kind,
			DF:        old.DF,
			Confirmed: old.Confirmed,
			Boost:     old.Boost,
			TTL:       old.TTL,
			ClearTTL:  old.TTL == 0 && norm.TTL != 0,
			ClearTerm: old.Term == "" && norm.Term != "",
			Reason:    undoReason(prop.Reason),
		}

	case OpSplitConfused:
		if !catalog.ValidName(prop.SourceRoom) || !catalog.ValidName(prop.TargetRoom) ||
			prop.SourceRoom == prop.TargetRoom || len(prop.MoveIDs) == 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: invalid split_confused arguments", ErrInvalidEdit)
		}
		srcIdx, dstIdx := -1, -1
		for i, g := range next.Rooms {
			if g.Name == prop.SourceRoom {
				srcIdx = i
			}
			if g.Name == prop.TargetRoom {
				dstIdx = i
			}
		}
		if srcIdx < 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: source room %q not found", ErrInvalidEdit, prop.SourceRoom)
		}
		srcSet := make(map[string]bool, len(next.Rooms[srcIdx].IDs))
		for _, id := range next.Rooms[srcIdx].IDs {
			srcSet[id] = true
		}
		moveSet := make(map[string]bool, len(prop.MoveIDs))
		moved := make([]string, 0, len(prop.MoveIDs))
		for _, id := range prop.MoveIDs {
			if moveSet[id] || !srcSet[id] {
				return State{}, EditProposal{}, fmt.Errorf("%w: invalid or duplicate move ID %q", ErrInvalidEdit, id)
			}
			moveSet[id] = true
			moved = append(moved, id)
		}
		slices.Sort(moved)
		// Splitting into a brand new room cannot leave the source room empty.
		// Rejoining into an existing room is permitted to empty SourceRoom.
		if dstIdx < 0 && len(moved) == len(next.Rooms[srcIdx].IDs) {
			return State{}, EditProposal{}, fmt.Errorf("%w: split_confused cannot empty %q into a new room", ErrInvalidEdit, prop.SourceRoom)
		}
		remaining := make([]string, 0, len(next.Rooms[srcIdx].IDs)-len(moved))
		for _, id := range next.Rooms[srcIdx].IDs {
			if !moveSet[id] {
				remaining = append(remaining, id)
			}
		}
		if dstIdx < 0 {
			next.Rooms = append(next.Rooms, catalog.Group{Name: prop.TargetRoom, IDs: moved})
		} else {
			next.Rooms[dstIdx].IDs = append(next.Rooms[dstIdx].IDs, moved...)
		}
		if len(remaining) == 0 {
			next.Rooms = slices.Delete(next.Rooms, srcIdx, srcIdx+1)
		} else {
			next.Rooms[srcIdx].IDs = remaining
		}
		inverse = EditProposal{
			Op:         OpSplitConfused,
			SourceRoom: prop.TargetRoom,
			TargetRoom: prop.SourceRoom,
			MoveIDs:    slices.Clone(moved),
			Reason:     undoReason(prop.Reason),
		}

	case OpSetStaleTTL:
		if prop.StaleTTL <= 0 || prop.StaleTTL > MaxStaleTTL {
			return State{}, EditProposal{}, fmt.Errorf("%w: stale_ttl %d out of [1,%d]", ErrInvalidEdit, prop.StaleTTL, MaxStaleTTL)
		}
		if prop.StaleTTL == next.StaleTTL {
			return State{}, EditProposal{}, fmt.Errorf("%w: stale_ttl already %d", ErrInvalidEdit, prop.StaleTTL)
		}
		oldTTL := next.StaleTTL
		next.StaleTTL = prop.StaleTTL
		inverse = EditProposal{
			Op:       OpSetStaleTTL,
			StaleTTL: oldTTL,
			Reason:   undoReason(prop.Reason),
		}

	case OpInviteCheck:
		kind := prop.CheckKind
		if kind == "" {
			kind = "probe"
		}
		ch, err := normalizeCheck(CheckRoute{
			Source: prop.Source,
			Target: prop.Target,
			Kind:   kind,
			TTL:    prop.CheckTTL,
		})
		if err != nil {
			return State{}, EditProposal{}, fmt.Errorf("%w: %v", ErrInvalidEdit, err)
		}
		if findCheckIndex(next, ch.Kind, ch.Source, ch.Target) >= 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: check route %s->%s (%s) already exists", ErrInvalidEdit, ch.Source, ch.Target, ch.Kind)
		}
		next.Checks = append(next.Checks, ch)
		inverse = EditProposal{
			Op:        OpDropCheck,
			Source:    ch.Source,
			Target:    ch.Target,
			CheckKind: ch.Kind,
			Reason:    undoReason(prop.Reason),
		}

	case OpDropCheck:
		kind := prop.CheckKind
		if kind == "" {
			kind = "probe"
		}
		idx := findCheckIndex(next, kind, prop.Source, prop.Target)
		if idx < 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: check route %s->%s (%s) not found", ErrInvalidEdit, prop.Source, prop.Target, kind)
		}
		old := next.Checks[idx]
		next.Checks = slices.Delete(next.Checks, idx, idx+1)
		inverse = EditProposal{
			Op:        OpInviteCheck,
			Source:    old.Source,
			Target:    old.Target,
			CheckKind: old.Kind,
			CheckTTL:  old.TTL,
			Reason:    undoReason(prop.Reason),
		}

	case OpRedirectCheck:
		kind := prop.CheckKind
		if kind == "" {
			kind = "probe"
		}
		if !validCheckIdent(prop.Source) || !validCheckIdent(prop.From) || !validCheckIdent(prop.To) ||
			prop.From == prop.To || prop.Source == prop.To {
			return State{}, EditProposal{}, fmt.Errorf("%w: invalid redirect_check endpoints", ErrInvalidEdit)
		}
		if prop.CheckTTL < 0 || (prop.ClearTTL && prop.CheckTTL > 0) {
			return State{}, EditProposal{}, fmt.Errorf("%w: invalid redirect_check ttl", ErrInvalidEdit)
		}
		idx := findCheckIndex(next, kind, prop.Source, prop.From)
		if idx < 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: check route %s->%s (%s) not found", ErrInvalidEdit, prop.Source, prop.From, kind)
		}
		if findCheckIndex(next, kind, prop.Source, prop.To) >= 0 {
			return State{}, EditProposal{}, fmt.Errorf("%w: check route %s->%s (%s) already exists", ErrInvalidEdit, prop.Source, prop.To, kind)
		}
		old := next.Checks[idx]
		ttl := old.TTL
		if prop.ClearTTL {
			ttl = 0
		} else if prop.CheckTTL > 0 {
			ttl = prop.CheckTTL
		}
		ch, err := normalizeCheck(CheckRoute{
			Source: prop.Source,
			Target: prop.To,
			Kind:   kind,
			TTL:    ttl,
		})
		if err != nil {
			return State{}, EditProposal{}, fmt.Errorf("%w: %v", ErrInvalidEdit, err)
		}
		next.Checks[idx] = ch
		inverse = EditProposal{
			Op:        OpRedirectCheck,
			Source:    prop.Source,
			From:      prop.To,
			To:        prop.From,
			CheckKind: old.Kind,
			CheckTTL:  old.TTL,
			ClearTTL:  old.TTL == 0 && ch.TTL != 0,
			Reason:    undoReason(prop.Reason),
		}

	default:
		return State{}, EditProposal{}, fmt.Errorf("%w: unknown op %q", ErrInvalidEdit, prop.Op)
	}

	norm, err := canonicalizeState(next)
	if err != nil {
		return State{}, EditProposal{}, fmt.Errorf("%w: %v", ErrInvalidEdit, err)
	}
	return norm, inverse, nil
}

func canonicalizeAndReturn(s State) (State, EditProposal, error) {
	norm, err := canonicalizeState(s)
	return norm, EditProposal{}, err
}

// ApplyEdits applies a slice of proposals sequentially without mutating before.
// If any edit fails, no state is updated and an error is returned.
func ApplyEdits(before State, props []EditProposal) (State, []EditProposal, error) {
	cur := before.Clone()
	inverses := make([]EditProposal, len(props))
	for i, prop := range props {
		next, inv, err := ApplyEdit(cur, prop)
		if err != nil {
			return State{}, nil, fmt.Errorf("edit %d (%s): %w", i, prop.Op, err)
		}
		cur = next
		inverses[i] = inv
	}
	slices.Reverse(inverses)
	return cur, inverses, nil
}

// EditTransitions extracts the canonical edge/route transitions caused by prop
// against before. It assumes prop is valid against before.
func EditTransitions(before State, prop EditProposal) ([]Transition, error) {
	switch prop.Op {
	case OpNoop:
		return nil, nil
	case OpAddLink:
		return []Transition{{Key: CanonicalEdgeKey(prop.A, prop.B), Direction: "+"}}, nil
	case OpDeleteLink:
		return []Transition{{Key: CanonicalEdgeKey(prop.A, prop.B), Direction: "-"}}, nil
	case OpRedirectLink:
		anchor := prop.Anchor
		if anchor == "" {
			anchor = prop.A
		}
		return []Transition{
			{Key: CanonicalEdgeKey(anchor, prop.From), Direction: "-"},
			{Key: CanonicalEdgeKey(anchor, prop.To), Direction: "+"},
			{Key: CanonicalRedirectEdgeKey(anchor, prop.From, prop.To), Direction: redirectDir(prop.From, prop.To)},
		}, nil
	case OpSplitConfused:
		dstExists := false
		srcLen := 0
		for _, g := range before.Rooms {
			if g.Name == prop.TargetRoom {
				dstExists = true
			}
			if g.Name == prop.SourceRoom {
				srcLen = len(g.IDs)
			}
		}
		splitDir := "split"
		if dstExists && len(prop.MoveIDs) == srcLen {
			splitDir = "merge"
		}
		return []Transition{
			{Key: CanonicalRoomPairKey(prop.SourceRoom, prop.TargetRoom), Direction: redirectDir(prop.SourceRoom, prop.TargetRoom)},
			{Key: CanonicalSplitIDsKey(prop.MoveIDs), Direction: splitDir},
		}, nil
	case OpSetStaleTTL:
		dir := "+"
		if prop.StaleTTL < before.StaleTTL {
			dir = "-"
		}
		return []Transition{{Key: "ttl:global", Direction: dir}}, nil
	case OpInviteCheck:
		return []Transition{{Key: CanonicalCheckKey(prop.CheckKind, prop.Source, prop.Target), Direction: "+"}}, nil
	case OpDropCheck:
		return []Transition{{Key: CanonicalCheckKey(prop.CheckKind, prop.Source, prop.Target), Direction: "-"}}, nil
	case OpRedirectCheck:
		return []Transition{
			{Key: CanonicalCheckKey(prop.CheckKind, prop.Source, prop.From), Direction: "-"},
			{Key: CanonicalCheckKey(prop.CheckKind, prop.Source, prop.To), Direction: "+"},
			{Key: CanonicalRedirectCheckKey(prop.CheckKind, prop.Source, prop.From, prop.To), Direction: redirectDir(prop.From, prop.To)},
		}, nil
	default:
		return nil, fmt.Errorf("%w: unknown op %q", ErrInvalidEdit, prop.Op)
	}
}

// DiffTransitions summarizes the state transitions between before and after
// (used when Rollback restores an earlier state).
func DiffTransitions(before, after State) []Transition {
	var ts []Transition
	beforeLinks := make(map[[2]string]bool, len(before.Links))
	for _, l := range before.Links {
		beforeLinks[[2]string{l.A, l.B}] = true
	}
	afterLinks := make(map[[2]string]bool, len(after.Links))
	for _, l := range after.Links {
		afterLinks[[2]string{l.A, l.B}] = true
		if !beforeLinks[[2]string{l.A, l.B}] {
			ts = append(ts, Transition{Key: CanonicalEdgeKey(l.A, l.B), Direction: "+"})
		}
	}
	for _, l := range before.Links {
		if !afterLinks[[2]string{l.A, l.B}] {
			ts = append(ts, Transition{Key: CanonicalEdgeKey(l.A, l.B), Direction: "-"})
		}
	}

	beforeChecks := make(map[[3]string]bool, len(before.Checks))
	for _, c := range before.Checks {
		beforeChecks[[3]string{c.Kind, c.Source, c.Target}] = true
	}
	afterChecks := make(map[[3]string]bool, len(after.Checks))
	for _, c := range after.Checks {
		afterChecks[[3]string{c.Kind, c.Source, c.Target}] = true
		if !beforeChecks[[3]string{c.Kind, c.Source, c.Target}] {
			ts = append(ts, Transition{Key: CanonicalCheckKey(c.Kind, c.Source, c.Target), Direction: "+"})
		}
	}
	for _, c := range before.Checks {
		if !afterChecks[[3]string{c.Kind, c.Source, c.Target}] {
			ts = append(ts, Transition{Key: CanonicalCheckKey(c.Kind, c.Source, c.Target), Direction: "-"})
		}
	}

	if after.StaleTTL > before.StaleTTL {
		ts = append(ts, Transition{Key: "ttl:global", Direction: "+"})
	} else if after.StaleTTL < before.StaleTTL {
		ts = append(ts, Transition{Key: "ttl:global", Direction: "-"})
	}

	beforeRoom := map[string]string{}
	beforeRooms := map[string]bool{}
	for _, g := range before.Rooms {
		beforeRooms[g.Name] = true
		for _, id := range g.IDs {
			beforeRoom[id] = g.Name
		}
	}
	afterRooms := map[string]bool{}
	movedByPair := map[[2]string][]string{}
	for _, g := range after.Rooms {
		afterRooms[g.Name] = true
		for _, id := range g.IDs {
			if prev := beforeRoom[id]; prev != "" && prev != g.Name {
				pair := [2]string{prev, g.Name}
				movedByPair[pair] = append(movedByPair[pair], id)
			}
		}
	}
	pairs := make([][2]string, 0, len(movedByPair))
	for pair := range movedByPair {
		pairs = append(pairs, pair)
	}
	slices.SortFunc(pairs, func(a, b [2]string) int {
		if a[0] != b[0] {
			return strings.Compare(a[0], b[0])
		}
		return strings.Compare(a[1], b[1])
	})
	for _, pair := range pairs {
		ids := movedByPair[pair]
		ts = append(ts, Transition{
			Key:       CanonicalRoomPairKey(pair[0], pair[1]),
			Direction: redirectDir(pair[0], pair[1]),
		})
		dir := "split"
		if beforeRooms[pair[1]] && !afterRooms[pair[0]] {
			dir = "merge"
		}
		ts = append(ts, Transition{
			Key:       CanonicalSplitIDsKey(ids),
			Direction: dir,
		})
	}
	return ts
}
