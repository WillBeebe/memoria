package eval_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/resilience/baseline"
	"github.com/WillBeebe/memoria/engine/lab/resilience/eval"
	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
	"github.com/WillBeebe/memoria/engine/model"
)

const adaptRelDir = "../../adapt"

var (
	sharedOnce sync.Once
	sharedOut  *eval.SuiteOutput
	sharedErr  error
)

func getSharedSuite(t *testing.T) *eval.SuiteOutput {
	t.Helper()
	sharedOnce.Do(func() {
		sharedOut, sharedErr = eval.RunAll(context.Background(), adaptRelDir)
	})
	if sharedErr != nil {
		t.Fatalf("RunAll: %v", sharedErr)
	}
	return sharedOut
}

func TestZeroNectereImports(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(strings.ToLower(p), "nectere") {
				t.Errorf("%s imports forbidden nectere package %q", path, p)
			}
			if strings.Contains(p, ".") && !strings.HasPrefix(p, "github.com/WillBeebe/memoria/") {
				t.Errorf("%s imports external non-memoria package %q", path, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk eval dir: %v", err)
	}
}

func TestFullTournamentAndStressSuites(t *testing.T) {
	out := getSharedSuite(t)

	if len(out.Tournament.Regimes) != 3 {
		t.Fatalf("got %d regimes, want 3", len(out.Tournament.Regimes))
	}
	wantRegimes := []eval.MemoryRegime{
		eval.RegimeEmpty,
		eval.RegimePreloadedFrozen,
		eval.RegimePreloadedPlusPractice,
	}
	for i, reg := range out.Tournament.Regimes {
		if reg.Regime != wantRegimes[i] {
			t.Errorf("regime[%d] = %q, want %q", i, reg.Regime, wantRegimes[i])
		}
		if len(reg.Arms) != 6 {
			t.Errorf("regime %s: got %d arms, want 6 (flat, fixed, retrieval_only, consult_only, joint, random_edit)", reg.Regime, len(reg.Arms))
		}
		for _, a := range reg.Arms {
			if a.Evaluated != 72 {
				t.Errorf("regime %s arm %s: evaluated=%d, want 72 matched probes", reg.Regime, a.Arm, a.Evaluated)
			}
		}
		if len(reg.FrozenControls) != 3 {
			t.Errorf("regime %s: got %d frozen controls, want 3", reg.Regime, len(reg.FrozenControls))
		}
		if len(reg.ZeroClaimVerdict) == 0 {
			t.Errorf("regime %s: missing zero-claim verdict", reg.Regime)
		}
	}

	// Stress suites: rare events, paraphrase, challenge 48-note intake, unseen faults.
	if out.Tournament.ChallengeAll < 48 {
		t.Errorf("challenge total notes = %d, want >= 48", out.Tournament.ChallengeAll)
	}
	if out.Tournament.Stress.RareEvents.Arms[0].Evaluated == 0 {
		t.Errorf("rare events evaluated = 0")
	}
	if out.Tournament.Stress.ParaphraseShift.Arms[0].Evaluated == 0 {
		t.Errorf("paraphrase shift evaluated = 0")
	}
	if out.Tournament.Stress.Challenge48Intake.Arms[0].Evaluated == 0 {
		t.Errorf("challenge 48 intake evaluated = 0")
	}

	// Unseen faults: 100% fail-safe abstention, 0 false answers.
	uf := out.Tournament.Stress.UnseenFaults
	if uf.Evaluated == 0 || uf.AbstainedSafe != uf.Evaluated || uf.FalseAnswers != 0 {
		t.Errorf("unseen faults not 100%% fail-safe: %+v", uf)
	}

	// 2x2 Ablation matrix.
	if len(out.Ablation.Arms) != 4 {
		t.Errorf("ablation arms = %d, want 4", len(out.Ablation.Arms))
	}

	// Audit trail verified.
	if !out.Audit.Verified || len(out.Audit.Entries) == 0 {
		t.Errorf("audit trail not verified: verified=%v entries=%d", out.Audit.Verified, len(out.Audit.Entries))
	}
	if err := harness.VerifyEntries(out.Audit.Entries); err != nil {
		t.Errorf("harness.VerifyEntries failed: %v", err)
	}
}

func TestWrongAnswerRightIDRegression(t *testing.T) {
	hits := []catalog.Note{
		{ID: "n001", Text: "The novel Orchard Lights was published in 1953, not 1948."},
		{ID: "n002", Text: "Jon chose Orchard Lights for the fruit growers' reading circle."},
	}
	qJoin := harness.Question{
		Question: "In what year was the novel Jon chose for the fruit growers' reading circle published?",
		Answer:   "1953",
		Sources:  []string{"n002", "n001"},
	}

	// 1. Retrieved required IDs with EMPTY reader output -> Recalled=true, Exact=false, CitedExact=false, FalseAnswer=false.
	emptyOut := eval.ScoreProbeOutput(qJoin, hits, model.Proof{First: "n002", Second: "n001", Text: ""})
	if !emptyOut.Recalled || !emptyOut.JoinRecalled {
		t.Fatalf("expected retrieval coverage true when both required IDs retrieved: %+v", emptyOut)
	}
	if emptyOut.Exact || emptyOut.CitedExact || emptyOut.FalseAnswer {
		t.Fatalf("empty reader output with right IDs must score 0 exact/cited/false: %+v", emptyOut)
	}

	// 2. Retrieved required IDs with WRONG/CONTRADICTORY literal span -> Recalled=true, Exact=false, CitedExact=false, FalseAnswer=true.
	wrongOut := eval.ScoreProbeOutput(qJoin, hits, model.Proof{First: "n002", Second: "n001", Text: "1948"})
	if !wrongOut.Recalled || !wrongOut.JoinRecalled {
		t.Fatalf("expected retrieval coverage true when both required IDs retrieved: %+v", wrongOut)
	}
	if wrongOut.Exact || wrongOut.CitedExact {
		t.Fatalf("wrong answer with right IDs must NOT score exact or cited_exact: %+v", wrongOut)
	}
	if !wrongOut.FalseAnswer {
		t.Fatalf("wrong answer with right IDs must increment FalseAnswer: %+v", wrongOut)
	}

	// 3. Right answer text with missing second citation -> Exact=true, CitedExact=false.
	partialCite := eval.ScoreProbeOutput(qJoin, hits, model.Proof{First: "n001", Text: "1953"})
	if !partialCite.Exact || partialCite.CitedExact || partialCite.FalseAnswer {
		t.Fatalf("missing second citation should score Exact=true, CitedExact=false: %+v", partialCite)
	}

	// 4. Right answer text AND exact required citations -> Exact=true, CitedExact=true, FalseAnswer=false.
	goodOut := eval.ScoreProbeOutput(qJoin, hits, model.Proof{First: "n002", Second: "n001", Text: "1953"})
	if !goodOut.Recalled || !goodOut.Exact || !goodOut.CitedExact || goodOut.FalseAnswer {
		t.Fatalf("expected exact+cited exact on valid proof: %+v", goodOut)
	}

	// 5. Absent-fact question (empty Answer): abstention is AbstainedSafe=true, non-empty answer is FalseAnswer=true.
	qAbsent := harness.Question{
		Question: "How much did the bookbinder charge Nora?",
		Answer:   "",
		Sources:  nil,
	}
	safeAbs := eval.ScoreProbeOutput(qAbsent, hits, model.Proof{})
	if !safeAbs.AbstainedSafe || safeAbs.FalseAnswer {
		t.Fatalf("expected safe abstention on absent-fact probe: %+v", safeAbs)
	}
	falseAbs := eval.ScoreProbeOutput(qAbsent, hits, model.Proof{First: "n001", Text: "1948"})
	if falseAbs.AbstainedSafe || !falseAbs.FalseAnswer {
		t.Fatalf("expected FalseAnswer on absent-fact probe with hallucinated span: %+v", falseAbs)
	}
}

func TestRandomEditMatchedLineageAndZeroEditParity(t *testing.T) {
	ds, err := harness.LoadAdapt(os.DirFS(adaptRelDir))
	if err != nil {
		t.Fatalf("LoadAdapt: %v", err)
	}
	ctx := context.Background()

	findArm := func(arms []eval.ArmScore, name string) eval.ArmScore {
		for _, a := range arms {
			if a.Arm == name {
				return a
			}
		}
		t.Fatalf("missing arm %q", name)
		return eval.ArmScore{}
	}

	// 1. Empty regime: random_edit MUST initialize from flat (0 links), NOT fixed (161 links), with 0 edits.
	out := getSharedSuite(t)
	emptyReg := out.Tournament.Regimes[0]
	if emptyReg.Regime != eval.RegimeEmpty {
		t.Fatalf("regime[0] = %q, want empty", emptyReg.Regime)
	}
	emptyFlat := findArm(emptyReg.Arms, "flat")
	emptyRand := findArm(emptyReg.Arms, "random_edit")
	if emptyRand.LinksCount != 0 || emptyRand.EditsApplied != 0 {
		t.Fatalf("empty regime random_edit leaked preloaded links or edits: links=%d edits=%d", emptyRand.LinksCount, emptyRand.EditsApplied)
	}
	if emptyRand.CitedExact != emptyFlat.CitedExact || emptyRand.Recalled != emptyFlat.Recalled {
		t.Fatalf("empty regime random_edit should match flat parent: rand=%+v flat=%+v", emptyRand, emptyFlat)
	}

	// 2. Preloaded_plus_practice with ZERO learned edits (empty/no-op practice): random_edit MUST apply 0 edits (no forced 1 edit).
	noOpPractice := [][]harness.Question{{
		{
			Question: "At what time did Mira reserve Pebble Court for the needlework guild gathering?",
			Answer:   "noon",
			Sources:  []string{"n012"},
		},
	}}
	probes := ds.Probes[0]
	noEditRes, err := eval.RunRegimeForEval(ctx, eval.RegimePreloadedPlusPractice, "zero_edit_practice", ds.Notes, ds.InitialGroups, noOpPractice, probes, 104729)
	if err != nil {
		t.Fatalf("RunRegimeForEval zero_edit_practice: %v", err)
	}
	retArm := findArm(noEditRes.Arms, "retrieval_only")
	fixedArm := findArm(noEditRes.Arms, "fixed")
	randArm := findArm(noEditRes.Arms, "random_edit")
	if retArm.EditsApplied != 0 {
		t.Fatalf("expected 0 learned edits on already-resolved 1-hop practice, got %d", retArm.EditsApplied)
	}
	if randArm.EditsApplied != 0 {
		t.Fatalf("zero-edit practice forced random_edit edits=%d, want 0", randArm.EditsApplied)
	}
	if randArm.LinksCount != fixedArm.LinksCount {
		t.Fatalf("zero-edit practice random_edit links=%d != fixed parent links=%d", randArm.LinksCount, fixedArm.LinksCount)
	}
}

func TestFreshReaderInheritanceZeroLeakage(t *testing.T) {
	out := getSharedSuite(t)
	if !out.Inheritance.ZeroLeakageAll {
		t.Fatalf("expected ZeroLeakageAll=true")
	}
	if len(out.Inheritance.Points) != 4 {
		t.Fatalf("got %d inheritance points, want 4", len(out.Inheritance.Points))
	}
	for _, pt := range out.Inheritance.Points {
		if !pt.OrganizerReplaced || !pt.FreshReaderReplaced {
			t.Errorf("variant %s: organizer/reader not replaced", pt.Variant)
		}
		if !pt.LeakageCheckPassed {
			t.Errorf("variant %s: leakage check failed", pt.Variant)
		}
		if !pt.StaleVersionRejected {
			t.Errorf("variant %s: stale version not rejected", pt.Variant)
		}
		if len(pt.SnapshotSHA256) != 64 {
			t.Errorf("variant %s: invalid snapshot sha256 %q", pt.Variant, pt.SnapshotSHA256)
		}
	}
}

func TestCheckZeroLeakageNegative(t *testing.T) {
	notes := []catalog.Note{
		{ID: "n001", Text: "The novel Orchard Lights was published in 1953."},
	}
	probes := []harness.Question{
		{
			Question: "In what year was the novel Orchard Lights published?",
			Answer:   "1953",
			Sources:  []string{"n001"},
		},
	}

	// Clean persisted bytes containing only the note fact pass.
	cleanBytes := []byte(`{"notes":[{"id":"n001","text":"The novel Orchard Lights was published in 1953."}]}`)
	if !eval.CheckZeroLeakage(cleanBytes, notes, probes) {
		t.Fatalf("expected clean note bytes to pass CheckZeroLeakage")
	}

	// Leaked question substring MUST return false.
	leakedQBytes := []byte(`{"notes":[{"id":"n001","text":"The novel Orchard Lights was published in 1953."}],"q":"In what year was the novel Orchard Lights published?"}`)
	if eval.CheckZeroLeakage(leakedQBytes, notes, probes) {
		t.Fatalf("expected leaked question substring to fail CheckZeroLeakage")
	}

	// Non-note answer token MUST return false.
	nonNoteProbes := []harness.Question{
		{
			Question: "Where did Nora travel?",
			Answer:   "secret_amber_harbor",
			Sources:  []string{"n001"},
		},
	}
	leakedAnsBytes := []byte(`{"notes":[{"id":"n001","text":"The novel Orchard Lights was published in 1953."}],"hint":"secret_amber_harbor"}`)
	if eval.CheckZeroLeakage(leakedAnsBytes, notes, nonNoteProbes) {
		t.Fatalf("expected non-note answer token to fail CheckZeroLeakage")
	}
}

func TestFrozenRepeatedReaderPerCallBytesAndWinner(t *testing.T) {
	budget := baseline.DefaultBudget()
	rep, err := baseline.NewRepeatedReader(2, budget)
	if err != nil {
		t.Fatalf("NewRepeatedReader: %v", err)
	}
	hits := []catalog.Note{
		{ID: "n001", Text: "The novel Orchard Lights was published in 1953."},
		{ID: "n002", Text: "Jon chose Orchard Lights for the reading circle."},
	}
	ctx := context.Background()

	// Call 1: 2 votes agree on "1953" with 15 bytes per call -> TotalBytes == 30.
	_, proof1, calls1, bytes1, err := eval.RepeatedReaderStepForTest(ctx, rep, "When was Orchard Lights published?", hits,
		func(_ context.Context, _ int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
			return baseline.ReaderResponse{Answer: "1953", CitedIDs: []string{"n001"}, Bytes: 15}, nil
		})
	if err != nil {
		t.Fatalf("RepeatedReaderStepForTest #1: %v", err)
	}
	if calls1 != 2 || bytes1 != 30 {
		t.Fatalf("call 1 got calls=%d bytes=%d, want calls=2 bytes=30", calls1, bytes1)
	}
	if proof1.Text != "1953" || proof1.First != "n001" {
		t.Fatalf("call 1 winner not propagated: %+v", proof1)
	}

	// Call 2: 2 votes agree on "Orchard" with 20 bytes per call -> per-call bytes MUST be 40 (not cumulative 70).
	_, proof2, calls2, bytes2, err := eval.RepeatedReaderStepForTest(ctx, rep, "Which novel?", hits,
		func(_ context.Context, _ int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
			return baseline.ReaderResponse{Answer: "Orchard", CitedIDs: []string{"n002"}, Bytes: 20}, nil
		})
	if err != nil {
		t.Fatalf("RepeatedReaderStepForTest #2: %v", err)
	}
	if calls2 != 2 || bytes2 != 40 {
		t.Fatalf("call 2 got calls=%d bytes=%d, want non-cumulative calls=2 bytes=40", calls2, bytes2)
	}
	if proof2.Text != "Orchard" || proof2.First != "n002" {
		t.Fatalf("call 2 winner not propagated: %+v", proof2)
	}

	// Call 3: split vote -> abstain -> empty proof.
	_, proof3, _, bytes3, err := eval.RepeatedReaderStepForTest(ctx, rep, "Tie test?", hits,
		func(_ context.Context, idx int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
			ans := "1953"
			if idx%2 == 1 {
				ans = "1948"
			}
			return baseline.ReaderResponse{Answer: ans, CitedIDs: []string{"n001"}, Bytes: 12}, nil
		})
	if err != nil {
		t.Fatalf("RepeatedReaderStepForTest #3: %v", err)
	}
	if bytes3 != 24 {
		t.Fatalf("call 3 got bytes=%d, want 24", bytes3)
	}
	if proof3.Text != "" {
		t.Fatalf("expected abstention on tied vote, got %+v", proof3)
	}
}

func TestContextShrinkageFailureFloor(t *testing.T) {
	out := getSharedSuite(t)
	if !out.Shrinkage.FailureFloorReached {
		t.Fatalf("expected context shrinkage to reach supported-answer failure floor")
	}
	if len(out.Shrinkage.Points) == 0 {
		t.Fatalf("expected non-empty shrinkage points")
	}
	sawPeakOK := false
	sawTightBelow := false
	for _, pt := range out.Shrinkage.Points {
		if pt.SlotLimit == 8 && pt.MaxBytes == 2048 && !pt.BelowFloor {
			sawPeakOK = true
		}
		if pt.SlotLimit == 1 && pt.MaxBytes == 64 && pt.BelowFloor {
			sawTightBelow = true
		}
	}
	if !sawPeakOK {
		t.Errorf("expected (8, 2048) peak to have BelowFloor=false (floor=%.2f)", out.Shrinkage.FailureFloorRate)
	}
	if !sawTightBelow {
		t.Errorf("expected tight (1, 64) to degrade to BelowFloor=true (floor=%.2f)", out.Shrinkage.FailureFloorRate)
	}
}

func TestContextShrinkageValidationErrors(t *testing.T) {
	probes := []harness.Question{{Question: "q", Answer: "a", Sources: []string{"n1"}}}
	ids := []string{"n1"}
	okFn := func(_ string, _ []string, _ int) ([]catalog.Note, error) { return nil, nil }

	if _, err := eval.RunContextShrinkage(nil, ids, map[string]eval.SearchFunc{"flat": okFn}, []string{"flat"}); err == nil {
		t.Errorf("expected error for empty probes")
	}
	if _, err := eval.RunContextShrinkage(probes, nil, map[string]eval.SearchFunc{"flat": okFn}, []string{"flat"}); err == nil {
		t.Errorf("expected error for empty ids")
	}
	if _, err := eval.RunContextShrinkage(probes, ids, map[string]eval.SearchFunc{"flat": nil}, []string{"flat"}); err == nil {
		t.Errorf("expected error for nil arm callback")
	}
}

func TestZeroClaimEnforcement(t *testing.T) {
	ds, err := harness.LoadAdapt(os.DirFS(adaptRelDir))
	if err != nil {
		t.Fatalf("LoadAdapt: %v", err)
	}

	// 1. Constructed no-gain reorganization counterexample MUST yield LearningClaimGranted=false.
	counterex := eval.RunNoGainCounterexample(ds.Notes, ds.InitialGroups)
	if counterex.LearningClaimGranted {
		t.Fatalf("no-gain counterexample unexpectedly granted learning claim: %+v", counterex)
	}
	if counterex.GateAccepted {
		t.Fatalf("SelectionGate unexpectedly accepted no-gain counterexample: %+v", counterex)
	}

	// 2. Real adapt fixtures: verify zero-claim invariant holds on every regime verdict.
	out := getSharedSuite(t)
	for _, reg := range out.Tournament.Regimes {
		for _, v := range reg.ZeroClaimVerdict {
			if reg.Regime != eval.RegimePreloadedPlusPractice || v.Arm == "consult_only" {
				if v.GateReason != "noop_empty_edits" || v.LearningClaimGranted {
					t.Errorf("regime %s arm %s with zero graph edits must be denied as noop_empty_edits: %+v", reg.Regime, v.Arm, v)
				}
			}
			if v.CandidateCitedExact <= v.FixedBaselineCitedExact ||
				v.CandidateCitedExact <= v.BestSimplerCitedExact ||
				v.CandidateCitedExact <= v.RandomControlCitedExact {
				if v.LearningClaimGranted {
					t.Errorf("regime %s granted claim without beating all baselines: %+v", reg.Regime, v)
				}
			}
		}
	}
}

func TestZeroEditHigherScoringCandidateDenied(t *testing.T) {
	ds, err := harness.LoadAdapt(os.DirFS(adaptRelDir))
	if err != nil {
		t.Fatalf("LoadAdapt: %v", err)
	}
	fixedLinks, err := harness.DeriveFixedLinks(ds.Notes, ds.InitialGroups)
	if err != nil {
		t.Fatalf("DeriveFixedLinks: %v", err)
	}
	before := harness.State{
		Schema:   harness.Schema,
		StaleTTL: harness.DefaultStaleTTL,
		Notes:    ds.Notes,
		Rooms:    ds.InitialGroups,
		Links:    fixedLinks,
	}
	base := eval.ArmScore{
		Arm: "fixed", Evaluated: 72, Answerable: 60, Recalled: 60, JoinsRecalled: 44,
		Exact: 28, CitedExact: 27, DirectExact: 11, AbstainedSafe: 10, FalseAnswers: 4, BytesUsed: 10000,
	}
	higher := base
	higher.Arm = "zero_edit_higher_cand"
	higher.Recalled = 60
	higher.Exact = 35
	higher.CitedExact = 35
	higher.DirectExact = 15

	// Zero graph edits with strictly higher CitedExact MUST be denied.
	verdict := eval.EvaluateZeroClaimForTest("zero_edit_higher_panel", higher, base, base, base, base, before, nil)
	if verdict.LearningClaimGranted {
		t.Fatalf("zero-edit higher-scoring candidate unexpectedly granted graph learning claim: %+v", verdict)
	}
	if verdict.GateAccepted {
		t.Fatalf("SelectionGate unexpectedly accepted zero-edit candidate: %+v", verdict)
	}
	if verdict.Reason != "zero_claim_no_graph_edits" || verdict.GateReason != "noop_empty_edits" {
		t.Fatalf("unexpected denial reason: %+v", verdict)
	}
	// Also test OpNoop-only slice with non-nil slice.
	noopSlice := []harness.EditProposal{{Op: harness.OpNoop, Reason: "noop"}}
	_ = baseline.ArmFixed
	verdictNoop := eval.EvaluateZeroClaimForTest("zero_edit_noop_panel", higher, base, base, base, base, before, noopSlice)
	if verdictNoop.LearningClaimGranted || verdictNoop.GateAccepted {
		t.Fatalf("OpNoop candidate unexpectedly granted claim: %+v", verdictNoop)
	}
}

func TestArtifactsReproducibilityAndSHA256SUMS(t *testing.T) {
	ctx := context.Background()
	out1 := getSharedSuite(t)
	out2, err := eval.RunAll(ctx, adaptRelDir)
	if err != nil {
		t.Fatalf("RunAll #2: %v", err)
	}
	art1, err := eval.RenderArtifacts(out1)
	if err != nil {
		t.Fatalf("RenderArtifacts #1: %v", err)
	}
	art2, err := eval.RenderArtifacts(out2)
	if err != nil {
		t.Fatalf("RenderArtifacts #2: %v", err)
	}

	// Byte-for-byte determinism across runs.
	for name, b1 := range art1 {
		b2, ok := art2[name]
		if !ok {
			t.Fatalf("missing artifact %s in run #2", name)
		}
		if !bytes.Equal(b1, b2) {
			t.Errorf("artifact %s is non-deterministic across runs", name)
		}
	}

	// Verify committed results/ directory matches fresh generation and SHA256SUMS.
	resultsDir := "results"
	sumsRaw, err := os.ReadFile(filepath.Join(resultsDir, "SHA256SUMS"))
	if err != nil {
		t.Fatalf("read committed results/SHA256SUMS: %v", err)
	}
	if !bytes.Equal(sumsRaw, art1["SHA256SUMS"]) {
		t.Errorf("committed results/SHA256SUMS differs from fresh RunAll output")
	}
	for _, line := range strings.Split(strings.TrimSpace(string(sumsRaw)), "\n") {
		parts := strings.Fields(line)
		if len(parts) != 2 {
			t.Fatalf("malformed SHA256SUMS line: %q", line)
		}
		wantHex, fname := parts[0], parts[1]
		diskBytes, err := os.ReadFile(filepath.Join(resultsDir, fname))
		if err != nil {
			t.Fatalf("read committed %s: %v", fname, err)
		}
		sum := sha256.Sum256(diskBytes)
		gotHex := hex.EncodeToString(sum[:])
		if gotHex != wantHex {
			t.Errorf("SHA256 mismatch for %s: got %s, want %s", fname, gotHex, wantHex)
		}
		if !bytes.Equal(diskBytes, art1[fname]) {
			t.Errorf("committed %s differs byte-for-byte from fresh RunAll output", fname)
		}
	}
}
