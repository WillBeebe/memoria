package retrieval

import (
	"cmp"
	"slices"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/recall"
)

// ErrQuery aliases recall.ErrQuery for invalid search inputs or budgets.
var ErrQuery = recall.ErrQuery

// Reader is an immutable, version-pinned retrieval index over an authorized
// scope snapshot. All methods are safe for concurrent use.
type Reader struct {
	state    State
	version  uint64
	revision Revision
	lexical  *recall.Reader
	notes    map[string]catalog.Note
	roomOf   map[string]string
	adjacent map[string][]OverlayLink
}

// OpenReader verifies the canonical JSON, SHA-256 digest, and room partition in
// one granted scope of an immutable engine.View, returning a pinned Reader.
func OpenReader(v engine.View, scope string) (*Reader, error) {
	raw, version, err := v.Read(scope)
	if err != nil {
		return nil, err
	}
	st, rev, err := verifyCanonicalDocument(raw)
	if err != nil {
		return nil, err
	}
	rev.Version = version

	tmp := engine.New()
	if _, err := catalog.Publish(tmp, scope, 0, st.Notes, st.Rooms); err != nil {
		return nil, err
	}
	snap, err := tmp.View(scope)
	if err != nil {
		return nil, err
	}
	lexical, err := recall.Open(snap, scope)
	if err != nil {
		return nil, err
	}

	notesMap := make(map[string]catalog.Note, len(st.Notes))
	for _, n := range st.Notes {
		notesMap[n.ID] = n
	}
	roomOf := make(map[string]string, len(st.Notes))
	for _, rm := range st.Rooms {
		for _, id := range rm.IDs {
			roomOf[id] = rm.Name
		}
	}
	adj := make(map[string][]OverlayLink)
	for _, lnk := range st.Overlay.Links {
		adj[lnk.A] = append(adj[lnk.A], lnk)
		adj[lnk.B] = append(adj[lnk.B], lnk)
	}

	return &Reader{
		state:    st,
		version:  version,
		revision: rev,
		lexical:  lexical,
		notes:    notesMap,
		roomOf:   roomOf,
		adjacent: adj,
	}, nil
}

// Version returns the pinned scope version observed when the Reader was opened.
func (r *Reader) Version() uint64 {
	if r == nil {
		return 0
	}
	return r.version
}

// Digest returns the SHA-256 hex digest of the canonical persisted state.
func (r *Reader) Digest() string {
	if r == nil {
		return ""
	}
	return r.revision.StateDigest
}

// StateDigest returns the SHA-256 hex digest of the canonical persisted state.
func (r *Reader) StateDigest() string { return r.Digest() }

// TopologyDigest returns the SHA-256 hex digest of canonical notes, rooms, and active links.
func (r *Reader) TopologyDigest() string {
	if r == nil {
		return ""
	}
	return r.revision.TopologyDigest
}

// Inventory returns a private copy of active room assignments and the pinned version.
// No note text is included.
func (r *Reader) Inventory() ([]catalog.Group, uint64) {
	if r == nil {
		return nil, 0
	}
	return cloneGroups(r.state.Rooms), r.version
}

// Overlay returns a private copy of the pinned LinkOverlay.
func (r *Reader) Overlay() LinkOverlay {
	if r == nil {
		return LinkOverlay{}
	}
	return r.state.Overlay.Clone()
}

// State returns a private copy of the complete pinned State.
func (r *Reader) State() State {
	if r == nil {
		return State{}
	}
	return r.state.Clone()
}

// NoteRoom returns the active room name for id, or "" if unknown.
func (r *Reader) NoteRoom(id string) string {
	if r == nil {
		return ""
	}
	return r.roomOf[id]
}

// Search ranks only notes explicitly listed in allowedIDs, up to limit (1..16).
// Active overlay links from the top lexical hit can boost eligible neighbors,
// but links never expand allowedIDs.
func (r *Reader) Search(question string, allowedIDs []string, limit int) ([]catalog.Note, error) {
	if r == nil || limit < 1 || limit > 16 {
		return nil, ErrQuery
	}
	ranked, err := r.lexical.Rank(question, allowedIDs)
	if err != nil {
		return nil, err
	}
	if len(ranked) == 0 {
		return []catalog.Note{}, nil
	}

	anchor := ranked[0]
	out := make([]catalog.Note, 0, min(limit, len(allowedIDs)))
	out = append(out, r.notes[anchor.ID])
	if limit == 1 {
		return out, nil
	}

	lexScores := make(map[string]int, len(allowedIDs))
	for _, id := range allowedIDs {
		lexScores[id] = 0
	}
	for _, m := range ranked {
		lexScores[m.ID] = m.Score
	}

	linkBonus := make(map[string]int64)
	for _, e := range r.adjacent[anchor.ID] {
		other := e.A
		if other == anchor.ID {
			other = e.B
		}
		if _, ok := lexScores[other]; !ok || other == anchor.ID {
			continue
		}
		bonus := int64(e.Weight) * int64(anchor.Score) / int64(max(1, e.DF-1))
		if bonus > linkBonus[other] {
			linkBonus[other] = bonus
		}
	}

	type scoredCandidate struct {
		id    string
		total int64
		lex   int
	}
	rest := make([]scoredCandidate, 0, len(allowedIDs))
	for _, id := range allowedIDs {
		if id == anchor.ID {
			continue
		}
		lex := lexScores[id]
		total := 100*int64(lex) + linkBonus[id]
		if total > 0 {
			rest = append(rest, scoredCandidate{id: id, total: total, lex: lex})
		}
	}
	slices.SortFunc(rest, func(a, b scoredCandidate) int {
		if c := cmp.Compare(b.total, a.total); c != 0 {
			return c
		}
		if c := cmp.Compare(b.lex, a.lex); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})

	for _, cand := range rest {
		if len(out) >= limit {
			break
		}
		out = append(out, r.notes[cand.id])
	}
	return out, nil
}

// SearchBudgeted enforces both exact allowedIDs grants, slot limit (1..16), and
// a context-shrinkage byte cap maxBytes (> 0). Each admitted note consumes
// len(note.ID)+len(note.Text) bytes in strict rank order.
func (r *Reader) SearchBudgeted(question string, allowedIDs []string, limit, maxBytes int) ([]catalog.Note, error) {
	if maxBytes <= 0 {
		return nil, ErrQuery
	}
	hits, err := r.Search(question, allowedIDs, limit)
	if err != nil {
		return nil, err
	}
	used := 0
	bounded := make([]catalog.Note, 0, len(hits))
	for _, n := range hits {
		cost := len(n.ID) + len(n.Text)
		if used+cost > maxBytes {
			break
		}
		used += cost
		bounded = append(bounded, n)
	}
	return bounded, nil
}
