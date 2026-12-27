package mater_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	materrt "github.com/WillBeebe/mater"
	"github.com/WillBeebe/memoria/bank"
	mmater "github.com/WillBeebe/memoria/mater"
)

func buildLedgerForEvents(t *testing.T, prefix string, outcome int) *mmater.SupportLedger {
	t.Helper()
	l := mmater.NewSupportLedger()
	for i := 0; i < 12; i++ {
		if _, err := l.Ingest(mmater.ObservationEvent{
			EventID:     prefix + "-" + string(rune('a'+i)),
			Kind:        mmater.KindObserved,
			A:           1,
			B:           2,
			Outcome:     outcome,
			Revision:    1,
			SourceClaim: "alpha-source",
		}); err != nil {
			t.Fatalf("ingest %d: %v", i, err)
		}
	}
	return l
}

func TestL01FailedPinApprovalClearsLiveLeaderAndPreservesConcurrentNewerApproval(t *testing.T) {
	dir := t.TempDir()
	pinA := publishSyntheticRoom(t, dir, "alpha", "", "w-fail-a", makeEventsFavoring(1, 2, 2)) // C
	pinB := publishSyntheticRoom(t, dir, "alpha", pinA, "w-fail-b", makeEventsFavoring(1, 2, 0))
	pinC := publishSyntheticRoom(t, dir, "alpha", pinB, "w-fail-c", makeEventsFavoring(1, 2, 0)) // A

	// Corrupt digest file under alpha/<corruptPin>.json (content != digest).
	corruptBytes := []byte(`{"schema":"tampered"}`)
	corruptPin := strings.Repeat("b", 64)
	if err := os.WriteFile(filepath.Join(dir, "alpha", corruptPin+".json"), corruptBytes, 0o600); err != nil {
		t.Fatalf("write corrupt pin: %v", err)
	}

	// Oversized 4097-byte file with matching SHA-256 hex filename.
	oversizeBytes := bytes.Repeat([]byte{'{'}, mmater.SnapshotBound+1)
	overSum := sha256.Sum256(oversizeBytes)
	oversizePin := hex.EncodeToString(overSum[:])
	if err := os.WriteFile(filepath.Join(dir, "alpha", oversizePin+".json"), oversizeBytes, 0o600); err != nil {
		t.Fatalf("write oversize pin: %v", err)
	}

	// Wrong-room snapshot copied under alpha/<wrongRoomPin>.json (valid SHA-256, room="other").
	wrongRoomPin := publishSyntheticRoom(t, dir, "other", "", "w-other-1", makeEventsFavoring(1, 2, 1))
	wrongRoomRaw, err := os.ReadFile(filepath.Join(dir, "other", wrongRoomPin+".json"))
	if err != nil {
		t.Fatalf("read wrong-room pin: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alpha", wrongRoomPin+".json"), wrongRoomRaw, 0o600); err != nil {
		t.Fatalf("copy wrong-room pin: %v", err)
	}

	missingPin := strings.Repeat("0", 64)
	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour
	auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}

	t.Run("clears_live_leader_synchronously_on_bad_pin", func(t *testing.T) {
		cases := []struct {
			name string
			pin  string
		}{
			{"missing_hex", missingPin},
			{"corrupt_digest", corruptPin},
			{"oversized_4097", oversizePin},
			{"wrong_room", wrongRoomPin},
			{"current_pointer", "current"},
			{"empty_pin", ""},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				reg := mmater.NewRegistry()
				key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "fail-" + tc.name}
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

				if err := reg.Approve(key, mmater.ReplacementApproval{
					Pin: pinA, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
					ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
				}); err != nil {
					t.Fatalf("Approve pinA: %v", err)
				}
				awaitNextPublish(t, "pinA", mv.Published(), runErr)
				if f, ok := mv.Current(); !ok || f.Prediction != "C" {
					t.Fatalf("expected live pinA leader C, got (%+v,%v)", f, ok)
				}

				err = reg.Approve(key, mmater.ReplacementApproval{
					Pin: tc.pin, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
					ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
				})
				if !errors.Is(err, mmater.ErrInvalidPin) {
					t.Fatalf("%s: Approve err=%v, want ErrInvalidPin", tc.name, err)
				}
				// Both ManagedView.Current and raw Watcher.Current must be immediately unavailable.
				if f, ok := mv.Current(); ok {
					t.Fatalf("%s: stale leader retained on ManagedView.Current: %+v", tc.name, f)
				}
				if f, ok := mv.Watcher().Current(); ok {
					t.Fatalf("%s: stale leader retained on raw Watcher.Current: %+v", tc.name, f)
				}
				if !mv.Revoked() || mv.RevokedGeneration() != 1 {
					t.Fatalf("%s: Revoked=%v RevokedGen=%d, want true, 1", tc.name, mv.Revoked(), mv.RevokedGeneration())
				}
				// Rollback to gen 1 pinA must remain rejected.
				if err := reg.Approve(key, mmater.ReplacementApproval{
					Pin: pinA, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
					ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
				}); !errors.Is(err, mmater.ErrViewRevoked) {
					t.Fatalf("%s: rollback gen1 err=%v, want ErrViewRevoked", tc.name, err)
				}
				// Verified recovery at gen 2 succeeds.
				if err := reg.Approve(key, mmater.ReplacementApproval{
					Pin: pinC, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
					ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
				}); err != nil {
					t.Fatalf("%s: recovery Approve gen2: %v", tc.name, err)
				}
				awaitNextPublish(t, "recovery", mv.Published(), runErr)
				if f, ok := mv.Current(); !ok || f.Pin != pinC {
					t.Fatalf("%s: recovery Current=(%+v,%v), want pinC", tc.name, f, ok)
				}

				drainViewCleanly(t, tc.name, mv, runErr, cancel)
				_ = reg.Shutdown()
			})
		}
	})

	t.Run("unauthorized_or_rollback_bad_pin_does_not_clear_live_leader", func(t *testing.T) {
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "unauth-bad-pin"}
		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 2,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runErr := make(chan error, 1)
		go func() { runErr <- mv.Run(ctx) }()

		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pinA, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve pinA: %v", err)
		}
		awaitNextPublish(t, "pinA", mv.Published(), runErr)

		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: "current", Generation: 3, PolicyRevision: "wrong-policy", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); !errors.Is(err, mmater.ErrPolicyMismatch) {
			t.Fatalf("wrong policy err=%v", err)
		}
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: "current", Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); !errors.Is(err, mmater.ErrGenerationRollback) {
			t.Fatalf("rollback err=%v", err)
		}
		if f, ok := mv.Current(); !ok || f.Pin != pinA {
			t.Fatalf("unauthorized/rollback bad pin cleared live leader: (%+v,%v)", f, ok)
		}
		drainViewCleanly(t, "unauth", mv, runErr, cancel)
		_ = reg.Shutdown()
	})

	t.Run("paused_missing_pin_failure_does_not_clear_concurrent_newer_approval", func(t *testing.T) {
		bfs := newBarrierFS(os.DirFS(dir))
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "race-bad-pin"}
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

		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pinA, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve pinA: %v", err)
		}
		awaitNextPublish(t, "pinA", mv.Published(), runErr)

		// Pause failing missingPin gen 2 inside unlocked pinned.Read.
		entered, release := bfs.arm(missingPin)
		failErr := make(chan error, 1)
		go func() {
			failErr <- reg.Approve(key, mmater.ReplacementApproval{
				Pin: missingPin, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
				ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
			})
		}()
		awaitSignal(t, "missingPin barrier", entered)

		// Concurrent newer gen 3 pinC commits and publishes while gen 2 is paused.
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pinC, Generation: 3, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve gen3 pinC: %v", err)
		}
		awaitNextPublish(t, "pinC", mv.Published(), runErr)

		release()
		if err := awaitErr(t, "missingPin Approve", failErr); !errors.Is(err, mmater.ErrInvalidPin) {
			t.Fatalf("missingPin err=%v, want ErrInvalidPin", err)
		}
		// Newer gen 3 must remain live and unrevoked.
		if mv.Revoked() || mv.Generation() != 3 {
			t.Fatalf("concurrent newer approval corrupted: revoked=%v gen=%d", mv.Revoked(), mv.Generation())
		}
		if f, ok := mv.Current(); !ok || f.Pin != pinC {
			t.Fatalf("Current = (%+v,%v), want pinC", f, ok)
		}
		drainViewCleanly(t, "race-bad-pin", mv, runErr, cancel)
		_ = reg.Shutdown()
	})

	t.Run("snapshot_ledger_mismatch_clears_live_leader", func(t *testing.T) {
		ledger := buildLedgerForEvents(t, "mm", 2) // matches pinA (12 C), mismatches pinC
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "mismatch-pin"}
		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			Ledger:             ledger,
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runErr := make(chan error, 1)
		go func() { runErr <- mv.Run(ctx) }()

		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pinA, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve pinA: %v", err)
		}
		awaitNextPublish(t, "pinA", mv.Published(), runErr)

		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pinC, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); !errors.Is(err, mmater.ErrSupportSnapshotMismatch) {
			t.Fatalf("mismatch Approve err=%v, want ErrSupportSnapshotMismatch", err)
		}
		if _, ok := mv.Current(); ok {
			t.Fatal("stale leader must be cleared immediately on snapshot-ledger mismatch")
		}
		drainViewCleanly(t, "mismatch-pin", mv, runErr, cancel)
		_ = reg.Shutdown()
	})
}

func TestL01PostPublicationSupportLedgerChangesInvalidateAndPreserveDuplicates(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishSyntheticRoom(t, dir, "alpha", "", "w-sup-1", makeEventsFavoring(1, 2, 2))
	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour
	auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}

	startLive := func(t *testing.T, id string) (*mmater.Registry, mmater.ViewKey, *mmater.ManagedView, *mmater.SupportLedger, <-chan error, context.CancelFunc) {
		t.Helper()
		ledger := buildLedgerForEvents(t, id, 2)
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: id}
		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			Ledger:             ledger,
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		runErr := make(chan error, 1)
		go func() { runErr <- mv.Run(ctx) }()
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			cancel()
			t.Fatalf("Approve: %v", err)
		}
		awaitNextPublish(t, id, mv.Published(), runErr)
		return reg, key, mv, ledger, runErr, cancel
	}

	t.Run("duplicate_and_forecast_preserve_live_leader", func(t *testing.T) {
		reg, _, mv, ledger, runErr, cancel := startLive(t, "dup-ok")
		defer func() { _ = reg.Shutdown() }()

		if out, err := ledger.Ingest(mmater.ObservationEvent{
			EventID: "dup-ok-a", Kind: mmater.KindObserved, A: 1, B: 2, Outcome: 2, Revision: 1, SourceClaim: "alpha-source",
		}); err != nil || out.Action != mmater.ActionSourceDuplicate {
			t.Fatalf("duplicate ingest = (%+v,%v)", out, err)
		}
		if out, err := ledger.Ingest(mmater.ObservationEvent{
			EventID: "dup-ok-fc", Kind: mmater.KindForecast, A: 1, B: 2, Outcome: 0, Revision: 1,
		}); err != nil || out.Action != mmater.ActionExcludedForecast {
			t.Fatalf("forecast ingest = (%+v,%v)", out, err)
		}
		if mv.Revoked() {
			t.Fatal("duplicate or excluded forecast must not revoke live view")
		}
		if f, ok := mv.Current(); !ok || f.Pin != pin1 {
			t.Fatalf("ManagedView.Current = (%+v,%v), want live pin1", f, ok)
		}
		if f, ok := mv.Watcher().Current(); !ok || f.Pin != pin1 {
			t.Fatalf("raw Watcher.Current = (%+v,%v), want live pin1", f, ok)
		}
		drainViewCleanly(t, "dup-ok", mv, runErr, cancel)
	})

	t.Run("mark_missing_support_and_contested_and_corrupt_invalidate_immediately", func(t *testing.T) {
		for _, mode := range []string{"missing", "contested", "corrupt"} {
			t.Run(mode, func(t *testing.T) {
				reg, key, mv, ledger, runErr, cancel := startLive(t, "loss-"+mode)
				defer func() { _ = reg.Shutdown() }()

				switch mode {
				case "missing":
					ledger.MarkMissingSupport()
				case "contested":
					out, err := ledger.Ingest(mmater.ObservationEvent{
						EventID: "bad-kind", Kind: mmater.IntakeKind(99), A: 1, B: 2, Outcome: 0, Revision: 1,
					})
					if err != nil || out.Action != mmater.ActionContested {
						t.Fatalf("contested ingest = (%+v,%v)", out, err)
					}
				case "corrupt":
					ledger.CorruptIncrementalCountForTest(0, 77)
				}

				if f, ok := mv.Current(); ok {
					t.Fatalf("%s: ManagedView.Current still returned cached leader %+v", mode, f)
				}
				if f, ok := mv.Watcher().Current(); ok {
					t.Fatalf("%s: raw Watcher.Current still returned cached leader %+v", mode, f)
				}
				if !mv.Revoked() {
					t.Fatalf("%s: expected mv.Revoked() == true", mode)
				}
				if err := reg.Approve(key, mmater.ReplacementApproval{
					Pin: pin1, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
					ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
				}); !errors.Is(err, mmater.ErrSupportUnreconstructible) {
					t.Fatalf("%s: re-approve err=%v, want ErrSupportUnreconstructible", mode, err)
				}
				drainViewCleanly(t, mode, mv, runErr, cancel)
			})
		}
	})

	t.Run("correction_after_publication_invalidates_rejects_stale_pin_and_recovers_with_rebuilt_pin", func(t *testing.T) {
		// Initial accepted set: 5 A (0), 0 B (1), 7 C (2) at (1,2) -> leader "C".
		var initEvents [12]bank.Event
		ledger := mmater.NewSupportLedger()
		for i := 0; i < 12; i++ {
			outcome := 2
			if i < 5 {
				outcome = 0
			}
			initEvents[i] = bank.Event{A: 1, B: 2, Outcome: outcome}
			if _, err := ledger.Ingest(mmater.ObservationEvent{
				EventID:     "corr-ev-" + string(rune('a'+i)),
				Kind:        mmater.KindObserved,
				A:           1,
				B:           2,
				Outcome:     outcome,
				Revision:    1,
				SourceClaim: "alpha-source",
			}); err != nil {
				t.Fatalf("ingest init %d: %v", i, err)
			}
		}
		corrDir := t.TempDir()
		oldPin := publishSyntheticRoom(t, corrDir, "alpha", "", "w-corr-init", initEvents)

		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "corr-post"}
		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: os.DirFS(corrDir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			Ledger:             ledger,
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		defer func() { _ = reg.Shutdown() }()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runErr := make(chan error, 1)
		go func() { runErr <- mv.Run(ctx) }()

		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: oldPin, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve oldPin: %v", err)
		}
		awaitNextPublish(t, "oldPin", mv.Published(), runErr)
		if f, ok := mv.Current(); !ok || f.Pin != oldPin || f.Counts != [3]int{5, 0, 7} || f.Prediction != "C" || f.Reason != "leader" || f.Evidence != 12 || f.Writers != 1 {
			t.Fatalf("initial forecast = (%+v,%v), want [5 0 7] C/leader", f, ok)
		}

		// Correct two C observations to A so accepted counts become [7, 0, 5] -> leader "A".
		if out, err := ledger.Ingest(mmater.ObservationEvent{
			EventID: "corr-ev-f-v2", Kind: mmater.KindCorrection,
			A: 1, B: 2, Outcome: 0, Revision: 2, SupersedesID: "corr-ev-f", SourceClaim: "alpha-source",
		}); err != nil || out.Action != mmater.ActionAcceptCorrection {
			t.Fatalf("correction 1 = (%+v,%v)", out, err)
		}
		// Immediately unavailable after the first correction on both ManagedView and raw Watcher.
		if f, ok := mv.Current(); ok {
			t.Fatalf("ManagedView.Current returned cached leader after correction: %+v", f)
		}
		if f, ok := mv.Watcher().Current(); ok {
			t.Fatalf("raw Watcher.Current returned cached leader after correction: %+v", f)
		}
		if !mv.Revoked() {
			t.Fatal("expected mv.Revoked() == true after correction")
		}
		// Re-approving the SAME pre-correction pin fails unconditionally under default ViewBinding.
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: oldPin, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); !errors.Is(err, mmater.ErrSupportSnapshotMismatch) {
			t.Fatalf("re-approve stale oldPin (rev 1) err=%v, want ErrSupportSnapshotMismatch", err)
		}

		if out, err := ledger.Ingest(mmater.ObservationEvent{
			EventID: "corr-ev-g-v2", Kind: mmater.KindCorrection,
			A: 1, B: 2, Outcome: 0, Revision: 2, SupersedesID: "corr-ev-g", SourceClaim: "alpha-source",
		}); err != nil || out.Action != mmater.ActionAcceptCorrection {
			t.Fatalf("correction 2 = (%+v,%v)", out, err)
		}
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: oldPin, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 2}, RequiredInputsVerified: true,
		}); !errors.Is(err, mmater.ErrSupportSnapshotMismatch) {
			t.Fatalf("re-approve stale oldPin (rev 2) err=%v, want ErrSupportSnapshotMismatch", err)
		}

		// Rebuild a fresh immutable canonical snapshot in room "alpha" from the corrected accepted set.
		var rebuiltEvents [12]bank.Event
		for i := 0; i < 12; i++ {
			outcome := 2
			if i < 7 {
				outcome = 0
			}
			rebuiltEvents[i] = bank.Event{A: 1, B: 2, Outcome: outcome}
		}
		rebuildDir := t.TempDir()
		newPin := publishSyntheticRoom(t, rebuildDir, "alpha", "", "w-corr-rebuilt", rebuiltEvents)
		if newPin == oldPin {
			t.Fatal("rebuilt pin must differ from stale pre-correction pin")
		}
		for _, ext := range []string{".json", ".ids"} {
			raw, err := os.ReadFile(filepath.Join(rebuildDir, "alpha", newPin+ext))
			if err != nil {
				t.Fatalf("read rebuilt %s: %v", ext, err)
			}
			if err := os.WriteFile(filepath.Join(corrDir, "alpha", newPin+ext), raw, 0o600); err != nil {
				t.Fatalf("copy rebuilt %s: %v", ext, err)
			}
		}

		// Verify full 27-cell ledger rebuild matches expected corrected counts.
		fullCounts, err := ledger.RebuildCounts()
		if err != nil {
			t.Fatalf("RebuildCounts: %v", err)
		}
		var wantFull [27]int
		wantFull[(1*3+2)*3+0] = 7
		wantFull[(1*3+2)*3+2] = 5
		if fullCounts != wantFull {
			t.Fatalf("RebuildCounts = %v, want %v", fullCounts, wantFull)
		}

		// Approve newly rebuilt matching pin at gen 2 with upgraded claim revision 2.
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: newPin, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 2}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve rebuilt newPin: %v", err)
		}
		awaitNextPublish(t, "newPin", mv.Published(), runErr)

		wantForecast := mmater.Forecast{
			Pin:           newPin,
			Room:          "alpha",
			X:             1,
			Y:             2,
			Writers:       1,
			Evidence:      12,
			Counts:        [3]int{7, 0, 5},
			Probabilities: [3]float64{8.0 / 15.0, 1.0 / 15.0, 6.0 / 15.0},
			Prediction:    "A",
			Reason:        "leader",
		}
		gotMV, okMV := mv.Current()
		if !okMV || gotMV != wantForecast {
			t.Fatalf("ManagedView.Current = (%+v,%v), want (%+v,true)", gotMV, okMV, wantForecast)
		}
		gotRaw, okRaw := mv.Watcher().Current()
		if !okRaw || gotRaw != wantForecast {
			t.Fatalf("raw Watcher.Current = (%+v,%v), want (%+v,true)", gotRaw, okRaw, wantForecast)
		}
		if mv.Revoked() {
			t.Fatal("expected mv.Revoked() == false after verified rebuilt pin recovery")
		}
		drainViewCleanly(t, "corr-post", mv, runErr, cancel)
	})

	t.Run("in_flight_read_fenced_by_ledger_loss", func(t *testing.T) {
		ledger := buildLedgerForEvents(t, "inflight", 2)
		reg := mmater.NewRegistry()
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "inflight-ledger"}
		entered := make(chan struct{}, 1)
		release := make(chan struct{})
		var pubCount atomic.Int32

		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: os.DirFS(dir), Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			Ledger:             ledger,
			AfterRead: func(ctx context.Context, _ string) error {
				select {
				case entered <- struct{}{}:
				default:
				}
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
				return nil
			},
			OnPublish: func(_ materrt.Guard, _ mmater.Forecast) { pubCount.Add(1) },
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
			t.Fatalf("Approve: %v", err)
		}
		awaitSignal(t, "inflight AfterRead", entered)
		ledger.MarkMissingSupport()
		close(release)

		drainViewCleanly(t, "inflight-ledger", mv, runErr, cancel)
		if pubCount.Load() != 0 {
			t.Fatalf("pubCount = %d, want 0", pubCount.Load())
		}
		if _, ok := mv.Watcher().Current(); ok {
			t.Fatal("raw Watcher must remain unavailable")
		}
		_ = reg.Shutdown()
	})
}

func TestL01TenantAgreementAndTenantScopedInvalidation(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishSyntheticRoom(t, dir, "shared-room", "", "w-ten-1", makeEventsFavoring(1, 2, 2))
	rootFS := os.DirFS(dir)
	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour

	t.Run("register_and_replace_and_admission_enforce_tenant_agreement", func(t *testing.T) {
		reg := mmater.NewRegistry()
		badSpecs := []struct {
			name string
			kT   string
			cT   string
			aT   string
		}{
			{"key_config_A_auth_B", "tA", "tA", "tB"},
			{"key_empty_config_A_auth_B", "", "tA", "tB"},
			{"key_A_config_B_auth_A", "tA", "tB", "tA"},
			{"key_A_config_empty_auth_B", "tA", "", "tB"},
			{"key_whitespace_padded", " tA ", "tA", "tA"},
		}
		for _, tc := range badSpecs {
			_, err := reg.Register(mmater.ViewBinding{
				Key:                mmater.ViewKey{Tenant: tc.kT, Room: "shared-room", ViewID: "v-" + tc.name},
				Config:             mmater.Config{Root: rootFS, Tenant: tc.cT, Room: "shared-room", X: 1, Y: 2, Limits: lim},
				PolicyRevision:     "policy-v1",
				Authority:          mmater.AuthorityScope{Tenant: tc.aT, Subject: "s1", Principal: "reader", Purpose: "forecast"},
				ExpectedGeneration: 1,
				Claims:             []mmater.ClaimRef{{ClaimID: "shared-claim", Revision: 1, Required: true}},
			})
			if err == nil {
				t.Fatalf("%s: expected Register error for tenant mismatch/whitespace", tc.name)
			}
			if !strings.Contains(tc.name, "whitespace") && !errors.Is(err, mmater.ErrAuthorityMismatch) {
				t.Fatalf("%s: err=%v, want ErrAuthorityMismatch", tc.name, err)
			}
		}

		// ExportSupportHandoff rejects mismatched tenant.
		ledger := mmater.NewSupportLedger()
		if _, err := ledger.ExportSupportHandoff(mmater.ViewBinding{
			Key:       mmater.ViewKey{Tenant: "tA", Room: "shared-room", ViewID: "v1"},
			Config:    mmater.Config{Room: "shared-room", Tenant: "tA"},
			Authority: mmater.AuthorityScope{Tenant: "tB", Subject: "s1", Principal: "reader", Purpose: "forecast"},
		}, pin1, 1); !errors.Is(err, mmater.ErrInvalidSupportHandoff) {
			t.Fatalf("ExportSupportHandoff mismatch err=%v, want ErrInvalidSupportHandoff", err)
		}

		// Empty or mismatched tenant rejected on AdmitInvalidations and AdmitEvidenceDiff.
		if _, err := reg.AdmitInvalidations("", 1, nil); !errors.Is(err, mmater.ErrAuthorityMismatch) {
			t.Fatalf("empty tenant AdmitInvalidations err=%v", err)
		}
		if _, err := reg.AdmitInvalidations(" tA ", 1, nil); !errors.Is(err, mmater.ErrAuthorityMismatch) {
			t.Fatalf("padded tenant AdmitInvalidations err=%v", err)
		}
		if _, err := reg.AdmitInvalidations("tA", 1, []mmater.InvalidationNotice{{
			Tenant: "tB", ClaimID: "shared-claim", Stale: true, RequiresInvalidation: true,
		}}); !errors.Is(err, mmater.ErrAuthorityMismatch) {
			t.Fatalf("cross-tenant notice err=%v, want ErrAuthorityMismatch", err)
		}
		if _, err := reg.AdmitEvidenceDiff("tA", 1, mmater.EvidenceDiff{
			Schema: mmater.EvidenceDiffSchema, Tenant: "tB",
		}); !errors.Is(err, mmater.ErrAuthorityMismatch) {
			t.Fatalf("cross-tenant diff err=%v, want ErrAuthorityMismatch", err)
		}
	})

	t.Run("same_local_claim_and_room_in_distinct_tenants_remain_isolated", func(t *testing.T) {
		reg := mmater.NewRegistry()
		authA := mmater.AuthorityScope{Tenant: "tA", Subject: "s1", Principal: "reader", Purpose: "forecast"}
		authB := mmater.AuthorityScope{Tenant: "tB", Subject: "s1", Principal: "reader", Purpose: "forecast"}
		keyA := mmater.ViewKey{Tenant: "tA", Room: "shared-room", ViewID: "v1"}
		keyB := mmater.ViewKey{Tenant: "tB", Room: "shared-room", ViewID: "v1"}

		// Normalize empty Key/Config tenant from Authority.Tenant for tA.
		mvA, err := reg.Register(mmater.ViewBinding{
			Key:                mmater.ViewKey{Room: "shared-room", ViewID: "v1"},
			Config:             mmater.Config{Root: rootFS, Room: "shared-room", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          authA,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		})
		if err != nil {
			t.Fatalf("Register tA: %v", err)
		}
		mvB, err := reg.Register(mmater.ViewBinding{
			Key:                keyB,
			Config:             mmater.Config{Root: rootFS, Tenant: "tB", Room: "shared-room", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          authB,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		})
		if err != nil {
			t.Fatalf("Register tB: %v", err)
		}

		if got := reg.AffectedViews("tA", "alpha-source"); !slices.Equal(got, []mmater.ViewKey{keyA}) {
			t.Fatalf("AffectedViews(tA) = %v, want [%v]", got, keyA)
		}
		if got := reg.AffectedViews("tB", "alpha-source"); !slices.Equal(got, []mmater.ViewKey{keyB}) {
			t.Fatalf("AffectedViews(tB) = %v, want [%v]", got, keyB)
		}

		ctxA, cancelA := context.WithCancel(t.Context())
		defer cancelA()
		errA := make(chan error, 1)
		go func() { errA <- mvA.Run(ctxA) }()
		ctxB, cancelB := context.WithCancel(t.Context())
		defer cancelB()
		errB := make(chan error, 1)
		go func() { errB <- mvB.Run(ctxB) }()

		if err := reg.Approve(keyA, mmater.ReplacementApproval{
			Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: authA,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve tA: %v", err)
		}
		if err := reg.Approve(keyB, mmater.ReplacementApproval{
			Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: authB,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve tB: %v", err)
		}
		awaitNextPublish(t, "tA", mvA.Published(), errA)
		awaitNextPublish(t, "tB", mvB.Published(), errB)

		// Admit V01 evidence diff strictly for tenant tA.
		_, diff := loadV01Fixture(t)
		affected, err := reg.AdmitEvidenceDiff("tA", 1, diff)
		if err != nil {
			t.Fatalf("AdmitEvidenceDiff(tA): %v", err)
		}
		if !slices.Equal(affected, []mmater.ViewKey{keyA}) {
			t.Fatalf("affected = %v, want [%v]", affected, keyA)
		}
		if _, ok := mvA.Current(); ok {
			t.Fatal("tA must be synchronously unavailable after tA invalidation")
		}
		if _, ok := mvA.Watcher().Current(); ok {
			t.Fatal("tA raw Watcher must be synchronously unavailable after tA invalidation")
		}
		if f, ok := mvB.Current(); !ok || f.Pin != pin1 || mvB.Revoked() {
			t.Fatalf("tB MUST stay live during tA invalidation, got (%+v,%v) revoked=%v", f, ok, mvB.Revoked())
		}
		if f, ok := mvB.Watcher().Current(); !ok || f.Pin != pin1 {
			t.Fatalf("tB raw Watcher MUST stay live during tA invalidation, got (%+v,%v)", f, ok)
		}

		// Closed-key floor isolation: close tB, invalidate tA again at gen 5 rev 10, re-register tB at gen 1 rev 1.
		drainViewCleanly(t, "tB", mvB, errB, cancelB)
		if err := reg.CloseView(keyB); err != nil {
			t.Fatalf("CloseView(tB): %v", err)
		}
		if _, err := reg.AdmitInvalidations("tA", 5, []mmater.InvalidationNotice{{
			ClaimID: "alpha-source", PriorRevision: 2, CurrentRevision: 10, Stale: true, RequiresInvalidation: true,
		}}); err != nil {
			t.Fatalf("AdmitInvalidations(tA gen5): %v", err)
		}
		if _, err := reg.Register(mmater.ViewBinding{
			Key:                keyB,
			Config:             mmater.Config{Root: rootFS, Tenant: "tB", Room: "shared-room", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          authB,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		}); err != nil {
			t.Fatalf("re-Register tB at gen1 after tA invalidation failed: %v", err)
		}
		if err := reg.Approve(keyB, mmater.ReplacementApproval{
			Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: authB,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve tB gen1 rev1 after tA invalidation failed: %v", err)
		}

		// Meanwhile tA cannot approve below gen 6 or rev 10.
		if err := reg.Approve(keyA, mmater.ReplacementApproval{
			Pin: pin1, Generation: 5, PolicyRevision: "policy-v1", Authority: authA,
			ClaimRevisions: map[string]uint64{"alpha-source": 10}, RequiredInputsVerified: true,
		}); !errors.Is(err, mmater.ErrViewRevoked) {
			t.Fatalf("tA gen5 err=%v, want ErrViewRevoked", err)
		}
		if err := reg.Approve(keyA, mmater.ReplacementApproval{
			Pin: pin1, Generation: 6, PolicyRevision: "policy-v1", Authority: authA,
			ClaimRevisions: map[string]uint64{"alpha-source": 9}, RequiredInputsVerified: true,
		}); !errors.Is(err, mmater.ErrClaimRevisionMismatch) {
			t.Fatalf("tA rev9 err=%v, want ErrClaimRevisionMismatch", err)
		}

		drainViewCleanly(t, "tA", mvA, errA, cancelA)
		if err := reg.Shutdown(); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if reg.AttachedCount() != 0 {
			t.Fatalf("AttachedCount = %d, want 0", reg.AttachedCount())
		}
	})
}
