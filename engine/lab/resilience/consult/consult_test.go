package consult_test

import (
	"bytes"
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/lab/resilience/consult"
)

func assertTraceCallParity(t *testing.T, res consult.EpisodeResult) {
	t.Helper()
	invoked := 0
	for _, tr := range res.Trace {
		if tr.Invoked {
			invoked++
		}
	}
	if invoked != res.ChecksUsed {
		t.Fatalf("trace/call parity mismatch for %s: invoked=%d ChecksUsed=%d trace=%+v", res.EpisodeID, invoked, res.ChecksUsed, res.Trace)
	}
}

const testPolicyScope = "resilience/consult/policy"

func TestPolicyVersioningTamperAndStaleRejection(t *testing.T) {
	c := engine.New()
	base := consult.DefaultPolicy()
	if err := base.Validate(); err != nil {
		t.Fatalf("DefaultPolicy invalid: %v", err)
	}
	if !base.VerifyDigest() {
		t.Fatal("DefaultPolicy digest invalid")
	}

	// Verify all 4 checks and 7 disagreement classes are represented.
	if got := consult.AllChecks(); !slices.Equal(got, []consult.Check{consult.CheckD, consult.CheckN, consult.CheckL, consult.CheckC}) {
		t.Fatalf("unexpected checks: %v", got)
	}
	wantClasses := []consult.DisagreementClass{
		consult.DisagreementMissingField,
		consult.DisagreementTemporalFlicker,
		consult.DisagreementCrossSourceConflict,
		consult.DisagreementCoordinateShift,
		consult.DisagreementCorroborationTie,
		consult.DisagreementRareAnomaly,
		consult.DisagreementUnseenFault,
	}
	if got := consult.AllDisagreementClasses(); !slices.Equal(got, wantClasses) {
		t.Fatalf("unexpected disagreement classes: %v", got)
	}

	p1, err := consult.PublishPolicy(c, testPolicyScope, 0, base)
	if err != nil {
		t.Fatalf("PublishPolicy v1: %v", err)
	}
	if p1.Version != 1 || !p1.VerifyDigest() {
		t.Fatalf("unexpected p1: version=%d verify=%t", p1.Version, p1.VerifyDigest())
	}

	// Stale expected version 0 must fail with engine.ErrStale.
	if _, err := consult.PublishPolicy(c, testPolicyScope, 0, base); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale for duplicate v0 publish, got %v", err)
	}

	v1, err := c.View(testPolicyScope)
	if err != nil {
		t.Fatalf("View v1: %v", err)
	}
	opened1, err := consult.OpenPolicy(v1, testPolicyScope)
	if err != nil || !reflect.DeepEqual(opened1, p1) {
		t.Fatalf("OpenPolicy mismatch: %v", err)
	}

	// Mutating returned policy copy must not affect coordinator or view.
	opened1.Routes[consult.DisagreementMissingField][0] = consult.CheckC
	reopened1, err := consult.OpenPolicy(v1, testPolicyScope)
	if err != nil || reopened1.Routes[consult.DisagreementMissingField][0] != consult.CheckD {
		t.Fatalf("view mutated via caller slice alias: %v", err)
	}

	// Publish v2 and verify pinned v1 view stays immutable while v2 opens cleanly.
	p2Draft := p1.Clone()
	p2Draft.ParentDigest = p1.Digest
	p2Draft.Routes[consult.DisagreementRareAnomaly] = []consult.Check{consult.CheckC, consult.CheckL}
	p2, err := consult.PublishPolicy(c, testPolicyScope, 1, p2Draft)
	if err != nil || p2.Version != 2 || p2.ParentDigest != p1.Digest || p2.Digest == p1.Digest {
		t.Fatalf("PublishPolicy v2 failed: %+v err=%v", p2, err)
	}
	if _, err := consult.PublishPolicy(c, testPolicyScope, 1, p2Draft); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale on stale version 1, got %v", err)
	}
	if still1, err := consult.OpenPolicy(v1, testPolicyScope); err != nil || still1.Version != 1 {
		t.Fatalf("pinned v1 changed: %+v err=%v", still1, err)
	}

	// Scope isolation checks.
	if _, err := consult.OpenPolicy(v1, "other/scope"); !errors.Is(err, engine.ErrDenied) {
		t.Fatalf("expected ErrDenied for ungranted scope, got %v", err)
	}
	emptyView, err := c.View("missing/scope")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := consult.OpenPolicy(emptyView, "missing/scope"); !errors.Is(err, engine.ErrMissing) {
		t.Fatalf("expected ErrMissing for absent scope, got %v", err)
	}

	// Structural validation rejects unsafe/invalid policies.
	badCases := []func(*consult.ConsultPolicy){
		func(p *consult.ConsultPolicy) { p.AbstainOnUnseen = false },
		func(p *consult.ConsultPolicy) { p.RequireAuthority = false },
		func(p *consult.ConsultPolicy) {
			p.Routes[consult.DisagreementUnseenFault] = []consult.Check{consult.CheckD}
		},
		func(p *consult.ConsultPolicy) { p.Routes[consult.DisagreementMissingField] = []consult.Check{"X"} },
		func(p *consult.ConsultPolicy) {
			p.Routes[consult.DisagreementMissingField] = []consult.Check{consult.CheckD, consult.CheckD}
		},
		func(p *consult.ConsultPolicy) {
			p.Routes[consult.DisagreementMissingField] = []consult.Check{consult.CheckD, consult.CheckN, consult.CheckL}
		},
		func(p *consult.ConsultPolicy) { delete(p.Routes, consult.DisagreementRareAnomaly) },
		func(p *consult.ConsultPolicy) { p.Budgets.MaxChecks = 0 },
		func(p *consult.ConsultPolicy) { p.Budgets.MaxPeerBytes = 0 },
		func(p *consult.ConsultPolicy) { p.Budgets.DeadlineTicks = 0 },
	}
	for i, mutate := range badCases {
		bad := consult.DefaultPolicy()
		mutate(&bad)
		if err := bad.Validate(); !errors.Is(err, consult.ErrInvalidPolicy) {
			t.Fatalf("badCase %d accepted: err=%v", i, err)
		}
	}

	// Tamper checks against raw coordinator payloads.
	raw, _, err := v1.Read(testPolicyScope)
	if err != nil {
		t.Fatal(err)
	}
	tamperedVariants := [][]byte{
		bytes.Replace(raw, []byte(`"D"`), []byte(`"N"`), 1),
		bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"extra":true`), 1),
		bytes.Replace(raw, []byte(`"abstain_on_unseen":true`), []byte(`"abstain_on_unseen":true,"abstain_on_unseen":false`), 1),
		bytes.Replace(raw, []byte(p1.Digest), []byte("0"+p1.Digest[1:]), 1),
	}
	for i, payload := range tamperedVariants {
		if bytes.Equal(payload, raw) {
			t.Fatalf("tamper variant %d did not modify bytes", i)
		}
		forged := engine.New()
		if _, err := forged.Publish(testPolicyScope, 0, payload); err != nil {
			t.Fatal(err)
		}
		fv, err := forged.View(testPolicyScope)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := consult.OpenPolicy(fv, testPolicyScope); !errors.Is(err, consult.ErrPolicyTampered) {
			t.Fatalf("tamper variant %d accepted: err=%v", i, err)
		}
	}
}

func TestConcurrentPolicyPublishRace(t *testing.T) {
	c := engine.New()
	if _, err := consult.PublishPolicy(c, testPolicyScope, 0, consult.DefaultPolicy()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := range 16 {
		wg.Go(func() {
			p := consult.DefaultPolicy()
			if i%2 == 0 {
				p.Routes[consult.DisagreementMissingField] = []consult.Check{consult.CheckD, consult.CheckN}
			}
			_, err := consult.PublishPolicy(c, testPolicyScope, 1, p)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)

	wins := 0
	for err := range errs {
		if err == nil {
			wins++
		} else if !errors.Is(err, engine.ErrStale) {
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("expected exactly 1 publish winner, got %d", wins)
	}
}

func TestSimulatorBudgetsEchoDedupAndFailSafeAbstention(t *testing.T) {
	c := engine.New()
	pol := consult.DefaultPolicy()
	pol.Budgets = consult.BudgetConfig{MaxChecks: 4, MaxPeerBytes: 500, DeadlineTicks: 10}
	pol.Routes[consult.DisagreementCorroborationTie] = []consult.Check{consult.CheckD, consult.CheckN, consult.CheckL}
	pol.Routes[consult.DisagreementCrossSourceConflict] = []consult.Check{consult.CheckD, consult.CheckN, consult.CheckL, consult.CheckC}
	if _, err := consult.PublishPolicy(c, testPolicyScope, 0, pol); err != nil {
		t.Fatal(err)
	}
	v, err := c.View(testPolicyScope)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Shared-origin echo deduplication prevents artificial 2-vs-1 majority!
	echoTie := consult.Episode{
		ID:               "ep-echo-tie",
		Class:            consult.DisagreementCorroborationTie,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "beta"},
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "shared-src", Candidate: "alpha", Resolves: true, Confidence: 70, Bytes: 100, LatencyTicks: 2},
			consult.CheckN: {Available: true, OriginID: "shared-src", Candidate: "alpha", Resolves: true, Confidence: 70, Bytes: 100, LatencyTicks: 2},
			consult.CheckL: {Available: true, OriginID: "indep-src", Candidate: "beta", Resolves: true, Confidence: 70, Bytes: 100, LatencyTicks: 2},
		},
	}
	res, err := consult.SimulateEpisode(t.Context(), v, testPolicyScope, echoTie, pol.Budgets)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Abstained || res.AbstainReason != "unresolved_tie" || res.EchoesDeduplicated != 1 || res.UniqueOrigins != 2 {
		t.Fatalf("echo should have been deduplicated to 1v1 tie: %+v", res)
	}
	assertTraceCallParity(t, res)

	// 2. Enforces fixed MaxChecks even if policy allows more.
	strictChecks := consult.BudgetConfig{MaxChecks: 1, MaxPeerBytes: 500, DeadlineTicks: 10}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, echoTie, strictChecks)
	if err != nil {
		t.Fatal(err)
	}
	if res.ChecksUsed != 1 || !res.BudgetCapped || res.Selected != "alpha" {
		t.Fatalf("MaxChecks=1 not enforced cleanly: %+v", res)
	}
	assertTraceCallParity(t, res)

	// 3. Enforces fixed MaxPeerBytes.
	strictBytes := consult.BudgetConfig{MaxChecks: 4, MaxPeerBytes: 150, DeadlineTicks: 10}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, echoTie, strictBytes)
	if err != nil {
		t.Fatal(err)
	}
	if res.PeerBytesUsed > 150 || !res.ByteBudgetExceeded || res.ChecksUsed != 1 {
		t.Fatalf("MaxPeerBytes=150 not enforced: %+v", res)
	}
	assertTraceCallParity(t, res)

	// 4. Enforces fixed DeadlineTicks and charges the attempted deadline-expired check.
	slowEp := consult.Episode{
		ID:               "ep-slow",
		Class:            consult.DisagreementCrossSourceConflict,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "beta"},
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: 50, Bytes: 50, LatencyTicks: 4},
			consult.CheckN: {Available: true, OriginID: "o2", Candidate: "beta", Resolves: true, Confidence: 90, Bytes: 50, LatencyTicks: 4},
			consult.CheckL: {Available: true, OriginID: "o3", Candidate: "beta", Resolves: true, Confidence: 90, Bytes: 50, LatencyTicks: 4},
		},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, slowEp, consult.BudgetConfig{MaxChecks: 4, MaxPeerBytes: 500, DeadlineTicks: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !res.DeadlineExceeded || res.TicksUsed != 5 || res.ChecksUsed != 2 {
		t.Fatalf("DeadlineTicks=5 not enforced with attempted-call charge: %+v", res)
	}
	assertTraceCallParity(t, res)

	// 5. Fail-safe abstention on unseen_fault, missing authority, denied view, and tampered policy.
	unseen := consult.Episode{
		ID:               "ep-unseen",
		Class:            consult.DisagreementUnseenFault,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "beta"},
		LocalLeader:      "alpha",
		LocalConfident:   true,
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: 100, Bytes: 50, LatencyTicks: 1},
		},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, unseen, pol.Budgets)
	if err != nil || !res.Abstained || res.AbstainReason != "unseen_fault" || res.ChecksUsed != 0 || res.Selected != "" {
		t.Fatalf("unseen_fault failed to abstain safely: %+v err=%v", res, err)
	}

	noAuth := echoTie
	noAuth.AuthorityGranted = false
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, noAuth, pol.Budgets)
	if err != nil || !res.Abstained || res.AbstainReason != "missing_authority" || res.ChecksUsed != 0 {
		t.Fatalf("missing authority failed to abstain safely: %+v err=%v", res, err)
	}

	res, err = consult.SimulateEpisode(t.Context(), engine.View{}, testPolicyScope, echoTie, pol.Budgets)
	if err != nil || !res.Abstained || res.AbstainReason != "missing_authority" || res.ChecksUsed != 0 {
		t.Fatalf("zero view failed to abstain safely: %+v err=%v", res, err)
	}

	// Unauthorized candidate suggested by peer check is ignored.
	foreign := consult.Episode{
		ID:               "ep-foreign",
		Class:            consult.DisagreementMissingField,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "beta"},
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "o1", Candidate: "foreign-injected", Resolves: true, Confidence: 99, Bytes: 50, LatencyTicks: 1},
		},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, foreign, pol.Budgets)
	if err != nil || !res.Abstained || res.Selected != "" {
		t.Fatalf("unauthorized candidate should be ignored and abstain: %+v err=%v", res, err)
	}

	// Duplicate LocalCandidates must not cause a spurious tie.
	dupCands := consult.Episode{
		ID:               "ep-dup-cands",
		Class:            consult.DisagreementMissingField,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "alpha", "beta"},
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 50, LatencyTicks: 1},
		},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, dupCands, pol.Budgets)
	if err != nil || res.Abstained || res.Selected != "alpha" {
		t.Fatalf("duplicate LocalCandidates caused false tie: %+v err=%v", res, err)
	}

	// Tampered policy in coordinator causes fail-safe abstention with policy_tampered.
	rawPol, _, err := v.Read(testPolicyScope)
	if err != nil {
		t.Fatal(err)
	}
	forgedPol := engine.New()
	if _, err := forgedPol.Publish(testPolicyScope, 0, bytes.Replace(rawPol, []byte(`"D"`), []byte(`"N"`), 1)); err != nil {
		t.Fatal(err)
	}
	fvPol, err := forgedPol.View(testPolicyScope)
	if err != nil {
		t.Fatal(err)
	}
	res, err = consult.SimulateEpisode(t.Context(), fvPol, testPolicyScope, dupCands, pol.Budgets)
	if err != nil || !res.Abstained || res.AbstainReason != "policy_tampered" || res.ChecksUsed != 0 {
		t.Fatalf("tampered policy failed to abstain safely: %+v err=%v", res, err)
	}

	// Missing origin_id and negative response metrics are rejected safely, and slow/oversized first check abstains.
	badMeta := consult.Episode{
		ID:               "ep-bad-meta",
		Class:            consult.DisagreementCorroborationTie,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "beta"},
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 50, LatencyTicks: 1},
			consult.CheckN: {Available: true, OriginID: "o2", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: -1, LatencyTicks: 1},
			consult.CheckL: {Available: true, OriginID: "o3", Candidate: "beta", Resolves: true, Confidence: 90, Bytes: 50, LatencyTicks: 12},
		},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, badMeta, pol.Budgets)
	if err != nil || !res.Abstained || res.AbstainReason != "deadline_exceeded" || res.ChecksUsed != 2 || res.TicksUsed != pol.Budgets.DeadlineTicks {
		t.Fatalf("expected deadline_exceeded abstention with invalid responses skipped: %+v err=%v", res, err)
	}
	assertTraceCallParity(t, res)

	// Canceled context fails with context.Canceled and abstained result.
	cctx, cancel := context.WithCancel(t.Context())
	cancel()
	res, err = consult.SimulateEpisode(cctx, v, testPolicyScope, dupCands, pol.Budgets)
	if !errors.Is(err, context.Canceled) || !res.Abstained || res.AbstainReason != "canceled" {
		t.Fatalf("canceled episode unexpected result: %+v err=%v", res, err)
	}
}

func TestConsultLearnerEditsUnobservedOscillationAndUndo(t *testing.T) {
	c := engine.New()
	p0 := consult.DefaultPolicy()
	p0.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 1024, DeadlineTicks: 10}
	// Start with only CheckD on temporal_flicker and [D, N] on rare_anomaly.
	p0.Routes[consult.DisagreementTemporalFlicker] = []consult.Check{consult.CheckD}
	p0.Routes[consult.DisagreementRareAnomaly] = []consult.Check{consult.CheckD, consult.CheckN}
	published0, err := consult.PublishPolicy(c, testPolicyScope, 0, p0)
	if err != nil {
		t.Fatal(err)
	}
	v0 := published0.Version
	cfg0Digest := published0.ConfigDigest()

	learner := consult.NewLearner(consult.LearnerConfig{
		MaxChecksPerClass: 2,
		MaxTotalEdits:     4,
		MinHelpfulCount:   2,
		MinScoreMargin:    2,
		CooldownWaves:     2,
		MaxReversals:      1,
	})

	// 1. Unobserved & pending misses MUST produce noop and zero stat updates.
	unobsWave := []consult.WaveObservation{
		{
			EpisodeID:       "u1",
			Class:           consult.DisagreementTemporalFlicker,
			Status:          consult.StatusUnobserved,
			Missed:          true,
			Disagreed:       true,
			HelpfulChecks:   []consult.Check{consult.CheckN},
			UnhelpfulChecks: []consult.Check{consult.CheckD},
		},
		{
			EpisodeID:     "u2",
			Class:         consult.DisagreementTemporalFlicker,
			Status:        consult.StatusPending,
			Missed:        true,
			HelpfulChecks: []consult.Check{consult.CheckN},
		},
	}
	polAfterUnobs, edit, err := learner.Step(t.Context(), c, testPolicyScope, v0, unobsWave)
	if err != nil || edit.Kind != consult.EditNoop || polAfterUnobs.Version != v0 || learner.ActiveEdits() != 0 {
		t.Fatalf("learned from unobserved misses: pol=%+v edit=%+v err=%v", polAfterUnobs, edit, err)
	}
	if st := learner.Stats(consult.DisagreementTemporalFlicker, consult.CheckN); st != (consult.CheckStats{}) {
		t.Fatalf("stats mutated on unobserved wave: %+v", st)
	}
	if learner.UnobservedSkipped() != 2 {
		t.Fatalf("expected 2 unobserved skipped, got %d", learner.UnobservedSkipped())
	}

	// 2. Settled wave on temporal_flicker triggers redirect_check (D -> N) or invite_check (N).
	// Make D unhelpful and N helpful so redirect_check D -> N wins cleanly!
	waveRedirect := []consult.WaveObservation{
		{EpisodeID: "s1", Class: consult.DisagreementTemporalFlicker, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckN}, UnhelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "s2", Class: consult.DisagreementTemporalFlicker, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckN}, UnhelpfulChecks: []consult.Check{consult.CheckD}},
	}
	p1, edit1, err := learner.Step(t.Context(), c, testPolicyScope, v0, waveRedirect)
	if err != nil || edit1.Kind != consult.EditRedirectCheck || edit1.SourceCheck != consult.CheckD || edit1.TargetCheck != consult.CheckN {
		t.Fatalf("expected redirect_check D->N, got edit=%+v err=%v", edit1, err)
	}
	if !slices.Equal(p1.Routes[consult.DisagreementTemporalFlicker], []consult.Check{consult.CheckN}) {
		t.Fatalf("unexpected route after redirect: %v", p1.Routes[consult.DisagreementTemporalFlicker])
	}

	// 3. Settled wave on cross_source_conflict invites CheckC (capacity=2, L already present, L neutral, C helpful).
	waveInvite := []consult.WaveObservation{
		{EpisodeID: "i1", Class: consult.DisagreementCrossSourceConflict, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckC}},
		{EpisodeID: "i2", Class: consult.DisagreementCrossSourceConflict, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckC}},
	}
	p2, edit2, err := learner.Step(t.Context(), c, testPolicyScope, p1.Version, waveInvite)
	if err != nil || edit2.Kind != consult.EditInviteCheck || edit2.TargetCheck != consult.CheckC {
		t.Fatalf("expected invite_check C, got edit=%+v err=%v", edit2, err)
	}
	if !slices.Equal(p2.Routes[consult.DisagreementCrossSourceConflict], []consult.Check{consult.CheckL, consult.CheckC}) {
		t.Fatalf("unexpected route after invite: %v", p2.Routes[consult.DisagreementCrossSourceConflict])
	}

	// 4. Settled wave on rare_anomaly where N keeps echoing D triggers drop_check(N).
	waveDrop := []consult.WaveObservation{
		{EpisodeID: "d1", Class: consult.DisagreementRareAnomaly, Status: consult.StatusSettled, Missed: true, EchoedChecks: []consult.Check{consult.CheckN}},
		{EpisodeID: "d2", Class: consult.DisagreementRareAnomaly, Status: consult.StatusSettled, Missed: true, EchoedChecks: []consult.Check{consult.CheckN}},
		{EpisodeID: "d3", Class: consult.DisagreementRareAnomaly, Status: consult.StatusSettled, Missed: true, EchoedChecks: []consult.Check{consult.CheckN}},
	}
	p3, edit3, err := learner.Step(t.Context(), c, testPolicyScope, p2.Version, waveDrop)
	if err != nil || edit3.Kind != consult.EditDropCheck || edit3.SourceCheck != consult.CheckN {
		t.Fatalf("expected drop_check N, got edit=%+v err=%v", edit3, err)
	}
	if !slices.Equal(p3.Routes[consult.DisagreementRareAnomaly], []consult.Check{consult.CheckD}) {
		t.Fatalf("unexpected route after drop: %v", p3.Routes[consult.DisagreementRareAnomaly])
	}

	// 5. Exact LIFO Undo rollback back to P2, P1, and P0.
	// First verify stale Undo fails with ErrStale without popping history.
	if _, _, err := learner.Undo(t.Context(), c, testPolicyScope, p2.Version); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale on stale Undo, got %v", err)
	}
	u3, inv3, err := learner.Undo(t.Context(), c, testPolicyScope, p3.Version)
	if err != nil || inv3.Kind != consult.EditInviteCheck || u3.ConfigDigest() != p2.ConfigDigest() {
		t.Fatalf("undo 3 failed: u3=%+v inv=%+v err=%v", u3, inv3, err)
	}
	u2, inv2, err := learner.Undo(t.Context(), c, testPolicyScope, u3.Version)
	if err != nil || inv2.Kind != consult.EditDropCheck || u2.ConfigDigest() != p1.ConfigDigest() {
		t.Fatalf("undo 2 failed: u2=%+v inv=%+v err=%v", u2, inv2, err)
	}
	u1, inv1, err := learner.Undo(t.Context(), c, testPolicyScope, u2.Version)
	if err != nil || inv1.Kind != consult.EditRedirectCheck || u1.ConfigDigest() != cfg0Digest {
		t.Fatalf("undo 1 failed: u1=%+v inv=%+v err=%v", u1, inv1, err)
	}
	if !reflect.DeepEqual(u1.Routes, published0.Routes) {
		t.Fatalf("routes mismatch after full undo: got=%v want=%v", u1.Routes, published0.Routes)
	}
	if _, _, err := learner.Undo(t.Context(), c, testPolicyScope, u1.Version); !errors.Is(err, consult.ErrNothingToUndo) {
		t.Fatalf("expected ErrNothingToUndo on empty stack, got %v", err)
	}
}

func TestConsultLearnerOscillationAvoidanceAndBudgetCap(t *testing.T) {
	c := engine.New()
	p0 := consult.DefaultPolicy()
	p0.Routes[consult.DisagreementMissingField] = []consult.Check{} // start empty so invite/drop can be tested
	pub, err := consult.PublishPolicy(c, testPolicyScope, 0, p0)
	if err != nil {
		t.Fatal(err)
	}
	learner := consult.NewLearner(consult.LearnerConfig{
		MaxChecksPerClass: 2,
		MaxTotalEdits:     3,
		MinHelpfulCount:   2,
		MinScoreMargin:    2,
		CooldownWaves:     2,
		MaxReversals:      1,
	})

	// Wave 1: invite D for missing_field.
	cur, ed, err := learner.Step(t.Context(), c, testPolicyScope, pub.Version, []consult.WaveObservation{
		{EpisodeID: "1", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "2", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
	})
	if err != nil || ed.Kind != consult.EditInviteCheck || ed.TargetCheck != consult.CheckD {
		t.Fatalf("wave 1 expected invite D, got %+v err=%v", ed, err)
	}

	// Wave 2 (immediately next wave, within CooldownWaves=2): strong negative evidence on D must NOT flip immediately.
	flipWave := []consult.WaveObservation{
		{EpisodeID: "3", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, UnhelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "4", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, UnhelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "5", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, UnhelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "6", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, UnhelpfulChecks: []consult.Check{consult.CheckD}},
	}
	cur2, ed2, err := learner.Step(t.Context(), c, testPolicyScope, cur.Version, flipWave)
	if err != nil || ed2.Kind != consult.EditNoop || ed2.Reason != "oscillation_avoidance" {
		t.Fatalf("expected cooldown block on wave 2, got %+v err=%v", ed2, err)
	}
	// Wave 3 (still within CooldownWaves=2: 3 - 1 == 2 <= 2): still blocked.
	cur3, ed3, err := learner.Step(t.Context(), c, testPolicyScope, cur2.Version, []consult.WaveObservation{
		{EpisodeID: "7", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, UnhelpfulChecks: []consult.Check{consult.CheckD}},
	})
	if err != nil || ed3.Kind != consult.EditNoop || ed3.Reason != "oscillation_avoidance" {
		t.Fatalf("expected cooldown block on wave 3, got %+v err=%v", ed3, err)
	}
	// Wave 4 (4 - 1 = 3 > 2): 1st reversal (drop D) is now permitted!
	cur4, ed4, err := learner.Step(t.Context(), c, testPolicyScope, cur3.Version, []consult.WaveObservation{
		{EpisodeID: "8", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, UnhelpfulChecks: []consult.Check{consult.CheckD}},
	})
	if err != nil || ed4.Kind != consult.EditDropCheck || ed4.SourceCheck != consult.CheckD {
		t.Fatalf("expected drop D after cooldown, got %+v err=%v", ed4, err)
	}

	// Advance past cooldown again (waves 5, 6, 7) with positive D evidence:
	// MaxReversals=1 must STILL block re-inviting D!
	reInviteWave := []consult.WaveObservation{
		{EpisodeID: "9", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "10", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "11", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "12", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "13", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "14", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
	}
	cur5 := cur4
	for w := range 4 {
		var edNext consult.PolicyEdit
		cur5, edNext, err = learner.Step(t.Context(), c, testPolicyScope, cur5.Version, reInviteWave)
		if err != nil {
			t.Fatal(err)
		}
		if edNext.Kind != consult.EditNoop || edNext.Reason != "oscillation_avoidance" {
			t.Fatalf("oscillation reversal cap failed at step %d: %+v", w, edNext)
		}
	}

	// Unseen fault must never receive any edit.
	cur6, edUnseen, err := learner.Step(t.Context(), c, testPolicyScope, cur5.Version, []consult.WaveObservation{
		{EpisodeID: "u1", Class: consult.DisagreementUnseenFault, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
		{EpisodeID: "u2", Class: consult.DisagreementUnseenFault, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckD}},
	})
	if err != nil || edUnseen.Kind != consult.EditNoop {
		t.Fatalf("unseen_fault should never mutate policy: %+v err=%v", edUnseen, err)
	}

	// MaxTotalEdits=3: currently 2 edits applied (invite D, drop D). Apply 1 more edit, then 4th must be noop.
	cur7, ed7, err := learner.Step(t.Context(), c, testPolicyScope, cur6.Version, []consult.WaveObservation{
		{EpisodeID: "c1", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckC}},
		{EpisodeID: "c2", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckC}},
	})
	if err != nil || ed7.Kind != consult.EditInviteCheck || ed7.TargetCheck != consult.CheckC {
		t.Fatalf("expected 3rd edit invite C, got %+v err=%v", ed7, err)
	}
	_, ed8, err := learner.Step(t.Context(), c, testPolicyScope, cur7.Version, []consult.WaveObservation{
		{EpisodeID: "c3", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckN}},
		{EpisodeID: "c4", Class: consult.DisagreementMissingField, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckN}},
	})
	if err != nil || ed8.Kind != consult.EditNoop || ed8.Reason != "edit_budget_exhausted" {
		t.Fatalf("expected edit_budget_exhausted, got %+v err=%v", ed8, err)
	}
}

func TestConcurrentLearnerStepRace(t *testing.T) {
	c := engine.New()
	p0, err := consult.PublishPolicy(c, testPolicyScope, 0, consult.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	learner := consult.NewLearner(consult.DefaultLearnerConfig())
	wave := []consult.WaveObservation{
		{EpisodeID: "r1", Class: consult.DisagreementCrossSourceConflict, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckC}},
		{EpisodeID: "r2", Class: consult.DisagreementCrossSourceConflict, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckC}},
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			_, _, err := learner.Step(context.Background(), c, testPolicyScope, p0.Version, wave)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	wins := 0
	for err := range errs {
		if err == nil {
			wins++
		} else if !errors.Is(err, engine.ErrStale) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("expected 1 concurrent winner, got %d", wins)
	}
}

func TestProposeApplyEditHistoryAndDriftRejection(t *testing.T) {
	c := engine.New()
	p0, err := consult.PublishPolicy(c, testPolicyScope, 0, consult.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	learner := consult.NewLearner(consult.DefaultLearnerConfig())
	edit, err := learner.Propose(p0, []consult.WaveObservation{
		{EpisodeID: "p1", Class: consult.DisagreementCrossSourceConflict, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckC}},
		{EpisodeID: "p2", Class: consult.DisagreementCrossSourceConflict, Status: consult.StatusSettled, Missed: true, HelpfulChecks: []consult.Check{consult.CheckC}},
	})
	if err != nil || edit.Kind != consult.EditInviteCheck || edit.TargetCheck != consult.CheckC {
		t.Fatalf("unexpected propose result: %+v err=%v", edit, err)
	}
	p1, err := learner.ApplyEdit(t.Context(), c, testPolicyScope, p0.Version, edit)
	if err != nil || len(learner.History()) != 1 {
		t.Fatalf("ApplyEdit failed: %v history=%d", err, len(learner.History()))
	}

	// External modification in coordinator must block Undo with ErrStale without popping history.
	ext := p1.Clone()
	ext.ParentDigest = p1.Digest
	ext.Routes[consult.DisagreementMissingField] = []consult.Check{consult.CheckD, consult.CheckN}
	pExt, err := consult.PublishPolicy(c, testPolicyScope, p1.Version, ext)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := learner.Undo(t.Context(), c, testPolicyScope, pExt.Version); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale when coordinator drifted externally, got %v", err)
	}
	if len(learner.History()) != 1 {
		t.Fatalf("history popped on rejected Undo: %d", len(learner.History()))
	}
}

func TestPolicyEditInverseAndApplyBudget(t *testing.T) {
	invite := consult.PolicyEdit{Wave: 1, Kind: consult.EditInviteCheck, Class: consult.DisagreementMissingField, TargetCheck: consult.CheckC, ScoreDelta: 2, Reversible: true}
	if inv := invite.Inverse(); inv.Kind != consult.EditDropCheck || inv.SourceCheck != consult.CheckC || inv.Inverse().Kind != consult.EditInviteCheck {
		t.Fatalf("unexpected invite inverse roundtrip: %+v", inv)
	}
	redir := consult.PolicyEdit{Wave: 2, Kind: consult.EditRedirectCheck, Class: consult.DisagreementTemporalFlicker, SourceCheck: consult.CheckD, TargetCheck: consult.CheckN, ScoreDelta: 3, Reversible: true}
	if inv := redir.Inverse(); inv.Kind != consult.EditRedirectCheck || inv.SourceCheck != consult.CheckN || inv.TargetCheck != consult.CheckD {
		t.Fatalf("unexpected redirect inverse: %+v", inv)
	}
	if inv := (consult.PolicyEdit{Wave: 3, Kind: consult.EditNoop}).Inverse(); inv.Kind != consult.EditNoop {
		t.Fatalf("unexpected noop inverse: %+v", inv)
	}

	c := engine.New()
	p0, err := consult.PublishPolicy(c, testPolicyScope, 0, consult.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	learner := consult.NewLearner(consult.LearnerConfig{
		MaxChecksPerClass: 2,
		MaxTotalEdits:     1,
		MinHelpfulCount:   2,
		MinScoreMargin:    2,
		CooldownWaves:     2,
		MaxReversals:      1,
	})
	p1, err := learner.ApplyEdit(t.Context(), c, testPolicyScope, p0.Version, consult.PolicyEdit{
		Kind:        consult.EditInviteCheck,
		Class:       consult.DisagreementMissingField,
		TargetCheck: consult.CheckC,
		Reversible:  true,
	})
	if err != nil || learner.ActiveEdits() != 1 {
		t.Fatalf("ApplyEdit failed: err=%v active=%d", err, learner.ActiveEdits())
	}
	if _, err := learner.ApplyEdit(t.Context(), c, testPolicyScope, p1.Version, consult.PolicyEdit{
		Kind:        consult.EditInviteCheck,
		Class:       consult.DisagreementRareAnomaly,
		TargetCheck: consult.CheckL,
		Reversible:  true,
	}); !errors.Is(err, consult.ErrBudgetExceeded) {
		t.Fatalf("expected ErrBudgetExceeded on second ApplyEdit, got %v", err)
	}
	u0, _, err := learner.Undo(t.Context(), c, testPolicyScope, p1.Version)
	if err != nil || learner.ActiveEdits() != 0 || u0.ConfigDigest() != p0.ConfigDigest() {
		t.Fatalf("Undo failed to restore budget and config: err=%v active=%d", err, learner.ActiveEdits())
	}
}

func TestSimulatorDeadlineCallChargeAndOverflowBoundaries(t *testing.T) {
	c := engine.New()
	pol := consult.DefaultPolicy()
	pol.Budgets = consult.BudgetConfig{MaxChecks: 4, MaxPeerBytes: 100, DeadlineTicks: 10}
	pol.Routes[consult.DisagreementMissingField] = []consult.Check{consult.CheckD}
	pol.Routes[consult.DisagreementCorroborationTie] = []consult.Check{consult.CheckD, consult.CheckN}
	pol.Routes[consult.DisagreementCrossSourceConflict] = []consult.Check{consult.CheckD, consult.CheckN, consult.CheckL}
	if _, err := consult.PublishPolicy(c, testPolicyScope, 0, pol); err != nil {
		t.Fatal(err)
	}
	v, err := c.View(testPolicyScope)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Exact first-check deadline expiration: MaxChecks=1, DeadlineTicks=1, latency=2
	// must charge 1 call matching the Invoked:true trace entry.
	firstSlow := consult.Episode{
		ID:               "ep-first-deadline",
		Class:            consult.DisagreementMissingField,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "beta"},
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 32, LatencyTicks: 2},
		},
	}
	res, err := consult.SimulateEpisode(t.Context(), v, testPolicyScope, firstSlow, consult.BudgetConfig{MaxChecks: 1, MaxPeerBytes: 100, DeadlineTicks: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Abstained || res.AbstainReason != "deadline_exceeded" || !res.DeadlineExceeded ||
		res.ChecksUsed != 1 || res.TicksUsed != 1 || res.PeerBytesUsed != 0 ||
		len(res.Trace) != 1 || !res.Trace[0].Invoked || res.Trace[0].SkippedReason != "deadline_exceeded" {
		t.Fatalf("deadline-expired first check failed accounting/parity: %+v", res)
	}
	assertTraceCallParity(t, res)

	// 2. Bytes overflow boundary: consuming 1 byte followed by Bytes=math.MaxInt must not wrap signed addition.
	bytesOverflow := consult.Episode{
		ID:               "ep-bytes-overflow",
		Class:            consult.DisagreementCorroborationTie,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "beta"},
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: 50, Bytes: 1, LatencyTicks: 1},
			consult.CheckN: {Available: true, OriginID: "o2", Candidate: "beta", Resolves: true, Confidence: 95, Bytes: math.MaxInt, LatencyTicks: 1},
		},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, bytesOverflow, pol.Budgets)
	if err != nil {
		t.Fatal(err)
	}
	if !res.ByteBudgetExceeded || res.PeerBytesUsed != 1 || res.ChecksUsed != 1 || res.Abstained || res.Selected != "alpha" ||
		len(res.Trace) != 2 || res.Trace[1].Invoked || res.Trace[1].SkippedReason != "max_peer_bytes_exceeded" {
		t.Fatalf("bytes MaxInt overflow boundary bypassed or corrupted usage: %+v", res)
	}
	assertTraceCallParity(t, res)

	// Exact byte capacity fit (1 + 99 == 100) succeeds, while +1 (1 + 100 > 100) exceeds.
	bytesExact := bytesOverflow
	bytesExact.ID = "ep-bytes-exact"
	bytesExact.Responses = map[consult.Check]consult.CheckResponse{
		consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: 50, Bytes: 1, LatencyTicks: 1},
		consult.CheckN: {Available: true, OriginID: "o2", Candidate: "alpha", Resolves: true, Confidence: 60, Bytes: 99, LatencyTicks: 1},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, bytesExact, pol.Budgets)
	if err != nil {
		t.Fatal(err)
	}
	if res.ByteBudgetExceeded || res.PeerBytesUsed != 100 || res.ChecksUsed != 2 || res.Selected != "alpha" {
		t.Fatalf("exact byte boundary rejected unexpectedly: %+v", res)
	}
	assertTraceCallParity(t, res)

	// 3. Latency ticks overflow boundary: consuming 1 tick followed by LatencyTicks=math.MaxInt must not wrap signed addition.
	ticksOverflow := consult.Episode{
		ID:               "ep-ticks-overflow",
		Class:            consult.DisagreementCorroborationTie,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "beta"},
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: 50, Bytes: 10, LatencyTicks: 1},
			consult.CheckN: {Available: true, OriginID: "o2", Candidate: "beta", Resolves: true, Confidence: 95, Bytes: 10, LatencyTicks: math.MaxInt},
		},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, ticksOverflow, pol.Budgets)
	if err != nil {
		t.Fatal(err)
	}
	if !res.DeadlineExceeded || res.TicksUsed != 10 || res.PeerBytesUsed != 10 || res.ChecksUsed != 2 || res.Selected != "alpha" ||
		len(res.Trace) != 2 || !res.Trace[1].Invoked || res.Trace[1].SkippedReason != "deadline_exceeded" {
		t.Fatalf("latency MaxInt overflow boundary bypassed or corrupted usage: %+v", res)
	}
	assertTraceCallParity(t, res)

	// Exact tick capacity fit (1 + 9 == 10) succeeds.
	ticksExact := ticksOverflow
	ticksExact.ID = "ep-ticks-exact"
	ticksExact.Responses = map[consult.Check]consult.CheckResponse{
		consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: 50, Bytes: 10, LatencyTicks: 1},
		consult.CheckN: {Available: true, OriginID: "o2", Candidate: "alpha", Resolves: true, Confidence: 60, Bytes: 10, LatencyTicks: 9},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, ticksExact, pol.Budgets)
	if err != nil {
		t.Fatal(err)
	}
	if res.DeadlineExceeded || res.TicksUsed != 10 || res.ChecksUsed != 2 || res.Selected != "alpha" {
		t.Fatalf("exact tick boundary rejected unexpectedly: %+v", res)
	}
	assertTraceCallParity(t, res)

	// 4. Confidence weight summation must not wrap negative on math.MaxInt confidences.
	confOverflow := consult.Episode{
		ID:               "ep-conf-overflow",
		Class:            consult.DisagreementCrossSourceConflict,
		AuthorityGranted: true,
		LocalCandidates:  []string{"alpha", "beta"},
		Responses: map[consult.Check]consult.CheckResponse{
			consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: math.MaxInt, Bytes: 10, LatencyTicks: 1},
			consult.CheckN: {Available: true, OriginID: "o2", Candidate: "alpha", Resolves: true, Confidence: math.MaxInt, Bytes: 10, LatencyTicks: 1},
			consult.CheckL: {Available: true, OriginID: "o3", Candidate: "beta", Resolves: true, Confidence: 10, Bytes: 10, LatencyTicks: 1},
		},
	}
	res, err = consult.SimulateEpisode(t.Context(), v, testPolicyScope, confOverflow, pol.Budgets)
	if err != nil {
		t.Fatal(err)
	}
	if res.Abstained || res.Selected != "alpha" {
		t.Fatalf("confidence sum wrapped or selected wrong candidate: %+v", res)
	}
	assertTraceCallParity(t, res)
}
