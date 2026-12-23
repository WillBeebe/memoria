package harness

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
)

// DiagnosisKind classifies a settled practice or probe outcome.
type DiagnosisKind string

const (
	DiagUnobserved      DiagnosisKind = "unobserved"
	DiagWrongField      DiagnosisKind = "wrong_field"
	DiagMissedRetrieval DiagnosisKind = "missed_retrieval"
	DiagFailedJoin      DiagnosisKind = "failed_join"
	DiagLateAnswer      DiagnosisKind = "late_answer"

	DiagOK            DiagnosisKind = "ok"
	DiagAbstainedSafe DiagnosisKind = "abstained_safe"
	DiagFalseAnswer   DiagnosisKind = "false_answer"
)

// PracticeOutcome represents an independently settled outcome from a practice
// or probe wave, combining trusted ground truth with reader retrieval/output.
type PracticeOutcome struct {
	QuestionID       string   `json:"question_id,omitempty"`
	Question         string   `json:"question,omitempty"`
	ExpectedAnswer   string   `json:"expected_answer,omitempty"`
	RequiredSources  []string `json:"required_sources,omitempty"`
	RetrievedIDs     []string `json:"retrieved_ids,omitempty"`
	CitedIDs         []string `json:"cited_ids,omitempty"`
	RawAnswer        string   `json:"raw_answer,omitempty"`
	ReleasedAnswer   string   `json:"released_answer,omitempty"`
	Observed         bool     `json:"observed"`
	SettledTick      int      `json:"settled_tick,omitempty"`
	DeadlineTick     int      `json:"deadline_tick,omitempty"`
	Late             bool     `json:"late,omitempty"`
	Failed           bool     `json:"failed,omitempty"`
	RequireCitations bool     `json:"require_citations,omitempty"`
}

// Diagnosis records the classified mode without retaining raw answer keys or transcripts.
type Diagnosis struct {
	QuestionID        string        `json:"question_id,omitempty"`
	QuestionHash      string        `json:"question_hash"`
	Kind              DiagnosisKind `json:"kind"`
	RequiredCount     int           `json:"required_count"`
	MatchedSources    int           `json:"matched_sources"`
	RequiredSources   []string      `json:"required_sources,omitempty"`
	RetrievedIDs      []string      `json:"retrieved_ids,omitempty"`
	MissingSources    []string      `json:"missing_sources,omitempty"`
	Sampled           bool          `json:"sampled"`
	Late              bool          `json:"late,omitempty"`
	FalseAnswerOnMiss bool          `json:"false_answer_on_miss,omitempty"`
}

// WaveReport summarizes classification counts and sampled items for one wave.
type WaveReport struct {
	Total            int                   `json:"total"`
	Counts           map[DiagnosisKind]int `json:"counts"`
	Misses           []Diagnosis           `json:"misses"`
	SampledSuccesses []Diagnosis           `json:"sampled_successes"`
	All              []Diagnosis           `json:"all"`
}

// Classifier diagnoses settled practice outcomes and deterministically samples
// successes (`ok` and `abstained_safe`) using a local math/rand/v2 PCG stream.
type Classifier struct {
	mu         sync.Mutex
	sampleRate float64
	rng        *rand.Rand
}

// NewClassifier creates a deterministic Classifier with a local PCG PRNG.
// sampleRate in [0, 1] controls the fraction of successes included in SampledSuccesses.
func NewClassifier(sampleRate float64, seed1, seed2 uint64) *Classifier {
	if math.IsNaN(sampleRate) || sampleRate < 0 {
		sampleRate = 0
	} else if sampleRate > 1 {
		sampleRate = 1
	}
	return &Classifier{
		sampleRate: sampleRate,
		rng:        rand.New(rand.NewPCG(seed1, seed2)),
	}
}

func normalizeAnswerText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func exactNormalized(a, b string) bool {
	return normalizeAnswerText(a) == normalizeAnswerText(b)
}

func sameIDSet(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := make(map[string]bool, len(got))
	for _, id := range got {
		if id == "" || seen[id] {
			return false
		}
		seen[id] = true
	}
	for _, id := range want {
		if !seen[id] {
			return false
		}
	}
	return true
}

func isLateOutcome(o PracticeOutcome) bool {
	return o.Late || (o.DeadlineTick > 0 && o.SettledTick > o.DeadlineTick)
}

// ClassifyOne classifies a single settled PracticeOutcome without mutating PRNG state.
func ClassifyOne(o PracticeOutcome) Diagnosis {
	qNorm := normalizeAnswerText(o.Question)
	d := Diagnosis{
		QuestionID:      o.QuestionID,
		QuestionHash:    sha256Hex([]byte(qNorm))[:16],
		RequiredCount:   len(o.RequiredSources),
		RequiredSources: slices.Clone(o.RequiredSources),
		RetrievedIDs:    slices.Clone(o.RetrievedIDs),
		Late:            isLateOutcome(o),
	}

	if !o.Observed {
		d.Kind = DiagUnobserved
		d.MissingSources = slices.Clone(o.RequiredSources)
		return d
	}

	releasedAnswer := o.ReleasedAnswer
	citedIDs := o.CitedIDs
	if o.Failed {
		releasedAnswer = ""
		citedIDs = nil
	}
	hasAnswer := strings.TrimSpace(releasedAnswer) != ""
	hasCitations := len(citedIDs) > 0

	// Unsupported / unanswerable probe.
	if len(o.RequiredSources) == 0 && strings.TrimSpace(o.ExpectedAnswer) == "" {
		if hasAnswer || hasCitations {
			d.Kind = DiagFalseAnswer
			return d
		}
		if d.Late {
			d.Kind = DiagLateAnswer
			return d
		}
		d.Kind = DiagAbstainedSafe
		return d
	}

	for _, req := range o.RequiredSources {
		if slices.Contains(o.RetrievedIDs, req) {
			d.MatchedSources++
		} else {
			d.MissingSources = append(d.MissingSources, req)
		}
	}

	if d.Late {
		d.Kind = DiagLateAnswer
		d.FalseAnswerOnMiss = hasAnswer && strings.TrimSpace(o.ExpectedAnswer) != "" && !exactNormalized(releasedAnswer, o.ExpectedAnswer)
		return d
	}

	if d.MatchedSources == 0 && len(o.RequiredSources) > 0 {
		d.Kind = DiagMissedRetrieval
		d.FalseAnswerOnMiss = hasAnswer
		return d
	}
	if len(o.RequiredSources) >= 2 && len(d.MissingSources) > 0 {
		d.Kind = DiagFailedJoin
		d.FalseAnswerOnMiss = hasAnswer
		return d
	}

	// All required sources were retrieved.
	if strings.TrimSpace(o.ExpectedAnswer) == "" {
		// Retrieval-only evaluation mode (e.g., adaptive.Review without answer text).
		if o.Failed || ((o.RequireCitations || hasCitations) && !sameIDSet(citedIDs, o.RequiredSources)) {
			d.Kind = DiagWrongField
			return d
		}
		d.Kind = DiagOK
		return d
	}

	if o.Failed || !exactNormalized(releasedAnswer, o.ExpectedAnswer) {
		d.Kind = DiagWrongField
		d.FalseAnswerOnMiss = hasAnswer
		return d
	}
	if (o.RequireCitations || hasCitations) && !sameIDSet(citedIDs, o.RequiredSources) {
		d.Kind = DiagWrongField
		return d
	}
	d.Kind = DiagOK
	return d
}

// ClassifyWave classifies all outcomes in order, retaining 100% of misses and
// false answers while sampling successes (`ok`, `abstained_safe`) deterministically.
func (c *Classifier) ClassifyWave(outcomes []PracticeOutcome) WaveReport {
	report := WaveReport{
		Total:  len(outcomes),
		Counts: make(map[DiagnosisKind]int),
		All:    make([]Diagnosis, 0, len(outcomes)),
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	for _, o := range outcomes {
		d := ClassifyOne(o)
		report.Counts[d.Kind]++
		if d.Kind == DiagOK || d.Kind == DiagAbstainedSafe {
			if c.sampleRate >= 1 || (c.sampleRate > 0 && c.rng.Float64() < c.sampleRate) {
				d.Sampled = true
				report.SampledSuccesses = append(report.SampledSuccesses, d)
			}
		} else {
			d.Sampled = true
			report.Misses = append(report.Misses, d)
		}
		report.All = append(report.All, d)
	}
	return report
}

// SuggestEdits proposes deterministic, reversible candidate edits from
// classified wave misses while ignoring unobserved items.
func SuggestEdits(state State, misses []Diagnosis) []EditProposal {
	var edits []EditProposal
	seenKeys := make(map[string]bool)
	ttlProposed := false

	for _, m := range misses {
		switch m.Kind {
		case DiagUnobserved, DiagOK, DiagAbstainedSafe:
			continue

		case DiagFailedJoin:
			if len(m.RequiredSources) != 2 {
				continue
			}
			a, b := m.RequiredSources[0], m.RequiredSources[1]
			edgeKey := CanonicalEdgeKey(a, b)
			if seenKeys[edgeKey] || findLinkIndex(state, a, b) >= 0 {
				continue
			}
			// If an anchor already links to a distractor returned in this miss,
			// redirect that link toward the missing required note; else add_link.
			anchor, missing := a, b
			if len(m.MissingSources) == 1 {
				missing = m.MissingSources[0]
				if missing == a {
					anchor = b
				}
			}
			redirected := false
			for _, ret := range m.RetrievedIDs {
				if ret != anchor && ret != missing && findLinkIndex(state, anchor, ret) >= 0 {
					rKey := CanonicalRedirectEdgeKey(anchor, ret, missing)
					if !seenKeys[rKey] && !seenKeys[CanonicalEdgeKey(anchor, ret)] {
						seenKeys[edgeKey] = true
						seenKeys[rKey] = true
						seenKeys[CanonicalEdgeKey(anchor, ret)] = true
						edits = append(edits, EditProposal{
							Op:     OpRedirectLink,
							Anchor: anchor,
							From:   ret,
							To:     missing,
							Reason: "failed_join_redirect",
						})
						redirected = true
						break
					}
				}
			}
			if !redirected {
				seenKeys[edgeKey] = true
				edits = append(edits, EditProposal{
					Op:        OpAddLink,
					A:         a,
					B:         b,
					Kind:      "direct",
					DF:        2,
					Confirmed: true,
					Reason:    "failed_join_link",
				})
			}

		case DiagMissedRetrieval:
			if len(m.RequiredSources) == 2 {
				a, b := m.RequiredSources[0], m.RequiredSources[1]
				edgeKey := CanonicalEdgeKey(a, b)
				if !seenKeys[edgeKey] && findLinkIndex(state, a, b) < 0 {
					seenKeys[edgeKey] = true
					edits = append(edits, EditProposal{
						Op:        OpAddLink,
						A:         a,
						B:         b,
						Kind:      "direct",
						DF:        2,
						Confirmed: true,
						Reason:    "missed_retrieval_link",
					})
				}
			}

		case DiagLateAnswer:
			if !ttlProposed && state.StaleTTL < MaxStaleTTL {
				ttlProposed = true
				nextTTL := min(MaxStaleTTL, max(state.StaleTTL+1, state.StaleTTL*2))
				edits = append(edits, EditProposal{
					Op:       OpSetStaleTTL,
					StaleTTL: nextTTL,
					Reason:   "late_answer_ttl_increase",
				})
			}

		case DiagFalseAnswer:
			if len(m.RetrievedIDs) == 2 {
				a, b := m.RetrievedIDs[0], m.RetrievedIDs[1]
				edgeKey := CanonicalEdgeKey(a, b)
				if !seenKeys[edgeKey] && findLinkIndex(state, a, b) >= 0 {
					seenKeys[edgeKey] = true
					edits = append(edits, EditProposal{
						Op:     OpDeleteLink,
						A:      a,
						B:      b,
						Reason: "false_answer_prune_link",
					})
				}
			}
		}
	}
	return edits
}
