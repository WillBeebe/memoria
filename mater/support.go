package mater

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/WillBeebe/memoria/bank"
	"github.com/WillBeebe/memoria/mater/internal/faripolicy"
	"github.com/WillBeebe/memoria/pinned"
)

const (
	// maxLedgerEvents mirrors Memoria's 1,000,000 writers * 12 events/writer upper bound.
	maxLedgerEvents = 12_000_000

	// SupportHandoffSchema identifies the neutral synthetic support handoff JSON produced by L01 for L02.
	SupportHandoffSchema = "memoria/support-handoff/v1"
)

var (
	// ErrSupportUnreconstructible indicates support counts cannot be verified against accepted observations.
	ErrSupportUnreconstructible = errors.New("memoria/mater: observed support cannot be reconstructed")
	// ErrSupportSnapshotMismatch indicates reconstructed ledger counts disagree with the pinned snapshot.
	ErrSupportSnapshotMismatch = errors.New("memoria/mater: observed support disagrees with snapshot")
	// ErrInvalidSupportHandoff indicates malformed or noncanonical support handoff JSON.
	ErrInvalidSupportHandoff = errors.New("memoria/mater: invalid support handoff")
)

// IntakeKind distinguishes exact observed events, single-shot corrections, and forecasts.
type IntakeKind uint8

const (
	KindObserved IntakeKind = iota + 1
	KindCorrection
	KindForecast
)

// IntakeAction names the deterministic Fari classification outcome for one intake event.
type IntakeAction uint8

const (
	ActionAcceptObserved   IntakeAction = 1
	ActionAcceptCorrection IntakeAction = 2
	ActionSourceDuplicate  IntakeAction = 3
	ActionExcludedForecast IntakeAction = 4
	ActionContested        IntakeAction = 5
)

// ObservationEvent represents one bounded candidate input to the SupportLedger.
// Exact observations and revision metadata are carried separately and never merged into counts.
type ObservationEvent struct {
	EventID      string
	Kind         IntakeKind
	A, B         int
	Outcome      int
	Revision     uint64
	SupersedesID string
	SourceClaim  string
	Digest       string
}

// RevisionMeta tracks revision/supersession provenance strictly separate from observation counts.
type RevisionMeta struct {
	EventID      string `json:"event_id"`
	Revision     uint64 `json:"revision"`
	SupersedesID string `json:"supersedes_id,omitempty"`
	SupersededBy string `json:"superseded_by,omitempty"`
	SourceClaim  string `json:"source_claim,omitempty"`
	Digest       string `json:"digest,omitempty"`
}

// IntakeOutcome records how an ObservationEvent was classified and counted.
type IntakeOutcome struct {
	Action IntakeAction
	Code   string
}

// LedgerCounters summarizes accepted, superseded, duplicate, forecast, and contested inputs.
type LedgerCounters struct {
	AcceptedObserved  uint64 `json:"accepted_observed"`
	SupersededEvents  uint64 `json:"superseded_events"`
	SourceDuplicates  uint64 `json:"source_duplicates"`
	ExcludedForecasts uint64 `json:"excluded_forecasts"`
	ContestedInputs   uint64 `json:"contested_inputs"`
	ActiveObserved    uint64 `json:"active_observed"`
}

// SupportLedger maintains exact accepted observed counts cleanly separated from revision metadata.
// Corrections may supersede a predecessor at most once; forecasts are excluded and counted;
// duplicates are counted idempotently; contested or unreconstructible states fail closed.
// SupportLedger maintains exact accepted observed counts cleanly separated from revision metadata.
// Corrections may supersede a predecessor at most once; forecasts are excluded and counted;
// duplicates are counted idempotently; contested or unreconstructible states fail closed.
//
// Lock ordering: l.mu is strictly a leaf lock relative to Registry/ManagedView locks.
// Listeners are snapshotted under l.mu and invoked only after releasing l.mu.
type SupportLedger struct {
	mu                sync.RWMutex
	seq               atomic.Uint64
	incrementalCounts [27]int
	active            map[string]bank.Event
	retained          map[string]ObservationEvent
	revisions         map[string]RevisionMeta
	supersededBy      map[string]string
	counters          LedgerCounters
	missingSupport    bool
	corrupt           bool
	nextListenerID    uint64
	listeners         map[uint64]func(uint64)
}

// NewSupportLedger creates an empty fail-closed SupportLedger.
func NewSupportLedger() *SupportLedger {
	return &SupportLedger{
		active:       make(map[string]bank.Event),
		retained:     make(map[string]ObservationEvent),
		revisions:    make(map[string]RevisionMeta),
		supersededBy: make(map[string]string),
		listeners:    make(map[uint64]func(uint64)),
	}
}

func (l *SupportLedger) currentSeq() uint64 {
	if l == nil {
		return 0
	}
	return l.seq.Load()
}

func (l *SupportLedger) addListener(fn func(uint64)) func() {
	if l == nil || fn == nil {
		return func() {}
	}
	l.mu.Lock()
	if l.listeners == nil {
		l.listeners = make(map[uint64]func(uint64))
	}
	l.nextListenerID++
	id := l.nextListenerID
	l.listeners[id] = fn
	l.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			delete(l.listeners, id)
			l.mu.Unlock()
		})
	}
}

func (l *SupportLedger) listenerCount() int {
	if l == nil {
		return 0
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.listeners)
}

func (l *SupportLedger) snapshotListenersLocked() []func(uint64) {
	if len(l.listeners) == 0 {
		return nil
	}
	out := make([]func(uint64), 0, len(l.listeners))
	for _, fn := range l.listeners {
		out = append(out, fn)
	}
	return out
}

func notifyLedgerListeners(listeners []func(uint64), seq uint64) {
	for _, fn := range listeners {
		fn(seq)
	}
}

func cellOffset(a, b, outcome int) int {
	return (a*3+b)*3 + outcome
}

// Ingest classifies ev via Fari policy, preserves strict separation between revision metadata
// and exact observation counts, and ensures a corrected event supersedes its predecessor at most once.
func (l *SupportLedger) Ingest(ev ObservationEvent) (IntakeOutcome, error) {
	l.mu.Lock()

	validKind := ev.Kind == KindObserved || ev.Kind == KindCorrection || ev.Kind == KindForecast
	validCoords := ev.A >= 0 && ev.A <= 2 && ev.B >= 0 && ev.B <= 2 && ev.Outcome >= 0 && ev.Outcome <= 2
	validIDs := strings.TrimSpace(ev.EventID) != "" && ev.EventID == strings.TrimSpace(ev.EventID)
	isForecast := ev.Kind == KindForecast
	isCorrection := ev.Kind == KindCorrection

	if !isForecast && ev.Revision == 0 {
		// Revision 0 is rejected as invalid unless excluded early as a forecast.
		validIDs = false
	}
	if ev.Kind == KindObserved && ev.SupersedesID != "" {
		// Only explicit KindCorrection events may name a superseded predecessor.
		validIDs = false
	}

	priorMeta, knownEvent := l.revisions[ev.EventID]
	sameRevision := knownEvent && priorMeta.Revision == ev.Revision
	var samePayload bool
	if knownEvent {
		if prev, ok := l.retained[ev.EventID]; ok {
			samePayload = validKind && validCoords &&
				prev.EventID == ev.EventID &&
				prev.Kind == ev.Kind &&
				prev.A == ev.A &&
				prev.B == ev.B &&
				prev.Outcome == ev.Outcome &&
				prev.Revision == ev.Revision &&
				prev.SupersedesID == ev.SupersedesID &&
				prev.SourceClaim == ev.SourceClaim &&
				prev.Digest == ev.Digest
		}
	}
	revisionRollback := knownEvent && ev.Revision < priorMeta.Revision

	var targetExists, targetAlreadyCorrected, validSupersedeRev bool
	if isCorrection && strings.TrimSpace(ev.SupersedesID) != "" {
		if targetMeta, ok := l.revisions[ev.SupersedesID]; ok {
			targetExists = true
			if _, already := l.supersededBy[ev.SupersedesID]; already {
				targetAlreadyCorrected = true
			}
			_, targetActive := l.active[ev.SupersedesID]
			if targetActive && ev.Revision > targetMeta.Revision && ev.SupersedesID != ev.EventID {
				validSupersedeRev = true
			}
		}
	}

	atCapacity := l.counters.ActiveObserved >= maxLedgerEvents
	verdict, err := faripolicy.TryClassifyIntake(faripolicy.IntakeInput{
		ValidKind:              validKind,
		IsForecast:             isForecast,
		IsCorrection:           isCorrection,
		ValidCoords:            validCoords,
		ValidIds:               validIDs,
		KnownEvent:             knownEvent,
		SameRevision:           sameRevision,
		SamePayload:            samePayload,
		RevisionRollback:       revisionRollback,
		TargetExists:           targetExists,
		TargetAlreadyCorrected: targetAlreadyCorrected,
		ValidSupersedeRev:      validSupersedeRev,
		AtCapacity:             atCapacity,
	})
	if err != nil {
		l.counters.ContestedInputs++
		l.corrupt = true
		newSeq := l.seq.Add(1)
		listeners := l.snapshotListenersLocked()
		l.mu.Unlock()
		notifyLedgerListeners(listeners, newSeq)
		return IntakeOutcome{Action: ActionContested, Code: "fari_trap"}, err
	}

	out := IntakeOutcome{
		Action: IntakeAction(verdict.Action),
		Code:   verdict.Code,
	}

	var changed bool
	var newSeq uint64
	switch out.Action {
	case ActionAcceptObserved:
		be := bank.Event{A: ev.A, B: ev.B, Outcome: ev.Outcome}
		l.active[ev.EventID] = be
		l.retained[ev.EventID] = ev
		l.revisions[ev.EventID] = RevisionMeta{
			EventID:     ev.EventID,
			Revision:    ev.Revision,
			SourceClaim: ev.SourceClaim,
			Digest:      ev.Digest,
		}
		l.incrementalCounts[cellOffset(ev.A, ev.B, ev.Outcome)]++
		l.counters.AcceptedObserved++
		l.counters.ActiveObserved++
		newSeq = l.seq.Add(1)
		changed = true

	case ActionAcceptCorrection:
		oldEv, wasOK := l.active[ev.SupersedesID]
		if !wasOK {
			l.counters.ContestedInputs++
			newSeq = l.seq.Add(1)
			listeners := l.snapshotListenersLocked()
			l.mu.Unlock()
			notifyLedgerListeners(listeners, newSeq)
			return IntakeOutcome{Action: ActionContested, Code: "contested_missing_target"}, nil
		}
		// Remove from active observed set only; retained payload stays intact for replay verification.
		delete(l.active, ev.SupersedesID)
		l.incrementalCounts[cellOffset(oldEv.A, oldEv.B, oldEv.Outcome)]--

		l.supersededBy[ev.SupersedesID] = ev.EventID
		if prevMeta, ok := l.revisions[ev.SupersedesID]; ok {
			prevMeta.SupersededBy = ev.EventID
			l.revisions[ev.SupersedesID] = prevMeta
		}

		be := bank.Event{A: ev.A, B: ev.B, Outcome: ev.Outcome}
		l.active[ev.EventID] = be
		l.retained[ev.EventID] = ev
		l.revisions[ev.EventID] = RevisionMeta{
			EventID:      ev.EventID,
			Revision:     ev.Revision,
			SupersedesID: ev.SupersedesID,
			SourceClaim:  ev.SourceClaim,
			Digest:       ev.Digest,
		}
		l.incrementalCounts[cellOffset(ev.A, ev.B, ev.Outcome)]++
		l.counters.AcceptedObserved++
		l.counters.SupersededEvents++
		newSeq = l.seq.Add(1)
		changed = true

	case ActionSourceDuplicate:
		l.counters.SourceDuplicates++

	case ActionExcludedForecast:
		l.counters.ExcludedForecasts++

	default:
		out.Action = ActionContested
		l.counters.ContestedInputs++
		newSeq = l.seq.Add(1)
		changed = true
	}
	var listeners []func(uint64)
	if changed {
		listeners = l.snapshotListenersLocked()
	}
	l.mu.Unlock()
	if changed {
		notifyLedgerListeners(listeners, newSeq)
	}
	return out, nil
}

// RebuildCounts recomputes [27]int deterministically from scratch using ONLY accepted active observations.
func (l *SupportLedger) RebuildCounts() ([27]int, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.rebuildCountsLocked()
}

func (l *SupportLedger) rebuildCountsLocked() ([27]int, error) {
	var zero [27]int
	if l.missingSupport || l.corrupt {
		return zero, ErrSupportUnreconstructible
	}
	ids := make([]string, 0, len(l.active))
	for id := range l.active {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var rebuilt [27]int
	for _, id := range ids {
		ev := l.active[id]
		if ev.A < 0 || ev.A > 2 || ev.B < 0 || ev.B > 2 || ev.Outcome < 0 || ev.Outcome > 2 {
			return zero, ErrSupportUnreconstructible
		}
		rebuilt[cellOffset(ev.A, ev.B, ev.Outcome)]++
	}
	return rebuilt, nil
}

// VerifyEquivalence checks that the ledger is reconstructible, uncorrupted, and matches incremental counts.
func (l *SupportLedger) VerifyEquivalence() error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.verifyEquivalenceLocked()
}

func (l *SupportLedger) verifyEquivalenceLocked() error {
	if l.missingSupport || l.corrupt {
		return ErrSupportUnreconstructible
	}
	rebuilt, err := l.rebuildCountsLocked()
	if err != nil {
		return err
	}
	if rebuilt != l.incrementalCounts ||
		uint64(len(l.active)) != l.counters.ActiveObserved ||
		uint64(len(l.retained)) != l.counters.AcceptedObserved {
		return ErrSupportUnreconstructible
	}
	return nil
}

// VerifyAgainstSnapshot proves that reconstructed active observed counts exactly match snap across all 9 cells.
func (l *SupportLedger) VerifyAgainstSnapshot(snap *bank.Reader) error {
	if snap == nil {
		return ErrSupportSnapshotMismatch
	}
	l.mu.RLock()
	defer l.mu.RUnlock()

	if err := l.verifyEquivalenceLocked(); err != nil {
		return err
	}
	if l.counters.ContestedInputs > 0 {
		return ErrSupportUnreconstructible
	}
	rebuilt, err := l.rebuildCountsLocked()
	if err != nil {
		return err
	}
	for a := 0; a < 3; a++ {
		for b := 0; b < 3; b++ {
			q, err := snap.Query(a, b)
			if err != nil {
				return err
			}
			for k := 0; k < 3; k++ {
				if q.Counts[k] != rebuilt[cellOffset(a, b, k)] {
					return fmt.Errorf("%w: cell (%d,%d,%d) snapshot=%d rebuilt=%d",
						ErrSupportSnapshotMismatch, a, b, k, q.Counts[k], rebuilt[cellOffset(a, b, k)])
				}
			}
		}
	}
	return nil
}

// Reconstructible reports whether support can be cleanly reconstructed without missing/corrupt state.
func (l *SupportLedger) Reconstructible() bool {
	return l.VerifyEquivalence() == nil
}

// Counters returns a point-in-time snapshot of ledger intake and audit counters.
func (l *SupportLedger) Counters() LedgerCounters {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.counters
}

// Revisions returns a defensive copy of tracked revision metadata (separate from observation counts).
func (l *SupportLedger) Revisions() map[string]RevisionMeta {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return maps.Clone(l.revisions)
}

// MarkMissingSupport simulates lost/incomplete observation backing so verification fails closed,
// atomically fencing bound watchers and synchronously notifying listeners.
func (l *SupportLedger) MarkMissingSupport() {
	l.mu.Lock()
	l.missingSupport = true
	newSeq := l.seq.Add(1)
	listeners := l.snapshotListenersLocked()
	l.mu.Unlock()
	notifyLedgerListeners(listeners, newSeq)
}

// CorruptIncrementalCountForTest perturbs incremental counts in tests to verify rebuild divergence fails closed,
// atomically fencing bound watchers and synchronously notifying listeners.
func (l *SupportLedger) CorruptIncrementalCountForTest(idx, val int) {
	l.mu.Lock()
	var changed bool
	var newSeq uint64
	var listeners []func(uint64)
	if idx >= 0 && idx < 27 {
		l.incrementalCounts[idx] = val
		l.corrupt = true
		newSeq = l.seq.Add(1)
		listeners = l.snapshotListenersLocked()
		changed = true
	}
	l.mu.Unlock()
	if changed {
		notifyLedgerListeners(listeners, newSeq)
	}
}

func (l *SupportLedger) health() (reconstructible bool, contested bool, seq uint64) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.verifyEquivalenceLocked() == nil, l.counters.ContestedInputs > 0, l.seq.Load()
}

// CellSupportDecision evaluates cell (x, y) from reconstructed active observations via Fari policy.
// Abstains fail-closed ("unavailable") whenever support is missing, corrupt, or has contested inputs.
func (l *SupportLedger) CellSupportDecision(x, y int) (faripolicy.SupportDecision, [3]int, error) {
	var zero [3]int
	if x < 0 || x > 2 || y < 0 || y > 2 {
		return faripolicy.SupportDecision{Abstain: true, Leader: -1, Reason: "unavailable"}, zero, errors.New("memoria/mater: context out of bounds")
	}
	l.mu.RLock()
	defer l.mu.RUnlock()

	err := l.verifyEquivalenceLocked()
	reconstructible := err == nil
	hasContested := l.counters.ContestedInputs > 0
	var cell [3]int
	if reconstructible {
		rebuilt, rerr := l.rebuildCountsLocked()
		if rerr != nil {
			reconstructible = false
		} else {
			base := (x*3 + y) * 3
			cell = [3]int{rebuilt[base], rebuilt[base+1], rebuilt[base+2]}
		}
	}
	dec, ferr := faripolicy.TryEvaluateSupport(
		reconstructible,
		hasContested,
		uint64(cell[0]),
		uint64(cell[1]),
		uint64(cell[2]),
		maxLedgerEvents,
	)
	if ferr != nil {
		return faripolicy.SupportDecision{Abstain: true, Leader: -1, Reason: "unavailable"}, zero, ferr
	}
	return dec, cell, nil
}

// SupportHandoffRecord is L01's neutral versioned synthetic support artifact emitted for downstream L02 consumption.
type SupportHandoffRecord struct {
	Schema                 string         `json:"schema"`
	Room                   string         `json:"room"`
	Pin                    string         `json:"pin"`
	PolicyRevision         string         `json:"policy_revision"`
	Authority              AuthorityScope `json:"authority"`
	ObservedGeneration     uint64         `json:"observed_generation"`
	Claims                 []ClaimRef     `json:"claims"`
	Writers                int            `json:"writers"`
	Counts                 [27]int        `json:"counts"`
	Counters               LedgerCounters `json:"counters"`
	SupportReconstructible bool           `json:"support_reconstructible"`
	RebuildVerified        bool           `json:"rebuild_verified"`
	SupportSHA256          string         `json:"support_sha256,omitempty"`
}

// ExportSupportHandoff constructs and canonical-hashes a synthetic support handoff record from verified state.
func (l *SupportLedger) ExportSupportHandoff(binding ViewBinding, pin string, writers int) (SupportHandoffRecord, error) {
	if !pinned.DefaultRoomCheck(binding.Config.Room) {
		return SupportHandoffRecord{}, fmt.Errorf("%w: invalid room %q", ErrInvalidSupportHandoff, binding.Config.Room)
	}
	if !pinned.IsValidPin(pin) {
		return SupportHandoffRecord{}, fmt.Errorf("%w: invalid pin %q", ErrInvalidSupportHandoff, pin)
	}
	if !binding.Authority.valid() {
		return SupportHandoffRecord{}, fmt.Errorf("%w: invalid authority scope", ErrInvalidSupportHandoff)
	}
	if (binding.Key.Tenant != "" && binding.Key.Tenant != binding.Authority.Tenant) ||
		(binding.Config.Tenant != "" && binding.Config.Tenant != binding.Authority.Tenant) {
		return SupportHandoffRecord{}, fmt.Errorf("%w: tenant mismatch across binding", ErrInvalidSupportHandoff)
	}
	l.mu.RLock()
	defer l.mu.RUnlock()

	err := l.verifyEquivalenceLocked()
	rebuilt, rerr := l.rebuildCountsLocked()
	reconstructible := err == nil && rerr == nil && l.counters.ContestedInputs == 0
	rebuildVerified := err == nil && rerr == nil

	claims := slices.Clone(binding.Claims)
	slices.SortFunc(claims, func(a, b ClaimRef) int {
		return strings.Compare(a.ClaimID, b.ClaimID)
	})

	rec := SupportHandoffRecord{
		Schema:                 SupportHandoffSchema,
		Room:                   binding.Config.Room,
		Pin:                    pin,
		PolicyRevision:         binding.PolicyRevision,
		Authority:              binding.Authority,
		ObservedGeneration:     binding.ExpectedGeneration,
		Claims:                 claims,
		Writers:                writers,
		Counts:                 rebuilt,
		Counters:               l.counters,
		SupportReconstructible: reconstructible,
		RebuildVerified:        rebuildVerified,
	}
	digest, err := rec.CanonicalSHA256()
	if err != nil {
		return SupportHandoffRecord{}, err
	}
	rec.SupportSHA256 = digest
	return rec, nil
}

// CanonicalSHA256 hashes the SupportHandoffRecord excluding SupportSHA256 itself.
func (r SupportHandoffRecord) CanonicalSHA256() (string, error) {
	if r.Schema != SupportHandoffSchema {
		return "", fmt.Errorf("%w: unsupported schema %q", ErrInvalidSupportHandoff, r.Schema)
	}
	unsigned := r
	unsigned.SupportSHA256 = ""
	raw, err := json.Marshal(unsigned)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
