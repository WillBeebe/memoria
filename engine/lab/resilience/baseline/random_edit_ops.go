package baseline

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/links"
)

func splitMix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func newLocalPCG(seed uint64) *rand.PCG {
	return rand.NewPCG(seed^0x243f6a8885a308d3, splitMix64(seed))
}

func marshalPCG(pcg *rand.PCG) (string, error) {
	b, err := pcg.MarshalBinary()
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func unmarshalPCG(stateHex string) (*rand.PCG, error) {
	raw, err := hex.DecodeString(stateHex)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid pcg state", ErrInvalidState)
	}
	var pcg rand.PCG
	if err := pcg.UnmarshalBinary(raw); err != nil {
		return nil, fmt.Errorf("%w: invalid pcg binary", ErrInvalidState)
	}
	return &pcg, nil
}

func canonicalSortedGroups(base []catalog.Group) []catalog.Group {
	out := cloneGroups(base)
	slices.SortFunc(out, func(a, b catalog.Group) int { return cmp.Compare(a.Name, b.Name) })
	for i := range out {
		slices.Sort(out[i].IDs)
	}
	return out
}

func canonicalAllowedIDs(ids []string, catalogSet map[string]bool) ([]string, map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil, fmt.Errorf("%w: empty allowed IDs", ErrUnauthorized)
	}
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !catalogSet[id] || seen[id] {
			return nil, nil, fmt.Errorf("%w: unauthorized or duplicate allowed ID %q", ErrUnauthorized, id)
		}
		seen[id] = true
		out = append(out, id)
	}
	slices.Sort(out)
	return out, seen, nil
}

func canonicalDisagreements(list []DisagreementClass) ([]DisagreementClass, map[DisagreementClass]bool, error) {
	if len(list) == 0 {
		list = DefaultDisagreementClasses()
	}
	seen := make(map[DisagreementClass]bool, len(list))
	out := make([]DisagreementClass, 0, len(list))
	for _, d := range list {
		if strings.TrimSpace(string(d)) == "" || seen[d] {
			return nil, nil, fmt.Errorf("%w: invalid or duplicate disagreement class %q", ErrInvalidState, d)
		}
		seen[d] = true
		out = append(out, d)
	}
	slices.Sort(out)
	return out, seen, nil
}

func canonicalEdge(e adaptive.Edge, allowedSet map[string]bool) (adaptive.Edge, error) {
	if e.A == "" || e.B == "" || e.A == e.B || !allowedSet[e.A] || !allowedSet[e.B] {
		return adaptive.Edge{}, fmt.Errorf("%w: edge endpoints (%q, %q) outside allowed IDs", ErrUnauthorized, e.A, e.B)
	}
	if e.B < e.A {
		e.A, e.B = e.B, e.A
	}
	switch e.Kind {
	case "phrase", "name", "term", "direct":
	default:
		return adaptive.Edge{}, fmt.Errorf("%w: unknown link kind %q", ErrIllegalEdit, e.Kind)
	}
	if e.DF < 2 || e.DF > links.MaxDF {
		return adaptive.Edge{}, fmt.Errorf("%w: edge DF %d out of [2,%d]", ErrIllegalEdit, e.DF, links.MaxDF)
	}
	if len(e.Term) > catalog.MaxNoteBytes || !utf8.ValidString(e.Term) {
		return adaptive.Edge{}, fmt.Errorf("%w: invalid edge term", ErrIllegalEdit)
	}
	return e, nil
}

func canonicalEdges(edges []adaptive.Edge, allowedSet map[string]bool, maxLinks int) ([]adaptive.Edge, error) {
	if maxLinks > 0 && len(edges) > maxLinks {
		return nil, fmt.Errorf("%w: initial links %d exceed MaxLinks %d", ErrBudget, len(edges), maxLinks)
	}
	seen := make(map[[2]string]bool, len(edges))
	out := make([]adaptive.Edge, 0, len(edges))
	for _, raw := range edges {
		e, err := canonicalEdge(raw, allowedSet)
		if err != nil {
			return nil, err
		}
		k := [2]string{e.A, e.B}
		if seen[k] {
			return nil, fmt.Errorf("%w: duplicate edge (%s, %s)", ErrIllegalEdit, e.A, e.B)
		}
		seen[k] = true
		out = append(out, e)
	}
	sortAdaptiveEdges(out)
	return out, nil
}

func canonicalChecks(checks []InvitedCheck, maxChecks int, disSet map[DisagreementClass]bool) ([]InvitedCheck, error) {
	if len(checks) > maxChecks {
		return nil, fmt.Errorf("%w: %d checks exceed MaxChecksPerEpisode %d", ErrBudget, len(checks), maxChecks)
	}
	seen := make(map[CheckID]bool, len(checks))
	out := make([]InvitedCheck, 0, len(checks))
	for _, chk := range checks {
		if !ValidCheck(chk.Check) || !disSet[chk.Disagreement] || seen[chk.Check] {
			return nil, fmt.Errorf("%w: invalid or duplicate check %+v", ErrIllegalEdit, chk)
		}
		seen[chk.Check] = true
		out = append(out, chk)
	}
	slices.SortFunc(out, func(a, b InvitedCheck) int { return cmp.Compare(a.Check, b.Check) })
	return out, nil
}

func sortAdaptiveEdges(edges []adaptive.Edge) {
	slices.SortFunc(edges, func(a, b adaptive.Edge) int {
		if a.A != b.A {
			return cmp.Compare(a.A, b.A)
		}
		return cmp.Compare(a.B, b.B)
	})
}

func buildAdjacency(edges []adaptive.Edge) map[string][]adaptive.Edge {
	adj := make(map[string][]adaptive.Edge)
	for _, e := range edges {
		adj[e.A] = append(adj[e.A], e)
		adj[e.B] = append(adj[e.B], e)
	}
	return adj
}

func serializeRandomEditDoc(doc *randomEditDoc) ([]byte, error) {
	if doc.Format != schemaRandomEdit {
		return nil, ErrInvalidState
	}
	if err := doc.Budget.Validate(); err != nil {
		return nil, err
	}
	if doc.Usage.Wave < 0 || doc.Usage.WaveEdits < 0 || doc.Usage.WaveEdits > doc.Budget.MaxEditsPerWave ||
		doc.Usage.TotalEdits < 0 || doc.Usage.TotalEdits > doc.Budget.MaxEditsTotal ||
		doc.Usage.CallsUsed < 0 || doc.Usage.CallsUsed > doc.Budget.MaxCalls ||
		doc.Usage.BytesUsed < 0 || doc.Usage.BytesUsed > doc.Budget.MaxBytes ||
		doc.Usage.Rollbacks < 0 ||
		doc.CheckCallsUsed < 0 || doc.CheckCallsUsed > doc.Usage.CallsUsed ||
		doc.CheckBytesUsed < 0 || doc.CheckBytesUsed > doc.Usage.BytesUsed {
		return nil, ErrInvalidState
	}
	if doc.CheckBytesUsed > 0 && doc.CheckCallsUsed == 0 {
		return nil, ErrInvalidState
	}
	if doc.Usage.Wave == 0 && doc.Usage.WaveEdits != 0 {
		return nil, ErrInvalidState
	}
	if doc.Usage.WaveEdits > doc.Usage.TotalEdits {
		return nil, ErrInvalidState
	}
	if _, err := catalog.Publish(engine.New(), "validate", 0, doc.Notes, doc.Base); err != nil {
		return nil, err
	}
	sortedNotes, _, catalogSet := canonicalNotesAndSet(doc.Notes)
	doc.Notes = sortedNotes
	doc.Base = canonicalSortedGroups(doc.Base)

	allowedIDs, allowedSet, err := canonicalAllowedIDs(doc.AllowedIDs, catalogSet)
	if err != nil {
		return nil, err
	}
	doc.AllowedIDs = allowedIDs

	disList, disSet, err := canonicalDisagreements(doc.AllowedDisagreements)
	if err != nil {
		return nil, err
	}
	doc.AllowedDisagreements = disList

	edges, err := canonicalEdges(doc.Links, allowedSet, doc.Budget.MaxLinks)
	if err != nil {
		return nil, err
	}
	doc.Links = edges

	checks, err := canonicalChecks(doc.InvitedChecks, doc.Budget.MaxChecksPerEpisode, disSet)
	if err != nil {
		return nil, err
	}
	doc.InvitedChecks = checks

	if doc.UndoStack == nil {
		doc.UndoStack = []EditRecord{}
	}
	if doc.Usage.TotalEdits != len(doc.UndoStack)+doc.Usage.Rollbacks {
		return nil, ErrInvalidState
	}
	if doc.Usage.TotalEdits == 0 && doc.Usage.Rollbacks == 0 && doc.Usage.Wave == 0 {
		wantPCG, err := marshalPCG(newLocalPCG(doc.Seed))
		if err != nil || doc.PCGState != wantPCG {
			return nil, ErrInvalidState
		}
	}
	var undoCalls, undoBytes, curWaveEdits int
	for _, rec := range doc.UndoStack {
		if rec.Wave < 1 || rec.Wave > doc.Usage.Wave {
			return nil, ErrInvalidState
		}
		if rec.Wave == doc.Usage.Wave {
			curWaveEdits++
		}
		if err := validateEditOp(rec.Op, allowedSet, disSet); err != nil {
			return nil, err
		}
		if rec.Op.Inverse == nil || rec.Op.Inverse.Inverse != nil ||
			!editOpsEqual(*rec.Op.Inverse, buildInverse(rec.Op)) ||
			rec.Op.Inverse.Cost != rec.Op.Cost {
			return nil, ErrInvalidState
		}
		wantBytes, err := measureEditBytes(rec.Op)
		if err != nil || rec.Op.Cost != (EditCost{Edits: 1, Calls: doc.Budget.CallCostPerEdit, Bytes: wantBytes}) {
			return nil, ErrInvalidState
		}
		if rec.Op.Cost.Calls > doc.Usage.CallsUsed-undoCalls || rec.Op.Cost.Bytes > doc.Usage.BytesUsed-undoBytes {
			return nil, ErrInvalidState
		}
		undoCalls += rec.Op.Cost.Calls
		undoBytes += rec.Op.Cost.Bytes
	}
	if doc.Usage.WaveEdits != curWaveEdits {
		return nil, ErrInvalidState
	}
	editCalls := doc.Usage.CallsUsed - doc.CheckCallsUsed
	if doc.Usage.TotalEdits > 0 && doc.Budget.CallCostPerEdit > editCalls/doc.Usage.TotalEdits {
		return nil, ErrInvalidState
	}
	if editCalls != doc.Usage.TotalEdits*doc.Budget.CallCostPerEdit {
		return nil, ErrInvalidState
	}
	editBytes := doc.Usage.BytesUsed - doc.CheckBytesUsed
	if doc.Usage.Rollbacks == 0 && (editCalls != undoCalls || editBytes != undoBytes) {
		return nil, ErrInvalidState
	}
	if editCalls < undoCalls || editBytes < undoBytes {
		return nil, ErrInvalidState
	}
	if doc.Usage.Rollbacks > 0 && editBytes <= undoBytes {
		return nil, ErrInvalidState
	}
	if _, err := unmarshalPCG(doc.PCGState); err != nil {
		return nil, err
	}

	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > catalog.MaxCatalogBytes {
		return nil, ErrInvalidState
	}
	return raw, nil
}

func (r *RandomEditControl) sampleLegalEdit(doc randomEditDoc, rng *rand.Rand) (EditOp, error) {
	if exceedsBudget(doc.Usage.TotalEdits, 1, doc.Budget.MaxEditsTotal) {
		return EditOp{}, fmt.Errorf("%w: total edit cap %d reached", ErrBudget, doc.Budget.MaxEditsTotal)
	}
	if exceedsBudget(doc.Usage.CallsUsed, doc.Budget.CallCostPerEdit, doc.Budget.MaxCalls) {
		return EditOp{}, fmt.Errorf("%w: call budget %d exhausted", ErrBudget, doc.Budget.MaxCalls)
	}

	legalKinds := r.legalEditKinds(doc)
	if len(legalKinds) == 0 {
		return EditOp{}, fmt.Errorf("%w: no legal edits available in current state", ErrIllegalEdit)
	}

	rng.Shuffle(len(legalKinds), func(i, j int) {
		legalKinds[i], legalKinds[j] = legalKinds[j], legalKinds[i]
	})
	for _, kind := range legalKinds {
		op, ok, err := r.sampleKindCandidate(doc, kind, rng)
		if err != nil {
			return EditOp{}, err
		}
		if !ok {
			continue
		}
		norm, err := r.normalizeCostAndInverse(op, doc.Budget)
		if err != nil {
			return EditOp{}, err
		}
		if !exceedsBudget(doc.Usage.BytesUsed, norm.Cost.Bytes, doc.Budget.MaxBytes) {
			return norm, nil
		}
	}
	return EditOp{}, fmt.Errorf("%w: byte budget %d cannot fit any legal edit", ErrBudget, doc.Budget.MaxBytes)
}

func (r *RandomEditControl) legalEditKinds(doc randomEditDoc) []EditKind {
	activeMap := make(map[[2]string]bool, len(doc.Links))
	for _, e := range doc.Links {
		activeMap[[2]string{e.A, e.B}] = true
	}
	n := len(doc.AllowedIDs)
	totalPairs := n * (n - 1) / 2
	maxLinks := doc.Budget.MaxLinks
	if maxLinks == 0 {
		maxLinks = catalog.MaxNotes
	}
	var kinds []EditKind
	if len(doc.Links) < maxLinks && len(doc.Links) < totalPairs {
		kinds = append(kinds, EditAddLink)
	}
	if len(doc.Links) > 0 {
		kinds = append(kinds, EditDeleteLink)
		if n >= 3 && r.hasAnyRedirectCandidate(doc, activeMap) {
			kinds = append(kinds, EditRedirectLink)
		}
	}
	if len(doc.InvitedChecks) < doc.Budget.MaxChecksPerEpisode && len(doc.InvitedChecks) < len(AllChecks) && len(doc.AllowedDisagreements) > 0 {
		kinds = append(kinds, EditInviteCheck)
	}
	if len(doc.InvitedChecks) > 0 {
		kinds = append(kinds, EditDropCheck)
	}
	return kinds
}

func (r *RandomEditControl) edgeForPair(a, b string) adaptive.Edge {
	if b < a {
		a, b = b, a
	}
	if cand, ok := r.candidates[[2]string{a, b}]; ok {
		return adaptive.Edge{Edge: cand, Confirmed: false, Boost: false}
	}
	return adaptive.Edge{
		Edge: links.Edge{A: a, B: b, Kind: "direct", DF: 2},
	}
}

func (r *RandomEditControl) sampleKindCandidate(doc randomEditDoc, kind EditKind, rng *rand.Rand) (EditOp, bool, error) {
	switch kind {
	case EditAddLink:
		return r.sampleAddLink(doc, rng)
	case EditDeleteLink:
		if len(doc.Links) == 0 {
			return EditOp{}, false, nil
		}
		return EditOp{Kind: EditDeleteLink, Edge: doc.Links[rng.IntN(len(doc.Links))]}, true, nil
	case EditRedirectLink:
		return r.sampleRedirectLink(doc, rng)
	case EditInviteCheck:
		return r.sampleInviteCheck(doc, rng)
	case EditDropCheck:
		if len(doc.InvitedChecks) == 0 {
			return EditOp{}, false, nil
		}
		chk := doc.InvitedChecks[rng.IntN(len(doc.InvitedChecks))]
		return EditOp{Kind: EditDropCheck, Check: chk.Check, Disagreement: chk.Disagreement}, true, nil
	default:
		return EditOp{}, false, ErrIllegalEdit
	}
}

func (r *RandomEditControl) sampleAddLink(doc randomEditDoc, rng *rand.Rand) (EditOp, bool, error) {
	activeMap := make(map[[2]string]bool, len(doc.Links))
	for _, e := range doc.Links {
		activeMap[[2]string{e.A, e.B}] = true
	}
	n := len(doc.AllowedIDs)
	totalPairs := n * (n - 1) / 2
	if len(activeMap) >= totalPairs {
		return EditOp{}, false, nil
	}
	if n <= 512 {
		inactive := make([][2]string, 0, totalPairs-len(activeMap))
		for i := range n {
			for j := i + 1; j < n; j++ {
				k := [2]string{doc.AllowedIDs[i], doc.AllowedIDs[j]}
				if !activeMap[k] {
					inactive = append(inactive, k)
				}
			}
		}
		if len(inactive) == 0 {
			return EditOp{}, false, nil
		}
		chosen := inactive[rng.IntN(len(inactive))]
		return EditOp{Kind: EditAddLink, Edge: r.edgeForPair(chosen[0], chosen[1])}, true, nil
	}
	for range 1024 {
		i := rng.IntN(n)
		j := rng.IntN(n - 1)
		if j >= i {
			j++
		}
		a, b := doc.AllowedIDs[i], doc.AllowedIDs[j]
		if b < a {
			a, b = b, a
		}
		if !activeMap[[2]string{a, b}] {
			return EditOp{Kind: EditAddLink, Edge: r.edgeForPair(a, b)}, true, nil
		}
	}
	return EditOp{}, false, nil
}

func (r *RandomEditControl) sampleRedirectLink(doc randomEditDoc, rng *rand.Rand) (EditOp, bool, error) {
	activeMap := make(map[[2]string]bool, len(doc.Links))
	for _, e := range doc.Links {
		activeMap[[2]string{e.A, e.B}] = true
	}
	type redir struct {
		from adaptive.Edge
		to   adaptive.Edge
	}
	if len(doc.AllowedIDs) <= 256 {
		var opts []redir
		for _, e := range doc.Links {
			for _, cand := range doc.AllowedIDs {
				if cand == e.A || cand == e.B {
					continue
				}
				for _, anchor := range []string{e.A, e.B} {
					x, y := anchor, cand
					if y < x {
						x, y = y, x
					}
					if !activeMap[[2]string{x, y}] {
						opts = append(opts, redir{from: e, to: r.edgeForPair(x, y)})
					}
				}
			}
		}
		if len(opts) == 0 {
			return EditOp{}, false, nil
		}
		pick := opts[rng.IntN(len(opts))]
		return EditOp{Kind: EditRedirectLink, FromEdge: pick.from, Edge: pick.to}, true, nil
	}
	for range 512 {
		e := doc.Links[rng.IntN(len(doc.Links))]
		cand := doc.AllowedIDs[rng.IntN(len(doc.AllowedIDs))]
		if cand == e.A || cand == e.B {
			continue
		}
		anchor := e.A
		if rng.IntN(2) == 1 {
			anchor = e.B
		}
		x, y := anchor, cand
		if y < x {
			x, y = y, x
		}
		if !activeMap[[2]string{x, y}] {
			return EditOp{Kind: EditRedirectLink, FromEdge: e, Edge: r.edgeForPair(x, y)}, true, nil
		}
	}
	return EditOp{}, false, nil
}

func (r *RandomEditControl) sampleInviteCheck(doc randomEditDoc, rng *rand.Rand) (EditOp, bool, error) {
	invited := make(map[CheckID]bool, len(doc.InvitedChecks))
	for _, c := range doc.InvitedChecks {
		invited[c.Check] = true
	}
	var uninvited []CheckID
	for _, c := range AllChecks {
		if !invited[c] {
			uninvited = append(uninvited, c)
		}
	}
	if len(uninvited) == 0 || len(doc.InvitedChecks) >= doc.Budget.MaxChecksPerEpisode || len(doc.AllowedDisagreements) == 0 {
		return EditOp{}, false, nil
	}
	chk := uninvited[rng.IntN(len(uninvited))]
	dis := doc.AllowedDisagreements[rng.IntN(len(doc.AllowedDisagreements))]
	return EditOp{Kind: EditInviteCheck, Check: chk, Disagreement: dis}, true, nil
}

func (r *RandomEditControl) hasAnyRedirectCandidate(doc randomEditDoc, activeMap map[[2]string]bool) bool {
	for _, e := range doc.Links {
		for _, cand := range doc.AllowedIDs {
			if cand == e.A || cand == e.B {
				continue
			}
			for _, anchor := range []string{e.A, e.B} {
				x, y := anchor, cand
				if y < x {
					x, y = y, x
				}
				if !activeMap[[2]string{x, y}] {
					return true
				}
			}
		}
	}
	return false
}

func (r *RandomEditControl) normalizeCostAndInverse(op EditOp, budget Budget) (EditOp, error) {
	if err := validateEditOp(op, r.allowedSet, r.disSet); err != nil {
		return EditOp{}, err
	}
	norm := cloneEditOp(op)
	if norm.Edge.B != "" && norm.Edge.B < norm.Edge.A {
		norm.Edge.A, norm.Edge.B = norm.Edge.B, norm.Edge.A
	}
	if norm.FromEdge.B != "" && norm.FromEdge.B < norm.FromEdge.A {
		norm.FromEdge.A, norm.FromEdge.B = norm.FromEdge.B, norm.FromEdge.A
	}
	inv := buildInverse(norm)
	rawBytes, err := measureEditBytes(norm)
	if err != nil {
		return EditOp{}, err
	}
	cost := EditCost{Edits: 1, Calls: budget.CallCostPerEdit, Bytes: rawBytes}
	norm.Cost = cost
	inv.Cost = cost
	if norm.Inverse != nil {
		if norm.Inverse.Inverse != nil ||
			!editOpsEqual(*norm.Inverse, inv) ||
			(norm.Inverse.Cost != (EditCost{}) && norm.Inverse.Cost != cost) {
			return EditOp{}, fmt.Errorf("%w: supplied inverse does not match exact inverse", ErrIllegalEdit)
		}
	}
	norm.Inverse = &inv
	return norm, nil
}

func buildInverse(op EditOp) EditOp {
	switch op.Kind {
	case EditAddLink:
		return EditOp{Kind: EditDeleteLink, Edge: op.Edge, Cost: op.Cost}
	case EditDeleteLink:
		return EditOp{Kind: EditAddLink, Edge: op.Edge, Cost: op.Cost}
	case EditRedirectLink:
		return EditOp{Kind: EditRedirectLink, FromEdge: op.Edge, Edge: op.FromEdge, Cost: op.Cost}
	case EditInviteCheck:
		return EditOp{Kind: EditDropCheck, Check: op.Check, Disagreement: op.Disagreement, Cost: op.Cost}
	case EditDropCheck:
		return EditOp{Kind: EditInviteCheck, Check: op.Check, Disagreement: op.Disagreement, Cost: op.Cost}
	default:
		return EditOp{}
	}
}

func editOpsEqual(a, b EditOp) bool {
	return a.Kind == b.Kind &&
		a.Edge == b.Edge &&
		a.FromEdge == b.FromEdge &&
		a.Check == b.Check &&
		a.Disagreement == b.Disagreement
}

func measureEditBytes(op EditOp) (int, error) {
	op.Inverse = nil
	op.Cost = EditCost{}
	raw, err := json.Marshal(op)
	if err != nil {
		return 0, err
	}
	return len(raw), nil
}

func validateEditOp(op EditOp, allowedSet map[string]bool, disSet map[DisagreementClass]bool) error {
	switch op.Kind {
	case EditAddLink, EditDeleteLink:
		if _, err := canonicalEdge(op.Edge, allowedSet); err != nil {
			return err
		}
		if op.FromEdge != (adaptive.Edge{}) || op.Check != "" || op.Disagreement != "" {
			return ErrIllegalEdit
		}
	case EditRedirectLink:
		from, err := canonicalEdge(op.FromEdge, allowedSet)
		if err != nil {
			return err
		}
		to, err := canonicalEdge(op.Edge, allowedSet)
		if err != nil {
			return err
		}
		if (from.A == to.A && from.B == to.B) || (from.A != to.A && from.A != to.B && from.B != to.A && from.B != to.B) {
			return fmt.Errorf("%w: redirect must change exactly one endpoint", ErrIllegalEdit)
		}
		if op.Check != "" || op.Disagreement != "" {
			return ErrIllegalEdit
		}
	case EditInviteCheck, EditDropCheck:
		if !ValidCheck(op.Check) || !disSet[op.Disagreement] {
			return ErrIllegalEdit
		}
		if op.Edge != (adaptive.Edge{}) || op.FromEdge != (adaptive.Edge{}) {
			return ErrIllegalEdit
		}
	default:
		return ErrIllegalEdit
	}
	return nil
}

func (r *RandomEditControl) applyOpToDocLocked(doc randomEditDoc, op EditOp) (randomEditDoc, error) {
	if op.Cost.Edits < 0 || op.Cost.Calls < 0 || op.Cost.Bytes < 0 {
		return randomEditDoc{}, fmt.Errorf("%w: negative edit cost", ErrInvalidState)
	}
	if exceedsBudget(doc.Usage.WaveEdits, op.Cost.Edits, doc.Budget.MaxEditsPerWave) {
		return randomEditDoc{}, fmt.Errorf("%w: wave edits %d+%d exceed MaxEditsPerWave %d", ErrBudget, doc.Usage.WaveEdits, op.Cost.Edits, doc.Budget.MaxEditsPerWave)
	}
	if exceedsBudget(doc.Usage.TotalEdits, op.Cost.Edits, doc.Budget.MaxEditsTotal) {
		return randomEditDoc{}, fmt.Errorf("%w: total edits %d+%d exceed MaxEditsTotal %d", ErrBudget, doc.Usage.TotalEdits, op.Cost.Edits, doc.Budget.MaxEditsTotal)
	}
	if exceedsBudget(doc.Usage.CallsUsed, op.Cost.Calls, doc.Budget.MaxCalls) {
		return randomEditDoc{}, fmt.Errorf("%w: calls %d+%d exceed MaxCalls %d", ErrBudget, doc.Usage.CallsUsed, op.Cost.Calls, doc.Budget.MaxCalls)
	}
	if exceedsBudget(doc.Usage.BytesUsed, op.Cost.Bytes, doc.Budget.MaxBytes) {
		return randomEditDoc{}, fmt.Errorf("%w: bytes %d+%d exceed MaxBytes %d", ErrBudget, doc.Usage.BytesUsed, op.Cost.Bytes, doc.Budget.MaxBytes)
	}
	next, err := mutateGraphAndChecks(doc, op, r.allowedSet, r.disSet)
	if err != nil {
		return randomEditDoc{}, err
	}
	next.Usage.WaveEdits += op.Cost.Edits
	next.Usage.TotalEdits += op.Cost.Edits
	next.Usage.CallsUsed += op.Cost.Calls
	next.Usage.BytesUsed += op.Cost.Bytes
	next.UndoStack = append(slices.Clone(doc.UndoStack), EditRecord{
		Wave: doc.Usage.Wave,
		Op:   cloneEditOp(op),
	})
	return next, nil
}

func mutateGraphAndChecks(doc randomEditDoc, op EditOp, allowedSet map[string]bool, disSet map[DisagreementClass]bool) (randomEditDoc, error) {
	if err := validateEditOp(op, allowedSet, disSet); err != nil {
		return randomEditDoc{}, err
	}
	next := doc
	next.Links = slices.Clone(doc.Links)
	next.InvitedChecks = slices.Clone(doc.InvitedChecks)

	switch op.Kind {
	case EditAddLink:
		maxLinks := doc.Budget.MaxLinks
		if maxLinks == 0 {
			maxLinks = catalog.MaxNotes
		}
		if len(next.Links) >= maxLinks {
			return randomEditDoc{}, fmt.Errorf("%w: MaxLinks %d reached", ErrBudget, maxLinks)
		}
		for _, e := range next.Links {
			if e.A == op.Edge.A && e.B == op.Edge.B {
				return randomEditDoc{}, fmt.Errorf("%w: link (%s, %s) already active", ErrIllegalEdit, e.A, e.B)
			}
		}
		next.Links = append(next.Links, op.Edge)
		sortAdaptiveEdges(next.Links)

	case EditDeleteLink:
		idx := slices.IndexFunc(next.Links, func(e adaptive.Edge) bool {
			return e.A == op.Edge.A && e.B == op.Edge.B
		})
		if idx < 0 {
			return randomEditDoc{}, fmt.Errorf("%w: link (%s, %s) not active", ErrIllegalEdit, op.Edge.A, op.Edge.B)
		}
		if next.Links[idx] != op.Edge {
			return randomEditDoc{}, fmt.Errorf("%w: delete link does not match active edge (%s, %s)", ErrIllegalEdit, op.Edge.A, op.Edge.B)
		}
		next.Links = slices.Delete(next.Links, idx, idx+1)

	case EditRedirectLink:
		idx := slices.IndexFunc(next.Links, func(e adaptive.Edge) bool {
			return e.A == op.FromEdge.A && e.B == op.FromEdge.B
		})
		if idx < 0 {
			return randomEditDoc{}, fmt.Errorf("%w: source link (%s, %s) not active", ErrIllegalEdit, op.FromEdge.A, op.FromEdge.B)
		}
		if next.Links[idx] != op.FromEdge {
			return randomEditDoc{}, fmt.Errorf("%w: redirect source does not match active edge (%s, %s)", ErrIllegalEdit, op.FromEdge.A, op.FromEdge.B)
		}
		for _, e := range next.Links {
			if e.A == op.Edge.A && e.B == op.Edge.B {
				return randomEditDoc{}, fmt.Errorf("%w: redirect target (%s, %s) already active", ErrIllegalEdit, op.Edge.A, op.Edge.B)
			}
		}
		next.Links[idx] = op.Edge
		sortAdaptiveEdges(next.Links)

	case EditInviteCheck:
		if len(next.InvitedChecks) >= doc.Budget.MaxChecksPerEpisode {
			return randomEditDoc{}, fmt.Errorf("%w: MaxChecksPerEpisode %d reached", ErrBudget, doc.Budget.MaxChecksPerEpisode)
		}
		for _, chk := range next.InvitedChecks {
			if chk.Check == op.Check {
				return randomEditDoc{}, fmt.Errorf("%w: check %s already invited", ErrIllegalEdit, op.Check)
			}
		}
		next.InvitedChecks = append(next.InvitedChecks, InvitedCheck{Check: op.Check, Disagreement: op.Disagreement})
		slices.SortFunc(next.InvitedChecks, func(a, b InvitedCheck) int { return cmp.Compare(a.Check, b.Check) })

	case EditDropCheck:
		idx := slices.IndexFunc(next.InvitedChecks, func(c InvitedCheck) bool {
			return c.Check == op.Check && c.Disagreement == op.Disagreement
		})
		if idx < 0 {
			return randomEditDoc{}, fmt.Errorf("%w: check %s (%s) not invited", ErrIllegalEdit, op.Check, op.Disagreement)
		}
		next.InvitedChecks = slices.Delete(next.InvitedChecks, idx, idx+1)
	}

	return next, nil
}

func cloneEditOp(op EditOp) EditOp {
	cp := op
	if op.Inverse != nil {
		inv := cloneEditOp(*op.Inverse)
		cp.Inverse = &inv
	}
	return cp
}
