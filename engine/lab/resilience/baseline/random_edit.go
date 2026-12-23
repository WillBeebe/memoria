package baseline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/links"
	"github.com/WillBeebe/memoria/engine/recall"
)

const schemaRandomEdit = "memoria-resilience-random-edit-v1"

// EditKind identifies the five equal-cost legal reversible edit operations.
type EditKind string

const (
	EditAddLink      EditKind = "add_link"
	EditDeleteLink   EditKind = "delete_link"
	EditRedirectLink EditKind = "redirect_link"
	EditInviteCheck  EditKind = "invite_check"
	EditDropCheck    EditKind = "drop_check"
)

// EditCost records the edit, call, and byte cost charged for one EditOp.
type EditCost struct {
	Edits int `json:"edits"`
	Calls int `json:"calls"`
	Bytes int `json:"bytes"`
}

// InvitedCheck represents an active resilience check invited for a disagreement class.
type InvitedCheck struct {
	Check        CheckID           `json:"check"`
	Disagreement DisagreementClass `json:"disagreement"`
}

// EditOp describes a legal reversible control edit over catalog links or {D, N, L, C} checks.
type EditOp struct {
	Kind         EditKind          `json:"kind"`
	Edge         adaptive.Edge     `json:"edge,omitzero"`
	FromEdge     adaptive.Edge     `json:"from_edge,omitzero"`
	Check        CheckID           `json:"check,omitempty"`
	Disagreement DisagreementClass `json:"disagreement,omitempty"`
	Cost         EditCost          `json:"cost"`
	Inverse      *EditOp           `json:"inverse,omitempty"`
}

// EditRecord stores one committed edit on the rollback stack without leaking
// queries, reader answers, or evaluation keys.
type EditRecord struct {
	Wave int    `json:"wave"`
	Op   EditOp `json:"op"`
}

// RandomEditConfig configures a deterministic equal-cost RandomEditControl.
type RandomEditConfig struct {
	Seed                 uint64              `json:"seed"`
	Budget               Budget              `json:"budget"`
	AllowedIDs           []string            `json:"allowed_ids"`
	InitialLinks         []adaptive.Edge     `json:"initial_links,omitempty"`
	InitialChecks        []InvitedCheck      `json:"initial_checks,omitempty"`
	AllowedDisagreements []DisagreementClass `json:"allowed_disagreements,omitempty"`
}

// WaveEditResult summarizes one deterministic RandomEditControl wave step.
type WaveEditResult struct {
	Wave          int            `json:"wave"`
	Version       uint64         `json:"version"`
	Applied       EditOp         `json:"applied"`
	Graph         adaptive.Graph `json:"graph"`
	InvitedChecks []InvitedCheck `json:"invited_checks"`
	Usage         BudgetUsage    `json:"usage"`
}

type randomEditDoc struct {
	Format               string              `json:"format"`
	Seed                 uint64              `json:"seed"`
	PCGState             string              `json:"pcg_state"`
	Budget               Budget              `json:"budget"`
	Usage                BudgetUsage         `json:"usage"`
	CheckCallsUsed       int                 `json:"check_calls_used,omitempty"`
	CheckBytesUsed       int                 `json:"check_bytes_used,omitempty"`
	Notes                []catalog.Note      `json:"notes"`
	Base                 []catalog.Group     `json:"base"`
	AllowedIDs           []string            `json:"allowed_ids"`
	AllowedDisagreements []DisagreementClass `json:"allowed_disagreements"`
	Links                []adaptive.Edge     `json:"links"`
	InvitedChecks        []InvitedCheck      `json:"invited_checks"`
	UndoStack            []EditRecord        `json:"undo_stack"`
}

type checkReservationState struct {
	mu            sync.Mutex
	scope         string
	budget        Budget
	ownerEnforced bool
	ownerCoord    *engine.Coordinator
	callsLimit    int
	bytesLimit    int
	callsUsed     int
	bytesUsed     int
}

// CheckReservation holds an explicit pre-allocated call and byte allowance
// for read-only check evaluations (via OpenRandomEditView) or owner-matched
// writable evaluations. When minted by RandomEditControl.ReserveChecks, the
// allowance is atomically charged against and bound to the originating
// coordinator budget owner.
//
// Accounting and synchronization live behind a shared private pointer so
// copied CheckReservation handles draw from the same allocation.
type CheckReservation struct {
	state *checkReservationState
}

// NewCheckReservation constructs an explicit externally enforced reservation
// for read-only check evaluations scoped to scope and budget.
func NewCheckReservation(scope string, budget Budget, maxCalls, maxBytes int) (*CheckReservation, error) {
	if strings.TrimSpace(scope) == "" {
		return nil, ErrInvalidState
	}
	if err := budget.Validate(); err != nil {
		return nil, err
	}
	if maxCalls < 1 || maxCalls > budget.MaxCalls || maxBytes < 0 || maxBytes > budget.MaxBytes {
		return nil, fmt.Errorf("%w: invalid reservation limits (%d calls, %d bytes)", ErrBudget, maxCalls, maxBytes)
	}
	return &CheckReservation{
		state: &checkReservationState{
			scope:         scope,
			budget:        budget,
			ownerEnforced: false,
			callsLimit:    maxCalls,
			bytesLimit:    maxBytes,
		},
	}, nil
}

// Scope returns the scope bound to this reservation.
func (cr *CheckReservation) Scope() string {
	if cr == nil || cr.state == nil {
		return ""
	}
	return cr.state.scope
}

// Remaining returns the unspent call and byte allowances on this reservation.
func (cr *CheckReservation) Remaining() (callsLeft, bytesLeft int) {
	if cr == nil || cr.state == nil {
		return 0, 0
	}
	st := cr.state
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.callsLimit - st.callsUsed, st.bytesLimit - st.bytesUsed
}

// Used returns the consumed calls and bytes recorded on this reservation.
func (cr *CheckReservation) Used() (callsUsed, bytesUsed int) {
	if cr == nil || cr.state == nil {
		return 0, 0
	}
	st := cr.state
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.callsUsed, st.bytesUsed
}

// RandomEditControl proposes and commits equal-cost legal reversible edits using
// a deterministic local math/rand/v2 PCG PRNG within matched edit/call/byte budgets
// and exact authorized ID grants, with full Rollback and engine.ErrStale checks.
type RandomEditControl struct {
	mu         sync.Mutex
	coord      *engine.Coordinator
	scope      string
	version    uint64
	doc        randomEditDoc
	pcg        *rand.PCG
	lexical    *recall.Reader
	notesByID  map[string]catalog.Note
	allowedSet map[string]bool
	disSet     map[DisagreementClass]bool
	candidates map[[2]string]links.Edge
	adjacent   map[string][]adaptive.Edge
}

// NewRandomEditControl initializes a versioned RandomEditControl in c under scope.
func NewRandomEditControl(c *engine.Coordinator, scope string, notes []catalog.Note, base []catalog.Group, cfg RandomEditConfig) (*RandomEditControl, uint64, error) {
	if c == nil {
		return nil, 0, ErrInvalidState
	}
	if err := cfg.Budget.Validate(); err != nil {
		return nil, 0, err
	}
	if _, err := catalog.Publish(engine.New(), "validate", 0, notes, base); err != nil {
		return nil, 0, err
	}

	sortedNotes, _, catalogSet := canonicalNotesAndSet(notes)
	sortedBase := canonicalSortedGroups(base)

	allowedIDs, allowedSet, err := canonicalAllowedIDs(cfg.AllowedIDs, catalogSet)
	if err != nil {
		return nil, 0, err
	}
	disList, disSet, err := canonicalDisagreements(cfg.AllowedDisagreements)
	if err != nil {
		return nil, 0, err
	}
	initLinks, err := canonicalEdges(cfg.InitialLinks, allowedSet, cfg.Budget.MaxLinks)
	if err != nil {
		return nil, 0, err
	}
	initChecks, err := canonicalChecks(cfg.InitialChecks, cfg.Budget.MaxChecksPerEpisode, disSet)
	if err != nil {
		return nil, 0, err
	}

	pcg := newLocalPCG(cfg.Seed)
	pcgHex, err := marshalPCG(pcg)
	if err != nil {
		return nil, 0, err
	}

	doc := randomEditDoc{
		Format:               schemaRandomEdit,
		Seed:                 cfg.Seed,
		PCGState:             pcgHex,
		Budget:               cfg.Budget,
		Notes:                sortedNotes,
		Base:                 sortedBase,
		AllowedIDs:           allowedIDs,
		AllowedDisagreements: disList,
		Links:                initLinks,
		InvitedChecks:        initChecks,
		UndoStack:            []EditRecord{},
	}
	raw, err := serializeRandomEditDoc(&doc)
	if err != nil {
		return nil, 0, err
	}
	ver, err := c.Publish(scope, 0, raw)
	if err != nil {
		return nil, 0, err
	}
	v, err := c.View(scope)
	if err != nil {
		return nil, 0, err
	}
	ctrl, err := openRandomEditFromView(c, v, scope)
	if err != nil {
		return nil, 0, err
	}
	return ctrl, ver, nil
}

// OpenRandomEditControl opens an existing RandomEditControl bound to c and v.
func OpenRandomEditControl(c *engine.Coordinator, v engine.View, scope string) (*RandomEditControl, error) {
	if c == nil {
		return nil, ErrInvalidState
	}
	return openRandomEditFromView(c, v, scope)
}

// OpenRandomEditView opens a read-only RandomEditControl from a pinned engine.View.
func OpenRandomEditView(v engine.View, scope string) (*RandomEditControl, error) {
	return openRandomEditFromView(nil, v, scope)
}

func openRandomEditFromView(c *engine.Coordinator, v engine.View, scope string) (*RandomEditControl, error) {
	raw, version, err := v.Read(scope)
	if err != nil {
		return nil, err
	}
	if len(raw) > catalog.MaxCatalogBytes {
		return nil, ErrInvalidState
	}
	var doc randomEditDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, ErrInvalidState
	}
	canonical, err := serializeRandomEditDoc(&doc)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, ErrInvalidState
	}

	pcg, err := unmarshalPCG(doc.PCGState)
	if err != nil {
		return nil, err
	}
	lex, err := buildRecallFromNotes(scope, doc.Notes, doc.Base)
	if err != nil {
		return nil, err
	}
	notesByID := make(map[string]catalog.Note, len(doc.Notes))
	var allowedNotes []catalog.Note
	allowedSet := make(map[string]bool, len(doc.AllowedIDs))
	for _, id := range doc.AllowedIDs {
		allowedSet[id] = true
	}
	for _, n := range doc.Notes {
		notesByID[n.ID] = n
		if allowedSet[n.ID] {
			allowedNotes = append(allowedNotes, n)
		}
	}
	disSet := make(map[DisagreementClass]bool, len(doc.AllowedDisagreements))
	for _, d := range doc.AllowedDisagreements {
		disSet[d] = true
	}
	candidates := make(map[[2]string]links.Edge)
	if len(allowedNotes) > 0 {
		ix, err := links.Build(allowedNotes)
		if err != nil {
			return nil, err
		}
		for _, e := range ix.Edges() {
			candidates[[2]string{e.A, e.B}] = e
		}
	}

	return &RandomEditControl{
		coord:      c,
		scope:      scope,
		version:    version,
		doc:        doc,
		pcg:        pcg,
		lexical:    lex,
		notesByID:  notesByID,
		allowedSet: allowedSet,
		disSet:     disSet,
		candidates: candidates,
		adjacent:   buildAdjacency(doc.Links),
	}, nil
}

// Kind returns ArmRandomEdit.
func (r *RandomEditControl) Kind() ArmKind { return ArmRandomEdit }

// Scope returns the authorized scope name.
func (r *RandomEditControl) Scope() string {
	if r == nil {
		return ""
	}
	return r.scope
}

// Version returns the latest known scope version.
func (r *RandomEditControl) Version() uint64 {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.version
}

// AllowedIDs returns a defensive copy of the authorized IDs grant.
func (r *RandomEditControl) AllowedIDs() []string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.doc.AllowedIDs)
}

// Budget returns the configured episode budget.
func (r *RandomEditControl) Budget() Budget {
	if r == nil {
		return Budget{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.doc.Budget
}

// Usage returns a copy of current cumulative budget usage.
func (r *RandomEditControl) Usage() BudgetUsage {
	if r == nil {
		return BudgetUsage{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.doc.Usage
}

// InvitedChecks returns a defensive copy of currently invited checks.
func (r *RandomEditControl) InvitedChecks() []InvitedCheck {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.doc.InvitedChecks)
}

// UndoHistory returns a defensive copy of committed edit records on the rollback stack.
func (r *RandomEditControl) UndoHistory() []EditRecord {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]EditRecord, len(r.doc.UndoStack))
	for i, rec := range r.doc.UndoStack {
		out[i] = EditRecord{Wave: rec.Wave, Op: cloneEditOp(rec.Op)}
	}
	return out
}

// Inventory returns a defensive copy of rooms and version.
func (r *RandomEditControl) Inventory() ([]catalog.Group, uint64) {
	if r == nil {
		return nil, 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	groups, _ := r.lexical.Inventory()
	return groups, r.version
}

// Graph returns a defensive copy of the current control graph.
func (r *RandomEditControl) Graph() adaptive.Graph {
	if r == nil {
		return adaptive.Graph{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	groups, _ := r.lexical.Inventory()
	return adaptive.Graph{
		Groups: groups,
		Links:  slices.Clone(r.doc.Links),
	}
}

// Search ranks authorized IDs using pure lexical slot 1 and active control links
// for slot 2, strictly bounded by AllowedIDs and ids.
func (r *RandomEditControl) Search(question string, ids []string, limit int) ([]catalog.Note, error) {
	if r == nil || limit < 1 || limit > 16 {
		return nil, recall.ErrQuery
	}
	r.mu.Lock()
	lex := r.lexical
	allowed := r.allowedSet
	notesByID := r.notesByID
	adj := r.adjacent
	r.mu.Unlock()

	ranked, err := rankAuthorized(lex, allowed, question, ids)
	if err != nil {
		return nil, err
	}
	return buildSearchHits(ranked, notesByID, adj, ids, limit), nil
}

func rankAuthorized(lex *recall.Reader, allowed map[string]bool, question string, ids []string) ([]recall.Match, error) {
	if err := validateAllowedSubset(ids, allowed); err != nil {
		return nil, err
	}
	return lex.Rank(question, ids)
}

func buildSearchHits(ranked []recall.Match, notesByID map[string]catalog.Note, adj map[string][]adaptive.Edge, ids []string, limit int) []catalog.Note {
	out := []catalog.Note{}
	if len(ranked) == 0 {
		return out
	}
	anchor := ranked[0]
	out = append(out, notesByID[anchor.ID])
	if limit == 1 {
		return out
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
	for _, e := range adj[anchor.ID] {
		other := e.A
		if other == anchor.ID {
			other = e.B
		}
		lexScore, ok := eligible[other]
		if !ok {
			continue
		}
		weight := map[string]int{"phrase": 90, "name": 65, "term": 35, "direct": 100}[e.Kind]
		if e.Confirmed {
			weight += 50
		}
		if e.Boost {
			weight += 25
		}
		denom := max(1, e.DF-1)
		scaled := 100*int64(lexScore) + int64(weight)*int64(anchor.Score)/int64(denom)
		if scaled > score || scaled == score && other < best {
			best, score = other, scaled
		}
	}
	if best != "" {
		out = append(out, notesByID[best])
	}
	for _, m := range ranked[1:] {
		if len(out) >= limit {
			break
		}
		if m.ID != best {
			out = append(out, notesByID[m.ID])
		}
	}
	return out
}

type checkLoopResult struct {
	outcomes      []CheckOutcome
	invokedCalls  int
	acceptedBytes int
	allPassed     bool
	anyFlagged    bool
}

func runInvitedCheckLoop(
	ctx context.Context,
	invited []InvitedCheck,
	question string,
	evidence []catalog.Note,
	bytesBaseline int,
	bytesCap int,
	evalFn CheckEvaluator,
) (checkLoopResult, error) {
	res := checkLoopResult{
		outcomes:  make([]CheckOutcome, 0, len(invited)),
		allPassed: true,
	}
	if bytesBaseline < 0 || bytesCap < 0 {
		return res, fmt.Errorf("%w: negative byte budget", ErrInvalidState)
	}
	for _, chk := range invited {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		res.invokedCalls++
		out, err := evalFn(ctx, CheckInput{
			Check:    chk.Check,
			Question: question,
			Hits:     slices.Clone(evidence),
			Round:    1,
		})
		if err != nil {
			return res, err
		}
		if out.Bytes < 0 {
			return res, fmt.Errorf("%w: negative check bytes", ErrInvalidState)
		}
		out.Check = chk.Check
		if curUsed, ok := checkCumulativeBudget(bytesBaseline, res.acceptedBytes, out.Bytes, bytesCap); !ok {
			return res, fmt.Errorf("%w: check bytes %d+%d exceed MaxBytes %d", ErrBudget, curUsed, out.Bytes, bytesCap)
		}
		res.acceptedBytes += out.Bytes
		res.outcomes = append(res.outcomes, out)
		if !out.Passed {
			res.allPassed = false
		}
		if out.Flagged {
			res.anyFlagged = true
		}
	}
	return res, nil
}

// ReserveChecks atomically pre-allocates maxCalls and maxBytes in the coordinator
// at expected version and returns an explicit CheckReservation for read-only
// check evaluations along with the updated scope version.
func (r *RandomEditControl) ReserveChecks(ctx context.Context, expected uint64, maxCalls, maxBytes int) (*CheckReservation, uint64, error) {
	if r == nil || r.coord == nil {
		return nil, 0, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if maxCalls < 1 || maxBytes < 0 {
		return nil, 0, fmt.Errorf("%w: invalid check reservation (%d calls, %d bytes)", ErrBudget, maxCalls, maxBytes)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	doc, ver, err := r.loadFreshLocked(expected)
	if err != nil {
		return nil, 0, err
	}
	if exceedsBudget(doc.Usage.CallsUsed, maxCalls, doc.Budget.MaxCalls) {
		return nil, 0, fmt.Errorf("%w: reserve calls %d+%d exceed MaxCalls %d", ErrBudget, doc.Usage.CallsUsed, maxCalls, doc.Budget.MaxCalls)
	}
	if exceedsBudget(doc.Usage.BytesUsed, maxBytes, doc.Budget.MaxBytes) {
		return nil, 0, fmt.Errorf("%w: reserve bytes %d+%d exceed MaxBytes %d", ErrBudget, doc.Usage.BytesUsed, maxBytes, doc.Budget.MaxBytes)
	}
	doc.CheckCallsUsed += maxCalls
	doc.Usage.CallsUsed += maxCalls
	doc.CheckBytesUsed += maxBytes
	doc.Usage.BytesUsed += maxBytes
	newVer, err := r.commitDocLocked(ctx, ver, doc, r.pcg)
	if err != nil {
		return nil, 0, err
	}
	return &CheckReservation{
		state: &checkReservationState{
			scope:         r.scope,
			budget:        doc.Budget,
			ownerEnforced: true,
			ownerCoord:    r.coord,
			callsLimit:    maxCalls,
			bytesLimit:    maxBytes,
		},
	}, newVer, nil
}

// EvaluateInvitedChecks runs only the currently invited {D, N, L, C} checks
// over authorized Search results, atomically reserving call budget and committing
// cumulative byte/call expenditure to the coordinator budget owner.
// Read-only controls (OpenRandomEditView) must use EvaluateInvitedChecksWithReservation.
func (r *RandomEditControl) EvaluateInvitedChecks(ctx context.Context, question string, ids []string, limit int, evalFn CheckEvaluator) (CheckReport, error) {
	if r == nil || r.coord == nil {
		return CheckReport{}, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return CheckReport{}, err
	}
	if evalFn == nil {
		return CheckReport{}, fmt.Errorf("%w: nil check evaluator", ErrInvalidState)
	}
	if limit < 1 || limit > 16 {
		return CheckReport{}, recall.ErrQuery
	}

	r.mu.Lock()
	lex := r.lexical
	allowed := r.allowedSet
	notesByID := r.notesByID
	r.mu.Unlock()

	// Validate query and authorization before mutating coordinator budget.
	ranked, err := rankAuthorized(lex, allowed, question, ids)
	if err != nil {
		return CheckReport{}, err
	}

	var (
		invited     []InvitedCheck
		evidence    []catalog.Note
		budget      Budget
		reservedVer uint64
		bytesBase   int
	)
	for {
		if err := ctx.Err(); err != nil {
			return CheckReport{}, err
		}
		r.mu.Lock()
		doc, liveVer, livePCG, err := r.loadLiveLocked()
		if err != nil {
			r.mu.Unlock()
			return CheckReport{}, err
		}
		evidence = buildSearchHits(ranked, notesByID, buildAdjacency(doc.Links), ids, limit)
		invited = slices.Clone(doc.InvitedChecks)
		neededCalls := len(invited)
		if neededCalls == 0 {
			r.doc = doc
			r.version = liveVer
			r.adjacent = buildAdjacency(doc.Links)
			*r.pcg = *livePCG
			r.mu.Unlock()
			return CheckReport{
				Kind:       ArmRandomEdit,
				ReviewMode: ReviewPrivate,
				Version:    liveVer,
				Hits:       evidence,
				Outcomes:   []CheckOutcome{},
				Passed:     true,
			}, nil
		}
		if exceedsBudget(doc.Usage.CallsUsed, neededCalls, doc.Budget.MaxCalls) {
			used, maxCalls := doc.Usage.CallsUsed, doc.Budget.MaxCalls
			r.mu.Unlock()
			return CheckReport{}, fmt.Errorf("%w: check calls %d+%d exceed MaxCalls %d", ErrBudget, used, neededCalls, maxCalls)
		}
		doc.CheckCallsUsed += neededCalls
		doc.Usage.CallsUsed += neededCalls
		newVer, err := r.commitDocLocked(ctx, liveVer, doc, livePCG)
		if err == nil {
			*r.pcg = *livePCG
			reservedVer = newVer
			bytesBase = doc.Usage.BytesUsed
			budget = doc.Budget
			r.mu.Unlock()
			break
		}
		r.mu.Unlock()
		if !errors.Is(err, engine.ErrStale) {
			return CheckReport{}, err
		}
	}

	neededCalls := len(invited)
	loopRes, loopErr := runInvitedCheckLoop(ctx, invited, question, evidence, bytesBase, budget.MaxBytes, evalFn)

	finalVer, settleErr := r.settleChecksInCoordLocked(ctx, reservedVer, neededCalls, loopRes, loopErr)
	if settleErr != nil {
		return CheckReport{}, settleErr
	}
	return CheckReport{
		Kind:       ArmRandomEdit,
		ReviewMode: ReviewPrivate,
		Version:    finalVer,
		Hits:       evidence,
		Outcomes:   loopRes.outcomes,
		CallsUsed:  neededCalls,
		BytesUsed:  loopRes.acceptedBytes,
		Passed:     loopRes.allPassed,
		Flagged:    loopRes.anyFlagged,
	}, nil
}

func (r *RandomEditControl) settleChecksInCoordLocked(
	ctx context.Context,
	reservedVer uint64,
	neededCalls int,
	loopRes checkLoopResult,
	loopErr error,
) (uint64, error) {
	refund := neededCalls - loopRes.invokedCalls
	if loopErr == nil && loopRes.acceptedBytes == 0 && refund == 0 {
		return reservedVer, nil
	}
	for {
		r.mu.Lock()
		doc, liveVer, livePCG, err := r.loadLiveLocked()
		if err != nil {
			r.mu.Unlock()
			if loopErr != nil {
				return 0, loopErr
			}
			return 0, err
		}
		if loopErr == nil {
			if loopRes.acceptedBytes < 0 {
				r.mu.Unlock()
				return 0, fmt.Errorf("%w: negative check bytes", ErrInvalidState)
			}
			if exceedsBudget(doc.Usage.BytesUsed, loopRes.acceptedBytes, doc.Budget.MaxBytes) {
				used, maxBytes := doc.Usage.BytesUsed, doc.Budget.MaxBytes
				r.mu.Unlock()
				return 0, fmt.Errorf("%w: concurrent check bytes %d+%d exceed MaxBytes %d", ErrBudget, used, loopRes.acceptedBytes, maxBytes)
			}
			doc.CheckBytesUsed += loopRes.acceptedBytes
			doc.Usage.BytesUsed += loopRes.acceptedBytes
			newVer, err := r.commitDocLocked(ctx, liveVer, doc, livePCG)
			if err == nil {
				*r.pcg = *livePCG
				r.mu.Unlock()
				return newVer, nil
			}
			r.mu.Unlock()
			if errors.Is(err, engine.ErrStale) {
				continue
			}
			return 0, err
		}

		if refund == 0 && loopRes.acceptedBytes == 0 {
			r.mu.Unlock()
			return 0, loopErr
		}
		if refund > 0 {
			if doc.CheckCallsUsed < refund || doc.Usage.CallsUsed < refund {
				r.mu.Unlock()
				return 0, loopErr
			}
			doc.CheckCallsUsed -= refund
			doc.Usage.CallsUsed -= refund
		}
		if loopRes.acceptedBytes > 0 {
			avail := max(0, doc.Budget.MaxBytes-doc.Usage.BytesUsed)
			addBytes := min(loopRes.acceptedBytes, avail)
			doc.CheckBytesUsed += addBytes
			doc.Usage.BytesUsed += addBytes
		}
		// Use Background on refund settlement so context cancellation cannot leak reserved calls.
		_, err = r.commitDocLocked(context.Background(), liveVer, doc, livePCG)
		if err == nil {
			*r.pcg = *livePCG
			r.mu.Unlock()
			return 0, loopErr
		}
		r.mu.Unlock()
		if !errors.Is(err, engine.ErrStale) {
			return 0, loopErr
		}
	}
}

// EvaluateInvitedChecksWithReservation executes invited checks under an explicit
// CheckReservation (required for read-only OpenRandomEditView controls).
func (r *RandomEditControl) EvaluateInvitedChecksWithReservation(
	ctx context.Context,
	res *CheckReservation,
	question string,
	ids []string,
	limit int,
	evalFn CheckEvaluator,
) (CheckReport, error) {
	if r == nil || res == nil || res.state == nil {
		return CheckReport{}, ErrInvalidState
	}
	st := res.state
	if err := ctx.Err(); err != nil {
		return CheckReport{}, err
	}
	if evalFn == nil {
		return CheckReport{}, fmt.Errorf("%w: nil check evaluator", ErrInvalidState)
	}
	if limit < 1 || limit > 16 {
		return CheckReport{}, recall.ErrQuery
	}

	r.mu.Lock()
	lex := r.lexical
	allowed := r.allowedSet
	notesByID := r.notesByID
	adj := r.adjacent
	invited := slices.Clone(r.doc.InvitedChecks)
	docBudget := r.doc.Budget
	docUsage := r.doc.Usage
	ver := r.version
	coord := r.coord
	r.mu.Unlock()

	if coord != nil {
		if !st.ownerEnforced {
			return CheckReport{}, fmt.Errorf("%w: coordinator-backed control requires ReserveChecks or EvaluateInvitedChecks", ErrUnauthorized)
		}
		if st.ownerCoord == nil || st.ownerCoord != coord {
			return CheckReport{}, fmt.Errorf("%w: reservation does not belong to control coordinator", ErrUnauthorized)
		}
	}
	if st.scope != r.scope || st.budget != docBudget {
		return CheckReport{}, fmt.Errorf("%w: reservation does not match control scope or budget", ErrUnauthorized)
	}

	ranked, err := rankAuthorized(lex, allowed, question, ids)
	if err != nil {
		return CheckReport{}, err
	}
	evidence := buildSearchHits(ranked, notesByID, adj, ids, limit)
	neededCalls := len(invited)
	if neededCalls == 0 {
		return CheckReport{
			Kind:       ArmRandomEdit,
			ReviewMode: ReviewPrivate,
			Version:    ver,
			Hits:       evidence,
			Outcomes:   []CheckOutcome{},
			Passed:     true,
		}, nil
	}

	st.mu.Lock()
	if st.callsUsed < 0 || st.bytesUsed < 0 || st.callsLimit < 1 || st.bytesLimit < 0 {
		st.mu.Unlock()
		return CheckReport{}, ErrInvalidState
	}
	if !st.ownerEnforced {
		if docUsage.CallsUsed < 0 || docBudget.MaxCalls < 1 || docUsage.BytesUsed < 0 || docBudget.MaxBytes <= 0 {
			st.mu.Unlock()
			return CheckReport{}, ErrInvalidState
		}
		remCalls, ok := remainingBudget(docUsage.CallsUsed, st.callsUsed, docBudget.MaxCalls)
		if !ok || neededCalls > remCalls {
			st.mu.Unlock()
			return CheckReport{}, fmt.Errorf("%w: reserved check calls %d+%d+%d exceed MaxCalls %d", ErrBudget, docUsage.CallsUsed, st.callsUsed, neededCalls, docBudget.MaxCalls)
		}
		if exceedsBudget(docUsage.BytesUsed, st.bytesUsed, docBudget.MaxBytes) {
			st.mu.Unlock()
			return CheckReport{}, fmt.Errorf("%w: reserved check bytes %d+%d exceed MaxBytes %d", ErrBudget, docUsage.BytesUsed, st.bytesUsed, docBudget.MaxBytes)
		}
	}
	if exceedsBudget(st.callsUsed, neededCalls, st.callsLimit) {
		used, limitCalls := st.callsUsed, st.callsLimit
		st.mu.Unlock()
		return CheckReport{}, fmt.Errorf("%w: reservation calls %d+%d exceed limit %d", ErrBudget, used, neededCalls, limitCalls)
	}
	st.callsUsed += neededCalls
	bytesBaseline := st.bytesUsed
	bytesCap := st.bytesLimit
	if !st.ownerEnforced {
		if viewCap := docBudget.MaxBytes - docUsage.BytesUsed; viewCap < bytesCap {
			bytesCap = viewCap
		}
	}
	st.mu.Unlock()

	loopRes, loopErr := runInvitedCheckLoop(ctx, invited, question, evidence, bytesBaseline, bytesCap, evalFn)

	st.mu.Lock()
	if loopErr != nil {
		if uninvoked := neededCalls - loopRes.invokedCalls; uninvoked > 0 && st.callsUsed >= uninvoked {
			st.callsUsed -= uninvoked
		}
		if loopRes.acceptedBytes > 0 {
			avail := max(0, bytesCap-st.bytesUsed)
			st.bytesUsed += min(loopRes.acceptedBytes, avail)
		}
		st.mu.Unlock()
		return CheckReport{}, loopErr
	}
	if loopRes.acceptedBytes < 0 {
		st.mu.Unlock()
		return CheckReport{}, fmt.Errorf("%w: negative check bytes", ErrInvalidState)
	}
	if exceedsBudget(st.bytesUsed, loopRes.acceptedBytes, bytesCap) {
		used := st.bytesUsed
		st.mu.Unlock()
		return CheckReport{}, fmt.Errorf("%w: concurrent reservation bytes %d+%d exceed limit %d", ErrBudget, used, loopRes.acceptedBytes, bytesCap)
	}
	st.bytesUsed += loopRes.acceptedBytes
	st.mu.Unlock()

	return CheckReport{
		Kind:       ArmRandomEdit,
		ReviewMode: ReviewPrivate,
		Version:    ver,
		Hits:       evidence,
		Outcomes:   loopRes.outcomes,
		CallsUsed:  neededCalls,
		BytesUsed:  loopRes.acceptedBytes,
		Passed:     loopRes.allPassed,
		Flagged:    loopRes.anyFlagged,
	}, nil
}

// BeginWave starts a new edit wave in c, resetting WaveEdits to zero and enforcing expected version.
func (r *RandomEditControl) BeginWave(ctx context.Context, expected uint64) (uint64, error) {
	if r == nil || r.coord == nil {
		return 0, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	doc, ver, err := r.loadFreshLocked(expected)
	if err != nil {
		return 0, err
	}
	doc.Usage.Wave++
	doc.Usage.WaveEdits = 0
	return r.commitDocLocked(ctx, ver, doc, r.pcg)
}

// ProposeEdit deterministically samples one legal reversible edit from the local
// math/rand/v2 PRNG without mutating coordinator state or charging budget.
func (r *RandomEditControl) ProposeEdit() (EditOp, error) {
	if r == nil {
		return EditOp{}, ErrInvalidState
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.doc.Usage.WaveEdits >= r.doc.Budget.MaxEditsPerWave {
		return EditOp{}, fmt.Errorf("%w: wave edit limit %d reached", ErrBudget, r.doc.Budget.MaxEditsPerWave)
	}
	trialPCG := *r.pcg
	op, err := r.sampleLegalEdit(r.doc, rand.New(&trialPCG))
	if err != nil {
		return EditOp{}, err
	}
	*r.pcg = trialPCG
	return op, nil
}

// StepWave advances to the next wave, deterministically samples one legal reversible
// edit under MaxEditsPerWave=1 & matched cost/byte caps, attaches its exact Inverse,
// and commits atomically to the coordinator at expected version.
func (r *RandomEditControl) StepWave(ctx context.Context, expected uint64) (WaveEditResult, error) {
	if r == nil || r.coord == nil {
		return WaveEditResult{}, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return WaveEditResult{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	doc, ver, err := r.loadFreshLocked(expected)
	if err != nil {
		return WaveEditResult{}, err
	}
	doc.Usage.Wave++
	doc.Usage.WaveEdits = 0

	trialPCG := *r.pcg
	op, err := r.sampleLegalEdit(doc, rand.New(&trialPCG))
	if err != nil {
		return WaveEditResult{}, err
	}
	nextDoc, err := r.applyOpToDocLocked(doc, op)
	if err != nil {
		return WaveEditResult{}, err
	}
	newVer, err := r.commitDocLocked(ctx, ver, nextDoc, &trialPCG)
	if err != nil {
		return WaveEditResult{}, err
	}
	*r.pcg = trialPCG
	groups, _ := r.lexical.Inventory()
	return WaveEditResult{
		Wave:          nextDoc.Usage.Wave,
		Version:       newVer,
		Applied:       cloneEditOp(op),
		Graph:         adaptive.Graph{Groups: groups, Links: slices.Clone(nextDoc.Links)},
		InvitedChecks: slices.Clone(nextDoc.InvitedChecks),
		Usage:         nextDoc.Usage,
	}, nil
}

// ApplyEdit validates and atomically commits an explicit legal reversible EditOp
// at expected version, enforcing grants, budgets, and exact inverse attachment.
func (r *RandomEditControl) ApplyEdit(ctx context.Context, expected uint64, op EditOp) (uint64, error) {
	if r == nil || r.coord == nil {
		return 0, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := validateEditOp(op, r.allowedSet, r.disSet); err != nil {
		return 0, err
	}
	doc, ver, err := r.loadFreshLocked(expected)
	if err != nil {
		return 0, err
	}
	if doc.Usage.Wave == 0 {
		doc.Usage.Wave = 1
	}
	normalized, err := r.normalizeCostAndInverse(op, doc.Budget)
	if err != nil {
		return 0, err
	}
	nextDoc, err := r.applyOpToDocLocked(doc, normalized)
	if err != nil {
		return 0, err
	}
	return r.commitDocLocked(ctx, ver, nextDoc, r.pcg)
}

// Rollback atomically undoes the most recently applied edit using its attached
// Inverse operation, enforcing expected version and restoring prior links/checks.
func (r *RandomEditControl) Rollback(ctx context.Context, expected uint64) (EditOp, uint64, error) {
	if r == nil || r.coord == nil {
		return EditOp{}, 0, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return EditOp{}, 0, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	doc, ver, err := r.loadFreshLocked(expected)
	if err != nil {
		return EditOp{}, 0, err
	}
	if len(doc.UndoStack) == 0 {
		return EditOp{}, 0, ErrEmptyRollback
	}
	top := doc.UndoStack[len(doc.UndoStack)-1]
	if top.Op.Inverse == nil {
		return EditOp{}, 0, ErrIllegalEdit
	}
	inv := cloneEditOp(*top.Op.Inverse)
	if err := validateEditOp(inv, r.allowedSet, r.disSet); err != nil {
		return EditOp{}, 0, err
	}
	restored, err := mutateGraphAndChecks(doc, inv, r.allowedSet, r.disSet)
	if err != nil {
		return EditOp{}, 0, err
	}
	restored.UndoStack = slices.Clone(doc.UndoStack[:len(doc.UndoStack)-1])
	restored.Usage.Rollbacks++
	if top.Wave == restored.Usage.Wave && restored.Usage.WaveEdits > 0 {
		restored.Usage.WaveEdits--
	}
	newVer, err := r.commitDocLocked(ctx, ver, restored, r.pcg)
	if err != nil {
		return EditOp{}, 0, err
	}
	return inv, newVer, nil
}

func (r *RandomEditControl) loadFreshLocked(expected uint64) (randomEditDoc, uint64, error) {
	if expected != r.version {
		return randomEditDoc{}, 0, fmt.Errorf("%w: expected version %d, pinned %d", engine.ErrStale, expected, r.version)
	}
	doc, liveVer, _, err := r.loadLiveLocked()
	if err != nil {
		return randomEditDoc{}, 0, err
	}
	if liveVer != expected {
		return randomEditDoc{}, 0, fmt.Errorf("%w: expected version %d, live %d", engine.ErrStale, expected, liveVer)
	}
	return doc, liveVer, nil
}

func (r *RandomEditControl) loadLiveLocked() (randomEditDoc, uint64, *rand.PCG, error) {
	v, err := r.coord.View(r.scope)
	if err != nil {
		return randomEditDoc{}, 0, nil, err
	}
	raw, liveVer, err := v.Read(r.scope)
	if err != nil {
		return randomEditDoc{}, 0, nil, err
	}
	var doc randomEditDoc
	if len(raw) > catalog.MaxCatalogBytes || json.Unmarshal(raw, &doc) != nil {
		return randomEditDoc{}, 0, nil, ErrInvalidState
	}
	canonical, err := serializeRandomEditDoc(&doc)
	if err != nil || !bytes.Equal(raw, canonical) {
		return randomEditDoc{}, 0, nil, ErrInvalidState
	}
	livePCG, err := unmarshalPCG(doc.PCGState)
	if err != nil {
		return randomEditDoc{}, 0, nil, err
	}
	return doc, liveVer, livePCG, nil
}

func (r *RandomEditControl) commitDocLocked(ctx context.Context, expected uint64, doc randomEditDoc, pcg *rand.PCG) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	pcgHex, err := marshalPCG(pcg)
	if err != nil {
		return 0, err
	}
	doc.PCGState = pcgHex
	raw, err := serializeRandomEditDoc(&doc)
	if err != nil {
		return 0, err
	}
	newVer, err := r.coord.Publish(r.scope, expected, raw)
	if err != nil {
		return 0, err
	}
	r.doc = doc
	r.version = newVer
	r.adjacent = buildAdjacency(doc.Links)
	return newVer, nil
}
