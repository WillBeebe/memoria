package consult_test

import (
	"bytes"
	"context"
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/lab/resilience/consult"
)

func TestMemoryPersistenceTamperAndStale(t *testing.T) {
	c := engine.New()
	m0 := consult.DefaultMemoryState()
	m1, err := consult.PublishMemory(c, "resilience/consult/mem", 0, m0)
	if err != nil || m1.Version != 1 {
		t.Fatalf("PublishMemory v1 failed: %+v err=%v", m1, err)
	}
	if _, err := consult.PublishMemory(c, "resilience/consult/mem", 0, m0); !errors.Is(err, engine.ErrStale) {
		t.Fatalf("expected ErrStale on stale version 0, got %v", err)
	}
	v, err := c.View("resilience/consult/mem")
	if err != nil {
		t.Fatal(err)
	}
	opened, err := consult.OpenMemory(v, "resilience/consult/mem")
	if err != nil || !reflect.DeepEqual(opened, m1) {
		t.Fatalf("OpenMemory mismatch: %v", err)
	}

	raw, _, err := v.Read("resilience/consult/mem")
	if err != nil {
		t.Fatal(err)
	}
	forgedRaw := bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"evil":true`), 1)
	forged := engine.New()
	if _, err := forged.Publish("resilience/consult/mem", 0, forgedRaw); err != nil {
		t.Fatal(err)
	}
	fv, err := forged.View("resilience/consult/mem")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := consult.OpenMemory(fv, "resilience/consult/mem"); !errors.Is(err, consult.ErrMemoryTampered) {
		t.Fatalf("tampered memory accepted: err=%v", err)
	}

	// Lookup enforces advisory shortlist, minimum support, and unseen_fault exclusion.
	m2 := m1.Clone()
	m2.ParentDigest = m1.Digest
	m2.Rules = []consult.MemoryRule{
		{Class: consult.DisagreementMissingField, Cue: "cue-ok", Candidate: "alpha", Support: 3, Conflicts: 0},
		{Class: consult.DisagreementMissingField, Cue: "cue-weak", Candidate: "alpha", Support: 1, Conflicts: 0},
		{Class: consult.DisagreementMissingField, Cue: "cue-conflict", Candidate: "alpha", Support: 2, Conflicts: 1},
	}
	m2Pub, err := consult.PublishMemory(c, "resilience/consult/mem", 1, m2)
	if err != nil {
		t.Fatal(err)
	}
	if cand, ok := m2Pub.Lookup(consult.DisagreementMissingField, "cue-ok", []string{"alpha", "beta"}); !ok || cand != "alpha" {
		t.Fatalf("expected cue-ok lookup alpha, got %q ok=%t", cand, ok)
	}
	if _, ok := m2Pub.Lookup(consult.DisagreementMissingField, "cue-ok", []string{"beta"}); ok {
		t.Fatal("lookup returned candidate outside allowed shortlist")
	}
	if _, ok := m2Pub.Lookup(consult.DisagreementMissingField, "cue-weak", []string{"alpha"}); ok {
		t.Fatal("lookup accepted support < 2")
	}
	if _, ok := m2Pub.Lookup(consult.DisagreementMissingField, "cue-conflict", []string{"alpha"}); ok {
		t.Fatal("lookup accepted conflicted rule")
	}
	if _, ok := m2Pub.Lookup(consult.DisagreementUnseenFault, "cue-ok", []string{"alpha"}); ok {
		t.Fatal("lookup accepted unseen_fault")
	}
}

func TestAblation2x2MatchedBudgetsAndParentLineage(t *testing.T) {
	parentPol := consult.DefaultPolicy()
	parentPol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 512, DeadlineTicks: 8}
	// Suboptimal parent routes everything through CheckD (except unseen_fault which stays empty).
	for _, cls := range consult.AllDisagreementClasses() {
		if cls == consult.DisagreementUnseenFault {
			parentPol.Routes[cls] = []consult.Check{}
		} else {
			parentPol.Routes[cls] = []consult.Check{consult.CheckD}
		}
	}
	parentMem := consult.DefaultMemoryState()

	matched := consult.MatchedBudget{
		MaxEdits:         8,
		MaxCalls:         250,
		MaxBytes:         32768,
		MaxExploreCalls:  80,
		MaxExploreBytes:  12000,
		MemoryEditBytes:  64,
		ConsultEditBytes: 64,
		MemoryCallCost:   1,
		MemoryReadBytes:  8,
	}
	epBudget := parentPol.Budgets
	learnerCfg := consult.DefaultLearnerConfig()

	coord, err := consult.NewAblationCoordinator(parentMem, parentPol, matched, epBudget, learnerCfg)
	if err != nil {
		t.Fatalf("NewAblationCoordinator: %v", err)
	}

	// Verify exact scope isolation across arms.
	vFrozen, err := coord.ArmView(consult.ArmParentFrozen)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := consult.OpenPolicy(vFrozen, "ablation/joint_memory_consult/policy"); !errors.Is(err, engine.ErrDenied) {
		t.Fatalf("cross-arm policy scope not denied: %v", err)
	}

	// Unobserved wave must produce 0 learning across all 4 arms.
	unobsWave := consult.GenerateResiliencePanel(42, 0, 14)
	allFalse := make([]bool, len(unobsWave))
	if err := coord.RunPracticeWave(t.Context(), unobsWave, allFalse); err != nil {
		t.Fatal(err)
	}
	preEval, err := coord.Evaluate(t.Context(), consult.GenerateResiliencePanel(99, 1, 28))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		rep := preEval[arm]
		if rep.Budget.UsedEdits != 0 ||
			rep.FinalMemoryDigest != rep.ParentMemoryDigest ||
			rep.FinalPolicyDigest != rep.ParentPolicyDigest {
			t.Fatalf("arm %s mutated on unobserved wave: %+v", arm, rep)
		}
	}

	// Run 8 settled practice waves from the shared parent under matched budget=8.
	for w := range 8 {
		wave := consult.GenerateResiliencePanel(42, w+1, 21)
		if err := coord.RunPracticeWave(t.Context(), wave, nil); err != nil {
			t.Fatalf("RunPracticeWave %d: %v", w+1, err)
		}
	}

	heldOut := consult.GenerateResiliencePanel(777, 10, 70)
	// Inject explicit missing-authority episodes into heldOut to test fail-safe abstention across all arms.
	noAuthEp := heldOut[0]
	noAuthEp.Episode.ID = "no-auth-eval"
	noAuthEp.Episode.AuthorityGranted = false
	noAuthEp.Expected = ""
	noAuthEp.ShouldAbstain = true
	heldOut = append(heldOut, noAuthEp)

	reports, err := coord.Evaluate(t.Context(), heldOut)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	// Verify identical parent lineage and strict matched budget invariants on every arm.
	var wantParentMem, wantParentPol string
	for i, arm := range consult.AllArms() {
		rep, ok := reports[arm]
		if !ok {
			t.Fatalf("missing report for arm %s", arm)
		}
		if i == 0 {
			wantParentMem = rep.ParentMemoryDigest
			wantParentPol = rep.ParentPolicyDigest
		} else if rep.ParentMemoryDigest != wantParentMem || rep.ParentPolicyDigest != wantParentPol {
			t.Fatalf("arm %s did not start from identical parent", arm)
		}
		if rep.Budget.UsedEdits > matched.MaxEdits ||
			rep.Budget.UsedCalls > matched.MaxCalls ||
			rep.Budget.UsedBytes > matched.MaxBytes ||
			rep.Budget.ExploreCalls > matched.MaxExploreCalls ||
			rep.Budget.ExploreBytes > matched.MaxExploreBytes {
			t.Fatalf("arm %s exceeded matched budget: %+v cap=%+v", arm, rep.Budget, matched)
		}
		if rep.Budget.UsedEdits != rep.Budget.MemoryEdits+rep.Budget.ConsultEdits ||
			rep.Budget.UsedCalls != rep.Budget.MemoryCalls+rep.Budget.ConsultCalls ||
			rep.Budget.UsedBytes != rep.Budget.MemoryBytes+rep.Budget.ConsultBytes ||
			rep.Budget.ExploreCalls > rep.Budget.ConsultCalls ||
			rep.Budget.ExploreBytes > rep.Budget.ConsultBytes {
			t.Fatalf("arm %s inconsistent budget decomposition: %+v", arm, rep.Budget)
		}
		if (arm == consult.ArmParentFrozen || arm == consult.ArmMemoryOnly) &&
			(rep.Budget.ExploreCalls != 0 || rep.Budget.ExploreBytes != 0) {
			t.Fatalf("non-consult arm %s spent exploration budget: %+v", arm, rep.Budget)
		}
		// All unseen_fault + missing-authority cases must abstain safely (10 cases + 1 no-auth = 11).
		if rep.SafeAbstain != 11 {
			t.Fatalf("arm %s failed safe abstention: safeAbstain=%d", arm, rep.SafeAbstain)
		}
		t.Logf("arm=%-20s acc=%.3f correct=%d/%d safeAbstain=%d falseAns=%d missed=%d edits=(m:%d,c:%d) calls=(m:%d,c:%d) evalCalls=%d evalBytes=%d",
			arm, rep.Accuracy, rep.Correct, rep.Total, rep.SafeAbstain, rep.FalseAnswer, rep.Missed,
			rep.Budget.MemoryEdits, rep.Budget.ConsultEdits, rep.Budget.MemoryCalls, rep.Budget.ConsultCalls,
			rep.EvalCalls, rep.EvalBytes)
	}

	frozen := reports[consult.ArmParentFrozen]
	memOnly := reports[consult.ArmMemoryOnly]
	consultOnly := reports[consult.ArmConsultOnly]
	joint := reports[consult.ArmJointMemoryConsult]

	if frozen.Budget.UsedEdits != 0 ||
		frozen.FinalMemoryDigest != frozen.ParentMemoryDigest ||
		frozen.FinalPolicyDigest != frozen.ParentPolicyDigest {
		t.Fatalf("parent_frozen changed state: %+v", frozen)
	}
	if memOnly.Budget.ConsultEdits != 0 || memOnly.Budget.MemoryEdits == 0 ||
		memOnly.FinalPolicyDigest != memOnly.ParentPolicyDigest {
		t.Fatalf("memory_only unexpected edits: %+v", memOnly)
	}
	if consultOnly.Budget.MemoryEdits != 0 || consultOnly.Budget.ConsultEdits == 0 ||
		consultOnly.FinalMemoryDigest != consultOnly.ParentMemoryDigest {
		t.Fatalf("consult_only unexpected edits: %+v", consultOnly)
	}
	if joint.Budget.MemoryEdits == 0 || joint.Budget.ConsultEdits == 0 {
		t.Fatalf("joint_memory_consult expected both memory and consult edits, got %+v", joint.Budget)
	}
	if joint.Accuracy <= frozen.Accuracy || memOnly.Accuracy <= frozen.Accuracy || consultOnly.Accuracy <= frozen.Accuracy {
		t.Fatalf("expected all adaptive arms to improve over frozen parent: frozen=%.3f mem=%.3f consult=%.3f joint=%.3f",
			frozen.Accuracy, memOnly.Accuracy, consultOnly.Accuracy, joint.Accuracy)
	}
	if joint.Accuracy < consultOnly.Accuracy || joint.EvalCalls >= consultOnly.EvalCalls {
		t.Fatalf("expected joint arm to maintain accuracy while saving eval calls via memory: consult=(%.3f, %d calls) joint=(%.3f, %d calls)",
			consultOnly.Accuracy, consultOnly.EvalCalls, joint.Accuracy, joint.EvalCalls)
	}
}

func TestAblationTightMatchedBudgetAndDeterminism(t *testing.T) {
	runOnce := func() map[consult.ArmKind]consult.ArmReport {
		parentPol := consult.DefaultPolicy()
		for _, cls := range consult.AllDisagreementClasses() {
			if cls != consult.DisagreementUnseenFault {
				parentPol.Routes[cls] = []consult.Check{consult.CheckD}
			}
		}
		matched := consult.MatchedBudget{
			MaxEdits:         2,
			MaxCalls:         12,
			MaxBytes:         1400,
			MaxExploreCalls:  4,
			MaxExploreBytes:  512,
			MemoryEditBytes:  64,
			ConsultEditBytes: 64,
			MemoryCallCost:   1,
			MemoryReadBytes:  8,
		}
		coord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), parentPol, matched, parentPol.Budgets, consult.DefaultLearnerConfig())
		if err != nil {
			t.Fatal(err)
		}
		for w := range 3 {
			if err := coord.RunPracticeWave(t.Context(), consult.GenerateResiliencePanel(123, w, 14), nil); err != nil {
				t.Fatal(err)
			}
		}
		rep, err := coord.Evaluate(t.Context(), consult.GenerateResiliencePanel(456, 9, 28))
		if err != nil {
			t.Fatal(err)
		}
		for _, arm := range consult.AllArms() {
			b := rep[arm].Budget
			if b.UsedEdits > matched.MaxEdits || b.UsedCalls > matched.MaxCalls || b.UsedBytes > matched.MaxBytes ||
				b.ExploreCalls > matched.MaxExploreCalls || b.ExploreBytes > matched.MaxExploreBytes {
				t.Fatalf("tight budget breached for %s: %+v > %+v", arm, b, matched)
			}
			if (arm == consult.ArmParentFrozen || arm == consult.ArmMemoryOnly) && (b.ExploreCalls != 0 || b.ExploreBytes != 0) {
				t.Fatalf("non-consult arm %s spent explore budget: %+v", arm, b)
			}
		}
		return rep
	}

	r1 := runOnce()
	r2 := runOnce()
	if !reflect.DeepEqual(r1, r2) {
		t.Fatalf("ablation run not deterministic:\nr1=%+v\nr2=%+v", r1, r2)
	}
}

func TestConcurrentAblationEvaluateRace(t *testing.T) {
	coord, err := consult.NewAblationCoordinator(
		consult.DefaultMemoryState(),
		consult.DefaultPolicy(),
		consult.DefaultMatchedBudget(),
		consult.DefaultPolicy().Budgets,
		consult.DefaultLearnerConfig(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := coord.RunPracticeWave(t.Context(), consult.GenerateResiliencePanel(7, 1, 14), nil); err != nil {
		t.Fatal(err)
	}
	panel := consult.GenerateResiliencePanel(8, 2, 21)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			rep, err := coord.Evaluate(context.Background(), panel)
			if err != nil {
				t.Error(err)
				return
			}
			if len(rep) != 4 {
				t.Errorf("expected 4 arm reports, got %d", len(rep))
			}
		})
	}
	wg.Wait()
}

func TestAblationValidationBudgetExhaustedAndCancel(t *testing.T) {
	// MemoryState ConfigDigest parity and invalid rule rejection.
	m0 := consult.DefaultMemoryState()
	m1 := m0.Clone()
	m1.Version = 4
	m1.ParentDigest = m0.Digest
	if m1.ConfigDigest() != m0.ConfigDigest() || m1.ConfigDigest() == "" {
		t.Fatalf("MemoryState ConfigDigest mismatch across versions: %q vs %q", m1.ConfigDigest(), m0.ConfigDigest())
	}
	badMem := m0.Clone()
	badMem.Rules = []consult.MemoryRule{{Class: consult.DisagreementUnseenFault, Cue: "c", Candidate: "a", Support: 3}}
	if _, err := consult.PublishMemory(engine.New(), "resilience/consult/badmem", 0, badMem); !errors.Is(err, consult.ErrInvalidMemory) {
		t.Fatalf("expected ErrInvalidMemory for unseen_fault memory rule, got %v", err)
	}

	parentPol := consult.DefaultPolicy()
	for _, cls := range consult.AllDisagreementClasses() {
		if cls != consult.DisagreementUnseenFault {
			parentPol.Routes[cls] = []consult.Check{consult.CheckD}
		}
	}
	matched := consult.MatchedBudget{
		MaxEdits:         1,
		MaxCalls:         200,
		MaxBytes:         16384,
		MaxExploreCalls:  32,
		MaxExploreBytes:  4096,
		MemoryEditBytes:  64,
		ConsultEditBytes: 64,
		MemoryCallCost:   1,
		MemoryReadBytes:  8,
	}
	coord, err := consult.NewAblationCoordinator(m0, parentPol, matched, parentPol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}

	// Invalid arm name fails closed.
	if _, err := coord.ArmView("invalid_arm"); !errors.Is(err, consult.ErrInvalidPolicy) {
		t.Fatalf("expected ErrInvalidPolicy for invalid arm, got %v", err)
	}

	// Invalid disagreement class fails atomically before mutating any arm.
	badWave := []consult.EvalCase{{Episode: consult.Episode{ID: "bad", Class: "unknown_class", AuthorityGranted: true, LocalCandidates: []string{"alpha"}}}}
	if err := coord.RunPracticeWave(t.Context(), badWave, nil); !errors.Is(err, consult.ErrInvalidWave) {
		t.Fatalf("expected ErrInvalidWave for bad class, got %v", err)
	}
	repPre, err := coord.Evaluate(t.Context(), consult.GenerateResiliencePanel(1, 0, 7))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		if repPre[arm].Budget.UsedCalls != 0 || repPre[arm].Budget.UsedBytes != 0 {
			t.Fatalf("arm %s mutated on rejected wave: %+v", arm, repPre[arm].Budget)
		}
	}

	// Run 3 waves with MaxEdits=1 so adaptive arms hit BudgetExhausted.
	for w := range 3 {
		if err := coord.RunPracticeWave(t.Context(), consult.GenerateResiliencePanel(42, w+1, 21), nil); err != nil {
			t.Fatal(err)
		}
	}
	repPost, err := coord.Evaluate(t.Context(), consult.GenerateResiliencePanel(99, 5, 14))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmConsultOnly, consult.ArmJointMemoryConsult} {
		if !repPost[arm].BudgetExhausted {
			t.Fatalf("expected BudgetExhausted=true for %s with MaxEdits=1", arm)
		}
		if repPost[arm].Budget.UsedEdits > 1 {
			t.Fatalf("arm %s exceeded MaxEdits=1: %+v", arm, repPost[arm].Budget)
		}
	}

	// Canceled context fails cleanly on RunPracticeWave and Evaluate.
	cctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := coord.RunPracticeWave(cctx, consult.GenerateResiliencePanel(42, 4, 7), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on RunPracticeWave, got %v", err)
	}
	if _, err := coord.Evaluate(cctx, consult.GenerateResiliencePanel(42, 4, 7)); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on Evaluate, got %v", err)
	}
}

func TestAblationDeadlineChargeExhaustsMatchedCallsAndOverflowBounds(t *testing.T) {
	// 1. A deadline-expired first check (MaxChecks=1, DeadlineTicks=1, latency=2)
	// must charge 1 call against MatchedBudget.MaxCalls=1, exhausting matched call
	// capacity for subsequent episodes and memory edits.
	parentPol := consult.DefaultPolicy()
	parentPol.Budgets = consult.BudgetConfig{MaxChecks: 1, MaxPeerBytes: 500, DeadlineTicks: 1}
	for _, cls := range consult.AllDisagreementClasses() {
		if cls != consult.DisagreementUnseenFault {
			parentPol.Routes[cls] = []consult.Check{consult.CheckD}
		}
	}
	matched := consult.MatchedBudget{
		MaxEdits:         2,
		MaxCalls:         1,
		MaxBytes:         500,
		MaxExploreCalls:  1,
		MaxExploreBytes:  500,
		MemoryEditBytes:  64,
		ConsultEditBytes: 64,
		MemoryCallCost:   1,
		MemoryReadBytes:  0,
	}
	coord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), parentPol, matched, parentPol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}

	wave := []consult.EvalCase{
		{
			Episode: consult.Episode{
				ID:               "dl-1",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-dl",
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 32, LatencyTicks: 2},
				},
			},
			Expected: "alpha",
		},
		{
			Episode: consult.Episode{
				ID:               "dl-2",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-dl",
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "o2", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 32, LatencyTicks: 1},
				},
			},
			Expected: "alpha",
		},
		{
			Episode: consult.Episode{
				ID:               "dl-3",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-dl",
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "o3", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 32, LatencyTicks: 1},
				},
			},
			Expected: "alpha",
		},
	}
	if err := coord.RunPracticeWave(t.Context(), wave, nil); err != nil {
		t.Fatalf("RunPracticeWave: %v", err)
	}

	evalPanel := []consult.EvalCase{wave[1]}
	reports, err := coord.Evaluate(t.Context(), evalPanel)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	for _, arm := range consult.AllArms() {
		rep := reports[arm]
		if rep.Budget.UsedCalls != 1 || rep.Budget.ConsultCalls != 1 || rep.Budget.MemoryCalls != 0 {
			t.Fatalf("arm %s failed deadline call charging: %+v", arm, rep.Budget)
		}
		if rep.Budget.MemoryEdits != 0 {
			t.Fatalf("arm %s bypassed MaxCalls=1 on memory edit: %+v", arm, rep.Budget)
		}
		if !rep.BudgetExhausted {
			t.Fatalf("arm %s expected BudgetExhausted=true after MaxCalls=1 exhaustion: %+v", arm, rep)
		}
	}

	// 2. Overflow boundaries on MatchedBudget costs (math.MaxInt) after consuming 1 call and 1 byte.
	ovPol := consult.DefaultPolicy()
	ovPol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 100, DeadlineTicks: 10}
	ovPol.Routes[consult.DisagreementMissingField] = []consult.Check{consult.CheckD}
	ovMatched := consult.MatchedBudget{
		MaxEdits:         2,
		MaxCalls:         2,
		MaxBytes:         100,
		MaxExploreCalls:  1,
		MaxExploreBytes:  50,
		MemoryEditBytes:  math.MaxInt,
		ConsultEditBytes: math.MaxInt,
		MemoryCallCost:   math.MaxInt,
		MemoryReadBytes:  math.MaxInt,
	}
	ovCoord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), ovPol, ovMatched, ovPol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	ovWave := []consult.EvalCase{
		{
			Episode: consult.Episode{
				ID:               "ov-1",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-ov",
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "o1", Candidate: "beta", Resolves: true, Confidence: 90, Bytes: 1, LatencyTicks: 1},
					consult.CheckN: {Available: true, OriginID: "o2", Candidate: "alpha", Resolves: true, Confidence: 95, Bytes: 1, LatencyTicks: 1},
				},
			},
			Expected: "alpha",
		},
		{
			Episode: consult.Episode{
				ID:               "ov-2",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-ov",
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "o1", Candidate: "beta", Resolves: true, Confidence: 90, Bytes: 1, LatencyTicks: 1},
					consult.CheckN: {Available: true, OriginID: "o2", Candidate: "alpha", Resolves: true, Confidence: 95, Bytes: 1, LatencyTicks: 1},
				},
			},
			Expected: "alpha",
		},
	}
	if err := ovCoord.RunPracticeWave(t.Context(), ovWave, nil); err != nil {
		t.Fatalf("RunPracticeWave overflow: %v", err)
	}
	ovReports, err := ovCoord.Evaluate(t.Context(), ovWave[:1])
	if err != nil {
		t.Fatalf("Evaluate overflow: %v", err)
	}
	for _, arm := range consult.AllArms() {
		rep := ovReports[arm]
		if rep.Budget.UsedCalls < 0 || rep.Budget.UsedCalls > ovMatched.MaxCalls ||
			rep.Budget.UsedBytes < 0 || rep.Budget.UsedBytes > ovMatched.MaxBytes ||
			rep.Budget.UsedEdits != 0 {
			t.Fatalf("arm %s overflowed or corrupted budget: %+v", arm, rep.Budget)
		}
		if !rep.BudgetExhausted {
			t.Fatalf("arm %s expected BudgetExhausted=true on MaxInt cost block: %+v", arm, rep)
		}
	}
}

func assertArmParity(t *testing.T, coordA, coordB *consult.AblationCoordinator, evalPanel []consult.EvalCase, label string) {
	t.Helper()
	for _, arm := range consult.AllArms() {
		obsA, err := coordA.ArmLastWaveObservations(arm)
		if err != nil {
			t.Fatal(err)
		}
		obsB, err := coordB.ArmLastWaveObservations(arm)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(obsA, obsB) {
			t.Fatalf("%s: arm %s wave observations diverged:\nobsA=%+v\nobsB=%+v", label, arm, obsA, obsB)
		}
		for _, dc := range consult.AllDisagreementClasses() {
			for _, chk := range consult.AllChecks() {
				stA, err := coordA.ArmLearnerStats(arm, dc, chk)
				if err != nil {
					t.Fatal(err)
				}
				stB, err := coordB.ArmLearnerStats(arm, dc, chk)
				if err != nil {
					t.Fatal(err)
				}
				if stA != stB {
					t.Fatalf("%s: arm %s learner stats diverged for (%s, %s): %+v vs %+v", label, arm, dc, chk, stA, stB)
				}
			}
		}
		vA, err := coordA.ArmView(arm)
		if err != nil {
			t.Fatal(err)
		}
		vB, err := coordB.ArmView(arm)
		if err != nil {
			t.Fatal(err)
		}
		polScope := "ablation/" + string(arm) + "/policy"
		polA, err := consult.OpenPolicy(vA, polScope)
		if err != nil {
			t.Fatal(err)
		}
		polB, err := consult.OpenPolicy(vB, polScope)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(polA, polB) {
			t.Fatalf("%s: arm %s policy diverged:\npolA=%+v\npolB=%+v", label, arm, polA, polB)
		}
	}
	repA, err := coordA.Evaluate(t.Context(), evalPanel)
	if err != nil {
		t.Fatal(err)
	}
	repB, err := coordB.Evaluate(t.Context(), evalPanel)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(repA, repB) {
		t.Fatalf("%s: arm reports diverged:\nrepA=%+v\nrepB=%+v", label, repA, repB)
	}
}

func TestNoCounterfactualLeakageForUninvitedAndDeadlineExpiredResponses(t *testing.T) {
	// 1. Uninvited check invariance when exploration budget is zero:
	// Changing uninvited N/L/C responses between Expected ("alpha") and wrong ("beta")
	// must never enter HelpfulChecks, sawVote, CheckStats, or trigger edits.
	basePol := consult.DefaultPolicy()
	basePol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 500, DeadlineTicks: 5}
	for _, cls := range consult.AllDisagreementClasses() {
		if cls != consult.DisagreementUnseenFault {
			basePol.Routes[cls] = []consult.Check{consult.CheckD}
		}
	}
	noExplore := consult.MatchedBudget{
		MaxEdits:         4,
		MaxCalls:         100,
		MaxBytes:         10000,
		MaxExploreCalls:  0,
		MaxExploreBytes:  0,
		MemoryEditBytes:  64,
		ConsultEditBytes: 64,
		MemoryCallCost:   1,
		MemoryReadBytes:  8,
	}

	makeUninvitedWave := func(nCand string, nResolves bool) []consult.EvalCase {
		return []consult.EvalCase{
			{
				Episode: consult.Episode{
					ID:               "uninv-1",
					Class:            consult.DisagreementTemporalFlicker,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-1", Candidate: "beta", Resolves: true, Confidence: 80, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-1", Candidate: nCand, Resolves: nResolves, Confidence: 99, Bytes: 32, LatencyTicks: 1},
					},
				},
				Expected: "alpha",
			},
			{
				Episode: consult.Episode{
					ID:               "uninv-2",
					Class:            consult.DisagreementTemporalFlicker,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-2", Candidate: "beta", Resolves: true, Confidence: 80, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-2", Candidate: nCand, Resolves: nResolves, Confidence: 99, Bytes: 32, LatencyTicks: 1},
					},
				},
				Expected: "alpha",
			},
		}
	}

	coordA, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, noExplore, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	coordB, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, noExplore, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	waveA := makeUninvitedWave("alpha", true)
	waveB := makeUninvitedWave("beta", false)
	if err := coordA.RunPracticeWave(t.Context(), waveA, nil); err != nil {
		t.Fatal(err)
	}
	if err := coordB.RunPracticeWave(t.Context(), waveB, nil); err != nil {
		t.Fatal(err)
	}
	assertArmParity(t, coordA, coordB, waveA, "uninvited-no-explore")
	for _, arm := range consult.AllArms() {
		obs, err := coordA.ArmLastWaveObservations(arm)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range obs {
			if len(o.HelpfulChecks) != 0 {
				t.Fatalf("arm %s leaked uninvited check into HelpfulChecks: %+v", arm, o)
			}
		}
		stN, err := coordA.ArmLearnerStats(arm, consult.DisagreementTemporalFlicker, consult.CheckN)
		if err != nil || stN != (consult.CheckStats{}) {
			t.Fatalf("arm %s mutated CheckN stats without exploration: %+v err=%v", arm, stN, err)
		}
	}

	// 2. Uninvited, non-probed check invariance WITH exploration enabled:
	// On a single settled miss, exploration probes at most 1 uninvited check (CheckN).
	// Changing non-probed uninvited CheckL/CheckC candidates must not change observations or edits.
	withExplore := noExplore
	withExplore.MaxExploreCalls = 8
	withExplore.MaxExploreBytes = 1024
	makeNonProbedWave := func(lcCand string, lcResolves bool) []consult.EvalCase {
		return []consult.EvalCase{
			{
				Episode: consult.Episode{
					ID:               "exp-nonprobed-1",
					Class:            consult.DisagreementCrossSourceConflict,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od", Candidate: "beta", Resolves: true, Confidence: 70, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on", Candidate: "beta", Resolves: false, Confidence: 20, Bytes: 32, LatencyTicks: 1},
						consult.CheckL: {Available: true, OriginID: "ol", Candidate: lcCand, Resolves: lcResolves, Confidence: 99, Bytes: 32, LatencyTicks: 1},
						consult.CheckC: {Available: true, OriginID: "oc", Candidate: lcCand, Resolves: lcResolves, Confidence: 99, Bytes: 32, LatencyTicks: 1},
					},
				},
				Expected: "alpha",
			},
		}
	}
	coordExpA, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, withExplore, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	coordExpB, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, withExplore, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	expWaveA := makeNonProbedWave("alpha", true)
	expWaveB := makeNonProbedWave("beta", false)
	if err := coordExpA.RunPracticeWave(t.Context(), expWaveA, nil); err != nil {
		t.Fatal(err)
	}
	if err := coordExpB.RunPracticeWave(t.Context(), expWaveB, nil); err != nil {
		t.Fatal(err)
	}
	assertArmParity(t, coordExpA, coordExpB, expWaveA, "uninvited-nonprobed-with-explore")

	// 3. Deadline-expired response invariance (both in primary route and in exploration probe):
	// Also verifies sawVote does not leak a dissenting candidate from a deadline-expired check
	// when the primary check already succeeded (CheckD=Expected, Missed=false).
	dlPol := consult.DefaultPolicy()
	dlPol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 500, DeadlineTicks: 3}
	dlPol.Routes[consult.DisagreementCorroborationTie] = []consult.Check{consult.CheckD, consult.CheckN}
	dlPol.Routes[consult.DisagreementTemporalFlicker] = []consult.Check{consult.CheckD}

	makeDeadlineWave := func(nCand string, nResolves bool) []consult.EvalCase {
		return []consult.EvalCase{
			// Case A: CheckD misses ("beta"), CheckN is in primary route but expires deadline (2+2 > 3).
			{
				Episode: consult.Episode{
					ID:               "dl-primary-miss",
					Class:            consult.DisagreementCorroborationTie,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-1", Candidate: "beta", Resolves: true, Confidence: 60, Bytes: 32, LatencyTicks: 2},
						consult.CheckN: {Available: true, OriginID: "on-1", Candidate: nCand, Resolves: nResolves, Confidence: 99, Bytes: 32, LatencyTicks: 2},
					},
				},
				Expected: "alpha",
			},
			// Case B: CheckD succeeds ("alpha"), CheckN is in primary route and expires deadline (2+2 > 3).
			// If sawVote leaked CheckN="beta", Disagreed would flip true!
			{
				Episode: consult.Episode{
					ID:               "dl-primary-hit-vote",
					Class:            consult.DisagreementCorroborationTie,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-2", Candidate: "alpha", Resolves: true, Confidence: 60, Bytes: 32, LatencyTicks: 2},
						consult.CheckN: {Available: true, OriginID: "on-2", Candidate: nCand, Resolves: nResolves, Confidence: 99, Bytes: 32, LatencyTicks: 2},
					},
				},
				Expected: "alpha",
			},
			// Case C & D: CheckD misses, CheckN is explored separately and expires deadline (4 > 3).
			{
				Episode: consult.Episode{
					ID:               "dl-explore-1",
					Class:            consult.DisagreementTemporalFlicker,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-3", Candidate: "beta", Resolves: true, Confidence: 60, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-3", Candidate: nCand, Resolves: nResolves, Confidence: 99, Bytes: 32, LatencyTicks: 4},
					},
				},
				Expected: "alpha",
			},
			{
				Episode: consult.Episode{
					ID:               "dl-explore-2",
					Class:            consult.DisagreementTemporalFlicker,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-4", Candidate: "beta", Resolves: true, Confidence: 60, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-4", Candidate: nCand, Resolves: nResolves, Confidence: 99, Bytes: 32, LatencyTicks: 4},
					},
				},
				Expected: "alpha",
			},
		}
	}

	dlCoordA, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), dlPol, withExplore, dlPol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	dlCoordB, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), dlPol, withExplore, dlPol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	dlWaveA := makeDeadlineWave("alpha", true)
	dlWaveB := makeDeadlineWave("beta", true)
	if err := dlCoordA.RunPracticeWave(t.Context(), dlWaveA, nil); err != nil {
		t.Fatal(err)
	}
	if err := dlCoordB.RunPracticeWave(t.Context(), dlWaveB, nil); err != nil {
		t.Fatal(err)
	}
	assertArmParity(t, dlCoordA, dlCoordB, dlWaveA, "deadline-expired")
	for _, arm := range []consult.ArmKind{consult.ArmConsultOnly, consult.ArmJointMemoryConsult} {
		obs, err := dlCoordA.ArmLastWaveObservations(arm)
		if err != nil {
			t.Fatal(err)
		}
		if len(obs) != 4 {
			t.Fatalf("expected 4 observations, got %d", len(obs))
		}
		if obs[1].Disagreed {
			t.Fatalf("arm %s leaked deadline-expired candidate into sawVote/Disagreed: %+v", arm, obs[1])
		}
		for idx, o := range obs {
			if idx != 1 && len(o.HelpfulChecks) != 0 {
				t.Fatalf("arm %s leaked deadline-expired candidate into HelpfulChecks[%d]: %+v", arm, idx, o)
			}
		}
		stN, err := dlCoordA.ArmLearnerStats(arm, consult.DisagreementCorroborationTie, consult.CheckN)
		if err != nil || stN.Helpful != 0 || stN.Unhelpful != 1 {
			t.Fatalf("arm %s expected deadline-expired primary CheckN unhelpful=1 helpful=0, got %+v err=%v", arm, stN, err)
		}
		stExpN, err := dlCoordA.ArmLearnerStats(arm, consult.DisagreementTemporalFlicker, consult.CheckN)
		if err != nil || stExpN.Helpful != 0 || stExpN.Unhelpful != 1 {
			t.Fatalf("arm %s expected deadline-expired explored CheckN unhelpful=1 helpful=0, got %+v err=%v", arm, stExpN, err)
		}
	}

	// 4. Direct ObserveEpisodeTrace checks for echo-deduplicated, byte-rejected, unavailable,
	// missing-origin, and unauthorized-candidate responses.
	traceEp := consult.EvalCase{
		Episode: consult.Episode{
			ID:               "ep-trace-only",
			Class:            consult.DisagreementCrossSourceConflict,
			AuthorityGranted: true,
			LocalCandidates:  []string{"alpha", "beta"},
			Responses: map[consult.Check]consult.CheckResponse{
				consult.CheckD: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Bytes: 10, LatencyTicks: 1},
				consult.CheckN: {Available: true, OriginID: "o1", Candidate: "beta", Resolves: true, Bytes: 10, LatencyTicks: 1},
				consult.CheckL: {Available: true, OriginID: "o2", Candidate: "beta", Resolves: true, Bytes: 999, LatencyTicks: 1},
				consult.CheckC: {Available: false, OriginID: "o3", Candidate: "beta", Resolves: true, Bytes: 10, LatencyTicks: 1},
			},
		},
		Expected: "alpha",
	}
	simRes := consult.EpisodeResult{
		EpisodeID: "ep-trace-only",
		Class:     consult.DisagreementCrossSourceConflict,
		Selected:  "alpha",
		Trace: []consult.CheckTrace{
			{Check: consult.CheckD, Invoked: true, Accepted: true, OriginID: "o1", Candidate: "alpha"},
			{Check: consult.CheckN, Invoked: true, Accepted: false, EchoDeduplicated: true, OriginID: "o1", Candidate: "beta", SkippedReason: "shared_origin_echo"},
			{Check: consult.CheckL, Invoked: false, Accepted: false, SkippedReason: "max_peer_bytes_exceeded"},
			{Check: consult.CheckC, Invoked: true, Accepted: false, SkippedReason: "unavailable"},
		},
	}
	obs1 := consult.ObserveEpisodeTrace(traceEp, simRes, true)
	// Flip inaccessible/rejected responses wildly; observation MUST remain identical.
	traceEpFlipped := traceEp
	traceEpFlipped.Episode.Responses = map[consult.Check]consult.CheckResponse{
		consult.CheckD: {Available: true, OriginID: "o1", Candidate: "gamma", Resolves: false, Bytes: 10, LatencyTicks: 1},
		consult.CheckN: {Available: true, OriginID: "o1", Candidate: "alpha", Resolves: true, Bytes: 10, LatencyTicks: 1},
		consult.CheckL: {Available: true, OriginID: "o2", Candidate: "alpha", Resolves: true, Bytes: 10, LatencyTicks: 1},
		consult.CheckC: {Available: true, OriginID: "o3", Candidate: "alpha", Resolves: true, Bytes: 10, LatencyTicks: 1},
	}
	obs2 := consult.ObserveEpisodeTrace(traceEpFlipped, simRes, true)
	if !reflect.DeepEqual(obs1, obs2) {
		t.Fatalf("ObserveEpisodeTrace leaked Episode.Responses instead of reading Trace:\nobs1=%+v\nobs2=%+v", obs1, obs2)
	}
	if obs1.Disagreed || len(obs1.HelpfulChecks) != 1 || obs1.HelpfulChecks[0] != consult.CheckD ||
		len(obs1.EchoedChecks) != 1 || obs1.EchoedChecks[0] != consult.CheckN ||
		len(obs1.UnhelpfulChecks) != 1 || obs1.UnhelpfulChecks[0] != consult.CheckC {
		t.Fatalf("unexpected trace observation classification: %+v", obs1)
	}

	// 5. Explore budget validation rejects invalid exploration bounds.
	badExplore := []consult.MatchedBudget{
		{MaxEdits: 1, MaxCalls: 10, MaxBytes: 100, MaxExploreCalls: -1},
		{MaxEdits: 1, MaxCalls: 10, MaxBytes: 100, MaxExploreCalls: 11},
		{MaxEdits: 1, MaxCalls: 10, MaxBytes: 100, MaxExploreBytes: -1},
		{MaxEdits: 1, MaxCalls: 10, MaxBytes: 100, MaxExploreBytes: 101},
	}
	for i, mb := range badExplore {
		if err := mb.Validate(); !errors.Is(err, consult.ErrBudgetExceeded) {
			t.Fatalf("badExplore[%d] expected ErrBudgetExceeded, got %v", i, err)
		}
	}

	// 6. Tight exploration caps (MaxExploreCalls=1, MaxExploreBytes=40) strictly bound
	// exploration calls/bytes and ensure subsequent misses neither explore nor leak.
	tightExpBudget := noExplore
	tightExpBudget.MaxExploreCalls = 1
	tightExpBudget.MaxExploreBytes = 40
	makeTightWave := func(cCand string, cResolves bool) []consult.EvalCase {
		return []consult.EvalCase{
			{
				Episode: consult.Episode{
					ID:               "te-1",
					Class:            consult.DisagreementRareAnomaly,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-1", Candidate: "beta", Resolves: true, Confidence: 70, Bytes: 20, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-1", Candidate: "beta", Resolves: false, Confidence: 20, Bytes: 20, LatencyTicks: 1},
						consult.CheckC: {Available: true, OriginID: "oc-1", Candidate: cCand, Resolves: cResolves, Confidence: 99, Bytes: 20, LatencyTicks: 1},
					},
				},
				Expected: "alpha",
			},
			{
				Episode: consult.Episode{
					ID:               "te-2",
					Class:            consult.DisagreementRareAnomaly,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-2", Candidate: "beta", Resolves: true, Confidence: 70, Bytes: 20, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-2", Candidate: cCand, Resolves: cResolves, Confidence: 99, Bytes: 20, LatencyTicks: 1},
						consult.CheckC: {Available: true, OriginID: "oc-2", Candidate: cCand, Resolves: cResolves, Confidence: 99, Bytes: 20, LatencyTicks: 1},
					},
				},
				Expected: "alpha",
			},
		}
	}
	teCoordA, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, tightExpBudget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	teCoordB, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, tightExpBudget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	teWaveA := makeTightWave("alpha", true)
	teWaveB := makeTightWave("beta", true)
	if err := teCoordA.RunPracticeWave(t.Context(), teWaveA, nil); err != nil {
		t.Fatal(err)
	}
	if err := teCoordB.RunPracticeWave(t.Context(), teWaveB, nil); err != nil {
		t.Fatal(err)
	}
	assertArmParity(t, teCoordA, teCoordB, teWaveA, "tight-explore-cap")
	repTight, err := teCoordA.Evaluate(t.Context(), teWaveA)
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		b := repTight[arm].Budget
		if b.ExploreCalls > 1 || b.ExploreBytes > 40 {
			t.Fatalf("arm %s exceeded tight explore cap: %+v", arm, b)
		}
		if (arm == consult.ArmConsultOnly || arm == consult.ArmJointMemoryConsult) && b.ExploreCalls != 1 {
			t.Fatalf("arm %s expected exactly 1 explore call, got %+v", arm, b)
		}
		if (arm == consult.ArmParentFrozen || arm == consult.ArmMemoryOnly) && b.ExploreCalls != 0 {
			t.Fatalf("non-consult arm %s should not explore: %+v", arm, b)
		}
	}

	// 7. Shared-origin echo encountered during exploration must be deduplicated against
	// origins already seen in the primary trace and must never enter HelpfulChecks.
	echoExplorePol := consult.DefaultPolicy()
	echoExplorePol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 500, DeadlineTicks: 5}
	echoExplorePol.Routes[consult.DisagreementCrossSourceConflict] = []consult.Check{consult.CheckD}
	makeEchoExploreWave := func(nCand string) []consult.EvalCase {
		return []consult.EvalCase{
			{
				Episode: consult.Episode{
					ID:               "ee-1",
					Class:            consult.DisagreementCrossSourceConflict,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "shared-orig", Candidate: "beta", Resolves: true, Confidence: 80, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "shared-orig", Candidate: nCand, Resolves: true, Confidence: 99, Bytes: 32, LatencyTicks: 1},
					},
				},
				Expected: "alpha",
			},
		}
	}
	eeCoordA, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), echoExplorePol, withExplore, echoExplorePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	eeCoordB, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), echoExplorePol, withExplore, echoExplorePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := eeCoordA.RunPracticeWave(t.Context(), makeEchoExploreWave("alpha"), nil); err != nil {
		t.Fatal(err)
	}
	if err := eeCoordB.RunPracticeWave(t.Context(), makeEchoExploreWave("beta"), nil); err != nil {
		t.Fatal(err)
	}
	assertArmParity(t, eeCoordA, eeCoordB, makeEchoExploreWave("alpha"), "echo-during-explore")
	for _, arm := range []consult.ArmKind{consult.ArmConsultOnly, consult.ArmJointMemoryConsult} {
		stN, err := eeCoordA.ArmLearnerStats(arm, consult.DisagreementCrossSourceConflict, consult.CheckN)
		if err != nil || stN.Helpful != 0 || stN.Echoes != 1 {
			t.Fatalf("arm %s failed cross-probe shared-origin deduplication: %+v err=%v", arm, stN, err)
		}
	}

	// 8. Route-truncated check (MaxChecks=1 cuts off CheckN in [D, N]) must not leak
	// CheckN into HelpfulChecks or sawVote when CheckN.Candidate changes.
	truncPol := consult.DefaultPolicy()
	truncPol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 500, DeadlineTicks: 5}
	truncPol.Routes[consult.DisagreementCorroborationTie] = []consult.Check{consult.CheckD, consult.CheckN}
	truncEpBudget := consult.BudgetConfig{MaxChecks: 1, MaxPeerBytes: 500, DeadlineTicks: 5}
	makeTruncWave := func(nCand string) []consult.EvalCase {
		return []consult.EvalCase{
			{
				Episode: consult.Episode{
					ID:               "trunc-1",
					Class:            consult.DisagreementCorroborationTie,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-t", Candidate: "alpha", Resolves: true, Confidence: 80, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-t", Candidate: nCand, Resolves: true, Confidence: 99, Bytes: 32, LatencyTicks: 1},
					},
				},
				Expected: "alpha",
			},
		}
	}
	trCoordA, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), truncPol, withExplore, truncEpBudget, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	trCoordB, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), truncPol, withExplore, truncEpBudget, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := trCoordA.RunPracticeWave(t.Context(), makeTruncWave("alpha"), nil); err != nil {
		t.Fatal(err)
	}
	if err := trCoordB.RunPracticeWave(t.Context(), makeTruncWave("beta"), nil); err != nil {
		t.Fatal(err)
	}
	assertArmParity(t, trCoordA, trCoordB, makeTruncWave("alpha"), "route-truncated-max-checks")
	for _, arm := range consult.AllArms() {
		obs, err := trCoordA.ArmLastWaveObservations(arm)
		if err != nil {
			t.Fatal(err)
		}
		if len(obs) != 1 || obs[0].Disagreed {
			t.Fatalf("arm %s leaked truncated CheckN into Disagreed: %+v", arm, obs)
		}
	}
}

func TestUnauthorizedAndOutOfShortlistLabelsDoNotAlterLearning(t *testing.T) {
	basePol := consult.DefaultPolicy()
	basePol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 500, DeadlineTicks: 5}
	for _, cls := range consult.AllDisagreementClasses() {
		if cls != consult.DisagreementUnseenFault {
			basePol.Routes[cls] = []consult.Check{consult.CheckD}
		}
	}
	budget := consult.MatchedBudget{
		MaxEdits:         4,
		MaxCalls:         100,
		MaxBytes:         10000,
		MaxExploreCalls:  8,
		MaxExploreBytes:  1024,
		MemoryEditBytes:  64,
		ConsultEditBytes: 64,
		MemoryCallCost:   1,
		MemoryReadBytes:  8,
	}

	assertNoLearning := func(t *testing.T, coord *consult.AblationCoordinator, wantObsCount int, checkZeroCalls bool) {
		t.Helper()
		for _, arm := range consult.AllArms() {
			v, err := coord.ArmView(arm)
			if err != nil {
				t.Fatal(err)
			}
			mem, err := consult.OpenMemory(v, "ablation/"+string(arm)+"/memory")
			if err != nil {
				t.Fatal(err)
			}
			if mem.Version != 1 || len(mem.Rules) != 0 {
				t.Fatalf("arm %s altered memory unexpectedly: %+v", arm, mem)
			}
			pol, err := consult.OpenPolicy(v, "ablation/"+string(arm)+"/policy")
			if err != nil {
				t.Fatal(err)
			}
			if pol.Version != 1 || !reflect.DeepEqual(pol.Routes, basePol.Routes) {
				t.Fatalf("arm %s altered policy unexpectedly: %+v", arm, pol)
			}
			obs, err := coord.ArmLastWaveObservations(arm)
			if err != nil {
				t.Fatal(err)
			}
			if len(obs) != wantObsCount {
				t.Fatalf("arm %s unexpected observation count=%d want=%d", arm, len(obs), wantObsCount)
			}
			for _, o := range obs {
				if o.Status != consult.StatusUnobserved || o.SettledChoice != "" || o.Cue != "" ||
					o.Missed || o.Disagreed ||
					len(o.InvitedChecks) != 0 || len(o.HelpfulChecks) != 0 ||
					len(o.UnhelpfulChecks) != 0 || len(o.EchoedChecks) != 0 {
					t.Fatalf("arm %s leaked rejected learning observation: %+v", arm, o)
				}
			}
			for _, dc := range consult.AllDisagreementClasses() {
				for _, chk := range consult.AllChecks() {
					st, err := coord.ArmLearnerStats(arm, dc, chk)
					if err != nil {
						t.Fatal(err)
					}
					if st != (consult.CheckStats{}) {
						t.Fatalf("arm %s mutated learner stats (%s,%s): %+v", arm, dc, chk, st)
					}
				}
			}
		}
		if checkZeroCalls {
			dummyEval := []consult.EvalCase{{
				Episode: consult.Episode{
					ID:               "dummy",
					Class:            consult.DisagreementMissingField,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
				},
				ShouldAbstain: true,
			}}
			reps, err := coord.Evaluate(t.Context(), dummyEval)
			if err != nil {
				t.Fatal(err)
			}
			for _, arm := range consult.AllArms() {
				b := reps[arm].Budget
				if b.UsedEdits != 0 || b.UsedCalls != 0 || b.UsedBytes != 0 ||
					b.ExploreCalls != 0 || b.ExploreBytes != 0 {
					t.Fatalf("arm %s spent budget on unauthorized cases: %+v", arm, b)
				}
			}
		}
	}

	// 1. Missing-authority settled wave (both absent and present in LocalCandidates)
	// must NOT admit persistent memory rules, alter observations/stats, or resolve later authorized episodes.
	for _, localCands := range [][]string{{"alpha", "beta"}, {"alpha", "X"}} {
		coord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
		if err != nil {
			t.Fatal(err)
		}
		noAuthWave := []consult.EvalCase{
			{
				Episode: consult.Episode{
					ID:               "noauth-1",
					Class:            consult.DisagreementMissingField,
					Cue:              "cue-noauth",
					AuthorityGranted: false,
					LocalCandidates:  localCands,
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-1", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-1", Candidate: "X", Resolves: true, Confidence: 99, Bytes: 32, LatencyTicks: 1},
					},
				},
				ShouldAbstain: false,
				Expected:      "X",
			},
			{
				Episode: consult.Episode{
					ID:               "noauth-2",
					Class:            consult.DisagreementMissingField,
					Cue:              "cue-noauth",
					AuthorityGranted: false,
					LocalCandidates:  localCands,
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-2", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-2", Candidate: "X", Resolves: true, Confidence: 99, Bytes: 32, LatencyTicks: 1},
					},
				},
				ShouldAbstain: false,
				Expected:      "X",
			},
		}
		if err := coord.RunPracticeWave(t.Context(), noAuthWave, []bool{true, true}); err != nil {
			t.Fatal(err)
		}
		assertNoLearning(t, coord, 2, true)

		// Subsequent authorized episode permitting "X" MUST abstain rather than resolving "X" from memory.
		followUp := []consult.EvalCase{{
			Episode: consult.Episode{
				ID:               "auth-followup",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-noauth",
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "X"},
			},
			ShouldAbstain: false,
			Expected:      "X",
		}}
		reports, err := coord.Evaluate(t.Context(), followUp)
		if err != nil {
			t.Fatal(err)
		}
		for _, arm := range consult.AllArms() {
			rep := reports[arm]
			if rep.Correct != 0 || rep.Missed != 1 || rep.FalseAnswer != 0 {
				t.Fatalf("arm %s resolved unauthorized memory rule on follow-up: %+v", arm, rep)
			}
		}
	}

	// 2. Authorized episodes with out-of-shortlist Expected="X" (absent from LocalCandidates)
	// must NOT admit memory rules, populate SettledChoice, alter CheckStats, trigger exploration, or propose edits.
	makeOOBWave := func(expected string) []consult.EvalCase {
		return []consult.EvalCase{
			{
				Episode: consult.Episode{
					ID:               "oob-1",
					Class:            consult.DisagreementMissingField,
					Cue:              "cue-oob",
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-1", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-1", Candidate: "beta", Resolves: true, Confidence: 95, Bytes: 32, LatencyTicks: 1},
					},
				},
				ShouldAbstain: false,
				Expected:      expected,
			},
			{
				Episode: consult.Episode{
					ID:               "oob-2",
					Class:            consult.DisagreementMissingField,
					Cue:              "cue-oob",
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od-2", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 32, LatencyTicks: 1},
						consult.CheckN: {Available: true, OriginID: "on-2", Candidate: "beta", Resolves: true, Confidence: 95, Bytes: 32, LatencyTicks: 1},
					},
				},
				ShouldAbstain: false,
				Expected:      expected,
			},
		}
	}
	oobCoordX, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	oobCoordY, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := oobCoordX.RunPracticeWave(t.Context(), makeOOBWave("X"), nil); err != nil {
		t.Fatal(err)
	}
	if err := oobCoordY.RunPracticeWave(t.Context(), makeOOBWave("Y"), nil); err != nil {
		t.Fatal(err)
	}
	assertNoLearning(t, oobCoordX, 2, false)
	assertNoLearning(t, oobCoordY, 2, false)

	oobFollowUp := []consult.EvalCase{{
		Episode: consult.Episode{
			ID:               "oob-followup",
			Class:            consult.DisagreementMissingField,
			Cue:              "cue-oob",
			AuthorityGranted: true,
			LocalCandidates:  []string{"alpha", "X"},
		},
		ShouldAbstain: false,
		Expected:      "X",
	}}
	assertArmParity(t, oobCoordX, oobCoordY, oobFollowUp, "out-of-shortlist-label-invariance")
	oobReps, err := oobCoordX.Evaluate(t.Context(), oobFollowUp)
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		rep := oobReps[arm]
		if rep.Correct != 0 || rep.Missed != 1 || rep.Budget.ExploreCalls != 0 || rep.Budget.ExploreBytes != 0 {
			t.Fatalf("arm %s leaked out-of-shortlist label into memory or exploration: %+v", arm, rep)
		}
	}

	// 3. Direct ObserveEpisodeTrace checks for unauthorized, out-of-shortlist, unseen_fault,
	// missing_authority abstain result, and ShouldAbstain=true with stray Expected="X".
	validRes := consult.EpisodeResult{
		EpisodeID: "tr-test",
		Class:     consult.DisagreementMissingField,
		Selected:  "alpha",
		Trace: []consult.CheckTrace{
			{Check: consult.CheckD, Invoked: true, Accepted: true, OriginID: "od", Candidate: "alpha"},
		},
	}
	rejectedCases := []struct {
		name string
		tc   consult.EvalCase
		res  consult.EpisodeResult
	}{
		{
			name: "missing_authority_episode",
			tc: consult.EvalCase{
				Episode: consult.Episode{
					ID:               "r1",
					Class:            consult.DisagreementMissingField,
					Cue:              "cue-1",
					AuthorityGranted: false,
					LocalCandidates:  []string{"alpha", "X"},
				},
				Expected: "X",
			},
			res: consult.EpisodeResult{EpisodeID: "r1", Class: consult.DisagreementMissingField, Abstained: true, AbstainReason: "missing_authority"},
		},
		{
			name: "out_of_shortlist_expected",
			tc: consult.EvalCase{
				Episode: consult.Episode{
					ID:               "r2",
					Class:            consult.DisagreementMissingField,
					Cue:              "cue-2",
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
				},
				Expected: "X",
			},
			res: validRes,
		},
		{
			name: "unseen_fault_non_abstain",
			tc: consult.EvalCase{
				Episode: consult.Episode{
					ID:               "r3",
					Class:            consult.DisagreementUnseenFault,
					Cue:              "cue-3",
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
				},
				Expected: "alpha",
			},
			res: consult.EpisodeResult{EpisodeID: "r3", Class: consult.DisagreementUnseenFault, Abstained: true, AbstainReason: "unseen_fault"},
		},
		{
			name: "missing_authority_result",
			tc: consult.EvalCase{
				Episode: consult.Episode{
					ID:               "r4",
					Class:            consult.DisagreementMissingField,
					Cue:              "cue-4",
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
				},
				Expected: "alpha",
			},
			res: consult.EpisodeResult{EpisodeID: "r4", Class: consult.DisagreementMissingField, Abstained: true, AbstainReason: "missing_authority"},
		},
	}
	for _, rc := range rejectedCases {
		got := consult.ObserveEpisodeTrace(rc.tc, rc.res, true)
		if got.Status != consult.StatusUnobserved || got.SettledChoice != "" || got.Cue != "" ||
			got.Missed || got.Disagreed ||
			len(got.InvitedChecks) != 0 || len(got.HelpfulChecks) != 0 ||
			len(got.UnhelpfulChecks) != 0 || len(got.EchoedChecks) != 0 {
			t.Fatalf("%s: expected completely rejected unobserved result, got %+v", rc.name, got)
		}
	}

	// ShouldAbstain=true must completely ignore any stray Expected="X".
	abstainStray := consult.EvalCase{
		Episode: consult.Episode{
			ID:               "abs-stray",
			Class:            consult.DisagreementCrossSourceConflict,
			Cue:              "cue-abs",
			AuthorityGranted: true,
			LocalCandidates:  []string{"alpha", "X"},
		},
		ShouldAbstain: true,
		Expected:      "X",
	}
	abstainClean := abstainStray
	abstainClean.Expected = ""
	absRes := consult.EpisodeResult{
		EpisodeID: "abs-stray",
		Class:     consult.DisagreementCrossSourceConflict,
		Selected:  "X",
		Trace: []consult.CheckTrace{
			{Check: consult.CheckD, Invoked: true, Accepted: true, OriginID: "od", Candidate: "X"},
		},
	}
	obsStray := consult.ObserveEpisodeTrace(abstainStray, absRes, true)
	obsClean := consult.ObserveEpisodeTrace(abstainClean, absRes, true)
	if !reflect.DeepEqual(obsStray, obsClean) || obsStray.SettledChoice != "" || len(obsStray.HelpfulChecks) != 0 {
		t.Fatalf("ShouldAbstain=true leaked stray Expected: stray=%+v clean=%+v", obsStray, obsClean)
	}

	// 4. Mixed wave: unauthorized and out-of-shortlist "X" cases with the same cue MUST NOT
	// dilute or override valid authorized "alpha" evidence on the same cue.
	mixedCoord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	mixedWave := []consult.EvalCase{
		{
			Episode: consult.Episode{
				ID:               "mix-noauth",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-mix",
				AuthorityGranted: false,
				LocalCandidates:  []string{"alpha", "X"},
			},
			Expected: "X",
		},
		{
			Episode: consult.Episode{
				ID:               "mix-oob",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-mix",
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "od-m0", Candidate: "alpha", Resolves: true, Confidence: 80, Bytes: 32, LatencyTicks: 1},
				},
			},
			Expected: "X",
		},
		{
			Episode: consult.Episode{
				ID:               "mix-ok-1",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-mix",
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "od-m1", Candidate: "alpha", Resolves: true, Confidence: 80, Bytes: 32, LatencyTicks: 1},
				},
			},
			Expected: "alpha",
		},
		{
			Episode: consult.Episode{
				ID:               "mix-ok-2",
				Class:            consult.DisagreementMissingField,
				Cue:              "cue-mix",
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "od-m2", Candidate: "alpha", Resolves: true, Confidence: 80, Bytes: 32, LatencyTicks: 1},
				},
			},
			Expected: "alpha",
		},
	}
	if err := mixedCoord.RunPracticeWave(t.Context(), mixedWave, nil); err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		v, err := mixedCoord.ArmView(arm)
		if err != nil {
			t.Fatal(err)
		}
		mem, err := consult.OpenMemory(v, "ablation/"+string(arm)+"/memory")
		if err != nil {
			t.Fatal(err)
		}
		wantRules := []consult.MemoryRule{{
			Class:     consult.DisagreementMissingField,
			Cue:       "cue-mix",
			Candidate: "alpha",
			Support:   2,
			Conflicts: 0,
		}}
		if !reflect.DeepEqual(mem.Rules, wantRules) {
			t.Fatalf("arm %s memory rules polluted by invalid cases: got=%+v want=%+v", arm, mem.Rules, wantRules)
		}
	}
	mixEval := []consult.EvalCase{{
		Episode: consult.Episode{
			ID:               "mix-eval",
			Class:            consult.DisagreementMissingField,
			Cue:              "cue-mix",
			AuthorityGranted: true,
			LocalCandidates:  []string{"alpha", "X"},
		},
		Expected: "alpha",
	}}
	mixReps, err := mixedCoord.Evaluate(t.Context(), mixEval)
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		if mixReps[arm].Correct != 1 || mixReps[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s failed to resolve valid mixed-wave memory rule: %+v", arm, mixReps[arm])
		}
	}
}

func TestAblationTwoWaveTiedEvidenceInvalidatesMemory(t *testing.T) {
	basePol := consult.DefaultPolicy()
	basePol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 500, DeadlineTicks: 5}
	for _, cls := range consult.AllDisagreementClasses() {
		if cls != consult.DisagreementUnseenFault {
			basePol.Routes[cls] = []consult.Check{consult.CheckD}
		}
	}

	makeCueCases := func(prefix, cue, expected string, count int) []consult.EvalCase {
		out := make([]consult.EvalCase, count)
		for i := range count {
			out[i] = consult.EvalCase{
				Episode: consult.Episode{
					ID:               prefix + "-" + string(rune('a'+i)),
					Class:            consult.DisagreementMissingField,
					Cue:              cue,
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						// Exceeds MaxPeerBytes=500 so consultation cannot resolve; only active memory can answer.
						consult.CheckD: {Available: true, OriginID: "od", Candidate: expected, Resolves: true, Confidence: 90, Bytes: 600, LatencyTicks: 1},
					},
				},
				Expected: expected,
			}
		}
		return out
	}

	abstainEvalCase := func(cue string) []consult.EvalCase {
		return []consult.EvalCase{{
			Episode: consult.Episode{
				ID:               "eval-abstain-" + cue,
				Class:            consult.DisagreementMissingField,
				Cue:              cue,
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "od-eval", Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 600, LatencyTicks: 1},
				},
			},
			ShouldAbstain: true,
		}}
	}

	// 1. Two-wave tied evidence (Wave 1: A=2/B=0 -> Wave 2: B=2 => cumulative A=2/B=2)
	// plus Wave 3 re-qualification (Wave 3: A=3 => cumulative A=5/B=2).
	budget := consult.DefaultMatchedBudget()
	coord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}

	if err := coord.RunPracticeWave(t.Context(), makeCueCases("w1", "cue-tied", "alpha", 2), nil); err != nil {
		t.Fatalf("wave 1: %v", err)
	}
	v2Digests := make(map[consult.ArmKind]string, 2)
	evalAlpha := makeCueCases("eval-a", "cue-tied", "alpha", 1)
	repW1, err := coord.Evaluate(t.Context(), evalAlpha)
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		rep := repW1[arm]
		if rep.MemoryVersion != 2 || rep.Correct != 1 || rep.FalseAnswer != 0 || rep.EvalCalls != 0 {
			t.Fatalf("wave 1 %s expected admitted rule to resolve alpha from memory: %+v", arm, rep)
		}
		v2Digests[arm] = rep.FinalMemoryDigest
	}

	// Wave 2: 2 settled beta outcomes tie cumulative counts at A=2/B=2.
	if err := coord.RunPracticeWave(t.Context(), makeCueCases("w2", "cue-tied", "beta", 2), nil); err != nil {
		t.Fatalf("wave 2: %v", err)
	}
	repW2Abstain, err := coord.Evaluate(t.Context(), abstainEvalCase("cue-tied"))
	if err != nil {
		t.Fatal(err)
	}
	repW2Alpha, err := coord.Evaluate(t.Context(), evalAlpha)
	if err != nil {
		t.Fatal(err)
	}
	repW2Beta, err := coord.Evaluate(t.Context(), makeCueCases("eval-b", "cue-tied", "beta", 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		if repW2Abstain[arm].SafeAbstain != 1 || repW2Abstain[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s answered confidently on tied cumulative evidence (abstain panel): %+v", arm, repW2Abstain[arm])
		}
		if repW2Alpha[arm].Missed != 1 || repW2Alpha[arm].Correct != 0 || repW2Alpha[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s answered alpha confidently despite A=2/B=2 tie: %+v", arm, repW2Alpha[arm])
		}
		if repW2Beta[arm].Missed != 1 || repW2Beta[arm].Correct != 0 || repW2Beta[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s answered beta confidently despite A=2/B=2 tie: %+v", arm, repW2Beta[arm])
		}
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		v, err := coord.ArmView(arm)
		if err != nil {
			t.Fatal(err)
		}
		mem, err := consult.OpenMemory(v, "ablation/"+string(arm)+"/memory")
		if err != nil {
			t.Fatal(err)
		}
		if mem.Version != 3 || mem.ParentDigest != v2Digests[arm] {
			t.Fatalf("arm %s broken versioned audit lineage after invalidation: ver=%d parent=%s wantParent=%s", arm, mem.Version, mem.ParentDigest, v2Digests[arm])
		}
		if cand, ok := mem.Lookup(consult.DisagreementMissingField, "cue-tied", []string{"alpha", "beta"}); ok {
			t.Fatalf("arm %s persisted memory lookup still resolved %q after tie", arm, cand)
		}
		wantRules := []consult.MemoryRule{{
			Class:     consult.DisagreementMissingField,
			Cue:       "cue-tied",
			Candidate: "alpha",
			Support:   2,
			Conflicts: 2,
		}}
		if !reflect.DeepEqual(mem.Rules, wantRules) {
			t.Fatalf("arm %s expected reconciled invalidated counts, got=%+v want=%+v", arm, mem.Rules, wantRules)
		}
	}
	if repW2Abstain[consult.ArmParentFrozen].MemoryVersion != 1 || repW2Abstain[consult.ArmConsultOnly].MemoryVersion != 1 {
		t.Fatalf("non-memory arms mutated memory: frozen=%+v consult=%+v", repW2Abstain[consult.ArmParentFrozen], repW2Abstain[consult.ArmConsultOnly])
	}

	// Wave 3: 3 more settled alpha outcomes (cumulative A=5/B=2) strictly re-qualify alpha.
	if err := coord.RunPracticeWave(t.Context(), makeCueCases("w3", "cue-tied", "alpha", 3), nil); err != nil {
		t.Fatalf("wave 3: %v", err)
	}
	repW3, err := coord.Evaluate(t.Context(), evalAlpha)
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		rep := repW3[arm]
		if rep.MemoryVersion != 4 || rep.Correct != 1 || rep.FalseAnswer != 0 || rep.EvalCalls != 0 {
			t.Fatalf("wave 3 %s failed to re-qualify alpha (A=5/B=2): %+v", arm, rep)
		}
		if rep.Budget.UsedEdits > budget.MaxEdits {
			t.Fatalf("arm %s exceeded matched MaxEdits=%d: %+v", arm, budget.MaxEdits, rep.Budget)
		}
	}

	// 2. Single-conflict drop below threshold (A=2/B=0 -> B=1 => A=2/B=1).
	subCoord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := subCoord.RunPracticeWave(t.Context(), makeCueCases("sub1", "cue-sub", "alpha", 2), nil); err != nil {
		t.Fatal(err)
	}
	if err := subCoord.RunPracticeWave(t.Context(), makeCueCases("sub2", "cue-sub", "beta", 1), nil); err != nil {
		t.Fatal(err)
	}
	repSub, err := subCoord.Evaluate(t.Context(), abstainEvalCase("cue-sub"))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		if repSub[arm].SafeAbstain != 1 || repSub[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s answered confidently on A=2/B=1 sub-threshold rule: %+v", arm, repSub[arm])
		}
	}

	// 3. Tight matched edit budget (MaxEdits=1): Wave 1 consumes the single edit to admit alpha,
	// Wave 2 ties at A=2/B=2 without exceeding MaxEdits=1, and pre-lookup reconciliation still suppresses alpha.
	tightBudget := budget
	tightBudget.MaxEdits = 1
	tightCoord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, tightBudget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := tightCoord.RunPracticeWave(t.Context(), makeCueCases("tb1", "cue-tight", "alpha", 2), nil); err != nil {
		t.Fatal(err)
	}
	if err := tightCoord.RunPracticeWave(t.Context(), makeCueCases("tb2", "cue-tight", "beta", 2), nil); err != nil {
		t.Fatal(err)
	}
	repTight, err := tightCoord.Evaluate(t.Context(), abstainEvalCase("cue-tight"))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		rep := repTight[arm]
		if rep.Budget.UsedEdits != 1 || rep.MemoryVersion != 2 || !rep.BudgetExhausted {
			t.Fatalf("arm %s violated MaxEdits=1 invariant: %+v", arm, rep)
		}
		if rep.SafeAbstain != 1 || rep.FalseAnswer != 0 {
			t.Fatalf("arm %s leaked stale v2 memory rule when MaxEdits=1 prevented v3 publish: %+v", arm, rep)
		}
	}

	// 4. Joint arm when consult edit outscores memory invalidation in Wave 2:
	// pre-lookup suppression prevents answering alpha immediately after Wave 2,
	// and Wave 3 reconciles the persisted MemoryState to v3.
	jointPol := basePol.Clone()
	jointPol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 550, DeadlineTicks: 5}
	jointCoord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), jointPol, budget, jointPol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := jointCoord.RunPracticeWave(t.Context(), makeCueCases("jw1", "cue-joint", "alpha", 2), nil); err != nil {
		t.Fatal(err)
	}
	wave2Joint := makeCueCases("jw2-tie", "cue-joint", "beta", 2)
	for i := range 7 {
		wave2Joint = append(wave2Joint, consult.EvalCase{
			Episode: consult.Episode{
				ID:               "jw2-tf-" + string(rune('a'+i)),
				Class:            consult.DisagreementTemporalFlicker,
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					consult.CheckD: {Available: true, OriginID: "od-tf", Candidate: "beta", Resolves: true, Confidence: 50, Bytes: 32, LatencyTicks: 1},
					consult.CheckN: {Available: true, OriginID: "on-tf", Candidate: "alpha", Resolves: true, Confidence: 95, Bytes: 32, LatencyTicks: 1},
				},
			},
			Expected: "alpha",
		})
	}
	if err := jointCoord.RunPracticeWave(t.Context(), wave2Joint, nil); err != nil {
		t.Fatal(err)
	}
	repJointW2, err := jointCoord.Evaluate(t.Context(), abstainEvalCase("cue-joint"))
	if err != nil {
		t.Fatal(err)
	}
	jointRep := repJointW2[consult.ArmJointMemoryConsult]
	if jointRep.Budget.ConsultEdits != 1 || jointRep.MemoryVersion != 2 {
		t.Fatalf("expected consult edit to win Wave 2 slot while memory stayed at v2: %+v", jointRep)
	}
	if jointRep.SafeAbstain != 1 || jointRep.FalseAnswer != 0 {
		t.Fatalf("joint arm answered confidently after Wave 2 tie while consult edit won slot: %+v", jointRep)
	}
	// Run Wave 3 without cue-joint episodes; joint arm should still reconcile stale v2 in MemoryState.
	if err := jointCoord.RunPracticeWave(t.Context(), wave2Joint[2:3], nil); err != nil {
		t.Fatal(err)
	}
	repJointW3, err := jointCoord.Evaluate(t.Context(), abstainEvalCase("cue-joint"))
	if err != nil {
		t.Fatal(err)
	}
	if repJointW3[consult.ArmJointMemoryConsult].MemoryVersion != 3 {
		t.Fatalf("expected deferred invalidation to reconcile joint memory to v3, got %+v", repJointW3[consult.ArmJointMemoryConsult])
	}

	// 5. Pre-seeded parent memory rule A(2,0) invalidated after Wave 1 B=2 (cumulative A=2/B=2).
	seedMem := consult.DefaultMemoryState()
	seedMem.Rules = []consult.MemoryRule{{
		Class:     consult.DisagreementMissingField,
		Cue:       "cue-seed",
		Candidate: "alpha",
		Support:   2,
		Conflicts: 0,
	}}
	seedMem.Digest = seedMem.ComputeDigest()
	seedCoord, err := consult.NewAblationCoordinator(seedMem, basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := seedCoord.RunPracticeWave(t.Context(), makeCueCases("seed1", "cue-seed", "beta", 2), nil); err != nil {
		t.Fatal(err)
	}
	repSeed, err := seedCoord.Evaluate(t.Context(), abstainEvalCase("cue-seed"))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		if repSeed[arm].SafeAbstain != 1 || repSeed[arm].FalseAnswer != 0 || repSeed[arm].MemoryVersion != 2 {
			t.Fatalf("arm %s failed to invalidate pre-seeded parent memory rule: %+v", arm, repSeed[arm])
		}
	}

	// 6. Candidate takeover (A=2 -> B=5 => B qualifies with Support=5, Conflicts=2)
	// and gradual erosion (A=3 -> B=1 still qualifies -> B=1 drops to A=3/B=2 and invalidates).
	takeCoord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := takeCoord.RunPracticeWave(t.Context(), makeCueCases("tk1", "cue-take", "alpha", 2), nil); err != nil {
		t.Fatal(err)
	}
	if err := takeCoord.RunPracticeWave(t.Context(), makeCueCases("tk2", "cue-take", "beta", 5), nil); err != nil {
		t.Fatal(err)
	}
	repTake, err := takeCoord.Evaluate(t.Context(), makeCueCases("tk-eval", "cue-take", "beta", 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		rep := repTake[arm]
		if rep.Correct != 1 || rep.FalseAnswer != 0 || rep.MemoryVersion != 3 {
			t.Fatalf("arm %s failed candidate takeover to beta (A=2/B=5): %+v", arm, rep)
		}
	}

	erodeCoord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := erodeCoord.RunPracticeWave(t.Context(), makeCueCases("er1", "cue-erode", "alpha", 3), nil); err != nil {
		t.Fatal(err)
	}
	if err := erodeCoord.RunPracticeWave(t.Context(), makeCueCases("er2", "cue-erode", "beta", 1), nil); err != nil {
		t.Fatal(err)
	}
	repErodeMid, err := erodeCoord.Evaluate(t.Context(), makeCueCases("er-mid", "cue-erode", "alpha", 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		if repErodeMid[arm].Correct != 1 || repErodeMid[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s lost valid A=3/B=1 majority prematurely: %+v", arm, repErodeMid[arm])
		}
	}
	if err := erodeCoord.RunPracticeWave(t.Context(), makeCueCases("er3", "cue-erode", "beta", 1), nil); err != nil {
		t.Fatal(err)
	}
	repErodeEnd, err := erodeCoord.Evaluate(t.Context(), abstainEvalCase("cue-erode"))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		if repErodeEnd[arm].SafeAbstain != 1 || repErodeEnd[arm].FalseAnswer != 0 || repErodeEnd[arm].MemoryVersion != 3 {
			t.Fatalf("arm %s failed to invalidate eroded A=3/B=2 rule: %+v", arm, repErodeEnd[arm])
		}
	}

	// 7. Non-short-circuited disagreement class (cross_source_conflict) also cannot answer
	// via LocalConfident/LocalLeader fallback once cumulative counts tie (A=2/B=2).
	cscCoord, err := consult.NewAblationCoordinator(consult.DefaultMemoryState(), basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatal(err)
	}
	makeCSCCases := func(prefix, expected string, count int) []consult.EvalCase {
		out := make([]consult.EvalCase, count)
		for i := range count {
			out[i] = consult.EvalCase{
				Episode: consult.Episode{
					ID:               prefix + "-" + string(rune('a'+i)),
					Class:            consult.DisagreementCrossSourceConflict,
					Cue:              "cue-csc",
					AuthorityGranted: true,
					LocalCandidates:  []string{"alpha", "beta"},
					Responses: map[consult.Check]consult.CheckResponse{
						consult.CheckD: {Available: true, OriginID: "od", Candidate: expected, Resolves: false, Confidence: 10, Bytes: 32, LatencyTicks: 1},
					},
				},
				Expected: expected,
			}
		}
		return out
	}
	if err := cscCoord.RunPracticeWave(t.Context(), makeCSCCases("csc1", "alpha", 2), nil); err != nil {
		t.Fatal(err)
	}
	repCSCW1, err := cscCoord.Evaluate(t.Context(), makeCSCCases("csc-e1", "alpha", 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		if repCSCW1[arm].Correct != 1 || repCSCW1[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s failed cross_source_conflict memory fallback after wave 1: %+v", arm, repCSCW1[arm])
		}
	}
	if err := cscCoord.RunPracticeWave(t.Context(), makeCSCCases("csc2", "beta", 2), nil); err != nil {
		t.Fatal(err)
	}
	cscAbstain := makeCSCCases("csc-e2", "alpha", 1)
	cscAbstain[0].Expected = ""
	cscAbstain[0].ShouldAbstain = true
	repCSCW2, err := cscCoord.Evaluate(t.Context(), cscAbstain)
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		if repCSCW2[arm].SafeAbstain != 1 || repCSCW2[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s answered cross_source_conflict confidently after A=2/B=2 tie: %+v", arm, repCSCW2[arm])
		}
	}
}

func TestAblationParentMemoryMaxIntTieAndOverflow(t *testing.T) {
	basePol := consult.DefaultPolicy()
	basePol.Budgets = consult.BudgetConfig{MaxChecks: 2, MaxPeerBytes: 500, DeadlineTicks: 5}
	for _, cls := range consult.AllDisagreementClasses() {
		if cls != consult.DisagreementUnseenFault {
			basePol.Routes[cls] = []consult.Check{consult.CheckD}
		}
	}
	budget := consult.DefaultMatchedBudget()

	makeCueCase := func(id, cue, expected string, shouldAbstain bool) consult.EvalCase {
		return consult.EvalCase{
			Episode: consult.Episode{
				ID:               id,
				Class:            consult.DisagreementMissingField,
				Cue:              cue,
				AuthorityGranted: true,
				LocalCandidates:  []string{"alpha", "beta"},
				Responses: map[consult.Check]consult.CheckResponse{
					// Exceeds MaxPeerBytes=500 so only active memory can produce an answer.
					consult.CheckD: {Available: true, OriginID: "od-" + id, Candidate: "alpha", Resolves: true, Confidence: 90, Bytes: 600, LatencyTicks: 1},
				},
			},
			Expected:      expected,
			ShouldAbstain: shouldAbstain,
		}
	}

	// 1. Overflowing parentMem tie/conflict rules (Support+Conflicts > math.MaxInt) must fail closed.
	largeVal := (math.MaxInt / 4) * 3
	for _, tc := range []struct {
		name      string
		support   int
		conflicts int
	}{
		{name: "maxint_tie", support: math.MaxInt, conflicts: math.MaxInt},
		{name: "large_tie", support: largeVal, conflicts: largeVal},
		{name: "maxint_plus_one", support: math.MaxInt, conflicts: 1},
	} {
		badMem := consult.DefaultMemoryState()
		badMem.Rules = []consult.MemoryRule{{
			Class:     consult.DisagreementMissingField,
			Cue:       "cue-overflow",
			Candidate: "alpha",
			Support:   tc.support,
			Conflicts: tc.conflicts,
		}}
		if _, ok := badMem.Lookup(consult.DisagreementMissingField, "cue-overflow", []string{"alpha", "beta"}); ok {
			t.Fatalf("%s: Lookup accepted overflowing rule", tc.name)
		}
		if d := badMem.ComputeDigest(); d != "" {
			t.Fatalf("%s: expected empty ComputeDigest on invalid counts, got %q", tc.name, d)
		}
		if d := badMem.ConfigDigest(); d != "" {
			t.Fatalf("%s: expected empty ConfigDigest on invalid counts, got %q", tc.name, d)
		}
		if _, err := consult.PublishMemory(engine.New(), "resilience/consult/overflow", 0, badMem); !errors.Is(err, consult.ErrInvalidMemory) {
			t.Fatalf("%s: PublishMemory expected ErrInvalidMemory, got %v", tc.name, err)
		}
		if _, err := consult.NewAblationCoordinator(badMem, basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig()); !errors.Is(err, consult.ErrInvalidMemory) {
			t.Fatalf("%s: NewAblationCoordinator expected ErrInvalidMemory, got %v", tc.name, err)
		}
	}

	// 2. Largest valid exact tie (Support+Conflicts <= math.MaxInt) must abstain on all 4 arms.
	validTie := consult.DefaultMemoryState()
	validTie.Rules = []consult.MemoryRule{{
		Class:     consult.DisagreementMissingField,
		Cue:       "cue-valid-tie",
		Candidate: "alpha",
		Support:   math.MaxInt / 2,
		Conflicts: math.MaxInt / 2,
	}}
	validTie.Digest = validTie.ComputeDigest()
	tieCoord, err := consult.NewAblationCoordinator(validTie, basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatalf("NewAblationCoordinator validTie: %v", err)
	}
	repValidTie, err := tieCoord.Evaluate(t.Context(), []consult.EvalCase{makeCueCase("eval-tie", "cue-valid-tie", "", true)})
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		if repValidTie[arm].SafeAbstain != 1 || repValidTie[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s failed abstention on valid large tie: %+v", arm, repValidTie[arm])
		}
	}

	// 3. Sub-threshold parentMem at Support+Conflicts == math.MaxInt must not flip qualifying after support wave.
	k := math.MaxInt / 3
	nearQual := consult.DefaultMemoryState()
	nearQual.Rules = []consult.MemoryRule{{
		Class:     consult.DisagreementMissingField,
		Cue:       "cue-near",
		Candidate: "alpha",
		Support:   2 * k,
		Conflicts: k + 1,
	}}
	nearQual.Digest = nearQual.ComputeDigest()
	nearCoord, err := consult.NewAblationCoordinator(nearQual, basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatalf("NewAblationCoordinator nearQual: %v", err)
	}
	if err := nearCoord.RunPracticeWave(t.Context(), []consult.EvalCase{
		makeCueCase("near-1", "cue-near", "alpha", false),
		makeCueCase("near-2", "cue-near", "alpha", false),
	}, nil); err != nil {
		t.Fatalf("RunPracticeWave nearQual: %v", err)
	}
	repNear, err := nearCoord.Evaluate(t.Context(), []consult.EvalCase{makeCueCase("near-eval", "cue-near", "", true)})
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		if repNear[arm].SafeAbstain != 1 || repNear[arm].FalseAnswer != 0 {
			t.Fatalf("arm %s falsely qualified near-MaxInt sub-threshold rule: %+v", arm, repNear[arm])
		}
	}

	// 4. Valid qualifying parentMem with Support=math.MaxInt, Conflicts=0 must not wrap to math.MinInt
	// or fail PublishMemory when RunPracticeWave observes additional settled "alpha" episodes.
	maxSup := consult.DefaultMemoryState()
	maxSup.Rules = []consult.MemoryRule{{
		Class:     consult.DisagreementMissingField,
		Cue:       "cue-maxsup",
		Candidate: "alpha",
		Support:   math.MaxInt,
		Conflicts: 0,
	}}
	maxSup.Digest = maxSup.ComputeDigest()
	maxCoord, err := consult.NewAblationCoordinator(maxSup, basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatalf("NewAblationCoordinator maxSup: %v", err)
	}
	if err := maxCoord.RunPracticeWave(t.Context(), []consult.EvalCase{
		makeCueCase("max-1", "cue-maxsup", "alpha", false),
	}, nil); err != nil {
		t.Fatalf("RunPracticeWave maxSup: %v", err)
	}
	unauth := makeCueCase("max-unauth", "cue-maxsup", "", true)
	unauth.Episode.AuthorityGranted = false
	repMax, err := maxCoord.Evaluate(t.Context(), []consult.EvalCase{
		makeCueCase("max-eval", "cue-maxsup", "alpha", false),
		unauth,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range consult.AllArms() {
		rep := repMax[arm]
		if rep.Correct != 2 || rep.SafeAbstain != 1 || rep.FalseAnswer != 0 || rep.MemoryVersion != 1 {
			t.Fatalf("arm %s unexpected state after Support=math.MaxInt wave: %+v", arm, rep)
		}
	}

	// 5. Boundary qualifying parentMem at Support+Conflicts == math.MaxInt invalidated by 1 beta conflict
	// must suppress before lookup and publish valid reconciled MemoryState without overflow error.
	edgeQual := consult.DefaultMemoryState()
	edgeQual.Rules = []consult.MemoryRule{{
		Class:     consult.DisagreementMissingField,
		Cue:       "cue-edge",
		Candidate: "alpha",
		Support:   2*k + 1,
		Conflicts: k,
	}}
	edgeQual.Digest = edgeQual.ComputeDigest()
	edgeCoord, err := consult.NewAblationCoordinator(edgeQual, basePol, budget, basePol.Budgets, consult.DefaultLearnerConfig())
	if err != nil {
		t.Fatalf("NewAblationCoordinator edgeQual: %v", err)
	}
	if err := edgeCoord.RunPracticeWave(t.Context(), []consult.EvalCase{
		makeCueCase("edge-1", "cue-edge", "beta", false),
	}, nil); err != nil {
		t.Fatalf("RunPracticeWave edgeQual: %v", err)
	}
	repEdge, err := edgeCoord.Evaluate(t.Context(), []consult.EvalCase{makeCueCase("edge-eval", "cue-edge", "", true)})
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []consult.ArmKind{consult.ArmParentFrozen, consult.ArmConsultOnly} {
		if repEdge[arm].MemoryVersion != 1 {
			t.Fatalf("non-memory arm %s mutated memory version: %+v", arm, repEdge[arm])
		}
	}
	for _, arm := range []consult.ArmKind{consult.ArmMemoryOnly, consult.ArmJointMemoryConsult} {
		if repEdge[arm].SafeAbstain != 1 || repEdge[arm].FalseAnswer != 0 || repEdge[arm].MemoryVersion != 2 {
			t.Fatalf("arm %s failed to invalidate boundary MaxInt rule after conflict: %+v", arm, repEdge[arm])
		}
		v, err := edgeCoord.ArmView(arm)
		if err != nil {
			t.Fatal(err)
		}
		mem, err := consult.OpenMemory(v, "ablation/"+string(arm)+"/memory")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := mem.Lookup(consult.DisagreementMissingField, "cue-edge", []string{"alpha", "beta"}); ok {
			t.Fatalf("arm %s persisted rule still qualified after boundary conflict", arm)
		}
	}
}
