package mater_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	materrt "github.com/WillBeebe/mater"
	"github.com/WillBeebe/memoria/bank"
	mmater "github.com/WillBeebe/memoria/mater"
)

// barrierFS wraps an fs.FS and pauses Open once for a target substring to deterministically
// exercise Registry.Approve's unlocked pinned.Read/bank.Open window without time.Sleep.
type barrierFS struct {
	base    fs.FS
	mu      sync.Mutex
	match   string
	entered chan struct{}
	release chan struct{}
	armed   bool
}

func newBarrierFS(base fs.FS) *barrierFS {
	return &barrierFS{base: base}
}

func (b *barrierFS) arm(substr string) (entered <-chan struct{}, release func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ent := make(chan struct{}, 1)
	rel := make(chan struct{})
	b.match = substr
	b.entered = ent
	b.release = rel
	b.armed = true
	var once sync.Once
	return ent, func() { once.Do(func() { close(rel) }) }
}

func (b *barrierFS) Open(name string) (fs.File, error) {
	b.mu.Lock()
	if b.armed && strings.Contains(name, b.match) {
		b.armed = false
		ent := b.entered
		rel := b.release
		b.mu.Unlock()
		select {
		case ent <- struct{}{}:
		default:
		}
		<-rel
	} else {
		b.mu.Unlock()
	}
	return b.base.Open(name)
}

func awaitSignal(t *testing.T, label string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
	}
}

func awaitErr(t *testing.T, label string, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
		return nil
	}
}

func TestL01ApproveTOCTOUStaleInvalidationAndConcurrentGenerations(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishSyntheticRoom(t, dir, "alpha", "", "w-toctou-1", makeEventsFavoring(1, 2, 2)) // C
	pin2 := publishSyntheticRoom(t, dir, "alpha", pin1, "w-toctou-2", makeEventsFavoring(1, 2, 0))
	pin3 := publishSyntheticRoom(t, dir, "alpha", pin2, "w-toctou-3", makeEventsFavoring(1, 2, 0)) // A

	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour
	auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}

	t.Run("gen2_claim_rev1_blocked_by_concurrent_gen1_invalidation_requiring_rev2", func(t *testing.T) {
		bfs := newBarrierFS(os.DirFS(dir))
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "toctou-rev"}
		var pubCount atomic.Int32

		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: bfs, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			OnPublish:          func(_ materrt.Guard, _ mmater.Forecast) { pubCount.Add(1) },
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runErr := make(chan error, 1)
		go func() { runErr <- mv.Run(ctx) }()

		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve gen1: %v", err)
		}
		awaitNextPublish(t, "gen1", mv.Published(), runErr)

		// Pause gen 2 (still carrying claim rev 1) during unlocked disk I/O.
		entered, release := bfs.arm(pin2)
		gen2Err := make(chan error, 1)
		go func() {
			gen2Err <- reg.Approve(key, mmater.ReplacementApproval{
				Pin: pin2, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
				ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
			})
		}()
		awaitSignal(t, "gen2 disk I/O barrier", entered)

		// Admit gen 1 invalidation bumping alpha-source 1 -> 2 while gen 2 is paused.
		if _, err := reg.AdmitInvalidations("t1", 1, []mmater.InvalidationNotice{{
			ClaimID: "alpha-source", PriorRevision: 1, CurrentRevision: 2, Stale: true, RequiresInvalidation: true,
		}}); err != nil {
			t.Fatalf("AdmitInvalidations: %v", err)
		}
		if _, ok := mv.Current(); ok {
			t.Fatal("expected unavailable immediately after invalidation")
		}

		release()
		err = awaitErr(t, "gen2 Approve", gen2Err)
		if !errors.Is(err, mmater.ErrClaimRevisionMismatch) {
			t.Fatalf("stale gen2 Approve err=%v, want ErrClaimRevisionMismatch", err)
		}
		if !mv.Revoked() || mv.RevokedGeneration() != 1 || mv.Generation() != 1 {
			t.Fatalf("stale gen2 mutated view state: revoked=%v revGen=%d gen=%d", mv.Revoked(), mv.RevokedGeneration(), mv.Generation())
		}
		if _, ok := mv.Current(); ok {
			t.Fatal("stale gen2 must not make revoked view readable")
		}
		if pubCount.Load() != 1 {
			t.Fatalf("pubCount = %d, want 1 (gen1 only)", pubCount.Load())
		}

		// Fresh gen 2 with updated claim rev 2 succeeds cleanly.
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pin2, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 2}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("fresh gen2 rev2 Approve: %v", err)
		}
		awaitNextPublish(t, "gen2 rev2", mv.Published(), runErr)
		if f, ok := mv.Current(); !ok || f.Pin != pin2 || mv.Revoked() {
			t.Fatalf("gen2 rev2 Current=(%+v,%v) revoked=%v", f, ok, mv.Revoked())
		}

		drainViewCleanly(t, "toctou-rev", mv, runErr, cancel)
		_ = reg.Shutdown()
	})

	t.Run("gen2_blocked_by_concurrent_dependency_invalidation_without_claim_bump", func(t *testing.T) {
		bfs := newBarrierFS(os.DirFS(dir))
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "toctou-dep"}

		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: bfs, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			Dependencies:       []string{"alpha-policy"},
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runErr := make(chan error, 1)
		go func() { runErr <- mv.Run(ctx) }()

		entered, release := bfs.arm(pin2)
		gen2Err := make(chan error, 1)
		go func() {
			gen2Err <- reg.Approve(key, mmater.ReplacementApproval{
				Pin: pin2, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
				ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
			})
		}()
		awaitSignal(t, "gen2 dep barrier", entered)

		// Dependency invalidation does not raise alpha-source revision, and triggerGen 1 < 2,
		// yet stateSeq and hub epoch changed, so in-flight gen2 must fail as ErrStaleApproval.
		if _, err := reg.AdmitInvalidations("t1", 1, []mmater.InvalidationNotice{{
			ClaimID: "alpha-policy", Stale: true, RequiresInvalidation: true,
		}}); err != nil {
			t.Fatalf("AdmitInvalidations: %v", err)
		}
		release()
		if err := awaitErr(t, "gen2 dep Approve", gen2Err); !errors.Is(err, mmater.ErrStaleApproval) {
			t.Fatalf("gen2 dep Approve err=%v, want ErrStaleApproval", err)
		}
		if !mv.Revoked() || mv.Generation() != 1 {
			t.Fatalf("view state changed by stale approval: revoked=%v gen=%d", mv.Revoked(), mv.Generation())
		}
		drainViewCleanly(t, "toctou-dep", mv, runErr, cancel)
		_ = reg.Shutdown()
	})

	t.Run("gen2_cannot_overwrite_concurrent_gen3", func(t *testing.T) {
		bfs := newBarrierFS(os.DirFS(dir))
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "toctou-gen3"}

		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: bfs, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runErr := make(chan error, 1)
		go func() { runErr <- mv.Run(ctx) }()

		entered, release := bfs.arm(pin2)
		gen2Err := make(chan error, 1)
		go func() {
			gen2Err <- reg.Approve(key, mmater.ReplacementApproval{
				Pin: pin2, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
				ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
			})
		}()
		awaitSignal(t, "gen2 barrier", entered)

		// Concurrent gen 3 completes and publishes pin3.
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pin3, Generation: 3, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve gen3: %v", err)
		}
		awaitNextPublish(t, "gen3", mv.Published(), runErr)

		release()
		if err := awaitErr(t, "gen2 Approve", gen2Err); !errors.Is(err, mmater.ErrGenerationRollback) {
			t.Fatalf("stale gen2 err=%v, want ErrGenerationRollback", err)
		}
		if mv.Generation() != 3 {
			t.Fatalf("Generation = %d, want 3", mv.Generation())
		}
		if f, ok := mv.Current(); !ok || f.Pin != pin3 {
			t.Fatalf("Current = (%+v,%v), want pin3=%s", f, ok, pin3)
		}

		drainViewCleanly(t, "toctou-gen3", mv, runErr, cancel)
		_ = reg.Shutdown()
	})

	t.Run("same_gen_concurrent_approve_rejected_as_stale", func(t *testing.T) {
		bfs := newBarrierFS(os.DirFS(dir))
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "toctou-same-gen"}

		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: bfs, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runErr := make(chan error, 1)
		go func() { runErr <- mv.Run(ctx) }()

		entered, release := bfs.arm(pin2)
		errA := make(chan error, 1)
		go func() {
			errA <- reg.Approve(key, mmater.ReplacementApproval{
				Pin: pin2, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
				ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
			})
		}()
		awaitSignal(t, "same-gen barrier", entered)

		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pin3, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("concurrent pin3 gen2 Approve: %v", err)
		}
		awaitNextPublish(t, "pin3 gen2", mv.Published(), runErr)

		release()
		if err := awaitErr(t, "pin2 gen2 Approve", errA); !errors.Is(err, mmater.ErrStaleApproval) {
			t.Fatalf("stale same-gen err=%v, want ErrStaleApproval", err)
		}
		if f, ok := mv.Current(); !ok || f.Pin != pin3 {
			t.Fatalf("Current = (%+v,%v), want pin3", f, ok)
		}
		drainViewCleanly(t, "toctou-same-gen", mv, runErr, cancel)
		_ = reg.Shutdown()
	})

	t.Run("replace_during_approve_returns_closed_and_leaves_replacement_clean", func(t *testing.T) {
		bfs := newBarrierFS(os.DirFS(dir))
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "toctou-replace"}

		if _, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: bfs, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		}); err != nil {
			t.Fatalf("Register: %v", err)
		}

		entered, release := bfs.arm(pin2)
		appErr := make(chan error, 1)
		go func() {
			appErr <- reg.Approve(key, mmater.ReplacementApproval{
				Pin: pin2, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
				ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
			})
		}()
		awaitSignal(t, "replace barrier", entered)

		mv2, err := reg.Replace(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: bfs, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 2,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		})
		if err != nil {
			t.Fatalf("Replace: %v", err)
		}
		release()
		if err := awaitErr(t, "old Approve", appErr); !errors.Is(err, mmater.ErrViewClosed) {
			t.Fatalf("old Approve after Replace err=%v, want ErrViewClosed", err)
		}
		if _, ok := mv2.Current(); ok {
			t.Fatal("replacement view must stay unapproved/unavailable")
		}
		_ = reg.Shutdown()
	})

	t.Run("ledger_contested_during_approve_blocks_commit", func(t *testing.T) {
		bfs := newBarrierFS(os.DirFS(dir))
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "toctou-ledger"}
		ledger := mmater.NewSupportLedger()
		for i := 0; i < 12; i++ {
			if _, err := ledger.Ingest(mmater.ObservationEvent{
				EventID: "l-ev-" + string(rune('a'+i)), Kind: mmater.KindObserved,
				A: 1, B: 2, Outcome: 2, Revision: 1, SourceClaim: "alpha-source",
			}); err != nil {
				t.Fatalf("ingest: %v", err)
			}
		}

		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: bfs, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			Ledger:             ledger,
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		entered, release := bfs.arm(pin1)
		appErr := make(chan error, 1)
		go func() {
			appErr <- reg.Approve(key, mmater.ReplacementApproval{
				Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
				ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
			})
		}()
		awaitSignal(t, "ledger barrier", entered)
		ledger.MarkMissingSupport()
		release()
		if err := awaitErr(t, "ledger Approve", appErr); !errors.Is(err, mmater.ErrSupportUnreconstructible) {
			t.Fatalf("Approve after ledger missing err=%v, want ErrSupportUnreconstructible", err)
		}
		if _, ok := mv.Current(); ok {
			t.Fatal("view must remain unavailable after ledger invalidation")
		}
		_ = reg.Shutdown()
	})
}

func TestL01PerKeyFloorPersistenceAcrossReplaceAndReregistration(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishSyntheticRoom(t, dir, "alpha", "", "w-floor-1", makeEventsFavoring(1, 2, 2))
	rootFS := os.DirFS(dir)
	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour
	auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
	key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "floor-persist"}

	reg := mmater.NewRegistry()
	if _, err := reg.Register(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 1,
		Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
	}); err != nil {
		t.Fatalf("Register gen1: %v", err)
	}
	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve gen1: %v", err)
	}
	// Admit invalidation raising alpha-source claim floor 1 -> 2 and revoked floor to 1.
	if _, err := reg.AdmitInvalidations("t1", 1, []mmater.InvalidationNotice{{
		ClaimID: "alpha-source", PriorRevision: 1, CurrentRevision: 2, Stale: true, RequiresInvalidation: true,
	}}); err != nil {
		t.Fatalf("AdmitInvalidations: %v", err)
	}

	// Replace at gen 2 declaring old claim revision 1 MUST NOT reset claim floor back to 1.
	if _, err := reg.Replace(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 2,
		Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
	}); err != nil {
		t.Fatalf("Replace gen2: %v", err)
	}
	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
	}); !errors.Is(err, mmater.ErrClaimRevisionMismatch) {
		t.Fatalf("Approve stale rev1 after Replace err=%v, want ErrClaimRevisionMismatch", err)
	}

	// CloseView + Register at gen 2 declaring old claim revision 1 MUST also keep claim floor 2.
	if err := reg.CloseView(key); err != nil {
		t.Fatalf("CloseView: %v", err)
	}
	if _, err := reg.Register(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 1,
		Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 2, Required: true}},
	}); !errors.Is(err, mmater.ErrGenerationRollback) {
		t.Fatalf("re-Register at revoked gen1 err=%v, want ErrGenerationRollback", err)
	}
	if _, err := reg.Register(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 2,
		Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
	}); err != nil {
		t.Fatalf("re-Register gen2: %v", err)
	}
	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
	}); !errors.Is(err, mmater.ErrClaimRevisionMismatch) {
		t.Fatalf("Approve stale rev1 after CloseView+Register err=%v, want ErrClaimRevisionMismatch", err)
	}
	// Approve at gen 4 with claim rev 3 advances both generation and claim high-water marks (no revocation).
	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 4, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"alpha-source": 3}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve gen4 rev3: %v", err)
	}

	// Replace below non-revoked generation high-water mark (4) must be rejected.
	if _, err := reg.Replace(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 3,
		Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 3, Required: true}},
	}); !errors.Is(err, mmater.ErrGenerationRollback) {
		t.Fatalf("Replace below maxGen err=%v, want ErrGenerationRollback", err)
	}

	// CloseView + invalidation while closed + re-register cannot evade invalidation or drop claim floor.
	if err := reg.CloseView(key); err != nil {
		t.Fatalf("CloseView 2: %v", err)
	}
	if _, err := reg.AdmitInvalidations("t1", 4, []mmater.InvalidationNotice{{
		ClaimID: "alpha-source", PriorRevision: 3, CurrentRevision: 4, Stale: true, RequiresInvalidation: true,
	}}); err != nil {
		t.Fatalf("AdmitInvalidations while closed: %v", err)
	}
	if _, err := reg.Register(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 4,
		Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 4, Required: true}},
	}); !errors.Is(err, mmater.ErrGenerationRollback) {
		t.Fatalf("re-Register at gen4 revoked while closed err=%v, want ErrGenerationRollback", err)
	}
	// Dropping alpha-source from Claims on the same ViewKey must still enforce its persisted floor (4).
	if _, err := reg.Register(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 5,
		Claims:             []mmater.ClaimRef{{ClaimID: "other-claim", Revision: 1, Required: true}},
	}); err != nil {
		t.Fatalf("re-Register gen5 with omitted claim: %v", err)
	}
	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 5, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"other-claim": 1}, RequiredInputsVerified: true,
	}); !errors.Is(err, mmater.ErrClaimRevisionMismatch) {
		t.Fatalf("Approve omitting alpha-source err=%v, want ErrClaimRevisionMismatch", err)
	}
	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 5, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"other-claim": 1, "alpha-source": 3}, RequiredInputsVerified: true,
	}); !errors.Is(err, mmater.ErrClaimRevisionMismatch) {
		t.Fatalf("Approve with stale alpha-source rev3 err=%v, want ErrClaimRevisionMismatch", err)
	}
	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 5, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"other-claim": 1, "alpha-source": 4}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve gen5 with full rev4: %v", err)
	}
	if got := reg.AffectedViews("t1", "alpha-source"); !slices.Equal(got, []mmater.ViewKey{key}) {
		t.Fatalf("AffectedViews(alpha-source) = %v, want [%v]", got, key)
	}
	_ = reg.Shutdown()
}

func TestL01DirectWatcherApproveBypassFailsClosed(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishSyntheticRoom(t, dir, "alpha", "", "w-bypass-1", makeEventsFavoring(1, 2, 2))
	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour
	auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
	key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "bypass"}

	reg := mmater.NewRegistry()
	mv, err := reg.Register(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 1,
		Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- mv.Run(ctx) }()

	// Calling Watcher().Approve directly without Registry.Approve must fail closed as unavailable.
	mv.Watcher().Approve(pin1)
	awaitNextPublish(t, "bypass attempt", mv.Published(), runErr)
	if f, ok := mv.Current(); !ok || f.Prediction != "" || f.Reason != "unavailable" {
		t.Fatalf("direct Watcher.Approve bypass got (%+v,%v), want unavailable/null", f, ok)
	}
	drainViewCleanly(t, "bypass", mv, runErr, cancel)
	_ = reg.Shutdown()
}

func TestL01SupportLedgerUnknownKindAndSupersededPayloadReplay(t *testing.T) {
	t.Run("unknown_kinds_rejected_as_contested", func(t *testing.T) {
		for _, kind := range []mmater.IntakeKind{0, 4, 99, 255} {
			l := mmater.NewSupportLedger()
			out, err := l.Ingest(mmater.ObservationEvent{
				EventID:     "ev-bad-kind",
				Kind:        kind,
				A:           1,
				B:           2,
				Outcome:     2,
				Revision:    1,
				SourceClaim: "alpha-source",
			})
			if err != nil {
				t.Fatalf("kind=%d unexpected err: %v", kind, err)
			}
			if out.Action != mmater.ActionContested || out.Code != "contested_invalid_kind" {
				t.Fatalf("kind=%d out=%+v, want ActionContested/contested_invalid_kind", kind, out)
			}
			c := l.Counters()
			if c.AcceptedObserved != 0 || c.ActiveObserved != 0 || c.ContestedInputs != 1 {
				t.Fatalf("kind=%d counters=%+v, want 0 accepted, 0 active, 1 contested", kind, c)
			}
			if dec, _, _ := l.CellSupportDecision(1, 2); !dec.Abstain || dec.Reason != "unavailable" {
				t.Fatalf("kind=%d decision=%+v, want unavailable abstention", kind, dec)
			}
		}
	})

	t.Run("observed_with_supersedes_id_rejected_as_contested", func(t *testing.T) {
		l := mmater.NewSupportLedger()
		out, err := l.Ingest(mmater.ObservationEvent{
			EventID:      "ev-obs-sup",
			Kind:         mmater.KindObserved,
			A:            1,
			B:            2,
			Outcome:      1,
			Revision:     1,
			SupersedesID: "ev-other",
		})
		if err != nil || out.Action != mmater.ActionContested {
			t.Fatalf("observed with SupersedesID got (%+v,%v), want ActionContested", out, err)
		}
	})

	t.Run("superseded_replay_full_payload_comparison_with_empty_digest", func(t *testing.T) {
		baseLedger := func(t *testing.T) *mmater.SupportLedger {
			t.Helper()
			l := mmater.NewSupportLedger()
			if out, err := l.Ingest(mmater.ObservationEvent{
				EventID:     "ev-1",
				Kind:        mmater.KindObserved,
				A:           1,
				B:           2,
				Outcome:     0,
				Revision:    1,
				SourceClaim: "src-a",
				Digest:      "", // intentionally empty digest
			}); err != nil || out.Action != mmater.ActionAcceptObserved {
				t.Fatalf("ingest ev-1: %+v err=%v", out, err)
			}
			if out, err := l.Ingest(mmater.ObservationEvent{
				EventID:      "ev-2",
				Kind:         mmater.KindCorrection,
				A:            1,
				B:            2,
				Outcome:      2,
				Revision:     2,
				SupersedesID: "ev-1",
				SourceClaim:  "src-a",
				Digest:       "",
			}); err != nil || out.Action != mmater.ActionAcceptCorrection {
				t.Fatalf("ingest ev-2: %+v err=%v", out, err)
			}
			return l
		}

		// Exact replay of superseded ev-1 (including empty digest & matching source) is a source duplicate.
		lExact := baseLedger(t)
		if out, err := lExact.Ingest(mmater.ObservationEvent{
			EventID: "ev-1", Kind: mmater.KindObserved, A: 1, B: 2, Outcome: 0, Revision: 1, SourceClaim: "src-a", Digest: "",
		}); err != nil || out.Action != mmater.ActionSourceDuplicate {
			t.Fatalf("exact superseded replay got (%+v,%v), want ActionSourceDuplicate", out, err)
		}
		if c := lExact.Counters(); c.SourceDuplicates != 1 || c.ContestedInputs != 0 {
			t.Fatalf("exact superseded replay counters=%+v", c)
		}

		// Mutating outcome, A, B, SourceClaim, Kind, or Digest on superseded ev-1 MUST be contested.
		cases := []struct {
			name string
			ev   mmater.ObservationEvent
		}{
			{"changed_outcome_empty_digest", mmater.ObservationEvent{EventID: "ev-1", Kind: mmater.KindObserved, A: 1, B: 2, Outcome: 1, Revision: 1, SourceClaim: "src-a"}},
			{"changed_A_empty_digest", mmater.ObservationEvent{EventID: "ev-1", Kind: mmater.KindObserved, A: 0, B: 2, Outcome: 0, Revision: 1, SourceClaim: "src-a"}},
			{"changed_B_empty_digest", mmater.ObservationEvent{EventID: "ev-1", Kind: mmater.KindObserved, A: 1, B: 0, Outcome: 0, Revision: 1, SourceClaim: "src-a"}},
			{"changed_source_empty_digest", mmater.ObservationEvent{EventID: "ev-1", Kind: mmater.KindObserved, A: 1, B: 2, Outcome: 0, Revision: 1, SourceClaim: "src-other"}},
			{"changed_kind_empty_digest", mmater.ObservationEvent{EventID: "ev-1", Kind: mmater.KindCorrection, A: 1, B: 2, Outcome: 0, Revision: 1, SourceClaim: "src-a"}},
			{"changed_digest", mmater.ObservationEvent{EventID: "ev-1", Kind: mmater.KindObserved, A: 1, B: 2, Outcome: 0, Revision: 1, SourceClaim: "src-a", Digest: "sha-new"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				l := baseLedger(t)
				out, err := l.Ingest(tc.ev)
				if err != nil {
					t.Fatalf("unexpected err: %v", err)
				}
				if out.Action != mmater.ActionContested {
					t.Fatalf("%s got %+v, want ActionContested", tc.name, out)
				}
				if c := l.Counters(); c.ContestedInputs != 1 || c.SourceDuplicates != 0 {
					t.Fatalf("%s counters=%+v, want 1 contested, 0 duplicates", tc.name, c)
				}
				if dec, _, _ := l.CellSupportDecision(1, 2); !dec.Abstain || dec.Reason != "unavailable" {
					t.Fatalf("%s decision=%+v, want unavailable abstention", tc.name, dec)
				}
			})
		}

		// Active event replay with changed SourceClaim (empty digest) MUST also be contested.
		lActive := baseLedger(t)
		if out, err := lActive.Ingest(mmater.ObservationEvent{
			EventID: "ev-2", Kind: mmater.KindCorrection, A: 1, B: 2, Outcome: 2, Revision: 2, SupersedesID: "ev-1", SourceClaim: "src-tampered",
		}); err != nil || out.Action != mmater.ActionContested {
			t.Fatalf("active replay changed source got (%+v,%v), want ActionContested", out, err)
		}
		if c := lActive.Counters(); c.ContestedInputs != 1 || c.SourceDuplicates != 0 {
			t.Fatalf("active replay changed source counters=%+v", c)
		}

		// RebuildCounts on exact ledger still matches only active ev-2 (never resurrected superseded ev-1).
		counts, err := lExact.RebuildCounts()
		if err != nil {
			t.Fatalf("RebuildCounts: %v", err)
		}
		var want [27]int
		want[(1*3+2)*3+2] = 1
		if counts != want {
			t.Fatalf("RebuildCounts = %v, want %v", counts, want)
		}
		_ = bank.Event{}
	})
}
