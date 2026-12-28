package mater_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

func publishSyntheticRoom(t *testing.T, dir, room, expected string, batchID string, events [12]bank.Event) string {
	t.Helper()
	pin, err := bank.Publish(dir, room, expected, []bank.Batch{{
		ID:     batchID,
		Events: events,
	}})
	if err != nil {
		t.Fatalf("bank.Publish(%s): %v", room, err)
	}
	return pin
}

func makeEventsFavoring(a, b, win int) [12]bank.Event {
	var evs [12]bank.Event
	for i := range evs {
		evs[i] = bank.Event{A: a, B: b, Outcome: win}
	}
	return evs
}

func awaitNextPublish(t *testing.T, label string, ch <-chan struct{}, runErr <-chan error) {
	t.Helper()
	select {
	case <-ch:
	case err := <-runErr:
		t.Fatalf("%s: Run exited early: %v", label, err)
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: timed out waiting for publication", label)
	}
}

func drainViewCleanly(t *testing.T, label string, v *mmater.ManagedView, runErr <-chan error, cancel context.CancelFunc) {
	t.Helper()
	defer cancel()
	deadline := time.Now().Add(2 * time.Second)
	var drainErr error
	for {
		drainErr = v.Drain(t.Context())
		if drainErr == nil || drainErr.Error() != "mater: Run has not started" || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if drainErr != nil {
		t.Fatalf("%s: Drain: %v", label, drainErr)
	}
	select {
	case err := <-runErr:
		if err != nil {
			t.Fatalf("%s: Run error after Drain: %v", label, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: timed out joining Run", label)
	}
}

func loadV01Fixture(t *testing.T) ([]byte, mmater.EvidenceDiff) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "v01-l01-evidence-diff.json"))
	if err != nil {
		t.Fatalf("read V01 fixture: %v", err)
	}
	diff, err := mmater.DecodeEvidenceDiffBytes(raw)
	if err != nil {
		t.Fatalf("DecodeEvidenceDiffBytes(v01): %v", err)
	}
	return raw, diff
}

func TestL01V01FixtureDecodeAndBoundedNegativeControls(t *testing.T) {
	raw, diff := loadV01Fixture(t)
	notices, err := mmater.MapEvidenceDiff(diff)
	if err != nil {
		t.Fatalf("MapEvidenceDiff: %v", err)
	}
	if len(notices) != 5 {
		t.Fatalf("mapped %d notices, want 5", len(notices))
	}
	gotIDs := make([]string, 0, len(notices))
	for _, n := range notices {
		gotIDs = append(gotIDs, n.ClaimID)
		if !n.RequiresInvalidation {
			t.Fatalf("expected RequiresInvalidation=true for V01 item %q", n.ClaimID)
		}
	}
	wantIDs := []string{"alpha-expiry-gate", "alpha-source", "alpha-policy", "alpha-stats", "alpha-view"}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("mapped claim IDs = %v, want %v", gotIDs, wantIDs)
	}
	if !notices[0].Expired || notices[0].Current || !notices[1].Current || notices[1].CurrentRevision != 2 {
		t.Fatalf("unexpected V01 mapped flags: n0=%+v n1=%+v", notices[0], notices[1])
	}

	// Negative controls on neutral diff decoder.
	if _, err := mmater.DecodeEvidenceDiffBytes(nil); !errors.Is(err, mmater.ErrInvalidDiff) {
		t.Fatalf("empty diff err=%v, want ErrInvalidDiff", err)
	}
	if _, err := mmater.DecodeEvidenceDiffBytes(bytes.Repeat([]byte{' '}, mmater.MaxInvalidationBytes+1)); !errors.Is(err, mmater.ErrDiffTooLarge) {
		t.Fatalf("oversize diff err=%v, want ErrDiffTooLarge", err)
	}
	wrongSchema := strings.Replace(string(raw), mmater.EvidenceDiffSchema, "vestigium/evidence-diff/v99", 1)
	if _, err := mmater.DecodeEvidenceDiffBytes([]byte(wrongSchema)); !errors.Is(err, mmater.ErrInvalidDiff) {
		t.Fatalf("wrong schema err=%v, want ErrInvalidDiff", err)
	}
	dupKey := `{"schema":"vestigium/evidence-diff/v1","schema":"vestigium/evidence-diff/v1","changes":[]}`
	if _, err := mmater.DecodeEvidenceDiffBytes([]byte(dupKey)); !errors.Is(err, mmater.ErrInvalidDiff) {
		t.Fatalf("duplicate JSON key err=%v, want ErrInvalidDiff", err)
	}
	if _, err := mmater.DecodeEvidenceDiffBytes(append(slices.Clone(raw), []byte(`{"extra":1}`)...)); !errors.Is(err, mmater.ErrInvalidDiff) {
		t.Fatalf("trailing JSON err=%v, want ErrInvalidDiff", err)
	}
	invalidUTF8 := bytes.Replace(slices.Clone(raw), []byte("alpha-view"), []byte{0xff, 0xfe, 'x'}, 1)
	if _, err := mmater.DecodeEvidenceDiffBytes(invalidUTF8); !errors.Is(err, mmater.ErrInvalidDiff) {
		t.Fatalf("invalid UTF-8 err=%v, want ErrInvalidDiff", err)
	}

	dupClaim := mmater.EvidenceDiff{
		Schema: mmater.EvidenceDiffSchema,
		Changes: []mmater.EvidenceChange{
			{ClaimID: "a", Stale: true},
			{ClaimID: "a", Expired: true},
		},
	}
	if _, err := mmater.MapEvidenceDiff(dupClaim); !errors.Is(err, mmater.ErrInvalidDiff) {
		t.Fatalf("duplicate claim_id err=%v, want ErrInvalidDiff", err)
	}
	tooMany := mmater.EvidenceDiff{
		Schema:  mmater.EvidenceDiffSchema,
		Changes: make([]mmater.EvidenceChange, mmater.MaxInvalidationChanges+1),
	}
	if _, err := mmater.MapEvidenceDiff(tooMany); !errors.Is(err, mmater.ErrDiffTooLarge) {
		t.Fatalf("excess changes err=%v, want ErrDiffTooLarge", err)
	}
}

func TestL01SelectiveSynchronousInvalidationAndReplacementGate(t *testing.T) {
	dir := t.TempDir()
	pinAlpha1 := publishSyntheticRoom(t, dir, "alpha", "", "w-alpha-1", makeEventsFavoring(1, 2, 2)) // C
	pinAlpha2 := publishSyntheticRoom(t, dir, "alpha", pinAlpha1, "w-alpha-2", func() [12]bank.Event {
		var out [12]bank.Event
		for i := range out {
			out[i] = bank.Event{A: 1, B: 2, Outcome: 0} // flips leader after enough A or fresh room
		}
		return out
	}())
	// Also test a distinct valid room snapshot in beta and gamma.
	pinAlphaFresh := publishSyntheticRoom(t, dir, "alpha-next", "", "w-alpha-fresh", makeEventsFavoring(1, 2, 0)) // A
	pinBeta1 := publishSyntheticRoom(t, dir, "beta", "", "w-beta-1", makeEventsFavoring(1, 2, 1))                 // B
	pinGamma1 := publishSyntheticRoom(t, dir, "gamma", "", "w-gamma-1", makeEventsFavoring(1, 2, 0))              // A
	_ = pinAlpha2

	rootFS := os.DirFS(dir)
	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour

	reg := mmater.NewRegistry()
	authAlpha := mmater.AuthorityScope{Tenant: "t1", Subject: "alpha-sub", Principal: "reader", Purpose: "forecast"}
	authBeta := mmater.AuthorityScope{Tenant: "t1", Subject: "beta-sub", Principal: "reader", Purpose: "forecast"}
	authGamma := mmater.AuthorityScope{Tenant: "t1", Subject: "gamma-sub", Principal: "reader", Purpose: "forecast"}

	keyAlpha := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "alpha-proj"}
	keyBeta := mmater.ViewKey{Tenant: "t1", Room: "beta", ViewID: "beta-proj"}
	keyGamma := mmater.ViewKey{Tenant: "t1", Room: "gamma", ViewID: "gamma-proj"}

	mvAlpha, err := reg.Register(mmater.ViewBinding{
		Key:                keyAlpha,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          authAlpha,
		ExpectedGeneration: 1,
		Claims: []mmater.ClaimRef{
			{ClaimID: "alpha-source", Revision: 1, Required: true},
			{ClaimID: "alpha-expiry-gate", Revision: 1, Required: true},
		},
		Dependencies: []string{"alpha-policy", "alpha-stats", "alpha-view"},
	})
	if err != nil {
		t.Fatalf("Register(alpha): %v", err)
	}
	mvBeta, err := reg.Register(mmater.ViewBinding{
		Key:                keyBeta,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "beta", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          authBeta,
		ExpectedGeneration: 1,
		Claims:             []mmater.ClaimRef{{ClaimID: "beta-source", Revision: 1, Required: true}},
	})
	if err != nil {
		t.Fatalf("Register(beta): %v", err)
	}
	mvGamma, err := reg.Register(mmater.ViewBinding{
		Key:                keyGamma,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "gamma", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          authGamma,
		ExpectedGeneration: 1,
		Claims:             []mmater.ClaimRef{{ClaimID: "gamma-source", Revision: 1, Required: true}},
	})
	if err != nil {
		t.Fatalf("Register(gamma): %v", err)
	}

	if reg.AttachedCount() != 3 {
		t.Fatalf("AttachedCount = %d, want 3", reg.AttachedCount())
	}
	if got := reg.AffectedViews("t1", "alpha-source"); !slices.Equal(got, []mmater.ViewKey{keyAlpha}) {
		t.Fatalf("AffectedViews(alpha-source) = %v, want [%v]", got, keyAlpha)
	}
	if got := reg.AffectedViews("t1", "alpha-policy"); !slices.Equal(got, []mmater.ViewKey{keyAlpha}) {
		t.Fatalf("AffectedViews(alpha-policy) = %v, want [%v]", got, keyAlpha)
	}

	baseCtx := t.Context()
	runView := func(mv *mmater.ManagedView) (<-chan error, context.CancelFunc) {
		c, cancel := context.WithCancel(baseCtx)
		ch := make(chan error, 1)
		go func() { ch <- mv.Run(c) }()
		return ch, cancel
	}
	errAlpha, cancelAlpha := runView(mvAlpha)
	defer cancelAlpha()
	errBeta, cancelBeta := runView(mvBeta)
	defer cancelBeta()
	errGamma, cancelGamma := runView(mvGamma)
	defer cancelGamma()

	if err := reg.Approve(keyAlpha, mmater.ReplacementApproval{
		Pin: pinAlpha1, Generation: 1, PolicyRevision: "policy-v1", Authority: authAlpha,
		ClaimRevisions: map[string]uint64{"alpha-source": 1, "alpha-expiry-gate": 1}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve(alpha gen1): %v", err)
	}
	if err := reg.Approve(keyBeta, mmater.ReplacementApproval{
		Pin: pinBeta1, Generation: 1, PolicyRevision: "policy-v1", Authority: authBeta,
		ClaimRevisions: map[string]uint64{"beta-source": 1}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve(beta gen1): %v", err)
	}
	if err := reg.Approve(keyGamma, mmater.ReplacementApproval{
		Pin: pinGamma1, Generation: 1, PolicyRevision: "policy-v1", Authority: authGamma,
		ClaimRevisions: map[string]uint64{"gamma-source": 1}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve(gamma gen1): %v", err)
	}

	awaitNextPublish(t, "alpha initial", mvAlpha.Published(), errAlpha)
	awaitNextPublish(t, "beta initial", mvBeta.Published(), errBeta)
	awaitNextPublish(t, "gamma initial", mvGamma.Published(), errGamma)

	if f, ok := mvAlpha.Current(); !ok || f.Prediction != "C" {
		t.Fatalf("alpha initial Current = (%+v, %v), want C", f, ok)
	}

	// Admit V01 diff: alpha MUST synchronously become unavailable at admission; beta & gamma MUST stay available.
	_, diff := loadV01Fixture(t)
	affected, err := reg.AdmitEvidenceDiff("t1", 1, diff)
	if err != nil {
		t.Fatalf("AdmitEvidenceDiff: %v", err)
	}
	if !slices.Equal(affected, []mmater.ViewKey{keyAlpha}) {
		t.Fatalf("affected views = %v, want [%v]", affected, keyAlpha)
	}
	if f, ok := mvAlpha.Current(); ok {
		t.Fatalf("alpha MUST be unavailable synchronously after admission, got %+v", f)
	}
	if !mvAlpha.Revoked() || mvAlpha.RevokedGeneration() != 1 {
		t.Fatalf("alpha Revoked=%v RevokedGen=%d, want true, 1", mvAlpha.Revoked(), mvAlpha.RevokedGeneration())
	}
	if f, ok := mvBeta.Current(); !ok || f.Prediction != "B" {
		t.Fatalf("beta MUST stay available during alpha invalidation, got (%+v, %v)", f, ok)
	}
	if f, ok := mvGamma.Current(); !ok || f.Prediction != "A" {
		t.Fatalf("gamma MUST stay available during alpha invalidation, got (%+v, %v)", f, ok)
	}

	// Replacement refused until ALL required inputs and new pin are verified.
	badApprovals := []struct {
		name string
		app  mmater.ReplacementApproval
		want error
	}{
		{
			name: "unverified_inputs",
			app: mmater.ReplacementApproval{
				Pin: pinAlpha1, Generation: 2, PolicyRevision: "policy-v1", Authority: authAlpha,
				ClaimRevisions: map[string]uint64{"alpha-source": 2, "alpha-expiry-gate": 2}, RequiredInputsVerified: false,
			},
			want: mmater.ErrInputsUnverified,
		},
		{
			name: "policy_mismatch",
			app: mmater.ReplacementApproval{
				Pin: pinAlpha1, Generation: 2, PolicyRevision: "policy-v2", Authority: authAlpha,
				ClaimRevisions: map[string]uint64{"alpha-source": 2, "alpha-expiry-gate": 2}, RequiredInputsVerified: true,
			},
			want: mmater.ErrPolicyMismatch,
		},
		{
			name: "authority_mismatch",
			app: mmater.ReplacementApproval{
				Pin: pinAlpha1, Generation: 2, PolicyRevision: "policy-v1",
				Authority:      mmater.AuthorityScope{Tenant: "t1", Subject: "other", Principal: "reader", Purpose: "forecast"},
				ClaimRevisions: map[string]uint64{"alpha-source": 2, "alpha-expiry-gate": 2}, RequiredInputsVerified: true,
			},
			want: mmater.ErrAuthorityMismatch,
		},
		{
			name: "stale_claim_revision_from_v01",
			app: mmater.ReplacementApproval{
				Pin: pinAlpha1, Generation: 2, PolicyRevision: "policy-v1", Authority: authAlpha,
				ClaimRevisions: map[string]uint64{"alpha-source": 1, "alpha-expiry-gate": 1}, RequiredInputsVerified: true,
			},
			want: mmater.ErrClaimRevisionMismatch,
		},
		{
			name: "current_pointer_rejected",
			app: mmater.ReplacementApproval{
				Pin: "current", Generation: 2, PolicyRevision: "policy-v1", Authority: authAlpha,
				ClaimRevisions: map[string]uint64{"alpha-source": 2, "alpha-expiry-gate": 2}, RequiredInputsVerified: true,
			},
			want: mmater.ErrInvalidPin,
		},
		{
			name: "missing_hex_pin_rejected",
			app: mmater.ReplacementApproval{
				Pin: strings.Repeat("0", 64), Generation: 2, PolicyRevision: "policy-v1", Authority: authAlpha,
				ClaimRevisions: map[string]uint64{"alpha-source": 2, "alpha-expiry-gate": 2}, RequiredInputsVerified: true,
			},
			want: mmater.ErrInvalidPin,
		},
		{
			name: "wrong_room_pin_rejected",
			app: mmater.ReplacementApproval{
				Pin: pinAlphaFresh, Generation: 2, PolicyRevision: "policy-v1", Authority: authAlpha,
				ClaimRevisions: map[string]uint64{"alpha-source": 2, "alpha-expiry-gate": 2}, RequiredInputsVerified: true,
			},
			want: mmater.ErrInvalidPin,
		},
	}
	for _, tc := range badApprovals {
		if err := reg.Approve(keyAlpha, tc.app); !errors.Is(err, tc.want) {
			t.Fatalf("%s: Approve err=%v, want %v", tc.name, err, tc.want)
		}
		if _, ok := mvAlpha.Current(); ok {
			t.Fatalf("%s: refused replacement must leave alpha unavailable", tc.name)
		}
	}

	// Publish valid replacement once all inputs and new pin are verified.
	pinAlphaB := publishSyntheticRoom(t, dir, "alpha", pinAlpha2, "w-alpha-3", makeEventsFavoring(1, 2, 0))
	if err := reg.Approve(keyAlpha, mmater.ReplacementApproval{
		Pin: pinAlphaB, Generation: 2, PolicyRevision: "policy-v1", Authority: authAlpha,
		ClaimRevisions: map[string]uint64{"alpha-source": 2, "alpha-expiry-gate": 2}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("verified replacement Approve failed: %v", err)
	}
	awaitNextPublish(t, "alpha replacement", mvAlpha.Published(), errAlpha)
	if f, ok := mvAlpha.Current(); !ok || f.Pin != pinAlphaB || mvAlpha.Generation() != 2 {
		t.Fatalf("alpha replacement Current = (%+v, %v) gen=%d", f, ok, mvAlpha.Generation())
	}

	drainViewCleanly(t, "alpha", mvAlpha, errAlpha, cancelAlpha)
	drainViewCleanly(t, "beta", mvBeta, errBeta, cancelBeta)
	drainViewCleanly(t, "gamma", mvGamma, errGamma, cancelGamma)
	if err := reg.Shutdown(); err != nil {
		t.Fatalf("Registry.Shutdown: %v", err)
	}
	if reg.AttachedCount() != 0 {
		t.Fatalf("AttachedCount after Shutdown = %d, want 0", reg.AttachedCount())
	}
}

func TestL01GenerationRollbackCannotRemoveRevocations(t *testing.T) {
	dir := t.TempDir()
	pin1 := publishSyntheticRoom(t, dir, "alpha", "", "w1", makeEventsFavoring(1, 2, 2))
	rootFS := os.DirFS(dir)
	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour

	reg := mmater.NewRegistry()
	auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
	key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "alpha-rollback"}

	mv, err := reg.Register(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 2,
		Claims:             []mmater.ClaimRef{{ClaimID: "claim-a", Revision: 1, Required: true}},
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- mv.Run(runCtx) }()

	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"claim-a": 1}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("initial Approve gen2: %v", err)
	}
	awaitNextPublish(t, "gen2", mv.Published(), runErr)

	// Revoke at generation 2.
	if _, err := reg.AdmitInvalidations("t1", 2, []mmater.InvalidationNotice{{
		ClaimID: "claim-a", Stale: true, PriorRevision: 1, CurrentRevision: 2, RequiresInvalidation: true,
	}}); err != nil {
		t.Fatalf("AdmitInvalidations: %v", err)
	}
	if _, ok := mv.Current(); ok {
		t.Fatal("expected unavailable after revocation")
	}

	// Rollback attempt to generation 1 MUST be refused and NEVER clear revocation.
	err = reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"claim-a": 2}, RequiredInputsVerified: true,
	})
	if !errors.Is(err, mmater.ErrGenerationRollback) {
		t.Fatalf("rollback Approve err=%v, want ErrGenerationRollback", err)
	}
	// Equal generation 2 attempt MUST also stay refused.
	err = reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"claim-a": 2}, RequiredInputsVerified: true,
	})
	if !errors.Is(err, mmater.ErrViewRevoked) {
		t.Fatalf("equal-gen Approve err=%v, want ErrViewRevoked", err)
	}
	if !mv.Revoked() || mv.RevokedGeneration() != 2 {
		t.Fatalf("revocation lost after rollback attempt: revoked=%v revGen=%d", mv.Revoked(), mv.RevokedGeneration())
	}

	// Even Replace with generation <= 2 must be rejected cleanly.
	_, repErr := reg.Replace(mmater.ViewBinding{
		Key:                key,
		Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
		PolicyRevision:     "policy-v1",
		Authority:          auth,
		ExpectedGeneration: 2,
		Claims:             []mmater.ClaimRef{{ClaimID: "claim-a", Revision: 2, Required: true}},
	})
	if !errors.Is(repErr, mmater.ErrGenerationRollback) {
		t.Fatalf("Replace rollback err=%v, want ErrGenerationRollback", repErr)
	}

	// Only strictly newer verified generation 3 recovers.
	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin1, Generation: 3, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"claim-a": 2}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve gen3: %v", err)
	}
	awaitNextPublish(t, "gen3 recovery", mv.Published(), runErr)
	if f, ok := mv.Current(); !ok || f.Prediction != "C" || mv.Generation() != 3 {
		t.Fatalf("gen3 recovery Current=(%+v,%v) gen=%d", f, ok, mv.Generation())
	}

	drainViewCleanly(t, "rollback", mv, runErr, cancel)
	if err := reg.Shutdown(); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if reg.AttachedCount() != 0 {
		t.Fatalf("AttachedCount = %d, want 0", reg.AttachedCount())
	}
}

func TestL01InFlightChangeABAFencingAndLateResultAfterDetach(t *testing.T) {
	dir := t.TempDir()
	pinA := publishSyntheticRoom(t, dir, "alpha", "", "writer-a", makeEventsFavoring(1, 2, 0)) // A
	pinB := publishSyntheticRoom(t, dir, "alpha", pinA, "writer-b", makeEventsFavoring(1, 2, 2))
	// Create an independent single-batch room snapshot where B wins cleanly so A != B visually too.
	pinBOnly := publishSyntheticRoom(t, dir, "bravo", "", "writer-bonly", makeEventsFavoring(1, 2, 1))
	_ = pinBOnly
	rootFS := os.DirFS(dir)
	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour

	t.Run("change_during_read_prevents_old_publication", func(t *testing.T) {
		reg := mmater.NewRegistry()
		auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "mid-read"}

		readEntered := make(chan struct{}, 1)
		releaseRead := make(chan struct{})
		var pubCount atomic.Int32
		var callNum atomic.Int32

		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			AfterRead: func(ctx context.Context, _ string) error {
				if callNum.Add(1) == 1 {
					select {
					case readEntered <- struct{}{}:
					default:
					}
					select {
					case <-releaseRead:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				return nil
			},
			OnPublish: func(_ materrt.Guard, _ mmater.Forecast) {
				pubCount.Add(1)
			},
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
			t.Fatalf("Approve: %v", err)
		}

		select {
		case <-readEntered:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for read barrier")
		}

		// Invalidate synchronously while AfterRead is paused!
		if _, err := reg.AdmitInvalidations("t1", 1, []mmater.InvalidationNotice{{
			ClaimID: "alpha-source", PriorRevision: 1, CurrentRevision: 2, Stale: true, RequiresInvalidation: true,
		}}); err != nil {
			t.Fatalf("AdmitInvalidations: %v", err)
		}
		close(releaseRead)

		drainViewCleanly(t, "mid-read", mv, runErr, cancel)
		if pubCount.Load() != 0 {
			t.Fatalf("stale read published %d times, want 0", pubCount.Load())
		}
		if _, ok := mv.Current(); ok {
			t.Fatal("stale read must not populate Current()")
		}
		if err := reg.Shutdown(); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if reg.AttachedCount() != 0 {
			t.Fatalf("AttachedCount = %d, want 0", reg.AttachedCount())
		}
	})

	t.Run("ABA_pin_sequence_fences_stale_A_and_publishes_B_then_fresh_A", func(t *testing.T) {
		reg := mmater.NewRegistry()
		auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "aba"}

		pass1Entered := make(chan struct{}, 1)
		releasePass1 := make(chan struct{})
		var mu sync.Mutex
		var published []mmater.Forecast
		pubSig := make(chan mmater.Forecast, 8)
		var callNum atomic.Int32

		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			AfterRead: func(ctx context.Context, pin string) error {
				if callNum.Add(1) == 1 && pin == pinA {
					select {
					case pass1Entered <- struct{}{}:
					default:
					}
					select {
					case <-releasePass1:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				return nil
			},
			OnPublish: func(_ materrt.Guard, f mmater.Forecast) {
				mu.Lock()
				published = append(published, f)
				mu.Unlock()
				pubSig <- f
			},
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runErr := make(chan error, 1)
		go func() { runErr <- mv.Run(ctx) }()

		// Step A(1): paused in AfterRead.
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pinA, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve A1: %v", err)
		}
		<-pass1Entered

		// Step B(2): supersede paused A(1) with B before A(1) resumes.
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pinB, Generation: 2, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve B2: %v", err)
		}
		close(releasePass1)

		var gotB mmater.Forecast
		select {
		case gotB = <-pubSig:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for B publish")
		}
		if gotB.Pin != pinB {
			t.Fatalf("first published pin = %s, want %s (stale A must not publish)", gotB.Pin, pinB)
		}

		// Step A(3): re-approve pinA at fresh generation 3 and verify it publishes under new generation.
		if err := reg.Approve(key, mmater.ReplacementApproval{
			Pin: pinA, Generation: 3, PolicyRevision: "policy-v1", Authority: auth,
			ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
		}); err != nil {
			t.Fatalf("Approve A3: %v", err)
		}
		var gotA3 mmater.Forecast
		select {
		case gotA3 = <-pubSig:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for A3 publish")
		}
		if gotA3.Pin != pinA {
			t.Fatalf("second published pin = %s, want %s", gotA3.Pin, pinA)
		}

		drainViewCleanly(t, "aba", mv, runErr, cancel)
		mu.Lock()
		nPub := len(published)
		mu.Unlock()
		if nPub != 2 {
			t.Fatalf("published count = %d (%+v), want exactly 2 ([B, A3])", nPub, published)
		}
		if err := reg.Shutdown(); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if reg.AttachedCount() != 0 {
			t.Fatalf("AttachedCount = %d, want 0", reg.AttachedCount())
		}
	})

	t.Run("late_result_after_detachment_and_replace_zero_retained_subscriptions", func(t *testing.T) {
		reg := mmater.NewRegistry()
		auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
		key := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "detach-late"}

		readEntered := make(chan struct{}, 1)
		releaseRead := make(chan struct{})
		var pubCount atomic.Int32

		mv, err := reg.Register(mmater.ViewBinding{
			Key:                key,
			Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
			AfterRead: func(ctx context.Context, _ string) error {
				select {
				case readEntered <- struct{}{}:
				default:
				}
				select {
				case <-releaseRead:
				case <-ctx.Done():
					return ctx.Err()
				}
				return nil
			},
			OnPublish: func(_ materrt.Guard, _ mmater.Forecast) {
				pubCount.Add(1)
			},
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
			t.Fatalf("Approve: %v", err)
		}
		<-readEntered

		// Detach view via CloseView while read is in flight.
		if err := reg.CloseView(key); err != nil {
			t.Fatalf("CloseView: %v", err)
		}
		if reg.AttachedCount() != 0 {
			t.Fatalf("AttachedCount immediately after CloseView = %d, want 0", reg.AttachedCount())
		}
		close(releaseRead)

		drainViewCleanly(t, "detach-late", mv, runErr, cancel)
		if pubCount.Load() != 0 {
			t.Fatalf("late detached result published %d times, want 0", pubCount.Load())
		}
		if _, ok := mv.Current(); ok {
			t.Fatal("closed view must report unavailable")
		}
		if reg.AttachedCount() != 0 {
			t.Fatalf("AttachedCount after shutdown = %d, want 0", reg.AttachedCount())
		}

		// Also verify Replace detaches old view cleanly before attaching replacement.
		keyRep := mmater.ViewKey{Tenant: "t1", Room: "alpha", ViewID: "replace-view"}
		_, err = reg.Register(mmater.ViewBinding{
			Key:                keyRep,
			Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 1,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		})
		if err != nil {
			t.Fatalf("Register(replace-view): %v", err)
		}
		if reg.AttachedCount() != 1 {
			t.Fatalf("AttachedCount before Replace = %d, want 1", reg.AttachedCount())
		}
		if _, err := reg.Replace(mmater.ViewBinding{
			Key:                keyRep,
			Config:             mmater.Config{Root: rootFS, Tenant: "t1", Room: "alpha", X: 1, Y: 2, Limits: lim},
			PolicyRevision:     "policy-v1",
			Authority:          auth,
			ExpectedGeneration: 2,
			Claims:             []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 2, Required: true}},
		}); err != nil {
			t.Fatalf("Replace: %v", err)
		}
		if reg.AttachedCount() != 1 {
			t.Fatalf("AttachedCount after Replace = %d, want 1 (old detached)", reg.AttachedCount())
		}
		if err := reg.Shutdown(); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if reg.AttachedCount() != 0 {
			t.Fatalf("AttachedCount after Shutdown = %d, want 0", reg.AttachedCount())
		}
	})
}

func TestL01SupportLedgerSeparationCorrectionAndRebuildEquivalence(t *testing.T) {
	dir := t.TempDir()
	var events [12]bank.Event
	// 11 events at (1,2) outcome C (index 2), 1 event at (1,2) outcome A (index 0); we'll test correction inside ledger.
	for i := 0; i < 10; i++ {
		events[i] = bank.Event{A: 1, B: 2, Outcome: 2}
	}
	events[10] = bank.Event{A: 1, B: 2, Outcome: 0}
	events[11] = bank.Event{A: 2, B: 0, Outcome: 1}

	pin := publishSyntheticRoom(t, dir, "support-room", "", "writer-01", events)
	rootFS := os.DirFS(dir)
	reader, err := bank.Open(rootFS, "support-room", pin)
	if err != nil {
		t.Fatalf("bank.Open: %v", err)
	}

	// Clean ledger matching disk snapshot after one event correction + duplicate + forecast exclusion.
	cleanLedger := mmater.NewSupportLedger()
	for i := 0; i < 10; i++ {
		res, err := cleanLedger.Ingest(mmater.ObservationEvent{
			EventID: "ev-0" + string(rune('a'+i)), Kind: mmater.KindObserved,
			A: 1, B: 2, Outcome: 2, Revision: 1, SourceClaim: "alpha-source", Digest: "sha-1",
		})
		if err != nil || res.Action != mmater.ActionAcceptObserved {
			t.Fatalf("ingest %d: %+v err=%v", i, res, err)
		}
	}
	// Initial event at (1,2,1), then corrected once to (1,2,0) matching disk event[10].
	if res, err := cleanLedger.Ingest(mmater.ObservationEvent{
		EventID: "ev-0k-v1", Kind: mmater.KindObserved, A: 1, B: 2, Outcome: 1, Revision: 1, SourceClaim: "alpha-source", Digest: "sha-k1",
	}); err != nil || res.Action != mmater.ActionAcceptObserved {
		t.Fatalf("ingest ev-0k-v1: %+v err=%v", res, err)
	}
	if res, err := cleanLedger.Ingest(mmater.ObservationEvent{
		EventID: "ev-0k-v2", Kind: mmater.KindCorrection, A: 1, B: 2, Outcome: 0, Revision: 2, SupersedesID: "ev-0k-v1", SourceClaim: "alpha-source", Digest: "sha-k2",
	}); err != nil || res.Action != mmater.ActionAcceptCorrection {
		t.Fatalf("correction ev-0k-v2: %+v err=%v", res, err)
	}
	if res, err := cleanLedger.Ingest(mmater.ObservationEvent{
		EventID: "ev-0l", Kind: mmater.KindObserved, A: 2, B: 0, Outcome: 1, Revision: 1, SourceClaim: "alpha-source", Digest: "sha-l1",
	}); err != nil || res.Action != mmater.ActionAcceptObserved {
		t.Fatalf("ingest ev-0l: %+v err=%v", res, err)
	}
	// Source duplicate & forecast must not alter counts.
	if res, err := cleanLedger.Ingest(mmater.ObservationEvent{
		EventID: "ev-0l", Kind: mmater.KindObserved, A: 2, B: 0, Outcome: 1, Revision: 1, SourceClaim: "alpha-source", Digest: "sha-l1",
	}); err != nil || res.Action != mmater.ActionSourceDuplicate {
		t.Fatalf("duplicate ev-0l: %+v err=%v", res, err)
	}
	if res, err := cleanLedger.Ingest(mmater.ObservationEvent{
		EventID: "fc-99", Kind: mmater.KindForecast, A: 1, B: 2, Outcome: 0, Revision: 99, SourceClaim: "alpha-forecast",
	}); err != nil || res.Action != mmater.ActionExcludedForecast {
		t.Fatalf("forecast fc-99: %+v err=%v", res, err)
	}

	c := cleanLedger.Counters()
	if c.SupersededEvents != 1 || c.SourceDuplicates != 1 || c.ExcludedForecasts != 1 || c.ContestedInputs != 0 || c.ActiveObserved != 12 {
		t.Fatalf("unexpected clean counters: %+v", c)
	}
	revs := cleanLedger.Revisions()
	if revs["ev-0k-v1"].SupersededBy != "ev-0k-v2" || revs["ev-0k-v2"].SupersedesID != "ev-0k-v1" {
		t.Fatalf("revision metadata mismatch: %+v", revs)
	}
	if err := cleanLedger.VerifyEquivalence(); err != nil {
		t.Fatalf("VerifyEquivalence: %v", err)
	}
	if err := cleanLedger.VerifyAgainstSnapshot(reader); err != nil {
		t.Fatalf("VerifyAgainstSnapshot: %v", err)
	}
	dec, cell, err := cleanLedger.CellSupportDecision(1, 2)
	if err != nil || dec.Abstain || dec.Leader != 2 || cell != [3]int{1, 0, 10} {
		t.Fatalf("CellSupportDecision(1,2) = (%+v, %v, %v), want leader C [1 0 10]", dec, cell, err)
	}

	// Negative control 1: second correction attempting to supersede same predecessor -> contested, abstain!
	if res, err := cleanLedger.Ingest(mmater.ObservationEvent{
		EventID: "ev-0k-v3", Kind: mmater.KindCorrection, A: 1, B: 2, Outcome: 1, Revision: 3, SupersedesID: "ev-0k-v1",
	}); err != nil || res.Action != mmater.ActionContested {
		t.Fatalf("double correction must be contested, got %+v err=%v", res, err)
	}
	if cleanLedger.Counters().ContestedInputs != 1 {
		t.Fatalf("ContestedInputs = %d, want 1", cleanLedger.Counters().ContestedInputs)
	}
	if dec, _, _ := cleanLedger.CellSupportDecision(1, 2); !dec.Abstain || dec.Reason != "unavailable" {
		t.Fatalf("contested ledger must abstain unavailable, got %+v", dec)
	}
	// Verify bound view refuses/abstains on contested or missing support.
	reg := mmater.NewRegistry()
	auth := mmater.AuthorityScope{Tenant: "t1", Subject: "s1", Principal: "reader", Purpose: "forecast"}
	key := mmater.ViewKey{Tenant: "t1", Room: "support-room", ViewID: "ledger-bound"}
	lim := mmater.DefaultLimits()
	lim.Reconcile = time.Hour
	if _, err := reg.Register(mmater.ViewBinding{
		Key: key, Config: mmater.Config{Root: rootFS, Tenant: "t1", Room: "support-room", X: 1, Y: 2, Limits: lim},
		PolicyRevision: "policy-v1", Authority: auth, ExpectedGeneration: 1,
		Claims: []mmater.ClaimRef{{ClaimID: "alpha-source", Revision: 1, Required: true}},
		Ledger: cleanLedger,
	}); err != nil {
		t.Fatalf("Register ledger view: %v", err)
	}
	if err := reg.Approve(key, mmater.ReplacementApproval{
		Pin: pin, Generation: 1, PolicyRevision: "policy-v1", Authority: auth,
		ClaimRevisions: map[string]uint64{"alpha-source": 1}, RequiredInputsVerified: true,
	}); !errors.Is(err, mmater.ErrSupportUnreconstructible) {
		t.Fatalf("Approve contested ledger err=%v, want ErrSupportUnreconstructible", err)
	}
	_ = reg.Shutdown()

	// Negative control 2: missing support fails closed to unavailable abstention.
	missingLedger := mmater.NewSupportLedger()
	_, _ = missingLedger.Ingest(mmater.ObservationEvent{
		EventID: "ev-1", Kind: mmater.KindObserved, A: 1, B: 2, Outcome: 2, Revision: 1,
	})
	missingLedger.MarkMissingSupport()
	if dec, _, _ := missingLedger.CellSupportDecision(1, 2); !dec.Abstain || dec.Reason != "unavailable" {
		t.Fatalf("missing support must abstain unavailable, got %+v", dec)
	}
	if err := missingLedger.VerifyEquivalence(); !errors.Is(err, mmater.ErrSupportUnreconstructible) {
		t.Fatalf("missing support VerifyEquivalence err=%v, want ErrSupportUnreconstructible", err)
	}

	// Negative control 3: count drift against active observation set fails closed.
	driftLedger := mmater.NewSupportLedger()
	_, _ = driftLedger.Ingest(mmater.ObservationEvent{
		EventID: "ev-1", Kind: mmater.KindObserved, A: 1, B: 2, Outcome: 2, Revision: 1,
	})
	driftLedger.CorruptIncrementalCountForTest(0, 999)
	if err := driftLedger.VerifyEquivalence(); !errors.Is(err, mmater.ErrSupportUnreconstructible) {
		t.Fatalf("corrupt count VerifyEquivalence err=%v, want ErrSupportUnreconstructible", err)
	}
}

func TestL01WireCompatibilityAndL02SyntheticSupportHandoff(t *testing.T) {
	if mmater.SnapshotBound != 4096 {
		t.Fatalf("SnapshotBound = %d, want 4096", mmater.SnapshotBound)
	}

	// Verify exact JSON wire compatibility for abstention ("prediction":null) across all 3 abstention reasons.
	for _, reason := range []string{"unseen", "tie", "unavailable"} {
		f := mmater.Forecast{Pin: strings.Repeat("a", 64), Room: "test", X: 1, Y: 2, Reason: reason}
		b, err := json.Marshal(f)
		if err != nil {
			t.Fatalf("marshal %s: %v", reason, err)
		}
		if !strings.Contains(string(b), `"prediction":null`) {
			t.Fatalf("%s wire JSON = %s, want explicit prediction:null", reason, b)
		}
	}

	// Standalone NewWatcher still attaches before approval and leaves 0 retained subscriptions after Drain.
	dir := t.TempDir()
	var evs [12]bank.Event
	for i := 0; i < 8; i++ {
		evs[i] = bank.Event{A: 1, B: 2, Outcome: 2}
	}
	for i := 8; i < 12; i++ {
		evs[i] = bank.Event{A: 1, B: 2, Outcome: 0}
	}
	pin := publishSyntheticRoom(t, dir, "l01-handoff-room", "", "handoff-writer-01", evs)
	w, err := mmater.NewWatcher(mmater.Config{
		Root:   os.DirFS(dir),
		Tenant: "t1",
		Room:   "l01-handoff-room",
		X:      1,
		Y:      2,
		Limits: mmater.DefaultLimits(),
	})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	if w.AttachedCount() != 1 {
		t.Fatalf("AttachedCount before Run = %d, want 1", w.AttachedCount())
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- w.Run(ctx) }()
	w.Approve(pin)
	awaitNextPublish(t, "standalone handoff", w.Published(), runErr)
	if f, ok := w.Current(); !ok || f.Prediction != "C" || f.Reason != "leader" {
		t.Fatalf("standalone Current = (%+v,%v), want C/leader", f, ok)
	}
	if err := w.Drain(t.Context()); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if err := <-runErr; err != nil {
		t.Fatalf("Run: %v", err)
	}
	cancel()
	_ = w.Close()
	if w.AttachedCount() != 0 {
		t.Fatalf("AttachedCount after shutdown = %d, want 0", w.AttachedCount())
	}

	// Build and verify deterministic L01 -> L02 synthetic support handoff matching testdata/l01-l02-support-handoff.json.
	ledger := mmater.NewSupportLedger()
	for i := 0; i < 8; i++ {
		_, err := ledger.Ingest(mmater.ObservationEvent{
			EventID:     "h-obs-" + string(rune('a'+i)),
			Kind:        mmater.KindObserved,
			A:           1,
			B:           2,
			Outcome:     2,
			Revision:    1,
			SourceClaim: "alpha-source",
			Digest:      "h-sha-c",
		})
		if err != nil {
			t.Fatalf("ingest %d: %v", i, err)
		}
	}
	for i := 8; i < 12; i++ {
		_, err := ledger.Ingest(mmater.ObservationEvent{
			EventID:     "h-obs-" + string(rune('a'+i)),
			Kind:        mmater.KindObserved,
			A:           1,
			B:           2,
			Outcome:     0,
			Revision:    1,
			SourceClaim: "alpha-expiry-gate",
			Digest:      "h-sha-a",
		})
		if err != nil {
			t.Fatalf("ingest %d: %v", i, err)
		}
	}
	// Record non-polluting duplicate and forecast metadata cleanly in handoff counters.
	_, _ = ledger.Ingest(mmater.ObservationEvent{
		EventID: "h-obs-a", Kind: mmater.KindObserved, A: 1, B: 2, Outcome: 2, Revision: 1, SourceClaim: "alpha-source", Digest: "h-sha-c",
	})
	_, _ = ledger.Ingest(mmater.ObservationEvent{
		EventID: "h-forecast-1", Kind: mmater.KindForecast, A: 1, B: 2, Outcome: 0, Revision: 1, SourceClaim: "alpha-forecast",
	})

	snap, err := bank.Open(os.DirFS(dir), "l01-handoff-room", pin)
	if err != nil {
		t.Fatalf("bank.Open: %v", err)
	}
	if err := ledger.VerifyAgainstSnapshot(snap); err != nil {
		t.Fatalf("VerifyAgainstSnapshot: %v", err)
	}

	// Apply 3 corrections to alpha-source (C -> A) so cell (1,2) shifts from [4, 0, 8] to [7, 0, 5] (leader "A").
	for i := 0; i < 3; i++ {
		id := "h-obs-" + string(rune('a'+i))
		out, err := ledger.Ingest(mmater.ObservationEvent{
			EventID:      id + "-v2",
			Kind:         mmater.KindCorrection,
			A:            1,
			B:            2,
			Outcome:      0,
			Revision:     2,
			SupersedesID: id,
			SourceClaim:  "alpha-source",
			Digest:       "h-sha-a-v2",
		})
		if err != nil || out.Action != mmater.ActionAcceptCorrection {
			t.Fatalf("correction %d = (%+v, %v), want accept_correction", i, out, err)
		}
	}
	if err := ledger.VerifyAgainstSnapshot(snap); !errors.Is(err, mmater.ErrSupportSnapshotMismatch) {
		t.Fatalf("pre-correction VerifyAgainstSnapshot err=%v, want ErrSupportSnapshotMismatch", err)
	}

	// Rebuild fresh immutable snapshot matching the post-correction accepted observed set (7 A, 5 C).
	var correctedEvs [12]bank.Event
	for i := 0; i < 7; i++ {
		correctedEvs[i] = bank.Event{A: 1, B: 2, Outcome: 0}
	}
	for i := 7; i < 12; i++ {
		correctedEvs[i] = bank.Event{A: 1, B: 2, Outcome: 2}
	}
	rebuildDir := t.TempDir()
	correctedPin := publishSyntheticRoom(t, rebuildDir, "l01-handoff-room", "", "handoff-writer-02", correctedEvs)
	if correctedPin == pin {
		t.Fatal("rebuilt corrected pin must differ from pre-correction pin")
	}
	for _, ext := range []string{".json", ".ids"} {
		raw, err := os.ReadFile(filepath.Join(rebuildDir, "l01-handoff-room", correctedPin+ext))
		if err != nil {
			t.Fatalf("read rebuilt %s: %v", ext, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "l01-handoff-room", correctedPin+ext), raw, 0o600); err != nil {
			t.Fatalf("copy rebuilt %s: %v", ext, err)
		}
	}
	correctedSnap, err := bank.Open(os.DirFS(dir), "l01-handoff-room", correctedPin)
	if err != nil {
		t.Fatalf("bank.Open(correctedPin): %v", err)
	}
	if err := ledger.VerifyAgainstSnapshot(correctedSnap); err != nil {
		t.Fatalf("VerifyAgainstSnapshot(correctedSnap): %v", err)
	}

	binding := mmater.ViewBinding{
		Key:                mmater.ViewKey{Tenant: "t1", Room: "l01-handoff-room", ViewID: "l01-handoff-view"},
		Config:             mmater.Config{Root: os.DirFS(dir), Tenant: "t1", Room: "l01-handoff-room", X: 1, Y: 2, Limits: mmater.DefaultLimits()},
		PolicyRevision:     "l01-policy-v1",
		Authority:          mmater.AuthorityScope{Tenant: "t1", Subject: "alpha-sub", Principal: "reader", Purpose: "handoff"},
		ExpectedGeneration: 2,
		Claims: []mmater.ClaimRef{
			{ClaimID: "alpha-expiry-gate", Revision: 2, Required: true},
			{ClaimID: "alpha-source", Revision: 2, Required: true},
		},
		Ledger: ledger,
	}
	reg := mmater.NewRegistry()
	if _, err := reg.Register(binding); err != nil {
		t.Fatalf("Register handoff view: %v", err)
	}
	defer func() { _ = reg.Shutdown() }()
	if err := reg.Approve(binding.Key, mmater.ReplacementApproval{
		Pin: pin, Generation: 2, PolicyRevision: binding.PolicyRevision, Authority: binding.Authority,
		ClaimRevisions: map[string]uint64{"alpha-expiry-gate": 2, "alpha-source": 2}, RequiredInputsVerified: true,
	}); !errors.Is(err, mmater.ErrSupportSnapshotMismatch) {
		t.Fatalf("Approve stale handoff pin err=%v, want ErrSupportSnapshotMismatch", err)
	}
	if err := reg.Approve(binding.Key, mmater.ReplacementApproval{
		Pin: correctedPin, Generation: 2, PolicyRevision: binding.PolicyRevision, Authority: binding.Authority,
		ClaimRevisions: map[string]uint64{"alpha-expiry-gate": 2, "alpha-source": 2}, RequiredInputsVerified: true,
	}); err != nil {
		t.Fatalf("Approve corrected handoff pin: %v", err)
	}

	rec, err := ledger.ExportSupportHandoff(binding, correctedPin, correctedSnap.Writers())
	if err != nil {
		t.Fatalf("ExportSupportHandoff: %v", err)
	}
	if !rec.SupportReconstructible || !rec.RebuildVerified ||
		rec.Counters.AcceptedObserved != 15 || rec.Counters.SupersededEvents != 3 ||
		rec.Counters.ActiveObserved != 12 || rec.Counters.ExcludedForecasts != 1 ||
		rec.Counters.SourceDuplicates != 1 || rec.Counters.ContestedInputs != 0 {
		t.Fatalf("unexpected handoff record: %+v", rec)
	}
	goldenRaw, err := os.ReadFile(filepath.Join("testdata", "l01-l02-support-handoff.json"))
	if err != nil {
		t.Fatalf("read testdata/l01-l02-support-handoff.json: %v", err)
	}
	var golden mmater.SupportHandoffRecord
	if err := json.Unmarshal(goldenRaw, &golden); err != nil {
		t.Fatalf("decode golden handoff: %v", err)
	}
	wantSum, err := golden.CanonicalSHA256()
	if err != nil {
		t.Fatalf("golden CanonicalSHA256: %v", err)
	}
	gotRaw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		t.Fatalf("marshal exported handoff: %v", err)
	}
	if rec.SupportSHA256 != wantSum || rec.Pin != golden.Pin || rec.Counts != golden.Counts || rec.Counters != golden.Counters || rec.SupportSHA256 != golden.SupportSHA256 || !bytes.Equal(append(gotRaw, '\n'), goldenRaw) {
		t.Fatalf("exported handoff mismatches golden\ngot:\n%s\nwant:\n%s", gotRaw, goldenRaw)
	}

	// Negative control on tampered support handoff digest.
	tampered := golden
	tampered.Counts[0]++
	badSum, err := tampered.CanonicalSHA256()
	if err != nil || badSum == tampered.SupportSHA256 {
		t.Fatalf("tampered handoff failed to diverge digest (%s == %s)", badSum, tampered.SupportSHA256)
	}
}
