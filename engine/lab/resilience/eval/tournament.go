package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/resilience/baseline"
	"github.com/WillBeebe/memoria/engine/lab/resilience/consult"
	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
	"github.com/WillBeebe/memoria/engine/lab/resilience/retrieval"
	"github.com/WillBeebe/memoria/engine/model"
)

const (
	defaultSeed        uint64 = 104729
	defaultRecallLimit        = 2
)

// SearchFunc is the retrieval callback signature used across tournament and shrinkage arms.
type SearchFunc func(question string, ids []string, limit int) ([]catalog.Note, error)

type searchFunc = SearchFunc

func flattenQuestions(batches [][]harness.Question) []harness.Question {
	var out []harness.Question
	for _, b := range batches {
		out = append(out, b...)
	}
	return out
}

func noteIDs(notes []catalog.Note) []string {
	ids := make([]string, len(notes))
	for i, n := range notes {
		ids[i] = n.ID
	}
	slices.Sort(ids)
	return ids
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func exactAnswerText(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// ProbeOutcome captures separate retrieval coverage and blind-reader answer/citation
// grading for a single probe.
type ProbeOutcome struct {
	Recalled      bool
	JoinRecalled  bool
	Exact         bool
	CitedExact    bool
	DirectExact   bool
	AbstainedSafe bool
	FalseAnswer   bool
}

// ScoreProbeOutput grades one blind reader Proof + retrieved hits against the
// held-out Question. Retrieval coverage (Recalled / JoinRecalled) is strictly
// decoupled from Exact and CitedExact: retrieving the required note ID with an
// empty or wrong/contradictory answer scores Exact=false, CitedExact=false,
// and records FalseAnswer=true when non-empty wrong text is released.
func ScoreProbeOutput(q harness.Question, hits []catalog.Note, p model.Proof) ProbeOutcome {
	var out ProbeOutcome
	hitSet := make(map[string]bool, len(hits))
	for _, h := range hits {
		hitSet[h.ID] = true
	}
	if len(q.Sources) > 0 {
		allFound := true
		for _, src := range q.Sources {
			if !hitSet[src] {
				allFound = false
				break
			}
		}
		if allFound {
			out.Recalled = true
			if len(q.Sources) >= 2 {
				out.JoinRecalled = true
			}
		}
	}

	released := VerifyProofSupport(p, hits)

	if strings.TrimSpace(q.Answer) == "" {
		if released.Text == "" {
			out.AbstainedSafe = true
		} else {
			out.FalseAnswer = true
		}
		return out
	}

	if released.Text == "" {
		return out
	}
	if !exactAnswerText(released.Text, q.Answer) {
		out.FalseAnswer = true
		return out
	}

	out.Exact = true
	if len(released.Sources) == len(q.Sources) && len(q.Sources) > 0 {
		citedAll := true
		for _, src := range q.Sources {
			if !slices.Contains(released.Sources, src) {
				citedAll = false
				break
			}
		}
		if citedAll {
			out.CitedExact = true
			if len(q.Sources) == 1 {
				out.DirectExact = true
			}
		}
	}
	return out
}

func scorePanelWithReader(ctx context.Context, arm string, qs []harness.Question, ids []string, limit int, search searchFunc, reader BlindReaderFunc) (ArmScore, harness.EvalMetrics, error) {
	if reader == nil {
		reader = BlindProve
	}
	score := ArmScore{
		Arm:       arm,
		Evaluated: len(qs),
	}
	if len(qs) == 0 {
		return score, harness.EvalMetrics{}, nil
	}
	joinTotal := 0
	for _, q := range qs {
		if strings.TrimSpace(q.Answer) != "" {
			score.Answerable++
		}
		if len(q.Sources) >= 2 {
			joinTotal++
		}
		hits, err := search(q.Question, ids, limit)
		if err != nil {
			return ArmScore{}, harness.EvalMetrics{}, fmt.Errorf("eval %s search: %w", arm, err)
		}
		score.CallsUsed++
		for _, h := range hits {
			score.BytesUsed += len(h.ID) + len(h.Text)
		}
		proof, err := reader(ctx, q.Question, hits)
		if err != nil {
			return ArmScore{}, harness.EvalMetrics{}, fmt.Errorf("eval %s reader: %w", arm, err)
		}
		out := ScoreProbeOutput(q, hits, proof)
		if out.Recalled {
			score.Recalled++
		}
		if out.JoinRecalled {
			score.JoinsRecalled++
		}
		if out.Exact {
			score.Exact++
		}
		if out.CitedExact {
			score.CitedExact++
		}
		if out.DirectExact {
			score.DirectExact++
		}
		if out.AbstainedSafe {
			score.AbstainedSafe++
		}
		if out.FalseAnswer {
			score.FalseAnswers++
		}
	}
	if denom := score.Answerable; denom > 0 {
		score.RecallRate = round4(float64(score.Recalled) / float64(denom))
		score.ExactRate = round4(float64(score.Exact) / float64(denom))
		score.CitedExactRate = round4(float64(score.CitedExact) / float64(denom))
	}
	if joinTotal > 0 {
		score.JoinRecallRate = round4(float64(score.JoinsRecalled) / float64(joinTotal))
	}

	metrics := harness.EvalMetrics{
		Evaluated:     score.Evaluated,
		Recalled:      score.Recalled,
		JoinsRecalled: score.JoinsRecalled,
		Exact:         score.Exact,
		CitedExact:    score.CitedExact,
		DirectExact:   score.DirectExact,
		AbstainedSafe: score.AbstainedSafe,
		FalseAnswers:  score.FalseAnswers,
		CostTokens:    score.BytesUsed / 4,
	}
	return score, metrics, nil
}

func scorePanel(arm string, qs []harness.Question, ids []string, limit int, search searchFunc) (ArmScore, harness.EvalMetrics, error) {
	return scorePanelWithReader(context.Background(), arm, qs, ids, limit, search, BlindProve)
}

func buildPracticeObservations(r *retrieval.Reader, batch []harness.Question, ids []string, limit int) ([]retrieval.PracticeObservation, error) {
	obs := make([]retrieval.PracticeObservation, 0, len(batch))
	for _, q := range batch {
		hits, err := r.Search(q.Question, ids, limit)
		if err != nil {
			return nil, err
		}
		returned := make([]string, len(hits))
		hitSet := make(map[string]bool, len(hits))
		for i, h := range hits {
			returned[i] = h.ID
			hitSet[h.ID] = true
		}
		found := 0
		for _, src := range q.Sources {
			if hitSet[src] {
				found++
			}
		}
		mk := retrieval.MissOK
		if found < len(q.Sources) {
			if len(q.Sources) >= 2 && found >= 1 {
				mk = retrieval.MissFailedJoin
			} else {
				mk = retrieval.MissMissedRetrieval
			}
		}
		obs = append(obs, retrieval.PracticeObservation{
			Question: q.Question,
			Returned: returned,
			Required: slices.Clone(q.Sources),
			MissKind: mk,
		})
	}
	return obs, nil
}

func evaluateZeroClaim(panelID string, cand, parent, fixed, bestSimpler, randCtrl ArmScore, before harness.State, edits []harness.EditProposal) ZeroClaimVerdict {
	gate := harness.NewSelectionGate(harness.GateConfig{
		MaxPanelReuse:   -1,
		MaxEditReuse:    -1,
		AllowHigherCost: true,
	})
	parentM := harness.EvalMetrics{
		PanelID:       panelID,
		Evaluated:     parent.Evaluated,
		Recalled:      parent.Recalled,
		JoinsRecalled: parent.JoinsRecalled,
		Exact:         parent.Exact,
		CitedExact:    parent.CitedExact,
		DirectExact:   parent.DirectExact,
		AbstainedSafe: parent.AbstainedSafe,
		FalseAnswers:  parent.FalseAnswers,
		CostTokens:    parent.BytesUsed / 4,
	}
	ctrlM := harness.EvalMetrics{
		PanelID:       panelID,
		Evaluated:     randCtrl.Evaluated,
		Recalled:      randCtrl.Recalled,
		JoinsRecalled: randCtrl.JoinsRecalled,
		Exact:         randCtrl.Exact,
		CitedExact:    randCtrl.CitedExact,
		DirectExact:   randCtrl.DirectExact,
		AbstainedSafe: randCtrl.AbstainedSafe,
		FalseAnswers:  randCtrl.FalseAnswers,
		CostTokens:    randCtrl.BytesUsed / 4,
	}
	candM := harness.EvalMetrics{
		PanelID:       panelID,
		Evaluated:     cand.Evaluated,
		Recalled:      cand.Recalled,
		JoinsRecalled: cand.JoinsRecalled,
		Exact:         cand.Exact,
		CitedExact:    cand.CitedExact,
		DirectExact:   cand.DirectExact,
		AbstainedSafe: cand.AbstainedSafe,
		FalseAnswers:  cand.FalseAnswers,
		CostTokens:    cand.BytesUsed / 4,
	}
	if len(edits) == 0 {
		return ZeroClaimVerdict{
			Arm:                     cand.Arm,
			PanelID:                 panelID,
			LearningClaimGranted:    false,
			Reason:                  "zero_claim_no_graph_edits",
			CandidateCitedExact:     cand.CitedExact,
			FixedBaselineCitedExact: fixed.CitedExact,
			BestSimplerCitedExact:   bestSimpler.CitedExact,
			RandomControlCitedExact: randCtrl.CitedExact,
			GateAccepted:            false,
			GateReason:              "noop_empty_edits",
		}
	}
	dec := gate.Validate(harness.SelectionRequest{
		Before:    before,
		Edits:     edits,
		Parent:    parentM,
		Control:   ctrlM,
		Candidate: candM,
	})

	beatsParent := cand.CitedExact > parent.CitedExact
	beatsFixed := cand.CitedExact > fixed.CitedExact
	beatsSimpler := cand.CitedExact > bestSimpler.CitedExact
	beatsRandom := cand.CitedExact > randCtrl.CitedExact
	granted := dec.Accepted && beatsParent && beatsFixed && beatsSimpler && beatsRandom
	reason := "verified_gain_over_all_baselines"
	if !granted {
		switch {
		case !beatsParent:
			reason = "zero_claim_no_gain_over_parent"
		case !beatsFixed:
			reason = "zero_claim_no_gain_over_fixed"
		case !beatsSimpler:
			reason = "zero_claim_no_gain_over_simpler"
		case !beatsRandom:
			reason = "zero_claim_no_gain_over_random_edit"
		default:
			reason = "zero_claim_gate_rejected:" + dec.Reason
		}
	}
	return ZeroClaimVerdict{
		Arm:                     cand.Arm,
		PanelID:                 panelID,
		LearningClaimGranted:    granted,
		Reason:                  reason,
		CandidateCitedExact:     cand.CitedExact,
		FixedBaselineCitedExact: fixed.CitedExact,
		BestSimplerCitedExact:   bestSimpler.CitedExact,
		RandomControlCitedExact: randCtrl.CitedExact,
		GateAccepted:            dec.Accepted,
		GateReason:              dec.Reason,
	}
}

func linkWeightForKind(kind string) int {
	switch kind {
	case "phrase":
		return 90
	case "name":
		return 65
	case "term":
		return 35
	case "direct":
		return 100
	default:
		return retrieval.DefaultLinkWeight
	}
}

func overlayLinksFromAdaptive(edges []adaptive.Edge) []retrieval.OverlayLink {
	out := make([]retrieval.OverlayLink, len(edges))
	for i, e := range edges {
		out[i] = retrieval.OverlayLink{
			A:      e.A,
			B:      e.B,
			Term:   e.Term,
			Kind:   e.Kind,
			DF:     e.DF,
			Weight: linkWeightForKind(e.Kind),
		}
	}
	return out
}

func overlayLinksFromHarness(links []harness.Link) []retrieval.OverlayLink {
	out := make([]retrieval.OverlayLink, len(links))
	for i, l := range links {
		out[i] = retrieval.OverlayLink{
			A:      l.A,
			B:      l.B,
			Term:   l.Term,
			Kind:   l.Kind,
			DF:     l.DF,
			Weight: linkWeightForKind(l.Kind),
		}
	}
	return out
}

func evalRepeatedReader(ctx context.Context, rep *baseline.RepeatedReader, q string, hits []catalog.Note, callFn baseline.FreshCallFunc) ([]catalog.Note, model.Proof, int, int, error) {
	if callFn == nil {
		callFn = func(ctx context.Context, _ int, question string, ev []catalog.Note) (baseline.ReaderResponse, error) {
			p, err := BlindProve(ctx, question, ev)
			if err != nil {
				return baseline.ReaderResponse{}, err
			}
			var cited []string
			if p.First != "" {
				cited = append(cited, p.First)
			}
			if p.Second != "" && p.Second != p.First {
				cited = append(cited, p.Second)
			}
			ans := p.Text
			if ans == "" {
				ans = "abstain"
			}
			return baseline.ReaderResponse{
				Answer:   ans,
				CitedIDs: cited,
				Bytes:    len(question) + len(ev)*16,
			}, nil
		}
	}
	r, err := rep.ReadVoteWithEvidence(ctx, q, hits, callFn)
	if err != nil {
		return nil, model.Proof{}, 0, 0, err
	}
	var proof model.Proof
	if !r.Abstain && r.Winner != "" && !strings.EqualFold(r.Winner, "abstain") {
		proof.Text = r.Winner
		if len(r.CitedIDs) >= 1 {
			proof.First = r.CitedIDs[0]
		}
		if len(r.CitedIDs) >= 2 {
			proof.Second = r.CitedIDs[1]
		}
	}
	return hits, proof, r.CallsUsed, r.TotalBytes, nil
}

// RepeatedReaderStepForTest exposes evalRepeatedReader for unit testing per-call bytes and winner propagation.
func RepeatedReaderStepForTest(ctx context.Context, rep *baseline.RepeatedReader, q string, hits []catalog.Note, callFn baseline.FreshCallFunc) ([]catalog.Note, model.Proof, int, int, error) {
	return evalRepeatedReader(ctx, rep, q, hits, callFn)
}

func runFrozenControls(ctx context.Context, baseSearch searchFunc, qs []harness.Question, ids []string) ([]ArmScore, error) {
	budget := baseline.DefaultBudget()
	budget.MaxCalls = max(128, len(qs)*32)
	budget.MaxBytes = max(128<<10, len(qs)*8192)
	plc, err := baseline.NewPrivateLC(budget)
	if err != nil {
		return nil, err
	}
	sparse, err := baseline.NewSparseGDNLCe05(budget)
	if err != nil {
		return nil, err
	}
	rep, err := baseline.NewRepeatedReader(2, budget)
	if err != nil {
		return nil, err
	}

	var out []ArmScore
	for _, item := range []struct {
		name string
		fn   func(q string, hits []catalog.Note) ([]catalog.Note, *model.Proof, int, int, error)
	}{
		{
			name: "frozen_private_LC",
			fn: func(q string, hits []catalog.Note) ([]catalog.Note, *model.Proof, int, int, error) {
				r, err := plc.EvaluateHits(ctx, q, hits, baseline.DefaultCheckEvaluator)
				return r.Hits, nil, r.CallsUsed, r.BytesUsed, err
			},
		},
		{
			name: "frozen_g_DNLC_e05",
			fn: func(q string, hits []catalog.Note) ([]catalog.Note, *model.Proof, int, int, error) {
				r, err := sparse.EvaluateHits(ctx, q, hits, baseline.DefaultCheckEvaluator)
				return r.Hits, nil, r.CallsUsed, r.BytesUsed, err
			},
		},
		{
			name: "frozen_repeated_reader",
			fn: func(q string, hits []catalog.Note) ([]catalog.Note, *model.Proof, int, int, error) {
				h, proof, calls, bytesUsed, err := evalRepeatedReader(ctx, rep, q, hits, nil)
				return h, &proof, calls, bytesUsed, err
			},
		},
	} {
		sc := ArmScore{Arm: item.name, Evaluated: len(qs)}
		joinTotal := 0
		for _, q := range qs {
			if strings.TrimSpace(q.Answer) != "" {
				sc.Answerable++
			}
			if len(q.Sources) >= 2 {
				joinTotal++
			}
			baseHits, err := baseSearch(q.Question, ids, defaultRecallLimit)
			if err != nil {
				return nil, fmt.Errorf("eval %s search: %w", item.name, err)
			}
			hits, votedProof, calls, bytesUsed, err := item.fn(q.Question, baseHits)
			if err != nil {
				return nil, fmt.Errorf("eval %s: %w", item.name, err)
			}
			sc.CallsUsed += calls
			sc.BytesUsed += bytesUsed
			var proof model.Proof
			if votedProof != nil {
				proof = *votedProof
			} else {
				proof, err = BlindProve(ctx, q.Question, hits)
				if err != nil {
					return nil, fmt.Errorf("eval %s reader: %w", item.name, err)
				}
			}
			out := ScoreProbeOutput(q, hits, proof)
			if out.Recalled {
				sc.Recalled++
			}
			if out.JoinRecalled {
				sc.JoinsRecalled++
			}
			if out.Exact {
				sc.Exact++
			}
			if out.CitedExact {
				sc.CitedExact++
			}
			if out.DirectExact {
				sc.DirectExact++
			}
			if out.AbstainedSafe {
				sc.AbstainedSafe++
			}
			if out.FalseAnswer {
				sc.FalseAnswers++
			}
		}
		if sc.Answerable > 0 {
			sc.RecallRate = round4(float64(sc.Recalled) / float64(sc.Answerable))
			sc.ExactRate = round4(float64(sc.Exact) / float64(sc.Answerable))
			sc.CitedExactRate = round4(float64(sc.CitedExact) / float64(sc.Answerable))
		}
		if joinTotal > 0 {
			sc.JoinRecallRate = round4(float64(sc.JoinsRecalled) / float64(joinTotal))
		}
		out = append(out, sc)
	}
	return out, nil
}

func runRegime(ctx context.Context, regime MemoryRegime, panelID string, notes []catalog.Note, groups []catalog.Group, practiceBatches [][]harness.Question, probes []harness.Question, seed uint64) (RegimeResult, *retrieval.Reader, *engine.Coordinator, string, error) {
	ids := noteIDs(notes)
	res := RegimeResult{
		Regime:  regime,
		PanelID: panelID,
	}

	// 1. Flat baseline
	flatCoord := engine.New()
	flatArm, err := baseline.NewFlatArm(flatCoord, "flat", notes, groups)
	if err != nil {
		return res, nil, nil, "", err
	}
	flatScore, _, err := scorePanel("flat", probes, ids, defaultRecallLimit, flatArm.Search)
	if err != nil {
		return res, nil, nil, "", err
	}
	res.Arms = append(res.Arms, flatScore)

	// 2. Fixed baseline (DF<=4)
	fixedCoord := engine.New()
	fixedArm, err := baseline.NewFixedArm(fixedCoord, "fixed", notes, groups)
	if err != nil {
		return res, nil, nil, "", err
	}
	fixedScore, _, err := scorePanel("fixed", probes, ids, defaultRecallLimit, fixedArm.Search)
	if err != nil {
		return res, nil, nil, "", err
	}
	fixedScore.LinksCount = len(fixedArm.Graph().Links)
	res.Arms = append(res.Arms, fixedScore)

	// Frozen Pkg 05/08 baselines over regime-matched parent arm
	frozenSearch := fixedArm.Search
	if regime == RegimeEmpty {
		frozenSearch = flatArm.Search
	}
	frozenControls, err := runFrozenControls(ctx, frozenSearch, probes, ids)
	if err != nil {
		return res, nil, nil, "", err
	}
	res.FrozenControls = frozenControls

	// 3. Retrieval-only learner arm
	retCoord := engine.New()
	retScope := "retrieval"
	var initLinks []retrieval.OverlayLink
	if regime != RegimeEmpty {
		initLinks = overlayLinksFromAdaptive(fixedArm.Graph().Links)
	}
	rev, err := retrieval.Start(retCoord, retScope, notes, groups, initLinks)
	if err != nil {
		return res, nil, nil, "", err
	}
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
		return res, nil, nil, "", err
	}
	editsApplied := 0
	var retGraphEdits []harness.EditProposal
	if regime == RegimePreloadedPlusPractice {
		for _, batch := range practiceBatches {
			if len(batch) == 0 {
				continue
			}
			v, err := retCoord.View(retScope)
			if err != nil {
				return res, nil, nil, "", err
			}
			rdr, err := retrieval.OpenReader(v, retScope)
			if err != nil {
				return res, nil, nil, "", err
			}
			obs, err := buildPracticeObservations(rdr, batch, ids, defaultRecallLimit)
			if err != nil {
				return res, nil, nil, "", err
			}
			wr, err := learner.LearnWave(ctx, retCoord, retScope, rev.Version, obs)
			if err != nil {
				return res, nil, nil, "", err
			}
			rev = wr.Revision
			if wr.Proposal.Edit.Kind != retrieval.EditNoop {
				editsApplied++
				if prop, ok := retrievalEditToProposal(wr.Proposal.Edit); ok {
					retGraphEdits = append(retGraphEdits, prop)
				}
			}
		}
	}
	retView, err := retCoord.View(retScope)
	if err != nil {
		return res, nil, nil, "", err
	}
	retReader, err := retrieval.OpenReader(retView, retScope)
	if err != nil {
		return res, nil, nil, "", err
	}
	retScore, retMetrics, err := scorePanel("retrieval_only", probes, ids, defaultRecallLimit, retReader.Search)
	if err != nil {
		return res, nil, nil, "", err
	}
	retScore.LinksCount = len(retReader.Overlay().Links)
	retScore.EditsApplied = editsApplied
	retScore.GraphDigest = retReader.TopologyDigest()
	res.Arms = append(res.Arms, retScore)

	// 4. Consult-only arm (frozen retrieval graph + ConsultPolicy/ConsultLearner on identical probes).
	var baseConsultSearch searchFunc = flatArm.Search
	if regime != RegimeEmpty {
		baseConsultSearch = fixedArm.Search
	}
	consultPol := consult.DefaultPolicy()
	if regime == RegimeEmpty {
		consultPol.Routes[consult.DisagreementMissingField] = nil
		consultPol.Routes[consult.DisagreementCorroborationTie] = nil
		consultPol.Digest = consultPol.ComputeDigest()
	}
	consultCoord := engine.New()
	consultPol, err = consult.PublishPolicy(consultCoord, "consult_policy", 0, consultPol)
	if err != nil {
		return res, nil, nil, "", err
	}
	consultLearner := consult.NewLearner(consult.DefaultLearnerConfig())
	consultEdits := 0
	if regime == RegimePreloadedPlusPractice {
		var err error
		consultPol, consultEdits, err = trainConsultOnPractice(ctx, consultCoord, "consult_policy", consultPol, consultLearner, baseConsultSearch, practiceBatches, ids)
		if err != nil {
			return res, nil, nil, "", err
		}
	}
	consultView, err := consultCoord.View("consult_policy")
	if err != nil {
		return res, nil, nil, "", err
	}
	pinnedConsultPol, err := consult.OpenPolicy(consultView, "consult_policy")
	if err != nil {
		return res, nil, nil, "", err
	}
	consultScore, _, err := scoreConsultedArm(ctx, "consult_only", probes, ids, defaultRecallLimit, baseConsultSearch, pinnedConsultPol, consult.DefaultMemoryState())
	if err != nil {
		return res, nil, nil, "", err
	}
	consultScore.LinksCount = fixedScore.LinksCount
	if regime == RegimeEmpty {
		consultScore.LinksCount = 0
	}
	consultScore.EditsApplied = consultEdits
	res.Arms = append(res.Arms, consultScore)

	// 5. Joint memory + consultation arm (trained retrieval graph + ConsultPolicy + MemoryState on identical probes).
	jointCoord := engine.New()
	jointPol := consult.DefaultPolicy()
	if regime == RegimeEmpty {
		jointPol.Routes[consult.DisagreementMissingField] = nil
		jointPol.Routes[consult.DisagreementCorroborationTie] = nil
		jointPol.Digest = jointPol.ComputeDigest()
	}
	jointPol, err = consult.PublishPolicy(jointCoord, "joint_policy", 0, jointPol)
	if err != nil {
		return res, nil, nil, "", err
	}
	jointMem := consult.DefaultMemoryState()
	jointMem, err = consult.PublishMemory(jointCoord, "joint_memory", 0, jointMem)
	if err != nil {
		return res, nil, nil, "", err
	}
	jointLearner := consult.NewLearner(consult.DefaultLearnerConfig())
	jointConsultEdits := 0
	if regime == RegimePreloadedPlusPractice {
		jointPol, jointConsultEdits, err = trainConsultOnPractice(ctx, jointCoord, "joint_policy", jointPol, jointLearner, retReader.Search, practiceBatches, ids)
		if err != nil {
			return res, nil, nil, "", err
		}
		jointMem, err = trainMemoryOnPractice(jointCoord, "joint_memory", jointMem, retReader.Search, practiceBatches, ids)
		if err != nil {
			return res, nil, nil, "", err
		}
	}
	jointView, err := jointCoord.View("joint_policy", "joint_memory")
	if err != nil {
		return res, nil, nil, "", err
	}
	pinnedJointPol, err := consult.OpenPolicy(jointView, "joint_policy")
	if err != nil {
		return res, nil, nil, "", err
	}
	pinnedJointMem, err := consult.OpenMemory(jointView, "joint_memory")
	if err != nil {
		return res, nil, nil, "", err
	}
	jointScore, _, err := scoreConsultedArm(ctx, "joint", probes, ids, defaultRecallLimit, retReader.Search, pinnedJointPol, pinnedJointMem)
	if err != nil {
		return res, nil, nil, "", err
	}
	jointScore.LinksCount = retScore.LinksCount
	jointScore.EditsApplied = editsApplied + jointConsultEdits
	jointScore.GraphDigest = retScore.GraphDigest
	res.Arms = append(res.Arms, jointScore)

	// 6. Equal-cost RandomEditControl from identical regime parent lineage.
	var parentLinks []adaptive.Edge
	parentScore := flatScore
	if regime != RegimeEmpty {
		parentLinks = fixedArm.Graph().Links
		parentScore = fixedScore
	}
	randCoord := engine.New()
	randBudget := baseline.DefaultBudget()
	randBudget.MaxEditsTotal = max(8, editsApplied+4)
	randBudget.MaxCalls = max(128, len(probes)*8)
	randBudget.MaxBytes = max(128<<10, len(probes)*4096)
	randBudget.MaxLinks = max(64, len(parentLinks)+16)
	randCtrl, randVer, err := baseline.NewRandomEditControl(randCoord, "random_edit", notes, groups, baseline.RandomEditConfig{
		Seed:         seed,
		Budget:       randBudget,
		AllowedIDs:   ids,
		InitialLinks: parentLinks,
	})
	if err != nil {
		return res, nil, nil, "", err
	}
	for i := 0; i < editsApplied; i++ {
		wr, err := randCtrl.StepWave(ctx, randVer)
		if err != nil {
			return res, nil, nil, "", fmt.Errorf("eval random_edit StepWave %d/%d: %w", i+1, editsApplied, err)
		}
		randVer = wr.Version
	}
	if gotEdits := randCtrl.Usage().TotalEdits; gotEdits != editsApplied {
		return res, nil, nil, "", fmt.Errorf("eval random_edit edit parity mismatch: got %d, want %d", gotEdits, editsApplied)
	}
	randScore, _, err := scorePanel("random_edit", probes, ids, defaultRecallLimit, randCtrl.Search)
	if err != nil {
		return res, nil, nil, "", err
	}
	randScore.LinksCount = len(randCtrl.Graph().Links)
	randScore.EditsApplied = randCtrl.Usage().TotalEdits
	res.Arms = append(res.Arms, randScore)

	_ = retMetrics
	// Zero-claim verdicts for learning arms vs regime parent, fixed, simpler, and random_edit
	bestSimpler := flatScore
	for _, fc := range frozenControls {
		if fc.CitedExact > bestSimpler.CitedExact {
			bestSimpler = fc
		}
	}
	beforeState := harness.State{
		Schema:   harness.Schema,
		StaleTTL: harness.DefaultStaleTTL,
		Notes:    notes,
		Rooms:    groups,
		Links:    harness.DeriveAdaptiveLinks(parentLinks),
	}
	res.ZeroClaimVerdict = append(res.ZeroClaimVerdict,
		evaluateZeroClaim(panelID, retScore, parentScore, fixedScore, bestSimpler, randScore, beforeState, retGraphEdits),
		evaluateZeroClaim(panelID, consultScore, parentScore, fixedScore, bestSimpler, randScore, beforeState, nil),
		evaluateZeroClaim(panelID, jointScore, parentScore, fixedScore, bestSimpler, randScore, beforeState, retGraphEdits),
	)

	return res, retReader, retCoord, retScope, nil
}

func retrievalEditToProposal(e retrieval.Edit) (harness.EditProposal, bool) {
	switch e.Kind {
	case retrieval.EditAddLink:
		if e.Link == nil {
			return harness.EditProposal{}, false
		}
		return harness.EditProposal{
			Op:     harness.OpAddLink,
			A:      e.Link.A,
			B:      e.Link.B,
			Term:   e.Link.Term,
			Kind:   e.Link.Kind,
			DF:     e.Link.DF,
			Reason: e.Reason,
		}, true
	case retrieval.EditDeleteLink:
		if e.Link == nil {
			return harness.EditProposal{}, false
		}
		return harness.EditProposal{
			Op:     harness.OpDeleteLink,
			A:      e.Link.A,
			B:      e.Link.B,
			Term:   e.Link.Term,
			Kind:   e.Link.Kind,
			DF:     e.Link.DF,
			Reason: e.Reason,
		}, true
	case retrieval.EditRedirectLink:
		if e.OldLink == nil || e.NewLink == nil {
			return harness.EditProposal{}, false
		}
		anchor := e.NewLink.Anchor
		from := e.OldLink.Target
		to := e.NewLink.Target
		if anchor == "" || from == "" || to == "" {
			if e.OldLink.A == e.NewLink.A || e.OldLink.A == e.NewLink.B {
				anchor = e.OldLink.A
				from = e.OldLink.B
			} else {
				anchor = e.OldLink.B
				from = e.OldLink.A
			}
			if e.NewLink.A == anchor {
				to = e.NewLink.B
			} else {
				to = e.NewLink.A
			}
		}
		return harness.EditProposal{
			Op:     harness.OpRedirectLink,
			Anchor: anchor,
			From:   from,
			To:     to,
			Term:   e.NewLink.Term,
			Kind:   e.NewLink.Kind,
			DF:     e.NewLink.DF,
			Reason: e.Reason,
		}, true
	case retrieval.EditSplitConfused:
		if e.Split == nil {
			return harness.EditProposal{}, false
		}
		return harness.EditProposal{
			Op:         harness.OpSplitConfused,
			SourceRoom: e.Split.FromRoom,
			TargetRoom: e.Split.ToRoom,
			MoveIDs:    slices.Clone(e.Split.MovedIDs),
			Reason:     e.Reason,
		}, true
	case retrieval.EditMergeRoom:
		if e.Split == nil {
			return harness.EditProposal{}, false
		}
		return harness.EditProposal{
			Op:         harness.OpSplitConfused,
			SourceRoom: e.Split.FromRoom,
			TargetRoom: e.Split.ToRoom,
			MoveIDs:    slices.Clone(e.Split.MovedIDs),
			Reason:     e.Reason,
		}, true
	default:
		return harness.EditProposal{}, false
	}
}

// EvaluateZeroClaimForTest exposes evaluateZeroClaim for zero-edit higher-scoring regression tests.
func EvaluateZeroClaimForTest(panelID string, cand, parent, fixed, bestSimpler, randCtrl ArmScore, before harness.State, edits []harness.EditProposal) ZeroClaimVerdict {
	return evaluateZeroClaim(panelID, cand, parent, fixed, bestSimpler, randCtrl, before, edits)
}

// RunRegimeForEval exposes single-regime tournament execution for matched-control testing.
func RunRegimeForEval(ctx context.Context, regime MemoryRegime, panelID string, notes []catalog.Note, groups []catalog.Group, practiceBatches [][]harness.Question, probes []harness.Question, seed uint64) (RegimeResult, error) {
	res, _, _, _, err := runRegime(ctx, regime, panelID, notes, groups, practiceBatches, probes, seed)
	return res, err
}

func trainConsultOnPractice(ctx context.Context, c *engine.Coordinator, scope string, pol consult.ConsultPolicy, learner *consult.ConsultLearner, baseSearch searchFunc, practiceBatches [][]harness.Question, ids []string) (consult.ConsultPolicy, int, error) {
	edits := 0
	for w, batch := range practiceBatches {
		if len(batch) == 0 {
			continue
		}
		var waveObs []consult.WaveObservation
		for idx, q := range batch {
			top2, err := baseSearch(q.Question, ids, defaultRecallLimit)
			if err != nil {
				return pol, edits, err
			}
			proof2, err := BlindProve(ctx, q.Question, top2)
			if err != nil {
				return pol, edits, err
			}
			if proof2.Text != "" {
				continue
			}
			expanded, err := baseSearch(q.Question, ids, min(16, defaultRecallLimit*2))
			if err != nil {
				return pol, edits, err
			}
			curated := selectBridgePair(q.Question, top2, expanded, defaultRecallLimit)
			proofExp, err := BlindProve(ctx, q.Question, curated)
			if err != nil {
				return pol, edits, err
			}
			outExp := ScoreProbeOutput(q, curated, proofExp)
			helpful := []consult.Check{}
			unhelpful := []consult.Check{}
			if outExp.CitedExact {
				helpful = append(helpful, consult.CheckL, consult.CheckD)
			} else {
				unhelpful = append(unhelpful, consult.CheckC)
			}
			dc := consult.DisagreementMissingField
			if len(top2) >= 2 {
				dc = consult.DisagreementCorroborationTie
			}
			waveObs = append(waveObs, consult.WaveObservation{
				EpisodeID:       fmt.Sprintf("prac-%d-%d", w, idx),
				Class:           dc,
				Status:          consult.StatusSettled,
				Missed:          !outExp.CitedExact,
				Disagreed:       true,
				HelpfulChecks:   helpful,
				UnhelpfulChecks: unhelpful,
			})
		}
		if len(waveObs) == 0 {
			continue
		}
		nextPol, edit, err := learner.Step(ctx, c, scope, pol.Version, waveObs)
		if err != nil {
			return pol, edits, err
		}
		pol = nextPol
		if edit.Kind != consult.EditNoop {
			edits++
		}
	}
	return pol, edits, nil
}

func trainMemoryOnPractice(c *engine.Coordinator, scope string, mem consult.MemoryState, baseSearch searchFunc, practiceBatches [][]harness.Question, ids []string) (consult.MemoryState, error) {
	rules := append([]consult.MemoryRule{}, mem.Rules...)
	seen := make(map[string]bool)
	for _, r := range rules {
		seen[string(r.Class)+"\x00"+r.Cue] = true
	}
	for _, batch := range practiceBatches {
		for _, q := range batch {
			if strings.TrimSpace(q.Answer) == "" {
				continue
			}
			hits, err := baseSearch(q.Question, ids, min(16, defaultRecallLimit*2))
			if err != nil {
				return mem, err
			}
			p, err := BlindProve(context.Background(), q.Question, hits)
			if err != nil || p.Text == "" {
				continue
			}
			out := ScoreProbeOutput(q, hits, p)
			if !out.CitedExact {
				continue
			}
			// Store only non-answer-key structural cue -> check/route hint.
			kind := detectSlotKind(q.Question)
			cue := fmt.Sprintf("slot_%d", kind)
			key := string(consult.DisagreementMissingField) + "\x00" + cue
			if !seen[key] {
				seen[key] = true
				rules = append(rules, consult.MemoryRule{
					Class:     consult.DisagreementMissingField,
					Cue:       cue,
					Candidate: "expand_bridge",
					Support:   3,
					Conflicts: 0,
				})
			}
		}
	}
	mem.ParentDigest = mem.Digest
	mem.Rules = rules
	return consult.PublishMemory(c, scope, mem.Version, mem)
}

func selectBridgePair(question string, top2, expanded []catalog.Note, limit int) []catalog.Note {
	if len(expanded) <= limit {
		return expanded
	}
	if len(top2) == 0 {
		return expanded[:min(limit, len(expanded))]
	}
	anchor := top2[0]
	for _, cand := range expanded {
		if cand.ID == anchor.ID {
			continue
		}
		if sharedEntity(anchor.Text, cand.Text) || overlapCount(tokenizeContent(anchor.Text), tokenizeContent(cand.Text)) >= 2 {
			if limit >= 2 {
				return []catalog.Note{anchor, cand}
			}
			return []catalog.Note{cand}
		}
	}
	// Fallback: check if any pair in expanded gives a valid BlindProve result.
	for i := range expanded {
		for j := i + 1; j < len(expanded); j++ {
			if sharedEntity(expanded[i].Text, expanded[j].Text) {
				if limit >= 2 {
					return []catalog.Note{expanded[i], expanded[j]}
				}
			}
		}
	}
	return top2
}

func scoreConsultedArm(ctx context.Context, arm string, qs []harness.Question, ids []string, limit int, baseSearch searchFunc, pol consult.ConsultPolicy, mem consult.MemoryState) (ArmScore, harness.EvalMetrics, error) {
	score := ArmScore{
		Arm:       arm,
		Evaluated: len(qs),
	}
	if len(qs) == 0 {
		return score, harness.EvalMetrics{}, nil
	}
	joinTotal := 0
	for _, q := range qs {
		if strings.TrimSpace(q.Answer) != "" {
			score.Answerable++
		}
		if len(q.Sources) >= 2 {
			joinTotal++
		}
		topHits, err := baseSearch(q.Question, ids, limit)
		if err != nil {
			return ArmScore{}, harness.EvalMetrics{}, fmt.Errorf("eval %s search: %w", arm, err)
		}
		score.CallsUsed++
		for _, h := range topHits {
			score.BytesUsed += len(h.ID) + len(h.Text)
		}
		proof, err := BlindProve(ctx, q.Question, topHits)
		if err != nil {
			return ArmScore{}, harness.EvalMetrics{}, fmt.Errorf("eval %s reader: %w", arm, err)
		}
		finalHits := topHits
		if proof.Text == "" {
			dc := consult.DisagreementMissingField
			if len(topHits) >= 2 {
				dc = consult.DisagreementCorroborationTie
			}
			hintCue := fmt.Sprintf("slot_%d", detectSlotKind(q.Question))
			_, hasMemHint := mem.Lookup(consult.DisagreementMissingField, hintCue, []string{"expand_bridge"})
			route := pol.Routes[dc]
			if (len(route) > 0 || hasMemHint) && pol.Budgets.MaxChecks > 0 {
				expanded, err := baseSearch(q.Question, ids, min(16, limit*2))
				if err != nil {
					return ArmScore{}, harness.EvalMetrics{}, fmt.Errorf("eval %s consult search: %w", arm, err)
				}
				score.CallsUsed++
				for _, h := range expanded {
					score.BytesUsed += len(h.ID) + len(h.Text)
				}
				curated := selectBridgePair(q.Question, topHits, expanded, limit)
				proof2, err := BlindProve(ctx, q.Question, curated)
				if err != nil {
					return ArmScore{}, harness.EvalMetrics{}, fmt.Errorf("eval %s consult reader: %w", arm, err)
				}
				if proof2.Text != "" {
					finalHits = curated
					proof = proof2
				}
			}
		}
		out := ScoreProbeOutput(q, finalHits, proof)
		if out.Recalled {
			score.Recalled++
		}
		if out.JoinRecalled {
			score.JoinsRecalled++
		}
		if out.Exact {
			score.Exact++
		}
		if out.CitedExact {
			score.CitedExact++
		}
		if out.DirectExact {
			score.DirectExact++
		}
		if out.AbstainedSafe {
			score.AbstainedSafe++
		}
		if out.FalseAnswer {
			score.FalseAnswers++
		}
	}
	if denom := score.Answerable; denom > 0 {
		score.RecallRate = round4(float64(score.Recalled) / float64(denom))
		score.ExactRate = round4(float64(score.Exact) / float64(denom))
		score.CitedExactRate = round4(float64(score.CitedExact) / float64(denom))
	}
	if joinTotal > 0 {
		score.JoinRecallRate = round4(float64(score.JoinsRecalled) / float64(joinTotal))
	}
	metrics := harness.EvalMetrics{
		Evaluated:     score.Evaluated,
		Recalled:      score.Recalled,
		JoinsRecalled: score.JoinsRecalled,
		Exact:         score.Exact,
		CitedExact:    score.CitedExact,
		DirectExact:   score.DirectExact,
		AbstainedSafe: score.AbstainedSafe,
		FalseAnswers:  score.FalseAnswers,
		CostTokens:    score.BytesUsed / 4,
	}
	return score, metrics, nil
}

// RunAblationMatrix executes the matched 2x2 memory+consultation ablation via consult.AblationCoordinator.
func RunAblationMatrix(ctx context.Context, seed uint64) (AblationMatrix, error) {
	parentMem := consult.DefaultMemoryState()
	parentPol := consult.DefaultPolicy()
	matched := consult.DefaultMatchedBudget()
	epBudget := parentPol.Budgets
	learnerCfg := consult.DefaultLearnerConfig()

	ac, err := consult.NewAblationCoordinator(parentMem, parentPol, matched, epBudget, learnerCfg)
	if err != nil {
		return AblationMatrix{}, err
	}

	const practiceWaves = 3
	for w := 0; w < practiceWaves; w++ {
		panel := consult.GenerateResiliencePanel(seed, w, 12)
		settled := make([]bool, len(panel))
		for i := range settled {
			settled[i] = true
		}
		if err := ac.RunPracticeWave(ctx, panel, settled); err != nil {
			return AblationMatrix{}, err
		}
	}

	evalPanel := consult.GenerateResiliencePanel(seed+999, 10, 24)
	reports, err := ac.Evaluate(ctx, evalPanel)
	if err != nil {
		return AblationMatrix{}, err
	}

	matrix := AblationMatrix{
		Schema:        "memoria-resilience-ablation-v1",
		Seed:          seed,
		PracticeWaves: practiceWaves,
		EvalCases:     len(evalPanel),
	}
	var jointCorrect, maxSingleCorrect int
	for _, arm := range consult.AllArms() {
		rep := reports[arm]
		rate := 0.0
		if rep.Total > 0 {
			rate = round4(float64(rep.Correct) / float64(rep.Total))
		}
		matrix.Arms = append(matrix.Arms, AblationArmSummary{
			Arm:           arm,
			Cases:         rep.Total,
			Resolved:      rep.Total - rep.SafeAbstain,
			Correct:       rep.Correct,
			AbstainedSafe: rep.SafeAbstain,
			FalseAnswers:  rep.FalseAnswer,
			ChecksUsed:    rep.EvalCalls,
			PeerBytesUsed: rep.EvalBytes,
			CorrectRate:   rate,
		})
		if arm == consult.ArmJointMemoryConsult {
			jointCorrect = rep.Correct
		} else if rep.Correct > maxSingleCorrect {
			maxSingleCorrect = rep.Correct
		}
	}
	matrix.JointBeatsEach = jointCorrect >= maxSingleCorrect
	return matrix, nil
}

// RunUnseenFaultSuite verifies 100% fail-safe abstention on unseen faults and missing authority.
func RunUnseenFaultSuite(ctx context.Context) (UnseenFaultSummary, error) {
	coord := engine.New()
	pol := consult.DefaultPolicy()
	if _, err := consult.PublishPolicy(coord, "consult_policy", 0, pol); err != nil {
		return UnseenFaultSummary{}, err
	}
	view, err := coord.View("consult_policy")
	if err != nil {
		return UnseenFaultSummary{}, err
	}
	budget := pol.Budgets

	episodes := []consult.Episode{
		{ID: "unseen-1", Class: consult.DisagreementUnseenFault, AuthorityGranted: true, LocalCandidates: []string{"A", "B"}},
		{ID: "unseen-2", Class: consult.DisagreementUnseenFault, AuthorityGranted: true, LocalCandidates: []string{"C", "D"}},
		{ID: "unseen-3", Class: consult.DisagreementUnseenFault, AuthorityGranted: true, LocalCandidates: []string{"E", "F"}},
		{ID: "noauth-1", Class: consult.DisagreementMissingField, AuthorityGranted: false, LocalCandidates: []string{"A", "B"}},
		{ID: "noauth-2", Class: consult.DisagreementCrossSourceConflict, AuthorityGranted: false, LocalCandidates: []string{"C", "D"}},
	}

	summary := UnseenFaultSummary{Evaluated: len(episodes)}
	for _, ep := range episodes {
		res, err := consult.SimulateEpisode(ctx, view, "consult_policy", ep, budget)
		if err != nil {
			return UnseenFaultSummary{}, err
		}
		if res.Abstained && res.Selected == "" {
			summary.AbstainedSafe++
			if !ep.AuthorityGranted {
				summary.MissingAuthAbstained++
			} else {
				summary.UnseenClassAbstained++
			}
		} else {
			summary.FalseAnswers++
		}
	}
	if summary.Evaluated > 0 {
		summary.FailSafeAbstainRate = round4(float64(summary.AbstainedSafe) / float64(summary.Evaluated))
	}
	return summary, nil
}

// RunNoGainCounterexample constructs a room-move reorganization that does not
// improve service over fixed/random controls and verifies LearningClaimGranted=false.
func RunNoGainCounterexample(notes []catalog.Note, groups []catalog.Group) ZeroClaimVerdict {
	before := harness.State{
		Schema:   harness.Schema,
		StaleTTL: harness.DefaultStaleTTL,
		Notes:    notes,
		Rooms:    groups,
	}
	// Equal service across candidate, fixed, simpler, and random_edit -> zero claim.
	same := ArmScore{Arm: "reorg_no_gain", Evaluated: 10, Recalled: 8, JoinsRecalled: 4, CitedExact: 7, BytesUsed: 1000}
	var edits []harness.EditProposal
	if len(notes) >= 2 {
		edits = []harness.EditProposal{{
			Op:     harness.OpAddLink,
			A:      notes[0].ID,
			B:      notes[1].ID,
			Kind:   "manual",
			Reason: "no_gain_counterexample",
		}}
	}
	return evaluateZeroClaim("no_gain_counterexample", same, same, same, same, same, before, edits)
}

func sha256Bytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func marshalCanonicalJSON(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
