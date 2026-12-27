package mater

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"

	materrt "github.com/WillBeebe/mater"
	"github.com/WillBeebe/mater/projection"
	"github.com/WillBeebe/memoria/bank"
	"github.com/WillBeebe/memoria/mater/internal/faripolicy"
	"github.com/WillBeebe/memoria/pinned"
)

var (
	// ErrViewExists indicates an active view is already registered under the same ViewKey.
	ErrViewExists = errors.New("memoria/mater: view key already registered")
	// ErrViewNotFound indicates the requested ViewKey is not registered.
	ErrViewNotFound = errors.New("memoria/mater: view not registered")
	// ErrViewClosed indicates the view was permanently closed or detached.
	ErrViewClosed = errors.New("memoria/mater: view closed")
	// ErrViewRevoked indicates the view is revoked at or above the requested generation.
	ErrViewRevoked = errors.New("memoria/mater: view revoked")
	// ErrGenerationRollback indicates an attempted rollback below active or revoked generation.
	ErrGenerationRollback = errors.New("memoria/mater: generation rollback rejected")
	// ErrPolicyMismatch indicates reader policy revision does not match the bound view policy.
	ErrPolicyMismatch = errors.New("memoria/mater: reader policy mismatch")
	// ErrAuthorityMismatch indicates authorization scope does not match the bound view scope.
	ErrAuthorityMismatch = errors.New("memoria/mater: authority scope mismatch")
	// ErrClaimRevisionMismatch indicates required source claim revisions are missing or stale.
	ErrClaimRevisionMismatch = errors.New("memoria/mater: source claim revision mismatch")
	// ErrInputsUnverified indicates required inputs have not all been verified before replacement approval.
	ErrInputsUnverified = errors.New("memoria/mater: replacement inputs not verified")
	// ErrInvalidPin indicates an invalid, corrupt, missing, oversized, or untrusted snapshot pin.
	ErrInvalidPin = errors.New("memoria/mater: snapshot pin verification failed")
	// ErrStaleApproval indicates view or ledger state changed while approval verification was in flight.
	ErrStaleApproval = errors.New("memoria/mater: approval superseded by concurrent state change")
)

// ViewKey uniquely identifies a managed projection view on an InvalidationHub.
type ViewKey struct {
	Tenant string `json:"tenant"`
	Room   string `json:"room"`
	ViewID string `json:"view_id"`
}

// AuthorityScope binds a view to an explicit authorization scope.
type AuthorityScope struct {
	Tenant    string `json:"tenant"`
	Subject   string `json:"subject"`
	Principal string `json:"principal"`
	Purpose   string `json:"purpose"`
}

func isTrimmedNonEmpty(s string) bool {
	return s != "" && strings.TrimSpace(s) == s
}

func (a AuthorityScope) valid() bool {
	return isTrimmedNonEmpty(a.Tenant) &&
		isTrimmedNonEmpty(a.Subject) &&
		isTrimmedNonEmpty(a.Principal) &&
		isTrimmedNonEmpty(a.Purpose)
}

// ClaimRef names a bound upstream source claim revision (and optional content digest).
type ClaimRef struct {
	ClaimID  string `json:"claim_id"`
	Revision uint64 `json:"revision"`
	Digest   string `json:"digest,omitempty"`
	Required bool   `json:"required"`
}

// ViewBinding declares the immutable room, policy, authorization scope, initial generation,
// source claim revisions, transitive dependency IDs, and optional support ledger for a view.
type ViewBinding struct {
	Key            ViewKey
	Config         Config
	PolicyRevision string
	Authority      AuthorityScope
	// ExpectedGeneration sets the initial positive view generation (>= 1).
	ExpectedGeneration uint64
	Claims             []ClaimRef
	// Dependencies lists additional upstream/intermediate claim IDs for reverse invalidation mapping.
	Dependencies []string
	// Ledger optionally binds a SupportLedger to enforce accepted-set snapshot equality on both
	// admission and load, and to fail closed on unreconstructible, contested, or mutated support.
	// Leave nil for standalone pinned-snapshot views without an attached ledger.
	Ledger *SupportLedger

	// BeforeRead and AfterRead are deterministic optional hooks for barrier/race verification (zero sleep).
	BeforeRead func(ctx context.Context, pin string) error
	AfterRead  func(ctx context.Context, pin string) error
	OnGuard    func(materrt.Guard)
	OnPublish  func(materrt.Guard, Forecast)
}

// ReplacementApproval supplies all verified inputs required to admit an initial or replacement pin.
type ReplacementApproval struct {
	Pin                    string
	Generation             uint64
	PolicyRevision         string
	Authority              AuthorityScope
	ClaimRevisions         map[string]uint64
	RequiredInputsVerified bool
}

// ManagedView wraps a FencedView-backed Watcher registered in Registry.
type ManagedView struct {
	key        ViewKey
	watcher    *Watcher
	binding    ViewBinding
	beforeRead func(ctx context.Context, pin string) error
	afterRead  func(ctx context.Context, pin string) error
	onGuard    func(materrt.Guard)
	onPublish  func(materrt.Guard, Forecast)

	mu                sync.RWMutex
	stateSeq          uint64
	closed            bool
	revoked           bool
	revokedGen        uint64
	currentGen        uint64
	hasApproval       bool
	approvedGen       uint64
	approvedPin       string
	approvedPolicy    string
	approvedAuthority AuthorityScope
	approvedClaims    map[string]uint64
	approvedLedgerSeq uint64
	minClaimRevs      map[string]uint64
	inputsVerified    bool
	approvedHubEpoch  uint64
	lastInvalidations []InvalidationNotice
}

// Watcher returns the underlying FencedView-backed Watcher.
func (mv *ManagedView) Watcher() *Watcher { return mv.watcher }

// Run runs the view's Mater Projection lifecycle loop.
func (mv *ManagedView) Run(ctx context.Context) error { return mv.watcher.Run(ctx) }

// Drain gracefully drains the underlying projection loop.
func (mv *ManagedView) Drain(ctx context.Context) error { return mv.watcher.Drain(ctx) }

// Current returns the latest published Forecast or false when unavailable/revoked/closed.
func (mv *ManagedView) Current() (Forecast, bool) { return mv.watcher.Current() }

// Published returns the publication notification channel.
func (mv *ManagedView) Published() <-chan struct{} { return mv.watcher.Published() }

// Revoked reports whether the view is currently marked revoked.
func (mv *ManagedView) Revoked() bool {
	mv.mu.RLock()
	defer mv.mu.RUnlock()
	return mv.revoked
}

// RevokedGeneration returns the highest generation at which this view was revoked.
func (mv *ManagedView) RevokedGeneration() uint64 {
	mv.mu.RLock()
	defer mv.mu.RUnlock()
	return mv.revokedGen
}

// Generation returns the currently admitted generation of the view.
func (mv *ManagedView) Generation() uint64 {
	mv.mu.RLock()
	defer mv.mu.RUnlock()
	return mv.currentGen
}

// LastInvalidations returns a defensive copy of notices that most recently revoked this view.
func (mv *ManagedView) LastInvalidations() []InvalidationNotice {
	mv.mu.RLock()
	defer mv.mu.RUnlock()
	return slices.Clone(mv.lastInvalidations)
}

func (mv *ManagedView) gateCheck(pin string, epochBefore uint64) (reconstructible bool, contested bool, allow bool) {
	mv.mu.RLock()
	closed := mv.closed
	revoked := mv.revoked
	revokedGen := mv.revokedGen
	curGen := mv.currentGen
	hasApproval := mv.hasApproval
	approvedGen := mv.approvedGen
	approvedPin := mv.approvedPin
	approvedEpoch := mv.approvedHubEpoch
	approvedLedgerSeq := mv.approvedLedgerSeq
	policyMatch := hasApproval && mv.approvedPolicy != "" && mv.approvedPolicy == mv.binding.PolicyRevision
	authMatch := hasApproval && mv.approvedAuthority.valid() && mv.approvedAuthority == mv.binding.Authority && mv.approvedAuthority.Tenant == mv.binding.Key.Tenant
	claimsOK := hasApproval && verifyClaimRevisions(mv.binding.Claims, mv.minClaimRevs, mv.approvedClaims)
	inputsVerified := hasApproval && mv.inputsVerified
	ledger := mv.binding.Ledger
	mv.mu.RUnlock()

	recon := true
	hasContested := false
	ledgerMatches := true
	if ledger != nil {
		var curSeq uint64
		recon, hasContested, curSeq = ledger.health()
		ledgerMatches = hasApproval && curSeq == approvedLedgerSeq
	}

	subPtr := mv.watcher.subPtr.Load()
	attached := subPtr != nil && !subPtr.Detached()
	liveEpoch := mv.watcher.currentEpoch()
	epochMatches := !closed && hasApproval && attached && liveEpoch == epochBefore && epochBefore == approvedEpoch

	dec, err := faripolicy.TryCanPublishView(faripolicy.ViewPolicyInput{
		Attached:               attached,
		Closed:                 closed,
		Revoked:                revoked,
		RevokedGen:             revokedGen,
		CurrentGen:             curGen,
		CandidateGen:           approvedGen,
		EpochMatches:           epochMatches,
		PinValid:               hasApproval && pinned.IsValidPin(pin) && approvedPin != "" && pin == approvedPin,
		PolicyMatch:            policyMatch,
		AuthorityMatch:         authMatch,
		RequiredClaimsOk:       claimsOK,
		RequiredInputsVerified: inputsVerified,
		SupportReconstructible: recon && ledgerMatches,
		HasContestedInputs:     hasContested,
	})
	if err != nil || !dec.Allowed {
		return recon, hasContested, false
	}
	return recon, hasContested, true
}

type keyFloor struct {
	revokedGen     uint64
	maxGen         uint64
	maxApprovedGen uint64
	minClaimRevs   map[string]uint64
	dependencies   map[string]struct{}
}

func cloneKeyFloor(kf *keyFloor) *keyFloor {
	if kf == nil {
		return &keyFloor{
			minClaimRevs: make(map[string]uint64),
			dependencies: make(map[string]struct{}),
		}
	}
	return &keyFloor{
		revokedGen:     kf.revokedGen,
		maxGen:         kf.maxGen,
		maxApprovedGen: kf.maxApprovedGen,
		minClaimRevs:   maps.Clone(kf.minClaimRevs),
		dependencies:   maps.Clone(kf.dependencies),
	}
}

type claimKey struct {
	tenant  string
	claimID string
}

// Registry coordinates FencedView watchers on a shared projection.InvalidationHub[ViewKey],
// maintaining tenant-scoped reverse claim-to-view mappings, synchronous invalidation admission,
// monotonic per-key revocation/generation/claim-revision floors, and clean shutdown detachment.
//
// Lock ordering: r.mu -> mv.mu -> {hub.mu, view.mu, ledger.mu}.
// Never hold r.mu or mv.mu across disk I/O, watcher Signal, or user hooks.
type Registry struct {
	hub *projection.InvalidationHub[ViewKey]

	mu            sync.Mutex
	views         map[ViewKey]*ManagedView
	keyFloors     map[ViewKey]*keyFloor
	reverseClaims map[claimKey]map[ViewKey]struct{}
	viewClaims    map[ViewKey][]string

	// Unexported deterministic test seams (nil in production).
	onApproveAfterVerify func(key ViewKey, candidate ReplacementApproval)
	onReplaceMidSwap     func(key ViewKey)
}

// NewRegistry creates a Registry backed by a shared projection.InvalidationHub[ViewKey].
func NewRegistry() *Registry {
	return &Registry{
		hub:           projection.NewInvalidationHub[ViewKey](),
		views:         make(map[ViewKey]*ManagedView),
		keyFloors:     make(map[ViewKey]*keyFloor),
		reverseClaims: make(map[claimKey]map[ViewKey]struct{}),
		viewClaims:    make(map[ViewKey][]string),
	}
}

func validateViewBinding(spec ViewBinding) error {
	if !isTrimmedNonEmpty(spec.Key.Room) || !isTrimmedNonEmpty(spec.Key.ViewID) {
		return errors.New("memoria/mater: ViewKey requires trimmed non-empty room and view_id")
	}
	if spec.Key.Tenant != "" && !isTrimmedNonEmpty(spec.Key.Tenant) {
		return errors.New("memoria/mater: ViewKey.Tenant must not have surrounding whitespace")
	}
	if spec.Config.Tenant != "" && !isTrimmedNonEmpty(spec.Config.Tenant) {
		return errors.New("memoria/mater: Config.Tenant must not have surrounding whitespace")
	}
	if spec.Config.Room != spec.Key.Room {
		return fmt.Errorf("memoria/mater: ViewKey.Room %q != Config.Room %q", spec.Key.Room, spec.Config.Room)
	}
	if !pinned.DefaultRoomCheck(spec.Config.Room) {
		return fmt.Errorf("memoria/mater: invalid room %q", spec.Config.Room)
	}
	if !isTrimmedNonEmpty(spec.PolicyRevision) {
		return errors.New("memoria/mater: PolicyRevision is required")
	}
	if !spec.Authority.valid() {
		return errors.New("memoria/mater: valid AuthorityScope is required")
	}
	if spec.ExpectedGeneration == 0 {
		return errors.New("memoria/mater: ExpectedGeneration must be >= 1")
	}
	if len(spec.Claims) == 0 {
		return errors.New("memoria/mater: at least one bound ClaimRef is required")
	}
	seen := make(map[string]struct{}, len(spec.Claims))
	for _, c := range spec.Claims {
		if !isTrimmedNonEmpty(c.ClaimID) || c.Revision == 0 {
			return fmt.Errorf("memoria/mater: invalid ClaimRef %+v", c)
		}
		if _, dup := seen[c.ClaimID]; dup {
			return fmt.Errorf("memoria/mater: duplicate ClaimRef %q", c.ClaimID)
		}
		seen[c.ClaimID] = struct{}{}
	}
	return nil
}

func normalizeViewBinding(spec ViewBinding) (ViewBinding, error) {
	if err := validateViewBinding(spec); err != nil {
		return ViewBinding{}, err
	}
	if spec.Key.Tenant == "" {
		if spec.Config.Tenant != "" {
			spec.Key.Tenant = spec.Config.Tenant
		} else {
			spec.Key.Tenant = spec.Authority.Tenant
		}
	}
	if spec.Config.Tenant == "" {
		spec.Config.Tenant = spec.Key.Tenant
	}
	if spec.Key.Tenant != spec.Config.Tenant || spec.Key.Tenant != spec.Authority.Tenant {
		return ViewBinding{}, fmt.Errorf("%w: tenant mismatch (key=%q config=%q authority=%q)",
			ErrAuthorityMismatch, spec.Key.Tenant, spec.Config.Tenant, spec.Authority.Tenant)
	}
	return spec, nil
}

func admitRevocationMax(cur, trigger uint64) uint64 {
	next, err := faripolicy.TryAdmitRevocation(cur, trigger)
	if err != nil {
		return max(cur, trigger)
	}
	return next
}

func (r *Registry) mergeKeyFloorLocked(key ViewKey, revokedGen, gen, approvedGen uint64, claims map[string]uint64, deps []string) *keyFloor {
	kf, ok := r.keyFloors[key]
	if !ok {
		kf = cloneKeyFloor(nil)
		r.keyFloors[key] = kf
	}
	kf.revokedGen = admitRevocationMax(kf.revokedGen, revokedGen)
	if gen > kf.maxGen {
		kf.maxGen = gen
	}
	if approvedGen > kf.maxApprovedGen {
		kf.maxApprovedGen = approvedGen
	}
	if kf.maxApprovedGen > kf.maxGen {
		kf.maxGen = kf.maxApprovedGen
	}
	if kf.revokedGen > kf.maxGen {
		kf.maxGen = kf.revokedGen
	}
	for cid, rev := range claims {
		if rev > kf.minClaimRevs[cid] {
			kf.minClaimRevs[cid] = rev
		}
	}
	for _, d := range deps {
		if d = strings.TrimSpace(d); d != "" {
			kf.dependencies[d] = struct{}{}
		}
	}
	return kf
}

func validateGenerationAgainstFloor(expectedGen uint64, kf *keyFloor) error {
	if kf == nil {
		return nil
	}
	if kf.revokedGen > 0 && expectedGen <= kf.revokedGen {
		return fmt.Errorf("%w: generation %d <= revoked floor %d", ErrGenerationRollback, expectedGen, kf.revokedGen)
	}
	if kf.maxGen > 0 && expectedGen < kf.maxGen {
		return fmt.Errorf("%w: generation %d < high-water generation %d", ErrGenerationRollback, expectedGen, kf.maxGen)
	}
	return nil
}

func (r *Registry) buildManagedViewLocked(spec ViewBinding, kf *keyFloor) (*ManagedView, []string, error) {
	claimsCopy := slices.Clone(spec.Claims)
	minClaims := make(map[string]uint64, len(claimsCopy))
	var claimIDs []string
	addClaimID := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(claimIDs, id) {
			claimIDs = append(claimIDs, id)
		}
	}
	var revokedGen uint64
	if kf != nil {
		revokedGen = kf.revokedGen
		for cid, rev := range kf.minClaimRevs {
			minClaims[cid] = rev
			addClaimID(cid)
		}
	}
	for _, c := range claimsCopy {
		if c.Revision > minClaims[c.ClaimID] {
			minClaims[c.ClaimID] = c.Revision
		}
		addClaimID(c.ClaimID)
	}
	for _, d := range spec.Dependencies {
		addClaimID(d)
	}
	slices.Sort(claimIDs)

	mv := &ManagedView{
		key: spec.Key,
		binding: ViewBinding{
			Key:                spec.Key,
			Config:             spec.Config,
			PolicyRevision:     spec.PolicyRevision,
			Authority:          spec.Authority,
			ExpectedGeneration: spec.ExpectedGeneration,
			Claims:             claimsCopy,
			Dependencies:       slices.Clone(spec.Dependencies),
			Ledger:             spec.Ledger,
		},
		beforeRead:   spec.BeforeRead,
		afterRead:    spec.AfterRead,
		onGuard:      spec.OnGuard,
		onPublish:    spec.OnPublish,
		revokedGen:   revokedGen,
		currentGen:   spec.ExpectedGeneration,
		minClaimRevs: minClaims,
	}

	hooks := watcherHooks{
		hub: r.hub,
		key: spec.Key,
		beforeRead: func(ctx context.Context, pin string) error {
			if mv.beforeRead != nil {
				return mv.beforeRead(ctx, pin)
			}
			return nil
		},
		afterRead: func(ctx context.Context, pin string) error {
			if mv.afterRead != nil {
				return mv.afterRead(ctx, pin)
			}
			return nil
		},
		gateCheck: mv.gateCheck,
		verifyReader: func(reader *bank.Reader) bool {
			if mv.binding.Ledger != nil {
				return mv.binding.Ledger.VerifyAgainstSnapshot(reader) == nil
			}
			return true
		},
		onGuard:   spec.OnGuard,
		onPublish: spec.OnPublish,
	}
	var unregLedger func()
	if spec.Ledger != nil {
		keyCopy := spec.Key
		unregLedger = spec.Ledger.addListener(func(changedSeq uint64) {
			r.invalidateForLedger(keyCopy, mv, changedSeq)
		})
		hooks.extraEpoch = spec.Ledger.currentSeq
		hooks.extraDetach = unregLedger
	}
	w, err := newWatcherWithHooks(spec.Config, reduceForecast, hooks)
	if err != nil {
		if unregLedger != nil {
			unregLedger()
		}
		return nil, nil, err
	}
	mv.watcher = w
	return mv, claimIDs, nil
}

func (r *Registry) installViewLocked(key ViewKey, mv *ManagedView, claimIDs []string) {
	r.views[key] = mv
	r.viewClaims[key] = claimIDs
	for _, cid := range claimIDs {
		ck := claimKey{tenant: key.Tenant, claimID: cid}
		set, ok := r.reverseClaims[ck]
		if !ok {
			set = make(map[ViewKey]struct{})
			r.reverseClaims[ck] = set
		}
		set[key] = struct{}{}
	}
}

// Register binds a new view to room, policy, authority, and claim revisions,
// attaching it to the registry hub BEFORE any approval can occur and preserving
// any prior per-key revocation, generation, and claim-revision high-water marks.
func (r *Registry) Register(spec ViewBinding) (*ManagedView, error) {
	spec, err := normalizeViewBinding(spec)
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.views[spec.Key]; exists {
		return nil, fmt.Errorf("%w: %+v", ErrViewExists, spec.Key)
	}
	kf := r.keyFloors[spec.Key]
	if err := validateGenerationAgainstFloor(spec.ExpectedGeneration, kf); err != nil {
		return nil, err
	}
	mv, claimIDs, err := r.buildManagedViewLocked(spec, kf)
	if err != nil {
		return nil, err
	}
	r.installViewLocked(spec.Key, mv, claimIDs)
	r.mergeKeyFloorLocked(spec.Key, mv.revokedGen, mv.currentGen, mv.approvedGen, mv.minClaimRevs, mv.binding.Dependencies)
	return mv, nil
}

// Replace atomically swaps any existing view at spec.Key with a newly attached view
// under r.mu so there is no reverse-index or subscription gap, closing the prior view
// and preserving per-key revocation, generation, and claim-revision high-water marks.
func (r *Registry) Replace(spec ViewBinding) (*ManagedView, error) {
	spec, err := normalizeViewBinding(spec)
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	effectiveFloor := cloneKeyFloor(r.keyFloors[spec.Key])
	prev, hasPrev := r.views[spec.Key]
	if hasPrev {
		prev.mu.RLock()
		effectiveFloor.revokedGen = admitRevocationMax(effectiveFloor.revokedGen, prev.revokedGen)
		if prev.currentGen > effectiveFloor.maxGen {
			effectiveFloor.maxGen = prev.currentGen
		}
		if effectiveFloor.revokedGen > effectiveFloor.maxGen {
			effectiveFloor.maxGen = effectiveFloor.revokedGen
		}
		for cid, rev := range prev.minClaimRevs {
			if rev > effectiveFloor.minClaimRevs[cid] {
				effectiveFloor.minClaimRevs[cid] = rev
			}
		}
		prev.mu.RUnlock()
	}
	if err := validateGenerationAgainstFloor(spec.ExpectedGeneration, effectiveFloor); err != nil {
		return nil, err
	}

	newMV, claimIDs, err := r.buildManagedViewLocked(spec, effectiveFloor)
	if err != nil {
		return nil, err
	}
	if r.onReplaceMidSwap != nil {
		r.onReplaceMidSwap(spec.Key)
	}

	if hasPrev {
		prev.mu.Lock()
		prev.closed = true
		prev.stateSeq++
		prev.mu.Unlock()
		r.removeReverseLocked(spec.Key)
	}
	r.installViewLocked(spec.Key, newMV, claimIDs)
	r.mergeKeyFloorLocked(spec.Key, newMV.revokedGen, newMV.currentGen, newMV.approvedGen, newMV.minClaimRevs, newMV.binding.Dependencies)
	if hasPrev {
		// view.mu and hub.mu are strictly leaf locks; Close detaches prev atomically under r.mu.
		_ = prev.watcher.Close()
	}
	return newMV, nil
}

func (r *Registry) removeReverseLocked(key ViewKey) {
	for _, cid := range r.viewClaims[key] {
		ck := claimKey{tenant: key.Tenant, claimID: cid}
		if set, ok := r.reverseClaims[ck]; ok {
			delete(set, key)
			if len(set) == 0 {
				delete(r.reverseClaims, ck)
			}
		}
	}
	delete(r.viewClaims, key)
}

func (r *Registry) revokeViewLocked(key ViewKey, mv *ManagedView, minRevokedGen uint64, notices []InvalidationNotice) {
	mv.stateSeq++
	mv.revoked = true
	nextRevGen := admitRevocationMax(mv.revokedGen, minRevokedGen)
	nextRevGen = admitRevocationMax(nextRevGen, mv.approvedGen)
	mv.revokedGen = nextRevGen

	baseApproved := mv.approvedClaims
	mv.hasApproval = false
	mv.approvedPin = ""
	mv.approvedPolicy = ""
	mv.approvedAuthority = AuthorityScope{}
	mv.approvedClaims = nil
	mv.approvedLedgerSeq = 0
	mv.inputsVerified = false
	if len(notices) > 0 {
		mv.lastInvalidations = slices.Clone(notices)
		if mv.minClaimRevs == nil {
			mv.minClaimRevs = make(map[string]uint64)
		}
		applyNoticesToClaimFloors(mv.minClaimRevs, baseApproved, notices)
	} else {
		mv.lastInvalidations = nil
	}
	r.mergeKeyFloorLocked(key, mv.revokedGen, mv.currentGen, mv.approvedGen, mv.minClaimRevs, nil)
}

func (r *Registry) revokeIfStillCurrent(key ViewKey, mv *ManagedView, expectedSeq, expectedSubEpoch uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.views[key] != mv {
		return
	}
	mv.mu.Lock()
	subNow := mv.watcher.subPtr.Load()
	if mv.closed || subNow == nil || subNow.Detached() || mv.stateSeq != expectedSeq || subNow.Epoch() != expectedSubEpoch || !mv.hasApproval {
		mv.mu.Unlock()
		return
	}
	r.revokeViewLocked(key, mv, mv.approvedGen, nil)
	mv.mu.Unlock()
	r.hub.Invalidate(func(k ViewKey) bool { return k == key })
}

func (r *Registry) invalidateForLedger(key ViewKey, mv *ManagedView, changedSeq uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.views[key] != mv {
		return
	}
	mv.mu.Lock()
	if mv.closed || !mv.hasApproval || mv.approvedLedgerSeq >= changedSeq {
		mv.mu.Unlock()
		return
	}
	r.revokeViewLocked(key, mv, mv.approvedGen, nil)
	mv.mu.Unlock()
	r.hub.Invalidate(func(k ViewKey) bool { return k == key })
}

func claimsSatisfyLocked(mv *ManagedView, kf *keyFloor, claims map[string]uint64) bool {
	if !verifyClaimRevisions(mv.binding.Claims, mv.minClaimRevs, claims) {
		return false
	}
	if kf != nil && !verifyClaimRevisions(nil, kf.minClaimRevs, claims) {
		return false
	}
	return true
}

func canApproveLocked(mv *ManagedView, kf *keyFloor, candidate ReplacementApproval, claims map[string]uint64, sub *projection.Subscription) (faripolicy.ViewPolicyDecision, error) {
	revokedGen := mv.revokedGen
	curGen := mv.currentGen
	if kf != nil {
		revokedGen = admitRevocationMax(revokedGen, kf.revokedGen)
		if kf.maxGen > curGen {
			curGen = kf.maxGen
		}
	}
	return faripolicy.TryCanApproveView(faripolicy.ViewPolicyInput{
		Attached:               sub != nil && !sub.Detached(),
		Closed:                 mv.closed,
		Revoked:                mv.revoked,
		RevokedGen:             revokedGen,
		CurrentGen:             curGen,
		CandidateGen:           candidate.Generation,
		EpochMatches:           true,
		PinValid:               pinned.IsValidPin(candidate.Pin),
		PolicyMatch:            candidate.PolicyRevision == mv.binding.PolicyRevision,
		AuthorityMatch:         candidate.Authority == mv.binding.Authority && candidate.Authority.Tenant == mv.binding.Key.Tenant,
		RequiredClaimsOk:       claimsSatisfyLocked(mv, kf, claims),
		RequiredInputsVerified: candidate.RequiredInputsVerified,
		SupportReconstructible: true,
		HasContestedInputs:     false,
	})
}

// Approve validates policy, authority, claim revisions, monotonic generation (rejecting rollbacks
// and revoked generations), support ledger integrity, and the pinned snapshot via pinned.Read + bank.Open
// BEFORE admitting a pin to the underlying FencedView.
//
// When a relevant authorized replacement fails pin or snapshot-support verification while an earlier
// approval is still live (same view identity, stateSeq, and hub epoch), Approve synchronously revokes
// the prior approval so a missing, untrusted, corrupt, or oversized pin never retains a previous leader.
//
// All floors, the combined invalidation epoch, ledger sequence, and a per-view version token are rechecked
// under r.mu + mv.mu after unlocked verification I/O, and watcher approval is staged via ApproveSilent
// before releasing locks so concurrent invalidations, replacements, or higher-generation approvals
// cannot be overwritten.
func (r *Registry) Approve(key ViewKey, candidate ReplacementApproval) error {
	claims := maps.Clone(candidate.ClaimRevisions)

	r.mu.Lock()
	mv, ok := r.views[key]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("%w: %+v", ErrViewNotFound, key)
	}
	afterVerifyHook := r.onApproveAfterVerify
	mv.mu.Lock()
	subPtr := mv.watcher.subPtr.Load()
	startSeq := mv.stateSeq
	startSubEpoch := subPtr.Epoch()
	startEpoch := mv.watcher.currentEpoch()
	kf := r.keyFloors[key]
	dec, ferr := canApproveLocked(mv, kf, candidate, claims, subPtr)
	if ferr != nil || !dec.Allowed {
		if ferr == nil && dec.Code == "invalid_pin" && mv.hasApproval && candidate.RequiredInputsVerified && claimsSatisfyLocked(mv, kf, claims) {
			r.revokeViewLocked(key, mv, mv.approvedGen, nil)
			mv.mu.Unlock()
			r.hub.Invalidate(func(k ViewKey) bool { return k == key })
			r.mu.Unlock()
			return ErrInvalidPin
		}
		mv.mu.Unlock()
		r.mu.Unlock()
		return approvalError(dec.Code, ferr)
	}
	cfg := mv.binding.Config
	ledger := mv.binding.Ledger
	var startLedgerSeq uint64
	if ledger != nil {
		recon, contested, seq := ledger.health()
		if !recon || contested {
			if mv.hasApproval {
				r.revokeViewLocked(key, mv, mv.approvedGen, nil)
				mv.mu.Unlock()
				r.hub.Invalidate(func(k ViewKey) bool { return k == key })
				r.mu.Unlock()
				return ErrSupportUnreconstructible
			}
			mv.mu.Unlock()
			r.mu.Unlock()
			return ErrSupportUnreconstructible
		}
		startLedgerSeq = seq
		startEpoch = startSubEpoch + seq
	}
	mv.mu.Unlock()
	r.mu.Unlock()

	// Verify immutable pinned bytes + bank schema outside registry/view locks.
	if _, err := pinned.Read(cfg.Root, cfg.Room, candidate.Pin, pinned.Options{MaxBytes: SnapshotBound}); err != nil {
		r.revokeIfStillCurrent(key, mv, startSeq, startSubEpoch)
		return fmt.Errorf("%w: %v", ErrInvalidPin, err)
	}
	reader, err := bank.Open(cfg.Root, cfg.Room, candidate.Pin)
	if err != nil {
		r.revokeIfStillCurrent(key, mv, startSeq, startSubEpoch)
		return fmt.Errorf("%w: %v", ErrInvalidPin, err)
	}
	if ledger != nil {
		if err := ledger.VerifyEquivalence(); err != nil {
			r.revokeIfStillCurrent(key, mv, startSeq, startSubEpoch)
			return err
		}
		if ledger.Counters().ContestedInputs > 0 {
			r.revokeIfStillCurrent(key, mv, startSeq, startSubEpoch)
			return ErrSupportUnreconstructible
		}
		if err := ledger.VerifyAgainstSnapshot(reader); err != nil {
			r.revokeIfStillCurrent(key, mv, startSeq, startSubEpoch)
			return err
		}
	}
	if afterVerifyHook != nil {
		afterVerifyHook(key, candidate)
	}

	r.mu.Lock()
	if r.views[key] != mv {
		r.mu.Unlock()
		return ErrViewClosed
	}
	mv.mu.Lock()
	subNow := mv.watcher.subPtr.Load()
	if mv.closed || subNow == nil || subNow.Detached() {
		mv.mu.Unlock()
		r.mu.Unlock()
		return ErrViewClosed
	}
	decNow, ferrNow := canApproveLocked(mv, r.keyFloors[key], candidate, claims, subNow)
	if ferrNow != nil || !decNow.Allowed {
		mv.mu.Unlock()
		r.mu.Unlock()
		return approvalError(decNow.Code, ferrNow)
	}
	var curLedgerSeq uint64
	if ledger != nil {
		recon, contested, seq := ledger.health()
		if !recon || contested {
			if mv.hasApproval && mv.stateSeq == startSeq && subNow.Epoch() == startSubEpoch {
				r.revokeViewLocked(key, mv, mv.approvedGen, nil)
				mv.mu.Unlock()
				r.hub.Invalidate(func(k ViewKey) bool { return k == key })
				r.mu.Unlock()
				return ErrSupportUnreconstructible
			}
			mv.mu.Unlock()
			r.mu.Unlock()
			return ErrSupportUnreconstructible
		}
		if seq != startLedgerSeq {
			if mv.hasApproval && mv.stateSeq == startSeq && subNow.Epoch() == startSubEpoch {
				r.revokeViewLocked(key, mv, mv.approvedGen, nil)
				mv.mu.Unlock()
				r.hub.Invalidate(func(k ViewKey) bool { return k == key })
				r.mu.Unlock()
				return ErrStaleApproval
			}
			mv.mu.Unlock()
			r.mu.Unlock()
			return ErrStaleApproval
		}
		curLedgerSeq = seq
	}
	if mv.stateSeq != startSeq || subNow.Epoch() != startSubEpoch || mv.watcher.currentEpoch() != startEpoch {
		mv.mu.Unlock()
		r.mu.Unlock()
		return ErrStaleApproval
	}

	// Stage pin and approvalEpoch under r.mu + mv.mu (view.mu is strictly a leaf lock),
	// then re-check ledger seq before mutating mv fields so a concurrent ledger mutation
	// between ledger.health and ApproveSilent cannot leave a stale epoch bound.
	mv.watcher.view.ApproveSilent(candidate.Pin)
	if ledger != nil {
		reconAfter, contestedAfter, seqAfter := ledger.health()
		if !reconAfter || contestedAfter || seqAfter != curLedgerSeq || subNow.Detached() || subNow.Epoch() != startSubEpoch {
			if mv.hasApproval {
				r.revokeViewLocked(key, mv, mv.approvedGen, nil)
			} else {
				mv.watcher.view.Revoke()
				mv.stateSeq++
				mv.revoked = true
			}
			mv.mu.Unlock()
			r.hub.Invalidate(func(k ViewKey) bool { return k == key })
			r.mu.Unlock()
			if !reconAfter || contestedAfter {
				return ErrSupportUnreconstructible
			}
			return ErrStaleApproval
		}
	}

	mv.stateSeq++
	mv.revoked = false
	mv.currentGen = candidate.Generation
	mv.hasApproval = true
	mv.approvedGen = candidate.Generation
	mv.approvedPin = candidate.Pin
	mv.approvedPolicy = candidate.PolicyRevision
	mv.approvedAuthority = candidate.Authority
	mv.inputsVerified = candidate.RequiredInputsVerified
	mv.approvedHubEpoch = startEpoch
	mv.approvedClaims = claims
	mv.approvedLedgerSeq = curLedgerSeq
	mv.lastInvalidations = nil
	for cid, curMin := range mv.minClaimRevs {
		if rev, ok := claims[cid]; ok && rev > curMin {
			mv.minClaimRevs[cid] = rev
		}
	}
	r.mergeKeyFloorLocked(key, mv.revokedGen, mv.currentGen, mv.approvedGen, mv.minClaimRevs, nil)
	mv.mu.Unlock()
	r.mu.Unlock()

	mv.watcher.Signal()
	return nil
}

func verifyClaimRevisions(required []ClaimRef, minRevs map[string]uint64, supplied map[string]uint64) bool {
	for _, ref := range required {
		if !ref.Required {
			continue
		}
		minRev := ref.Revision
		if r2, ok := minRevs[ref.ClaimID]; ok && r2 > minRev {
			minRev = r2
		}
		rev, ok := supplied[ref.ClaimID]
		if !ok || rev < minRev {
			return false
		}
	}
	for cid, minRev := range minRevs {
		if rev, ok := supplied[cid]; !ok || rev < minRev {
			return false
		}
	}
	return true
}

func approvalError(code string, fariErr error) error {
	if fariErr != nil {
		return fariErr
	}
	switch code {
	case "closed":
		return ErrViewClosed
	case "generation_rollback":
		return ErrGenerationRollback
	case "revoked_generation":
		return ErrViewRevoked
	case "policy_mismatch":
		return ErrPolicyMismatch
	case "authority_mismatch":
		return ErrAuthorityMismatch
	case "claim_revision_mismatch":
		return ErrClaimRevisionMismatch
	case "inputs_unverified":
		return ErrInputsUnverified
	case "invalid_pin":
		return ErrInvalidPin
	default:
		return fmt.Errorf("memoria/mater: approval denied (%s)", code)
	}
}

// AdmitEvidenceDiff maps a validated bounded neutral EvidenceDiff (MapEvidenceDiff) and synchronously
// marks all affected bound views within tenant unavailable at local admission while preserving
// unrelated views and other tenants.
func (r *Registry) AdmitEvidenceDiff(tenant string, triggerGen uint64, diff EvidenceDiff) ([]ViewKey, error) {
	if !isTrimmedNonEmpty(tenant) {
		return nil, fmt.Errorf("%w: tenant is required for evidence diff admission", ErrAuthorityMismatch)
	}
	if diff.Tenant != "" && diff.Tenant != tenant {
		return nil, fmt.Errorf("%w: diff tenant %q != %q", ErrAuthorityMismatch, diff.Tenant, tenant)
	}
	notices, err := MapEvidenceDiff(diff)
	if err != nil {
		return nil, err
	}
	return r.AdmitInvalidations(tenant, triggerGen, notices)
}

// AdmitInvalidations resolves affected views within tenant via the tenant-scoped reverse claim index
// and synchronously marks them unavailable at local admission (updating Fari revocation generation +
// hub Invalidate under r.mu). Unrelated views and distinct tenants sharing identical local claim IDs
// remain readable and uninterrupted.
func (r *Registry) AdmitInvalidations(tenant string, triggerGen uint64, notices []InvalidationNotice) ([]ViewKey, error) {
	if !isTrimmedNonEmpty(tenant) {
		return nil, fmt.Errorf("%w: tenant is required for invalidation admission", ErrAuthorityMismatch)
	}
	if triggerGen == 0 {
		return nil, errors.New("memoria/mater: invalidation trigger generation must be >= 1")
	}
	if len(notices) > MaxInvalidationChanges {
		return nil, fmt.Errorf("%w: %d notices exceed %d", ErrDiffTooLarge, len(notices), MaxInvalidationChanges)
	}
	for i, n := range notices {
		if n.Tenant != "" && n.Tenant != tenant {
			return nil, fmt.Errorf("%w: notice[%d] tenant %q != %q", ErrAuthorityMismatch, i, n.Tenant, tenant)
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	affectedSet := make(map[ViewKey]struct{})
	perViewNotices := make(map[ViewKey][]InvalidationNotice)

	for _, n := range notices {
		if !n.RequiresInvalidation {
			continue
		}
		n.Tenant = tenant
		candidates := noticeCandidateClaims(n)

		seenForNotice := make(map[ViewKey]struct{})
		for _, cid := range candidates {
			for key := range r.reverseClaims[claimKey{tenant: tenant, claimID: cid}] {
				if _, dup := seenForNotice[key]; dup {
					continue
				}
				seenForNotice[key] = struct{}{}
				affectedSet[key] = struct{}{}
				perViewNotices[key] = append(perViewNotices[key], n)
			}
		}
	}

	affected := make([]ViewKey, 0, len(affectedSet))
	for k := range affectedSet {
		affected = append(affected, k)
	}
	slices.SortFunc(affected, compareViewKey)

	for _, key := range affected {
		mv, ok := r.views[key]
		if !ok {
			continue
		}
		mv.mu.Lock()
		r.revokeViewLocked(key, mv, triggerGen, perViewNotices[key])
		mv.mu.Unlock()
	}

	// Also advance persisted floors for currently closed keys in the same tenant referencing
	// invalidated claims so closing and immediately reopening cannot bypass an invalidation.
	for key, kf := range r.keyFloors {
		if key.Tenant != tenant {
			continue
		}
		if _, active := r.views[key]; active {
			continue
		}
		var matched []InvalidationNotice
		for _, n := range notices {
			if !n.RequiresInvalidation {
				continue
			}
			for _, cid := range noticeCandidateClaims(n) {
				if _, hasClaim := kf.minClaimRevs[cid]; hasClaim {
					matched = append(matched, n)
					break
				}
				if _, hasDep := kf.dependencies[cid]; hasDep {
					matched = append(matched, n)
					break
				}
			}
		}
		if len(matched) > 0 {
			kf.revokedGen = admitRevocationMax(kf.revokedGen, triggerGen)
			kf.revokedGen = admitRevocationMax(kf.revokedGen, kf.maxApprovedGen)
			if kf.revokedGen > kf.maxGen {
				kf.maxGen = kf.revokedGen
			}
			applyNoticesToClaimFloors(kf.minClaimRevs, nil, matched)
		}
	}

	if len(affectedSet) > 0 {
		// Synchronously advances hub epoch and invokes FencedView.Revoke() under r.mu.
		// All r.hub subscriptions are registered with view.Revoke (leaf view.mu).
		r.hub.Invalidate(func(k ViewKey) bool {
			_, ok := affectedSet[k]
			return ok
		})
	}
	return affected, nil
}

func noticeCandidateClaims(n InvalidationNotice) []string {
	candidates := make([]string, 0, 1+len(n.RootClaimIDs)+len(n.ImmediateCauses))
	candidates = append(candidates, n.ClaimID)
	candidates = append(candidates, n.RootClaimIDs...)
	candidates = append(candidates, n.ImmediateCauses...)
	return candidates
}

func applyNoticesToClaimFloors(minClaimRevs, baseApproved map[string]uint64, notices []InvalidationNotice) {
	for _, n := range notices {
		curMin, tracked := minClaimRevs[n.ClaimID]
		if !tracked {
			continue
		}
		reqRev := n.CurrentRevision
		if n.PinnedCurrentRevision > reqRev {
			reqRev = n.PinnedCurrentRevision
		}
		if n.Expired {
			expiredRev := n.CurrentRevision
			if n.PinnedCurrentRevision > expiredRev {
				expiredRev = n.PinnedCurrentRevision
			}
			if baseRev, hasBase := baseApproved[n.ClaimID]; hasBase && baseRev > expiredRev {
				expiredRev = baseRev
			}
			if expiredRev == 0 {
				expiredRev = curMin
			}
			if expiredRev == math.MaxUint64 {
				reqRev = math.MaxUint64
			} else if expiredRev+1 > reqRev {
				reqRev = expiredRev + 1
			}
		}
		if reqRev > curMin {
			minClaimRevs[n.ClaimID] = reqRev
		}
	}
}

// AffectedViews returns a deterministic sorted copy of views registered against claimID within tenant.
func (r *Registry) AffectedViews(tenant, claimID string) []ViewKey {
	if !isTrimmedNonEmpty(tenant) || !isTrimmedNonEmpty(claimID) {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	set := r.reverseClaims[claimKey{tenant: tenant, claimID: claimID}]
	out := make([]ViewKey, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.SortFunc(out, compareViewKey)
	return out
}

// View looks up a registered view by key.
func (r *Registry) View(key ViewKey) (*ManagedView, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	mv, ok := r.views[key]
	return mv, ok
}

// AttachedCount returns the exact number of live subscriptions currently attached to the hub.
func (r *Registry) AttachedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hub.Count()
}

// CloseView permanently closes a registered view and synchronously detaches its hub subscription,
// preserving its per-key revocation, generation, and claim-revision high-water marks.
func (r *Registry) CloseView(key ViewKey) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	mv, ok := r.views[key]
	if !ok {
		return fmt.Errorf("%w: %+v", ErrViewNotFound, key)
	}
	mv.mu.Lock()
	mv.closed = true
	mv.stateSeq++
	r.mergeKeyFloorLocked(key, mv.revokedGen, mv.currentGen, mv.approvedGen, mv.minClaimRevs, mv.binding.Dependencies)
	mv.mu.Unlock()
	r.removeReverseLocked(key)
	delete(r.views, key)
	return mv.watcher.Close()
}

// Shutdown closes every remaining registered view, draining reverse maps and hub subscriptions to zero,
// while preserving per-key revocation, generation, and claim-revision high-water marks.
func (r *Registry) Shutdown() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var joined error
	for k, mv := range r.views {
		mv.mu.Lock()
		mv.closed = true
		mv.stateSeq++
		r.mergeKeyFloorLocked(k, mv.revokedGen, mv.currentGen, mv.approvedGen, mv.minClaimRevs, mv.binding.Dependencies)
		mv.mu.Unlock()
		r.removeReverseLocked(k)
		delete(r.views, k)
		joined = errors.Join(joined, mv.watcher.Close())
	}
	return joined
}

func compareViewKey(a, b ViewKey) int {
	if c := strings.Compare(a.Tenant, b.Tenant); c != 0 {
		return c
	}
	if strings.Compare(a.Room, b.Room) != 0 {
		return strings.Compare(a.Room, b.Room)
	}
	return strings.Compare(a.ViewID, b.ViewID)
}
