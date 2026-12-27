package mater

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/WillBeebe/memoria/bank"
)

func publishInternalRoom(t *testing.T, dir, room, expected, batchID string, outcome int) string {
	t.Helper()
	var evs [12]bank.Event
	for i := range evs {
		evs[i] = bank.Event{A: 1, B: 2, Outcome: outcome}
	}
	pin, err := bank.Publish(dir, room, expected, []bank.Batch{{ID: batchID, Events: evs}})
	if err != nil {
		t.Fatalf("bank.Publish: %v", err)
	}
	return pin
}

func TestGateCheckEnforcesClaimsPolicyAuthorityAndEpoch(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishInternalRoom(t, dir, "alpha", "", "w-gate-1", 2)
	lim := DefaultLimits()
	lim.Reconcile = time.Hour
	auth := AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
	key := ViewKey{Tenant: "t1", Room: "alpha", ViewID: "gate-check"}

	reg := NewRegistry()
	mv, err := reg.Register(ViewBinding{
		Key:                key,
		Config:             Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 1,
		Claims:             []ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() { _ = reg.Shutdown() }()

	if err := reg.Approve(key, ReplacementApproval{
		Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	ep := mv.watcher.subPtr.Load().Epoch()
	if _, _, ok := mv.gateCheck(pin1, ep); !ok {
		t.Fatal("expected gateCheck to allow verified approved state")
	}

	// Wrong epoch rejected.
	if _, _, ok := mv.gateCheck(pin1, ep+1); ok {
		t.Fatal("expected gateCheck to reject mismatched epoch")
	}

	// Raising minClaimRevs above approvedClaims MUST make gateCheck reject (not hardcoded true).
	mv.mu.Lock()
	mv.minClaimRevs["alpha-source"] = 2
	mv.mu.Unlock()
	if _, _, ok := mv.gateCheck(pin1, ep); ok {
		t.Fatal("expected gateCheck to reject stale approvedClaims < minClaimRevs")
	}
	mv.mu.Lock()
	mv.minClaimRevs["alpha-source"] = 1
	mv.mu.Unlock()

	// Policy mismatch rejected.
	mv.mu.Lock()
	mv.approvedPolicy = "policy-wrong"
	mv.mu.Unlock()
	if _, _, ok := mv.gateCheck(pin1, ep); ok {
		t.Fatal("expected gateCheck to reject policy mismatch")
	}
	mv.mu.Lock()
	mv.approvedPolicy = "policy-v1"
	mv.mu.Unlock()

	// Authority mismatch rejected.
	mv.mu.Lock()
	mv.approvedAuthority = AuthorityScope{Tenant: "t1", Subject: "other", Principal: "reader", Purpose: "forecast"}
	mv.mu.Unlock()
	if _, _, ok := mv.gateCheck(pin1, ep); ok {
		t.Fatal("expected gateCheck to reject authority mismatch")
	}
}

func TestReplaceHasNoReverseIndexOrSubscriptionGap(t *testing.T) {
	dir := t.TempDir()
	lim := DefaultLimits()
	lim.Reconcile = time.Hour
	auth := AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
	key := ViewKey{Tenant: "t1", Room: "alpha", ViewID: "replace-gap"}

	reg := NewRegistry()
	if _, err := reg.Register(ViewBinding{
		Key:                key,
		Config:             Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 1,
		Claims:             []ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// Deterministic pause hook inside Replace while r.mu is held: concurrent AdmitInvalidations
	// must serialize cleanly after Replace finishes and never observe an empty reverse index.
	midEntered := make(chan struct{})
	midRelease := make(chan struct{})
	reg.onReplaceMidSwap = func(_ ViewKey) {
		close(midEntered)
		<-midRelease
	}

	repDone := make(chan *ManagedView, 1)
	go func() {
		mv2, err := reg.Replace(ViewBinding{
			Key:                key,
			Config:             Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 2,
			Claims:             []ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		})
		if err != nil {
			t.Errorf("Replace: %v", err)
		}
		repDone <- mv2
	}()

	<-midEntered

	invDone := make(chan []ViewKey, 1)
	go func() {
		affected, err := reg.AdmitInvalidations("t1", 2, []InvalidationNotice{{
			ClaimID: "alpha-source", PriorRevision: 1, CurrentRevision: 2, Stale: true, RequiresInvalidation: true,
		}})
		if err != nil {
			t.Errorf("AdmitInvalidations: %v", err)
		}
		invDone <- affected
	}()

	// Release Replace; AdmitInvalidations must see the replacement view (no dropped invalidation).
	close(midRelease)
	mv2 := <-repDone
	affected := <-invDone
	if !slices.Equal(affected, []ViewKey{key}) {
		t.Fatalf("AdmitInvalidations during Replace affected=%v, want [%v]", affected, key)
	}
	if !mv2.Revoked() {
		t.Fatal("replacement view must be marked revoked by serialized invalidation")
	}
	if reg.AttachedCount() != 1 {
		t.Fatalf("AttachedCount = %d, want 1", reg.AttachedCount())
	}

	// Concurrent stress: AttachedCount and AffectedViews must never observe a gap during repeated Replace.
	reg.onReplaceMidSwap = nil
	const iters = 40
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				if cnt := reg.AttachedCount(); cnt != 1 {
					t.Errorf("observed AttachedCount=%d during Replace, want 1", cnt)
					return
				}
				if got := reg.AffectedViews("t1", "alpha-source"); !slices.Equal(got, []ViewKey{key}) {
					t.Errorf("observed reverse-index gap %v during Replace, want [%v]", got, key)
					return
				}
			}
		}
	}()
	for i := uint64(3); i < 3+iters; i++ {
		if _, err := reg.Replace(ViewBinding{
			Key:                key,
			Config:             Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: i,
			Claims:             []ClaimRef{{ClaimID: "alpha-source", Revision: 2, Required: true}},
		}); err != nil {
			t.Fatalf("Replace(%d): %v", i, err)
		}
	}
	close(stop)
	wg.Wait()

	if err := reg.Shutdown(); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if reg.AttachedCount() != 0 {
		t.Fatalf("AttachedCount after Shutdown = %d, want 0", reg.AttachedCount())
	}
}

func TestApproveAfterVerifyHookBlocksConcurrentInvalidationAndApproval(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishInternalRoom(t, dir, "alpha", "", "w-hook-1", 2)
	pin2 := publishInternalRoom(t, dir, "alpha", pin1, "w-hook-2", 0)
	lim := DefaultLimits()
	lim.Reconcile = time.Hour
	auth := AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
	key := ViewKey{Tenant: "t1", Room: "alpha", ViewID: "after-verify"}

	reg := NewRegistry()
	mv, err := reg.Register(ViewBinding{
		Key:                key,
		Config:             Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 1,
		Claims:             []ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() { _ = reg.Shutdown() }()

	// Pause right after pinned.Read/bank.Open and before acquiring commit lock.
	entered := make(chan struct{})
	release := make(chan struct{})
	reg.onApproveAfterVerify = func(_ ViewKey, c ReplacementApproval) {
		if c.Generation == 2 {
			close(entered)
			<-release
		}
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- reg.Approve(key, ReplacementApproval{
			Pin: pin2, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 2}, RequiredInputsVerified: true,
		})
	}()
	<-entered

	// Even when gen 2 already carried claim rev 2, a concurrent invalidation at gen 1 between
	// verify and commit bumps stateSeq and hub epoch, forcing ErrStaleApproval.
	if _, err := reg.AdmitInvalidations("t1", 1, []InvalidationNotice{{
		ClaimID: "alpha-source", PriorRevision: 1, CurrentRevision: 2, Stale: true, RequiresInvalidation: true,
	}}); err != nil {
		t.Fatalf("AdmitInvalidations: %v", err)
	}
	close(release)
	if err := <-errCh; err != ErrStaleApproval {
		t.Fatalf("Approve after concurrent invalidation = %v, want ErrStaleApproval", err)
	}
	if !mv.Revoked() || mv.hasApproval {
		t.Fatalf("stale approval cleared revoked or staged approval: revoked=%v hasApproval=%v", mv.Revoked(), mv.hasApproval)
	}
}

func TestGateCheckEnforcesApprovedLedgerSeqAndListenerCleanup(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishInternalRoom(t, dir, "alpha", "", "w-lseq-1", 2)
	lim := DefaultLimits()
	lim.Reconcile = time.Hour
	auth := AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
	key := ViewKey{Tenant: "t1", Room: "alpha", ViewID: "ledger-seq"}

	ledger := NewSupportLedger()
	for i := 0; i < 12; i++ {
		if _, err := ledger.Ingest(ObservationEvent{
			EventID: "ls-" + string(rune('a'+i)), Kind: KindObserved,
			A: 1, B: 2, Outcome: 2, Revision: 1, SourceClaim: "alpha-source",
		}); err != nil {
			t.Fatalf("ingest: %v", err)
		}
	}

	reg := NewRegistry()
	mv, err := reg.Register(ViewBinding{
		Key:                key,
		Config:             Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 1,
		Claims:             []ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		Ledger:             ledger,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if ledger.listenerCount() != 1 {
		t.Fatalf("listenerCount after Register = %d, want 1", ledger.listenerCount())
	}

	if err := reg.Approve(key, ReplacementApproval{
		Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	ep := mv.watcher.currentEpoch()
	if _, _, ok := mv.gateCheck(pin1, ep); !ok {
		t.Fatal("expected gateCheck to allow matching approvedLedgerSeq")
	}

	// Simulate ledger seq advancing while bypassing revoke callback: gateCheck must still reject
	// because approvedLedgerSeq is actively enforced (and epoch must match).
	mv.mu.Lock()
	mv.approvedLedgerSeq--
	mv.mu.Unlock()
	if _, _, ok := mv.gateCheck(pin1, ep); ok {
		t.Fatal("expected gateCheck to reject mismatched approvedLedgerSeq")
	}
	mv.mu.Lock()
	mv.approvedLedgerSeq++
	mv.mu.Unlock()

	// Replace detaches old ledger listener and attaches exactly one new listener.
	if _, err := reg.Replace(ViewBinding{
		Key:                key,
		Config:             Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 2,
		Claims:             []ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		Ledger:             ledger,
	}); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if ledger.listenerCount() != 1 {
		t.Fatalf("listenerCount after Replace = %d, want 1", ledger.listenerCount())
	}

	// Shutdown detaches all listeners cleanly.
	if err := reg.Shutdown(); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if ledger.listenerCount() != 0 {
		t.Fatalf("listenerCount after Shutdown = %d, want 0", ledger.listenerCount())
	}
	if reg.AttachedCount() != 0 {
		t.Fatalf("AttachedCount after Shutdown = %d, want 0", reg.AttachedCount())
	}
}

func TestBoundLedgerLoadRejectsMismatchedSnapshot(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishInternalRoom(t, dir, "alpha", "", "w-load-1", 2)
	pin2 := publishInternalRoom(t, dir, "alpha", pin1, "w-load-2", 0)
	lim := DefaultLimits()
	lim.Reconcile = time.Hour
	auth := AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
	key := ViewKey{Tenant: "t1", Room: "alpha", ViewID: "load-mismatch"}

	ledger := NewSupportLedger()
	for i := 0; i < 12; i++ {
		if _, err := ledger.Ingest(ObservationEvent{
			EventID: "lm-" + string(rune('a'+i)), Kind: KindObserved,
			A: 1, B: 2, Outcome: 2, Revision: 1, SourceClaim: "alpha-source",
		}); err != nil {
			t.Fatalf("ingest: %v", err)
		}
	}

	reg := NewRegistry()
	mv, err := reg.Register(ViewBinding{
		Key:                key,
		Config:             Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 1,
		Claims:             []ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		Ledger:             ledger,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() { _ = reg.Shutdown() }()

	// Admission rejects mismatched pin2 under default ViewBinding (no opt-in flag).
	if err := reg.Approve(key, ReplacementApproval{
		Pin: pin2, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
	}); !errors.Is(err, ErrSupportSnapshotMismatch) {
		t.Fatalf("expected Approve to reject mismatched pin2 with ErrSupportSnapshotMismatch, got %v", err)
	}

	// Simulate an admission bypass and drive the real FencedView loader against mismatched pin2:
	// verifyReader must block and clear reader even when gateCheck passes.
	mv.mu.Lock()
	mv.hasApproval = true
	mv.approvedGen = 1
	mv.approvedPin = pin2
	mv.approvedPolicy = "policy-v1"
	mv.approvedAuthority = auth
	mv.approvedClaims = map[string]uint64{"alpha-source": 1}
	mv.approvedLedgerSeq = ledger.currentSeq()
	mv.approvedHubEpoch = mv.watcher.currentEpoch()
	mv.inputsVerified = true
	mv.mu.Unlock()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- mv.Run(ctx) }()
	mv.Watcher().Approve(pin2)
	select {
	case <-mv.Published():
	case err := <-runErr:
		t.Fatalf("Run exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for blocked publication")
	}
	f, ok := mv.Current()
	if !ok || f.Prediction != "" || f.Reason != "unavailable" || f.Counts != [3]int{} {
		t.Fatalf("blocked load published (%+v,%v), want unavailable with zero counts", f, ok)
	}
	if err := mv.Drain(t.Context()); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if err := <-runErr; err != nil {
		t.Fatalf("Run: %v", err)
	}
}
