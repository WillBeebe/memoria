package faripolicy_test

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"os"
	"testing"

	"github.com/WillBeebe/memoria/mater/internal/faripolicy"
)

func TestFariSourceDigestMatchesPolicyFile(t *testing.T) {
	raw, err := os.ReadFile("policy.fari")
	if err != nil {
		t.Fatalf("read policy.fari: %v", err)
	}
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	if got != faripolicy.FariSourceDigest {
		t.Fatalf("policy.fari digest = %s, want generated %s", got, faripolicy.FariSourceDigest)
	}
}

func TestViewPolicyStateMachineAndMonotonicRevocation(t *testing.T) {
	base := faripolicy.ViewPolicyInput{
		Attached:               true,
		Closed:                 false,
		Revoked:                false,
		RevokedGen:             0,
		CurrentGen:             1,
		CandidateGen:           1,
		EpochMatches:           true,
		PinValid:               true,
		PolicyMatch:            true,
		AuthorityMatch:         true,
		RequiredClaimsOk:       true,
		RequiredInputsVerified: true,
		SupportReconstructible: true,
		HasContestedInputs:     false,
	}

	d, err := faripolicy.TryCanPublishView(base)
	if err != nil || !d.Allowed || d.Code != "ok" {
		t.Fatalf("happy publish failed: %+v err=%v", d, err)
	}

	// Attach-before-approve check.
	unattached := base
	unattached.Attached = false
	if d, err := faripolicy.TryCanApproveView(unattached); err != nil || d.Allowed || d.Code != "not_attached" {
		t.Fatalf("unattached approve = %+v err=%v, want not_attached", d, err)
	}

	// Revocation admitted at generation 2; rollback to generation 1 or re-use of gen 2 MUST stay revoked.
	revFloor, err := faripolicy.TryAdmitRevocation(1, 2)
	if err != nil || revFloor != 2 {
		t.Fatalf("admit revocation(1,2) = %d err=%v, want 2", revFloor, err)
	}
	if back, err := faripolicy.TryAdmitRevocation(revFloor, 1); err != nil || back != 2 {
		t.Fatalf("admit revocation rollback (2,1) = %d err=%v, want 2", back, err)
	}

	revokedRollback := base
	revokedRollback.Revoked = true
	revokedRollback.RevokedGen = 2
	revokedRollback.CurrentGen = 2
	revokedRollback.CandidateGen = 1
	if d, err := faripolicy.TryCanApproveView(revokedRollback); err != nil || d.Allowed || !d.Revoked || d.Code != "generation_rollback" {
		t.Fatalf("rollback over revocation = %+v err=%v, want revoked generation_rollback", d, err)
	}

	revokedSame := revokedRollback
	revokedSame.CandidateGen = 2
	if d, err := faripolicy.TryCanApproveView(revokedSame); err != nil || d.Allowed || !d.Revoked || d.Code != "revoked_generation" {
		t.Fatalf("same-gen reapprove over revocation = %+v err=%v, want revoked_generation", d, err)
	}

	// Rejected when an approval targets an already-revoked generation even if caller clears revoked.
	staleRev := base
	staleRev.Revoked = false
	staleRev.RevokedGen = 2
	staleRev.CurrentGen = 2
	staleRev.CandidateGen = 2
	if d, err := faripolicy.TryCanApproveView(staleRev); err != nil || d.Allowed || !d.Revoked || d.Code != "revoked_generation" {
		t.Fatalf("stale revoked_gen = %+v err=%v, want revoked_generation", d, err)
	}

	// Strictly higher verified generation clears revocation only when all checks pass.
	recovered := revokedRollback
	recovered.CandidateGen = 3
	if d, err := faripolicy.TryCanPublishView(recovered); err != nil || !d.Allowed || d.Revoked || d.Code != "ok" {
		t.Fatalf("recovered gen 3 = %+v err=%v, want allowed", d, err)
	}

	// Epoch mismatch, contested support, and unreconstructible support fail closed.
	staleEpoch := base
	staleEpoch.EpochMatches = false
	if d, err := faripolicy.TryCanPublishView(staleEpoch); err != nil || d.Allowed || d.Code != "stale_epoch" {
		t.Fatalf("stale epoch = %+v err=%v, want stale_epoch", d, err)
	}
	contested := base
	contested.HasContestedInputs = true
	if d, err := faripolicy.TryCanPublishView(contested); err != nil || d.Allowed || d.Code != "contested_support" {
		t.Fatalf("contested support = %+v err=%v, want contested_support", d, err)
	}
	unrec := base
	unrec.SupportReconstructible = false
	if d, err := faripolicy.TryCanPublishView(unrec); err != nil || d.Allowed || d.Code != "unreconstructible_support" {
		t.Fatalf("unreconstructible = %+v err=%v, want unreconstructible_support", d, err)
	}
}

func TestIntakeAndSupportEvaluation(t *testing.T) {
	badKind := faripolicy.IntakeInput{ValidKind: false, ValidCoords: true, ValidIds: true}
	if v, err := faripolicy.TryClassifyIntake(badKind); err != nil || v.Action != 5 || v.Code != "contested_invalid_kind" {
		t.Fatalf("invalid kind = %+v err=%v, want contested_invalid_kind", v, err)
	}
	bothKinds := faripolicy.IntakeInput{ValidKind: true, IsForecast: true, IsCorrection: true, ValidCoords: true, ValidIds: true}
	if v, err := faripolicy.TryClassifyIntake(bothKinds); err != nil || v.Action != 5 || v.Code != "contested_invalid_kind" {
		t.Fatalf("conflicting kinds = %+v err=%v, want contested_invalid_kind", v, err)
	}

	obs := faripolicy.IntakeInput{ValidKind: true, ValidCoords: true, ValidIds: true}
	if v, err := faripolicy.TryClassifyIntake(obs); err != nil || v.Action != 1 || v.Code != "accept_observed" {
		t.Fatalf("observed = %+v err=%v", v, err)
	}

	fc := faripolicy.IntakeInput{ValidKind: true, IsForecast: true}
	if v, err := faripolicy.TryClassifyIntake(fc); err != nil || v.Action != 4 || v.Code != "excluded_forecast" {
		t.Fatalf("forecast = %+v err=%v", v, err)
	}

	corr1 := faripolicy.IntakeInput{
		ValidKind: true, IsCorrection: true, ValidCoords: true, ValidIds: true,
		TargetExists: true, TargetAlreadyCorrected: false, ValidSupersedeRev: true,
	}
	if v, err := faripolicy.TryClassifyIntake(corr1); err != nil || v.Action != 2 || v.Code != "accept_correction" {
		t.Fatalf("first correction = %+v err=%v", v, err)
	}

	corr2 := corr1
	corr2.TargetAlreadyCorrected = true
	if v, err := faripolicy.TryClassifyIntake(corr2); err != nil || v.Action != 5 || v.Code != "contested_double_correction" {
		t.Fatalf("second correction = %+v err=%v", v, err)
	}

	dup := faripolicy.IntakeInput{
		ValidKind: true, ValidCoords: true, ValidIds: true, KnownEvent: true, SameRevision: true, SamePayload: true,
	}
	if v, err := faripolicy.TryClassifyIntake(dup); err != nil || v.Action != 3 || v.Code != "source_duplicate" {
		t.Fatalf("duplicate = %+v err=%v", v, err)
	}

	// Overflow-safe support evaluation: MaxUint64 must abstain cleanly without trapping.
	if s, err := faripolicy.TryEvaluateSupport(true, false, math.MaxUint64, 1, 0, math.MaxUint64); err != nil || !s.Abstain || s.Reason != "unavailable" {
		t.Fatalf("overflow check = %+v err=%v, want unavailable abstention without trap", s, err)
	}
	if s, err := faripolicy.TryEvaluateSupport(true, false, 0, 0, 0, 12000000); err != nil || !s.Abstain || s.Reason != "unseen" {
		t.Fatalf("unseen = %+v err=%v", s, err)
	}
	if s, err := faripolicy.TryEvaluateSupport(true, false, 4, 4, 1, 12000000); err != nil || !s.Abstain || s.Reason != "tie" {
		t.Fatalf("tie = %+v err=%v", s, err)
	}
	if s, err := faripolicy.TryEvaluateSupport(true, false, 2, 7, 1, 12000000); err != nil || s.Abstain || s.Leader != 1 || s.Reason != "leader" {
		t.Fatalf("leader = %+v err=%v", s, err)
	}
	if s, err := faripolicy.TryEvaluateSupport(false, false, 2, 7, 1, 12000000); err != nil || !s.Abstain || s.Reason != "unavailable" {
		t.Fatalf("unreconstructible = %+v err=%v", s, err)
	}
}
