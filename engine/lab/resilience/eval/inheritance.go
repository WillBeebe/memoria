package eval

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/resilience/baseline"
	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
	"github.com/WillBeebe/memoria/engine/lab/resilience/retrieval"
)

// CheckZeroLeakage scans persisted coordinator bytes to verify that no probe
// questions, non-note answer keys, or forbidden transcript markers leaked into
// saved memory.
func CheckZeroLeakage(savedBytes []byte, notes []catalog.Note, probes []harness.Question) bool {
	lower := strings.ToLower(string(savedBytes))
	for _, marker := range []string{"answer_key", "transcript", "ground_truth"} {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	var noteCorpus strings.Builder
	for _, n := range notes {
		noteCorpus.WriteString(strings.ToLower(n.Text))
		noteCorpus.WriteByte('\n')
	}
	corpus := noteCorpus.String()
	for _, q := range probes {
		qText := strings.ToLower(strings.TrimSpace(q.Question))
		if len(qText) >= 8 && strings.Contains(lower, qText) && !strings.Contains(corpus, qText) {
			return false
		}
		ans := strings.ToLower(strings.TrimSpace(q.Answer))
		if len(ans) >= 5 && strings.Contains(lower, ans) && !strings.Contains(corpus, ans) {
			return false
		}
	}
	return true
}

// RunInheritanceSuite replaces BOTH the organizer (via coord.Save -> engine.Load)
// and the reader (opened fresh from loadedCoord.View(scope)) with zero transcript
// or answer-key leakage, comparing inherited_graph vs raw_facts_fresh vs
// fixed_baseline vs prior_revision.
func RunInheritanceSuite(ctx context.Context, notes []catalog.Note, groups []catalog.Group, practiceBatches [][]harness.Question, probes []harness.Question) (InheritanceCurves, error) {
	ids := noteIDs(notes)
	curves := InheritanceCurves{
		Schema:         "memoria-resilience-inheritance-v1",
		PanelID:        "adapt_probes_inheritance",
		ZeroLeakageAll: true,
	}

	// Build prior revision (version 1) and trained inherited graph.
	origCoord := engine.New()
	scope := "inherit_graph"
	fixedLinks, err := harness.DeriveFixedLinks(notes, groups)
	if err != nil {
		return curves, err
	}
	initLinks := overlayLinksFromHarness(fixedLinks)
	rev1, err := retrieval.Start(origCoord, scope, notes, groups, initLinks)
	if err != nil {
		return curves, err
	}

	// Save version 1 (prior_revision) before practice.
	var priorBuf bytes.Buffer
	if err := origCoord.Save(&priorBuf); err != nil {
		return curves, err
	}
	priorBytes := priorBuf.Bytes()

	// Run practice waves on origCoord.
	learner, err := retrieval.NewLearner(retrieval.LearnerConfig{
		CooldownWaves: 2,
		DefaultWeight: retrieval.DefaultLinkWeight,
		Consultation: retrieval.ConsultationConfig{
			MaxConsults: 2,
			SlotLimit:   defaultRecallLimit,
			MaxBytes:    2048,
		},
	})
	if err != nil {
		return curves, err
	}
	curVer := rev1.Version
	for _, batch := range practiceBatches {
		if len(batch) == 0 {
			continue
		}
		v, err := origCoord.View(scope)
		if err != nil {
			return curves, err
		}
		rdr, err := retrieval.OpenReader(v, scope)
		if err != nil {
			return curves, err
		}
		obs, err := buildPracticeObservations(rdr, batch, ids, defaultRecallLimit)
		if err != nil {
			return curves, err
		}
		wr, err := learner.LearnWave(ctx, origCoord, scope, curVer, obs)
		if err != nil {
			return curves, err
		}
		curVer = wr.Revision.Version
	}

	// Replace organizer via Save -> Load into a brand-new Coordinator.
	var inheritedBuf bytes.Buffer
	if err := origCoord.Save(&inheritedBuf); err != nil {
		return curves, err
	}
	inheritedBytes := inheritedBuf.Bytes()
	loadedCoord, err := engine.Load(bytes.NewReader(inheritedBytes))
	if err != nil {
		return curves, fmt.Errorf("inheritance engine.Load: %w", err)
	}

	// Verify stale-version rejection on the loaded coordinator.
	staleRejected := false
	if _, err := loadedCoord.Publish(scope, 0, []byte("{}")); errors.Is(err, engine.ErrStale) {
		staleRejected = true
	}

	// Open fresh reader from immutable engine.View.
	inheritedView, err := loadedCoord.View(scope)
	if err != nil {
		return curves, err
	}
	inheritedReader, err := retrieval.OpenReader(inheritedView, scope)
	if err != nil {
		return curves, err
	}
	inhScore, _, err := scorePanel("inherited_graph", probes, ids, defaultRecallLimit, inheritedReader.Search)
	if err != nil {
		return curves, err
	}
	inhLeakOK := CheckZeroLeakage(inheritedBytes, notes, probes)
	curves.Points = append(curves.Points, InheritancePoint{
		Variant:              "inherited_graph",
		Version:              inheritedReader.Version(),
		OrganizerReplaced:    true,
		FreshReaderReplaced:  true,
		LeakageCheckPassed:   inhLeakOK,
		StaleVersionRejected: staleRejected,
		Evaluated:            inhScore.Evaluated,
		Recalled:             inhScore.Recalled,
		JoinsRecalled:        inhScore.JoinsRecalled,
		CitedExact:           inhScore.CitedExact,
		CitedExactRate:       inhScore.CitedExactRate,
		PersistedBytes:       len(inheritedBytes),
		SnapshotSHA256:       sha256Bytes(inheritedBytes),
	})

	// 2. Prior revision (loaded from version 1 Save -> Load).
	priorCoord, err := engine.Load(bytes.NewReader(priorBytes))
	if err != nil {
		return curves, err
	}
	priorStale := false
	if _, err := priorCoord.Publish(scope, 0, []byte("{}")); errors.Is(err, engine.ErrStale) {
		priorStale = true
	}
	priorView, err := priorCoord.View(scope)
	if err != nil {
		return curves, err
	}
	priorReader, err := retrieval.OpenReader(priorView, scope)
	if err != nil {
		return curves, err
	}
	priorScore, _, err := scorePanel("prior_revision", probes, ids, defaultRecallLimit, priorReader.Search)
	if err != nil {
		return curves, err
	}
	priorLeakOK := CheckZeroLeakage(priorBytes, notes, probes)
	curves.Points = append(curves.Points, InheritancePoint{
		Variant:              "prior_revision",
		Version:              priorReader.Version(),
		OrganizerReplaced:    true,
		FreshReaderReplaced:  true,
		LeakageCheckPassed:   priorLeakOK,
		StaleVersionRejected: priorStale,
		Evaluated:            priorScore.Evaluated,
		Recalled:             priorScore.Recalled,
		JoinsRecalled:        priorScore.JoinsRecalled,
		CitedExact:           priorScore.CitedExact,
		CitedExactRate:       priorScore.CitedExactRate,
		PersistedBytes:       len(priorBytes),
		SnapshotSHA256:       sha256Bytes(priorBytes),
	})

	// 3. Raw-facts fresh graph (flat, zero links, Save -> Load organizer + OpenFlatArm).
	rawCoord := engine.New()
	if _, err := baseline.NewFlatArm(rawCoord, "raw_facts", notes, groups); err != nil {
		return curves, err
	}
	var rawBuf bytes.Buffer
	if err := rawCoord.Save(&rawBuf); err != nil {
		return curves, err
	}
	rawBytes := rawBuf.Bytes()
	loadedRawCoord, err := engine.Load(bytes.NewReader(rawBytes))
	if err != nil {
		return curves, fmt.Errorf("raw_facts engine.Load: %w", err)
	}
	rawStale := false
	if _, err := loadedRawCoord.Publish("raw_facts", 0, []byte("{}")); errors.Is(err, engine.ErrStale) {
		rawStale = true
	}
	rawView, err := loadedRawCoord.View("raw_facts")
	if err != nil {
		return curves, err
	}
	flatArm, err := baseline.OpenFlatArm(rawView, "raw_facts")
	if err != nil {
		return curves, err
	}
	rawScore, _, err := scorePanel("raw_facts_fresh", probes, ids, defaultRecallLimit, flatArm.Search)
	if err != nil {
		return curves, err
	}
	rawLeakOK := CheckZeroLeakage(rawBytes, notes, probes)
	curves.Points = append(curves.Points, InheritancePoint{
		Variant:              "raw_facts_fresh",
		Version:              flatArm.Version(),
		OrganizerReplaced:    true,
		FreshReaderReplaced:  true,
		LeakageCheckPassed:   rawLeakOK,
		StaleVersionRejected: rawStale,
		Evaluated:            rawScore.Evaluated,
		Recalled:             rawScore.Recalled,
		JoinsRecalled:        rawScore.JoinsRecalled,
		CitedExact:           rawScore.CitedExact,
		CitedExactRate:       rawScore.CitedExactRate,
		PersistedBytes:       len(rawBytes),
		SnapshotSHA256:       sha256Bytes(rawBytes),
	})

	// 4. Fixed baseline (DF<=4, Save -> Load organizer + OpenFixedArm).
	fixedCoord := engine.New()
	if _, err := baseline.NewFixedArm(fixedCoord, "fixed_base", notes, groups); err != nil {
		return curves, err
	}
	var fixedBuf bytes.Buffer
	if err := fixedCoord.Save(&fixedBuf); err != nil {
		return curves, err
	}
	fixedBytes := fixedBuf.Bytes()
	loadedFixedCoord, err := engine.Load(bytes.NewReader(fixedBytes))
	if err != nil {
		return curves, fmt.Errorf("fixed_baseline engine.Load: %w", err)
	}
	fixedStale := false
	if _, err := loadedFixedCoord.Publish("fixed_base", 0, []byte("{}")); errors.Is(err, engine.ErrStale) {
		fixedStale = true
	}
	fixedView, err := loadedFixedCoord.View("fixed_base")
	if err != nil {
		return curves, err
	}
	fixedArm, err := baseline.OpenFixedArm(fixedView, "fixed_base")
	if err != nil {
		return curves, err
	}
	fixedScore, _, err := scorePanel("fixed_baseline", probes, ids, defaultRecallLimit, fixedArm.Search)
	if err != nil {
		return curves, err
	}
	fixedLeakOK := CheckZeroLeakage(fixedBytes, notes, probes)
	curves.Points = append(curves.Points, InheritancePoint{
		Variant:              "fixed_baseline",
		Version:              fixedArm.Version(),
		OrganizerReplaced:    true,
		FreshReaderReplaced:  true,
		LeakageCheckPassed:   fixedLeakOK,
		StaleVersionRejected: fixedStale,
		Evaluated:            fixedScore.Evaluated,
		Recalled:             fixedScore.Recalled,
		JoinsRecalled:        fixedScore.JoinsRecalled,
		CitedExact:           fixedScore.CitedExact,
		CitedExactRate:       fixedScore.CitedExactRate,
		PersistedBytes:       len(fixedBytes),
		SnapshotSHA256:       sha256Bytes(fixedBytes),
	})

	for _, pt := range curves.Points {
		if !pt.LeakageCheckPassed {
			curves.ZeroLeakageAll = false
		}
	}
	return curves, nil
}
