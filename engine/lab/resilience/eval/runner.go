package eval

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/lab/resilience/baseline"
	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
)

// RunAll executes the complete Cogitamus Pkg 10 Wave B evaluation suite against
// adaptDir (e.g. "../../adapt") and returns deterministic results + audit trail.
func RunAll(ctx context.Context, adaptDir string) (*SuiteOutput, error) {
	ds, err := harness.LoadAdapt(os.DirFS(adaptDir))
	if err != nil {
		return nil, fmt.Errorf("eval: load adapt: %w", err)
	}

	audit := harness.NewAuditTrail()
	recordAudit := func(ver, prev uint64, kind, reason string, payload any) error {
		raw, err := marshalCanonicalJSON(payload)
		if err != nil {
			return err
		}
		_, err = audit.Append(harness.AuditEntry{
			Version:     ver,
			PrevVersion: prev,
			Kind:        kind,
			Reason:      reason,
			StateSHA256: sha256Bytes(raw),
		})
		return err
	}

	baseProbes := flattenQuestions(ds.Probes)
	paraphraseProbes := flattenQuestions(ds.ParaphraseProbes)

	// Select rare-event subset: 2-hop join probes (requiring 2 distinct sources).
	var rareProbes []harness.Question
	for _, q := range baseProbes {
		if len(q.Sources) >= 2 {
			rareProbes = append(rareProbes, q)
		}
	}

	// 1. K=4 Tournament across all 3 memory regimes.
	tournament := TournamentResults{
		Schema:       "memoria-resilience-tournament-v1",
		Seed:         defaultSeed,
		AdaptNotes:   len(ds.Notes),
		AdaptProbes:  len(baseProbes),
		ChallengeAll: len(ds.AllChallengeNotes()),
	}

	regimes := []MemoryRegime{
		RegimeEmpty,
		RegimePreloadedFrozen,
		RegimePreloadedPlusPractice,
	}
	var lastRetReader searchFunc
	for i, reg := range regimes {
		rr, retReader, _, _, err := runRegime(ctx, reg, "adapt_probes_"+string(reg), ds.Notes, ds.InitialGroups, ds.Practice, baseProbes, defaultSeed+uint64(i))
		if err != nil {
			return nil, fmt.Errorf("eval regime %s: %w", reg, err)
		}
		tournament.Regimes = append(tournament.Regimes, rr)
		if reg == RegimePreloadedPlusPractice {
			lastRetReader = retReader.Search
		}
		if err := recordAudit(uint64(i+1), uint64(i), "tournament_regime", "completed regime "+string(reg), rr); err != nil {
			return nil, err
		}
	}

	// 2. Stress suites: rare events, paraphrase shift, 48-note challenge intake, unseen faults, no-gain counterexample.
	rareRes, _, _, _, err := runRegime(ctx, RegimePreloadedPlusPractice, "stress_rare_events", ds.Notes, ds.InitialGroups, ds.Practice, rareProbes, defaultSeed+10)
	if err != nil {
		return nil, err
	}
	paraRes, _, _, _, err := runRegime(ctx, RegimePreloadedPlusPractice, "stress_paraphrase_shift", ds.Notes, ds.InitialGroups, ds.ParaphrasePractice, paraphraseProbes, defaultSeed+20)
	if err != nil {
		return nil, err
	}

	// Challenge 48-note intake extension.
	challengeNotes := ds.AllChallengeNotes()
	challengeGroups := ds.InitialGroups
	if len(ds.ChallengeRooms) > 0 {
		for _, k := range []string{"step4", "fixed", "flat"} {
			if g, ok := ds.ChallengeRooms[k]; ok && len(g) > 0 {
				challengeGroups = g
				break
			}
		}
	} else if ds.ChallengeIntake != nil && len(ds.ChallengeIntake.Rooms) > 0 {
		challengeGroups = harness.MergeInitialRooms(append(slices.Clone(ds.InitialRevisions), *ds.ChallengeIntake))
	}
	challengeRes, _, _, _, err := runRegime(ctx, RegimePreloadedPlusPractice, "stress_challenge_48_intake", challengeNotes, challengeGroups, ds.Practice, ds.ChallengeProbes, defaultSeed+30)
	if err != nil {
		return nil, err
	}

	unseenRes, err := RunUnseenFaultSuite(ctx)
	if err != nil {
		return nil, err
	}
	noGain := RunNoGainCounterexample(ds.Notes, ds.InitialGroups)

	tournament.Stress = StressSuiteResult{
		RareEvents:        rareRes,
		ParaphraseShift:   paraRes,
		Challenge48Intake: challengeRes,
		UnseenFaults:      unseenRes,
		NoGainCounterex:   noGain,
	}
	if err := recordAudit(4, 3, "stress_suite", "completed rare, paraphrase, challenge-48, unseen-fault, and no-gain suites", tournament.Stress); err != nil {
		return nil, err
	}

	// 3. 2x2 Memory + Consultation Ablation Matrix.
	ablation, err := RunAblationMatrix(ctx, defaultSeed)
	if err != nil {
		return nil, err
	}
	if err := recordAudit(5, 4, "ablation_matrix", "completed 2x2 memory+consultation ablation", ablation); err != nil {
		return nil, err
	}

	// 4. Fresh-Reader Inheritance Suite (Save -> Load organizer + fresh reader).
	inheritance, err := RunInheritanceSuite(ctx, ds.Notes, ds.InitialGroups, ds.Practice, baseProbes)
	if err != nil {
		return nil, err
	}
	if err := recordAudit(6, 5, "inheritance_suite", "completed organizer Save->Load and fresh-reader inheritance", inheritance); err != nil {
		return nil, err
	}

	// 5. Context-Shrinkage Curves down to supported-answer failure floor.
	flatArm, err := baseline.NewFlatArm(engine.New(), "shrink_flat", ds.Notes, ds.InitialGroups)
	if err != nil {
		return nil, err
	}
	fixedArm, err := baseline.NewFixedArm(engine.New(), "shrink_fixed", ds.Notes, ds.InitialGroups)
	if err != nil {
		return nil, err
	}
	armsMap := map[string]searchFunc{
		"flat":           flatArm.Search,
		"fixed":          fixedArm.Search,
		"retrieval_only": lastRetReader,
	}
	shrinkage, err := RunContextShrinkage(baseProbes, noteIDs(ds.Notes), armsMap, []string{"flat", "fixed", "retrieval_only"})
	if err != nil {
		return nil, err
	}
	if err := recordAudit(7, 6, "context_shrinkage", "completed slot and byte shrinkage sweep", shrinkage); err != nil {
		return nil, err
	}

	if err := audit.Verify(); err != nil {
		return nil, fmt.Errorf("eval: audit verify failed: %w", err)
	}
	auditArt := AuditTrailArtifact{
		Schema:   "memoria-resilience-audit-v1",
		Verified: true,
		Entries:  audit.Entries(),
	}

	out := &SuiteOutput{
		Tournament:  tournament,
		Ablation:    ablation,
		Inheritance: inheritance,
		Shrinkage:   shrinkage,
		Audit:       auditArt,
	}
	out.ReportMD = renderReportMD(out)
	return out, nil
}

func renderReportMD(out *SuiteOutput) string {
	var b strings.Builder
	b.WriteString("# Memoria Pkg 10 (Learn the Connections) — Wave B Evaluation Report\n\n")
	b.WriteString("Generated deterministically under the Memoria Advisory Invariant (zero Nectere imports, zero external dependencies, immutable `engine.View` grants, zero answer-key/transcript leakage).\n\n")

	b.WriteString("## 1. K=4 Tournament Across Memory Regimes (Matched Probes + Blind Reader Grading)\n\n")
	for _, reg := range out.Tournament.Regimes {
		fmt.Fprintf(&b, "### Regime: `%s` (`%s`)\n\n", reg.Regime, reg.PanelID)
		b.WriteString("| Arm | Evaluated | Answerable | Recalled | Joins | Exact | Cited Exact | Cited Rate | Abstained Safe | False Answers | Links | Edits |\n")
		b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
		for _, a := range reg.Arms {
			fmt.Fprintf(&b, "| `%s` | %d | %d | %d | %d | %d | %d | %.4f | %d | %d | %d | %d |\n",
				a.Arm, a.Evaluated, a.Answerable, a.Recalled, a.JoinsRecalled, a.Exact, a.CitedExact, a.CitedExactRate, a.AbstainedSafe, a.FalseAnswers, a.LinksCount, a.EditsApplied)
		}
		for _, fc := range reg.FrozenControls {
			fmt.Fprintf(&b, "| `%s` | %d | %d | %d | %d | %d | %d | %.4f | %d | %d | %d | %d |\n",
				fc.Arm, fc.Evaluated, fc.Answerable, fc.Recalled, fc.JoinsRecalled, fc.Exact, fc.CitedExact, fc.CitedExactRate, fc.AbstainedSafe, fc.FalseAnswers, fc.LinksCount, fc.EditsApplied)
		}
		b.WriteString("\n")
		for _, v := range reg.ZeroClaimVerdict {
			fmt.Fprintf(&b, "- **Zero-Claim Verdict (`%s`)**: `LearningClaimGranted=%v` (`%s`, gate=`%s`)\n",
				v.Arm, v.LearningClaimGranted, v.Reason, v.GateReason)
		}
		b.WriteString("\n")
	}

	b.WriteString("## 2. Synthetic Episode 2x2 Memory + Consultation Ablation (`consult.AblationCoordinator`)\n\n")
	b.WriteString("| Arm | Cases | Resolved | Correct | Correct Rate | Abstained Safe | False Answers | Checks | Echoes Dedup |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, a := range out.Ablation.Arms {
		fmt.Fprintf(&b, "| `%s` | %d | %d | %d | %.4f | %d | %d | %d | %d |\n",
			a.Arm, a.Cases, a.Resolved, a.Correct, a.CorrectRate, a.AbstainedSafe, a.FalseAnswers, a.ChecksUsed, a.EchoesDeduplicated)
	}

	b.WriteString("\n## 3. Stress Suites (Rare Events, Changed Conditions, Unseen Faults, No-Gain Counterexample)\n\n")
	fmt.Fprintf(&b, "- **Unseen Faults & Missing Authority**: %d/%d fail-safe abstained (rate=%.4f, false_answers=%d)\n",
		out.Tournament.Stress.UnseenFaults.AbstainedSafe, out.Tournament.Stress.UnseenFaults.Evaluated,
		out.Tournament.Stress.UnseenFaults.FailSafeAbstainRate, out.Tournament.Stress.UnseenFaults.FalseAnswers)
	fmt.Fprintf(&b, "- **No-Gain Reorganization Counterexample**: `LearningClaimGranted=%v` (`%s`)\n",
		out.Tournament.Stress.NoGainCounterex.LearningClaimGranted, out.Tournament.Stress.NoGainCounterex.Reason)

	b.WriteString("\n## 4. Fresh-Reader Inheritance (Organizer Save->Load + Fresh Reader)\n\n")
	b.WriteString("| Variant | Version | Org Replaced | Reader Replaced | Zero Leakage | Stale Rejected | Cited Exact | Rate | Bytes |\n")
	b.WriteString("|---|---:|---|---|---|---|---:|---:|---:|\n")
	for _, p := range out.Inheritance.Points {
		fmt.Fprintf(&b, "| `%s` | %d | %v | %v | %v | %v | %d/%d | %.4f | %d |\n",
			p.Variant, p.Version, p.OrganizerReplaced, p.FreshReaderReplaced, p.LeakageCheckPassed,
			p.StaleVersionRejected, p.CitedExact, p.Evaluated, p.CitedExactRate, p.PersistedBytes)
	}

	b.WriteString("\n## 5. Context-Shrinkage Failure Floor\n\n")
	fmt.Fprintf(&b, "- **Failure Floor Rate**: %.2f | **Reached**: %v | **Min Slot Before Failure**: %d | **Min Bytes Before Failure**: %d\n",
		out.Shrinkage.FailureFloorRate, out.Shrinkage.FailureFloorReached, out.Shrinkage.MinSlotBeforeFailure, out.Shrinkage.MinByteBeforeFailure)
	fmt.Fprintf(&b, "- **Audit Trail**: %d hash-chained entries verified (`verified=%v`).\n",
		len(out.Audit.Entries), out.Audit.Verified)

	return b.String()
}

// RenderArtifacts serializes all 6 primary artifacts and computes SHA256SUMS.
func RenderArtifacts(out *SuiteOutput) (map[string][]byte, error) {
	files := make(map[string][]byte, 7)
	var err error
	if files["tournament_results.json"], err = marshalCanonicalJSON(out.Tournament); err != nil {
		return nil, err
	}
	if files["ablation_matrix.json"], err = marshalCanonicalJSON(out.Ablation); err != nil {
		return nil, err
	}
	if files["inheritance_curves.json"], err = marshalCanonicalJSON(out.Inheritance); err != nil {
		return nil, err
	}
	if files["context_shrinkage.json"], err = marshalCanonicalJSON(out.Shrinkage); err != nil {
		return nil, err
	}
	if files["audit_trail.json"], err = marshalCanonicalJSON(out.Audit); err != nil {
		return nil, err
	}
	files["report.md"] = []byte(out.ReportMD)

	names := make([]string, 0, len(files))
	for k := range files {
		names = append(names, k)
	}
	slices.Sort(names)

	var sums strings.Builder
	for _, name := range names {
		fmt.Fprintf(&sums, "%s  %s\n", sha256Bytes(files[name]), name)
	}
	files["SHA256SUMS"] = []byte(sums.String())
	return files, nil
}

// WriteResults writes all deterministic artifacts and SHA256SUMS into outDir.
func WriteResults(outDir string, out *SuiteOutput) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	files, err := RenderArtifacts(out)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for k := range files {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(outDir, name), files[name], 0o644); err != nil {
			return err
		}
	}
	return nil
}
