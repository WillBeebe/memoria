package retrieval

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
)

// MissKind classifies an independently resolved practice outcome.
type MissKind string

const (
	MissOK              MissKind = "ok"
	MissUnobserved      MissKind = "unobserved"
	MissWrongField      MissKind = "wrong_field"
	MissMissedRetrieval MissKind = "missed_retrieval"
	MissFailedJoin      MissKind = "failed_join"
	MissLateAnswer      MissKind = "late_answer"
)

// Valid reports whether m is one of the six supported practice miss kinds.
func (m MissKind) Valid() bool {
	switch m {
	case MissOK, MissUnobserved, MissWrongField, MissMissedRetrieval, MissFailedJoin, MissLateAnswer:
		return true
	default:
		return false
	}
}

// Actionable reports whether m can motivate a retrieval-graph or room edit.
// ok, unobserved, and late_answer never modify memory topology.
func (m MissKind) Actionable() bool {
	switch m {
	case MissWrongField, MissMissedRetrieval, MissFailedJoin:
		return true
	default:
		return false
	}
}

// PracticeObservation records one resolved practice lookup using only source
// IDs and diagnostic miss classification (never test answers or transcripts).
type PracticeObservation struct {
	Question string   `json:"question"`
	Returned []string `json:"returned"`
	Required []string `json:"required"`
	MissKind MissKind `json:"miss_kind"`
}

// Diagnostics summarizes how a practice wave was classified before proposing an edit.
type Diagnostics struct {
	Total           int `json:"total"`
	OK              int `json:"ok"`
	Unobserved      int `json:"unobserved"`
	WrongField      int `json:"wrong_field"`
	MissedRetrieval int `json:"missed_retrieval"`
	FailedJoin      int `json:"failed_join"`
	LateAnswer      int `json:"late_answer"`
	SkippedOsc      int `json:"skipped_oscillating"`
}

// ConsultationConfig captures the fixed consultation policy parameters held
// constant in the memory-only ablation arm.
type ConsultationConfig struct {
	MaxConsults int `json:"max_consults"`
	SlotLimit   int `json:"slot_limit"`
	MaxBytes    int `json:"max_bytes"`
}

// LearnerConfig configures a RetrievalLearner instance. Zero values use safe defaults.
type LearnerConfig struct {
	CooldownWaves int                `json:"cooldown_waves"`
	DefaultWeight int                `json:"default_weight"`
	Consultation  ConsultationConfig `json:"consultation"`
}

// Proposal is the single reversible edit recommended from one practice wave.
type Proposal struct {
	Version           uint64             `json:"version"`
	Edit              Edit               `json:"edit"`
	Diagnostics       Diagnostics        `json:"diagnostics"`
	ConsultationFixed bool               `json:"consultation_fixed"`
	Consultation      ConsultationConfig `json:"consultation"`
}

// WaveResult pairs a wave Proposal with its committed Coordinator Revision.
type WaveResult struct {
	Proposal Proposal `json:"proposal"`
	Revision Revision `json:"revision"`
}

// RetrievalLearner proposes and atomically applies single reversible room-link
// edits from resolved practice waves while keeping consultation fixed.
type RetrievalLearner struct {
	cfg LearnerConfig
}

// NewLearner validates cfg and constructs a RetrievalLearner.
func NewLearner(cfg LearnerConfig) (*RetrievalLearner, error) {
	if cfg.CooldownWaves < 0 || cfg.DefaultWeight < 0 || cfg.DefaultWeight > MaxLinkWeight ||
		cfg.Consultation.MaxConsults < 0 || cfg.Consultation.SlotLimit < 0 || cfg.Consultation.MaxBytes < 0 {
		return nil, ErrState
	}
	if cfg.CooldownWaves == 0 {
		cfg.CooldownWaves = DefaultCooldownWaves
	}
	if cfg.DefaultWeight == 0 {
		cfg.DefaultWeight = DefaultLinkWeight
	}
	return &RetrievalLearner{cfg: cfg}, nil
}

// Config returns a copy of the learner configuration.
func (l *RetrievalLearner) Config() LearnerConfig {
	if l == nil {
		return LearnerConfig{}
	}
	return l.cfg
}

// Consultation returns the fixed consultation settings (always unchanged by learning).
func (l *RetrievalLearner) Consultation() ConsultationConfig {
	if l == nil {
		return ConsultationConfig{}
	}
	return l.cfg.Consultation
}

type scoredProposal struct {
	key   string
	score int
	count int
	edit  Edit
}

// Propose inspects a pinned Reader and a batch of independently resolved
// practice observations, returning at most one reversible edit (or noop) with
// an exact inverse Undo edit attached.
func (l *RetrievalLearner) Propose(r *Reader, wave []PracticeObservation) (Proposal, error) {
	if l == nil || r == nil || len(wave) == 0 || len(wave) > catalog.MaxNotes {
		return Proposal{}, ErrFeedback
	}

	diag := Diagnostics{Total: len(wave)}
	for _, obs := range wave {
		if err := validateObservation(r, obs); err != nil {
			return Proposal{}, err
		}
		switch obs.MissKind {
		case MissOK:
			diag.OK++
		case MissUnobserved:
			diag.Unobserved++
		case MissWrongField:
			diag.WrongField++
		case MissMissedRetrieval:
			diag.MissedRetrieval++
		case MissFailedJoin:
			diag.FailedJoin++
		case MissLateAnswer:
			diag.LateAnswer++
		}
	}

	nextWave := r.state.Overlay.Wave + 1
	activeLinks := make(map[CanonicalEdge]OverlayLink, len(r.state.Overlay.Links))
	for _, lnk := range r.state.Overlay.Links {
		activeLinks[lnk.canonicalEdge()] = lnk
	}
	cooldownMap := make(map[CanonicalEdge]EdgeCooldown, len(r.state.Overlay.Reversals))
	for _, cd := range r.state.Overlay.Reversals {
		cooldownMap[CanonicalEdge{A: cd.A, B: cd.B}] = cd
	}
	splitCooldownMap := make(map[[2]string]SplitCooldown, len(r.state.Overlay.SplitReversals))
	for _, sc := range r.state.Overlay.SplitReversals {
		splitCooldownMap[[2]string{sc.Room, sc.ID}] = sc
	}
	roomsByName := make(map[string]catalog.Group, len(r.state.Rooms))
	for _, rm := range r.state.Rooms {
		roomsByName[rm.Name] = rm
	}

	isEdgeOsc := func(edge CanonicalEdge) bool {
		cd, ok := cooldownMap[edge]
		return ok && cd.CooldownUntil >= nextWave
	}
	isSplitOsc := func(room string, moved []string) bool {
		for _, id := range moved {
			if sc, ok := splitCooldownMap[[2]string{room, id}]; ok && sc.CooldownUntil >= nextWave {
				return true
			}
		}
		return false
	}

	candidates := make(map[string]*scoredProposal)
	addCandidate := func(key string, weight int, edit Edit) {
		if existing, ok := candidates[key]; ok {
			existing.score += weight
			existing.count++
			return
		}
		candidates[key] = &scoredProposal{
			key:   key,
			score: weight,
			count: 1,
			edit:  edit,
		}
	}

	for _, obs := range wave {
		if !obs.MissKind.Actionable() {
			continue
		}
		perObsSkipped := make(map[CanonicalEdge]bool)
		markOsc := func(edge CanonicalEdge) {
			if !perObsSkipped[edge] {
				perObsSkipped[edge] = true
				diag.SkippedOsc++
			}
		}
		perObsSplitSkipped := make(map[string]bool)
		markSplitOsc := func(room string) {
			if !perObsSplitSkipped[room] {
				perObsSplitSkipped[room] = true
				diag.SkippedOsc++
			}
		}

		present, missing, wrong := partitionObservation(obs)

		// 1. Candidate redirect_link: replace active (anchor, wrong) with (anchor, missing).
		if len(present) > 0 && len(missing) > 0 && len(wrong) > 0 {
			wRedirect := redirectWeight(obs.MissKind)
			for _, a := range present {
				for _, w := range wrong {
					oldEdge := CanonicalizeEdge(a, w)
					oldLnk, active := activeLinks[oldEdge]
					if !active {
						continue
					}
					for _, m := range missing {
						if a == m {
							continue
						}
						newEdge := CanonicalizeEdge(a, m)
						if _, exists := activeLinks[newEdge]; exists || oldEdge == newEdge {
							continue
						}
						if isEdgeOsc(oldEdge) {
							markOsc(oldEdge)
							continue
						}
						if isEdgeOsc(newEdge) {
							markOsc(newEdge)
							continue
						}
						edit := makeRedirectEdit(oldLnk, a, m, l.cfg.DefaultWeight)
						key := "redirect:" + oldEdge.A + ":" + oldEdge.B + "->" + newEdge.A + ":" + newEdge.B
						addCandidate(key, wRedirect, edit)
					}
				}
			}
		}

		// 2. Candidate add_link: link missing required partner pairs.
		if len(obs.Required) >= 2 {
			wAdd := addWeight(obs.MissKind)
			anchors := present
			if len(anchors) == 0 {
				anchors = obs.Required[:1]
			}
			for _, a := range anchors {
				for _, m := range missing {
					if a == m {
						continue
					}
					edge := CanonicalizeEdge(a, m)
					if _, exists := activeLinks[edge]; exists {
						continue
					}
					if isEdgeOsc(edge) {
						markOsc(edge)
						continue
					}
					edit := makeAddEdit(a, m, l.cfg.DefaultWeight)
					key := "add:" + edge.A + ":" + edge.B
					addCandidate(key, wAdd, edit)
				}
			}
		}

		// 3. Candidate delete_link: drop active links connected to wrong returned notes.
		if len(wrong) > 0 {
			wDel := deleteWeight(obs.MissKind)
			for _, x := range obs.Returned {
				for _, w := range wrong {
					if x == w {
						continue
					}
					edge := CanonicalizeEdge(x, w)
					oldLnk, active := activeLinks[edge]
					if !active {
						continue
					}
					if isEdgeOsc(edge) {
						markOsc(edge)
						continue
					}
					edit := makeDeleteEdit(oldLnk)
					key := "del:" + edge.A + ":" + edge.B
					addCandidate(key, wDel, edit)
				}
			}
		}

		// 4. Candidate split_confused: separate wrong notes from multi-note rooms.
		if len(wrong) > 0 {
			byRoom := make(map[string][]string)
			for _, w := range wrong {
				if rmName := r.roomOf[w]; rmName != "" {
					byRoom[rmName] = append(byRoom[rmName], w)
				}
			}
			requiredRooms := make(map[string]bool, len(obs.Required))
			for _, reqID := range obs.Required {
				if rmName := r.roomOf[reqID]; rmName != "" {
					requiredRooms[rmName] = true
				}
			}
			for rmName, wrongIDs := range byRoom {
				rm, ok := roomsByName[rmName]
				if !ok || len(rm.IDs) < 2 {
					continue
				}
				slices.Sort(wrongIDs)
				moved := wrongIDs
				if len(moved) >= len(rm.IDs) {
					moved = wrongIDs[:1]
				}
				if isSplitOsc(rmName, moved) {
					markSplitOsc(rmName)
					continue
				}
				wSplit := splitWeight(obs.MissKind, requiredRooms[rmName])
				toRoom := nextSplitRoomName(rmName, r.state.Rooms, r.state.Base)
				edit := makeSplitEdit(rmName, toRoom, moved)
				key := "split:" + rmName + ":" + strings.Join(moved, ",")
				addCandidate(key, wSplit, edit)
			}
		}
	}

	chosen := Edit{
		Kind:   EditNoop,
		Reason: noopReason(diag),
		Undo: &Edit{
			Kind:   EditNoop,
			IsUndo: true,
			Reason: "undo noop",
		},
	}

	if len(candidates) > 0 {
		ranked := make([]*scoredProposal, 0, len(candidates))
		for _, cand := range candidates {
			ranked = append(ranked, cand)
		}
		slices.SortFunc(ranked, func(a, b *scoredProposal) int {
			if c := cmp.Compare(b.score, a.score); c != 0 {
				return c
			}
			if c := cmp.Compare(b.count, a.count); c != 0 {
				return c
			}
			return cmp.Compare(a.key, b.key)
		})
		chosen = ranked[0].edit
	}

	return Proposal{
		Version:           r.version,
		Edit:              chosen,
		Diagnostics:       diag,
		ConsultationFixed: true,
		Consultation:      l.cfg.Consultation,
	}, nil
}

// Apply atomically validates and publishes edit to scope if the current version
// matches expected. Returns engine.ErrStale on version mismatch.
func (l *RetrievalLearner) Apply(ctx context.Context, c *engine.Coordinator, scope string, expected uint64, edit Edit) (Revision, error) {
	if l == nil {
		return Revision{}, ErrState
	}
	return applyEditWithCooldown(ctx, c, scope, expected, edit, l.cfg.CooldownWaves)
}

// Rollback atomically applies edit's exact inverse Undo edit against scope at
// expected version for lossless rollback while recording reversal cooldowns.
func (l *RetrievalLearner) Rollback(ctx context.Context, c *engine.Coordinator, scope string, expected uint64, edit Edit) (Revision, error) {
	if l == nil || edit.Undo == nil {
		return Revision{}, ErrEdit
	}
	if err := validateInversePair(edit, nil); err != nil {
		return Revision{}, err
	}
	undo := cloneEdit(*edit.Undo)
	undo.IsUndo = true
	return l.Apply(ctx, c, scope, expected, undo)
}

// LearnWave reads the pinned state at expected version, proposes one reversible
// edit from wave, and publishes it atomically via Coordinator.
func (l *RetrievalLearner) LearnWave(ctx context.Context, c *engine.Coordinator, scope string, expected uint64, wave []PracticeObservation) (WaveResult, error) {
	if l == nil || c == nil {
		return WaveResult{}, ErrState
	}
	if err := ctx.Err(); err != nil {
		return WaveResult{}, err
	}
	v, err := c.View(scope)
	if err != nil {
		return WaveResult{}, err
	}
	r, err := OpenReader(v, scope)
	if err != nil {
		return WaveResult{}, err
	}
	if r.version != expected {
		return WaveResult{}, engine.ErrStale
	}
	prop, err := l.Propose(r, wave)
	if err != nil {
		return WaveResult{}, err
	}
	rev, err := l.Apply(ctx, c, scope, expected, prop.Edit)
	if err != nil {
		return WaveResult{}, err
	}
	return WaveResult{Proposal: prop, Revision: rev}, nil
}

func validateObservation(r *Reader, obs PracticeObservation) error {
	if !obs.MissKind.Valid() {
		return ErrFeedback
	}
	if !utf8.ValidString(obs.Question) || len(obs.Question) > 16<<10 || strings.TrimSpace(obs.Question) == "" {
		return ErrFeedback
	}
	if err := validateIDList(r, obs.Returned, false); err != nil {
		return err
	}
	requireNonEmpty := obs.MissKind.Actionable()
	if err := validateIDList(r, obs.Required, requireNonEmpty); err != nil {
		return err
	}
	return nil
}

func validateIDList(r *Reader, ids []string, requireNonEmpty bool) error {
	if requireNonEmpty && len(ids) == 0 {
		return ErrFeedback
	}
	if len(ids) > len(r.notes) {
		return ErrFeedback
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if _, ok := r.notes[id]; !ok || seen[id] {
			return ErrFeedback
		}
		seen[id] = true
	}
	return nil
}

func partitionObservation(obs PracticeObservation) (present, missing, wrong []string) {
	returnedSet := make(map[string]bool, len(obs.Returned))
	for _, id := range obs.Returned {
		returnedSet[id] = true
	}
	requiredSet := make(map[string]bool, len(obs.Required))
	for _, id := range obs.Required {
		requiredSet[id] = true
		if returnedSet[id] {
			present = append(present, id)
		} else {
			missing = append(missing, id)
		}
	}
	for _, id := range obs.Returned {
		if !requiredSet[id] {
			wrong = append(wrong, id)
		}
	}
	return present, missing, wrong
}

func redirectWeight(kind MissKind) int {
	switch kind {
	case MissFailedJoin, MissWrongField:
		return 120
	case MissMissedRetrieval:
		return 110
	default:
		return 0
	}
}

func addWeight(kind MissKind) int {
	switch kind {
	case MissFailedJoin, MissMissedRetrieval:
		return 100
	case MissWrongField:
		return 40
	default:
		return 0
	}
}

func deleteWeight(kind MissKind) int {
	switch kind {
	case MissWrongField:
		return 100
	case MissMissedRetrieval:
		return 70
	case MissFailedJoin:
		return 60
	default:
		return 0
	}
}

func splitWeight(kind MissKind, sharedRoom bool) int {
	switch kind {
	case MissWrongField:
		if sharedRoom {
			return 95
		}
		return 80
	case MissMissedRetrieval:
		if sharedRoom {
			return 65
		}
		return 50
	case MissFailedJoin:
		return 40
	default:
		return 0
	}
}

func makeAddEdit(anchor, target string, weight int) Edit {
	edge := CanonicalizeEdge(anchor, target)
	lnk := OverlayLink{
		A:      edge.A,
		B:      edge.B,
		Anchor: anchor,
		Target: target,
		Kind:   "direct",
		DF:     2,
		Weight: weight,
	}
	undoLnk := lnk
	return Edit{
		Kind:   EditAddLink,
		Link:   &lnk,
		Reason: "add_link:" + edge.A + "<->" + edge.B,
		Undo: &Edit{
			Kind:   EditDeleteLink,
			Link:   &undoLnk,
			IsUndo: true,
			Reason: "undo_add_link:" + edge.A + "<->" + edge.B,
		},
	}
}

func makeDeleteEdit(existing OverlayLink) Edit {
	lnk := existing
	undoLnk := existing
	return Edit{
		Kind:   EditDeleteLink,
		Link:   &lnk,
		Reason: "delete_link:" + existing.A + "<->" + existing.B,
		Undo: &Edit{
			Kind:   EditAddLink,
			Link:   &undoLnk,
			IsUndo: true,
			Reason: "undo_delete_link:" + existing.A + "<->" + existing.B,
		},
	}
}

func makeRedirectEdit(oldLnk OverlayLink, anchor, newTarget string, weight int) Edit {
	newEdge := CanonicalizeEdge(anchor, newTarget)
	newLnk := OverlayLink{
		A:      newEdge.A,
		B:      newEdge.B,
		Anchor: anchor,
		Target: newTarget,
		Kind:   "direct",
		DF:     2,
		Weight: weight,
	}
	oldCopy := oldLnk
	newCopy := newLnk
	undoOld := newLnk
	undoNew := oldLnk
	return Edit{
		Kind:    EditRedirectLink,
		OldLink: &oldCopy,
		NewLink: &newCopy,
		Reason:  "redirect_link:" + oldLnk.A + "<->" + oldLnk.B + "->" + newEdge.A + "<->" + newEdge.B,
		Undo: &Edit{
			Kind:    EditRedirectLink,
			OldLink: &undoOld,
			NewLink: &undoNew,
			IsUndo:  true,
			Reason:  "undo_redirect_link:" + newEdge.A + "<->" + newEdge.B + "->" + oldLnk.A + "<->" + oldLnk.B,
		},
	}
}

func makeSplitEdit(fromRoom, toRoom string, moved []string) Edit {
	fwdMoved := slices.Clone(moved)
	slices.Sort(fwdMoved)
	undoMoved := slices.Clone(fwdMoved)
	return Edit{
		Kind: EditSplitConfused,
		Split: &RoomSplit{
			FromRoom: fromRoom,
			ToRoom:   toRoom,
			MovedIDs: fwdMoved,
		},
		Reason: "split_confused:" + fromRoom + "->" + toRoom,
		Undo: &Edit{
			Kind: EditMergeRoom,
			Split: &RoomSplit{
				FromRoom: toRoom,
				ToRoom:   fromRoom,
				MovedIDs: undoMoved,
			},
			IsUndo: true,
			Reason: "undo_split_confused:" + toRoom + "->" + fromRoom,
		},
	}
}

func cloneEdit(e Edit) Edit {
	out := e
	if e.Link != nil {
		l := *e.Link
		out.Link = &l
	}
	if e.OldLink != nil {
		l := *e.OldLink
		out.OldLink = &l
	}
	if e.NewLink != nil {
		l := *e.NewLink
		out.NewLink = &l
	}
	if e.Split != nil {
		out.Split = e.Split.clone()
	}
	if e.Undo != nil {
		u := cloneEdit(*e.Undo)
		out.Undo = &u
	}
	return out
}

func noopReason(d Diagnostics) string {
	if d.SkippedOsc > 0 {
		return "noop:oscillating_edges_skipped"
	}
	if d.WrongField == 0 && d.MissedRetrieval == 0 && d.FailedJoin == 0 {
		return "noop:non_actionable_misses"
	}
	return "noop:no_eligible_edit"
}
