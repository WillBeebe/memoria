package consult

import (
	"context"
	"errors"
	"math"
	"slices"

	"github.com/WillBeebe/memoria/engine"
)

// CheckResponse describes the simulated reply from one specialist check {D,N,L,C}.
type CheckResponse struct {
	Available    bool   `json:"available"`
	OriginID     string `json:"origin_id"`
	Candidate    string `json:"candidate"`
	Resolves     bool   `json:"resolves"`
	Confidence   int    `json:"confidence"`
	Bytes        int    `json:"bytes"`
	LatencyTicks int    `json:"latency_ticks"`
}

// Episode describes one reader-visible disagreement case without ground-truth
// answer keys or hidden transcripts.
type Episode struct {
	ID               string                  `json:"id"`
	Class            DisagreementClass       `json:"class"`
	Cue              string                  `json:"cue,omitempty"`
	AuthorityGranted bool                    `json:"authority_granted"`
	LocalCandidates  []string                `json:"local_candidates"`
	LocalLeader      string                  `json:"local_leader,omitempty"`
	LocalConfident   bool                    `json:"local_confident"`
	Responses        map[Check]CheckResponse `json:"responses"`
}

// CheckTrace records the deterministic budget and deduplication decision for one
// check slot evaluated during an episode.
type CheckTrace struct {
	Check            Check  `json:"check"`
	Invoked          bool   `json:"invoked"`
	Accepted         bool   `json:"accepted"`
	EchoDeduplicated bool   `json:"echo_deduplicated,omitempty"`
	OriginID         string `json:"origin_id,omitempty"`
	Candidate        string `json:"candidate,omitempty"`
	Bytes            int    `json:"bytes"`
	Ticks            int    `json:"ticks"`
	SkippedReason    string `json:"skipped_reason,omitempty"`
}

// EpisodeResult captures the consultation outcome, strict budget accounting,
// echo deduplication counts, and fail-safe abstention metadata.
type EpisodeResult struct {
	EpisodeID          string            `json:"episode_id"`
	Class              DisagreementClass `json:"class"`
	Selected           string            `json:"selected,omitempty"`
	Abstained          bool              `json:"abstained"`
	AbstainReason      string            `json:"abstain_reason,omitempty"`
	PolicyVersion      uint64            `json:"policy_version"`
	PolicyDigest       string            `json:"policy_digest,omitempty"`
	ChecksUsed         int               `json:"checks_used"`
	PeerBytesUsed      int               `json:"peer_bytes_used"`
	TicksUsed          int               `json:"ticks_used"`
	UniqueOrigins      int               `json:"unique_origins"`
	EchoesDeduplicated int               `json:"echoes_deduplicated"`
	BudgetCapped       bool              `json:"budget_capped"`
	ByteBudgetExceeded bool              `json:"byte_budget_exceeded"`
	DeadlineExceeded   bool              `json:"deadline_exceeded"`
	Trace              []CheckTrace      `json:"trace,omitempty"`
}

// SimulateEpisode runs one deterministic consultation episode against a pinned
// engine.View grant and fixed hard BudgetConfig. Missing authority, denied/tampered
// policies, unseen faults, and unresolved ties always fail closed to abstention.
func SimulateEpisode(ctx context.Context, v engine.View, scope string, ep Episode, fixedBudget BudgetConfig) (EpisodeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return EpisodeResult{
			EpisodeID:     ep.ID,
			Class:         ep.Class,
			Abstained:     true,
			AbstainReason: "canceled",
		}, err
	}
	if err := fixedBudget.Validate(); err != nil {
		return EpisodeResult{
			EpisodeID:     ep.ID,
			Class:         ep.Class,
			Abstained:     true,
			AbstainReason: "invalid_budget",
		}, err
	}
	if !ep.AuthorityGranted {
		return EpisodeResult{
			EpisodeID:     ep.ID,
			Class:         ep.Class,
			Abstained:     true,
			AbstainReason: "missing_authority",
		}, nil
	}
	pol, err := OpenPolicy(v, scope)
	if err != nil {
		reason := "policy_unavailable"
		switch {
		case errors.Is(err, engine.ErrDenied), errors.Is(err, engine.ErrMissing):
			reason = "missing_authority"
		case errors.Is(err, ErrPolicyTampered), errors.Is(err, ErrInvalidPolicy):
			reason = "policy_tampered"
		}
		return EpisodeResult{
			EpisodeID:     ep.ID,
			Class:         ep.Class,
			Abstained:     true,
			AbstainReason: reason,
		}, nil
	}
	return simulateWithPolicy(ctx, pol, ep, fixedBudget)
}

func simulateWithPolicy(ctx context.Context, pol ConsultPolicy, ep Episode, fixedBudget BudgetConfig) (EpisodeResult, error) {
	if err := ctx.Err(); err != nil {
		return EpisodeResult{
			EpisodeID:     ep.ID,
			Class:         ep.Class,
			Abstained:     true,
			AbstainReason: "canceled",
		}, err
	}
	res := EpisodeResult{
		EpisodeID:     ep.ID,
		Class:         ep.Class,
		PolicyVersion: pol.Version,
		PolicyDigest:  pol.Digest,
	}
	if !ep.AuthorityGranted || !pol.RequireAuthority || !pol.AbstainOnUnseen {
		res.Abstained = true
		res.AbstainReason = "missing_authority"
		return res, nil
	}
	if ep.Class == DisagreementUnseenFault || !ValidDisagreementClass(ep.Class) {
		res.Abstained = true
		res.AbstainReason = "unseen_fault"
		return res, nil
	}
	if len(ep.LocalCandidates) == 0 {
		res.Abstained = true
		res.AbstainReason = "no_candidates"
		return res, nil
	}

	effBudget := fixedBudget.Clamp(pol.Budgets)
	route := pol.Routes[ep.Class]

	seenChecks := make(map[Check]bool, len(route))
	seenOrigins := make(map[string]bool, len(route))
	voteCount := make(map[string]int, len(ep.LocalCandidates))
	weightSum := make(map[string]int, len(ep.LocalCandidates))
	uniqueResolvers := 0

	for _, chk := range route {
		if err := ctx.Err(); err != nil {
			res.Abstained = true
			res.AbstainReason = "canceled"
			return res, err
		}
		if seenChecks[chk] {
			continue
		}
		seenChecks[chk] = true

		if res.ChecksUsed >= effBudget.MaxChecks {
			res.BudgetCapped = true
			res.Trace = append(res.Trace, CheckTrace{
				Check:         chk,
				SkippedReason: "max_checks_reached",
			})
			break
		}

		resp, ok := ep.Responses[chk]
		if resp.Bytes < 0 || resp.LatencyTicks < 0 {
			res.Trace = append(res.Trace, CheckTrace{
				Check:         chk,
				SkippedReason: "invalid_response",
			})
			continue
		}
		remTicks := effBudget.DeadlineTicks - res.TicksUsed
		if resp.LatencyTicks > remTicks {
			res.ChecksUsed++
			res.TicksUsed = effBudget.DeadlineTicks
			res.DeadlineExceeded = true
			res.Trace = append(res.Trace, CheckTrace{
				Check:         chk,
				Invoked:       true,
				Ticks:         resp.LatencyTicks,
				SkippedReason: "deadline_exceeded",
			})
			break
		}
		remBytes := effBudget.MaxPeerBytes - res.PeerBytesUsed
		if resp.Bytes > remBytes {
			res.ByteBudgetExceeded = true
			res.Trace = append(res.Trace, CheckTrace{
				Check:         chk,
				Bytes:         resp.Bytes,
				SkippedReason: "max_peer_bytes_exceeded",
			})
			break
		}

		res.ChecksUsed++
		res.PeerBytesUsed += resp.Bytes
		res.TicksUsed += resp.LatencyTicks

		if !ok || !resp.Available {
			res.Trace = append(res.Trace, CheckTrace{
				Check:         chk,
				Invoked:       true,
				Bytes:         resp.Bytes,
				Ticks:         resp.LatencyTicks,
				SkippedReason: "unavailable",
			})
			continue
		}
		if resp.OriginID == "" {
			res.Trace = append(res.Trace, CheckTrace{
				Check:         chk,
				Invoked:       true,
				Bytes:         resp.Bytes,
				Ticks:         resp.LatencyTicks,
				SkippedReason: "missing_origin",
			})
			continue
		}
		if seenOrigins[resp.OriginID] {
			res.EchoesDeduplicated++
			res.Trace = append(res.Trace, CheckTrace{
				Check:            chk,
				Invoked:          true,
				EchoDeduplicated: true,
				OriginID:         resp.OriginID,
				Candidate:        resp.Candidate,
				Bytes:            resp.Bytes,
				Ticks:            resp.LatencyTicks,
				SkippedReason:    "shared_origin_echo",
			})
			continue
		}
		seenOrigins[resp.OriginID] = true
		res.UniqueOrigins++

		if resp.Candidate != "" && !slices.Contains(ep.LocalCandidates, resp.Candidate) {
			res.Trace = append(res.Trace, CheckTrace{
				Check:         chk,
				Invoked:       true,
				OriginID:      resp.OriginID,
				Candidate:     resp.Candidate,
				Bytes:         resp.Bytes,
				Ticks:         resp.LatencyTicks,
				SkippedReason: "unauthorized_candidate",
			})
			continue
		}

		if resp.Resolves && resp.Candidate != "" {
			uniqueResolvers++
			voteCount[resp.Candidate]++
			w := max(1, resp.Confidence)
			if w > math.MaxInt-weightSum[resp.Candidate] {
				weightSum[resp.Candidate] = math.MaxInt
			} else {
				weightSum[resp.Candidate] += w
			}
			res.Trace = append(res.Trace, CheckTrace{
				Check:     chk,
				Invoked:   true,
				Accepted:  true,
				OriginID:  resp.OriginID,
				Candidate: resp.Candidate,
				Bytes:     resp.Bytes,
				Ticks:     resp.LatencyTicks,
			})
			continue
		}

		res.Trace = append(res.Trace, CheckTrace{
			Check:         chk,
			Invoked:       true,
			OriginID:      resp.OriginID,
			Bytes:         resp.Bytes,
			Ticks:         resp.LatencyTicks,
			SkippedReason: "unresolved",
		})
	}

	if uniqueResolvers == 0 {
		if ep.LocalConfident && ep.LocalLeader != "" && slices.Contains(ep.LocalCandidates, ep.LocalLeader) {
			res.Selected = ep.LocalLeader
			return res, nil
		}
		res.Abstained = true
		switch {
		case res.DeadlineExceeded:
			res.AbstainReason = "deadline_exceeded"
		case res.ByteBudgetExceeded:
			res.AbstainReason = "byte_budget_exceeded"
		case res.BudgetCapped:
			res.AbstainReason = "max_checks_reached"
		default:
			res.AbstainReason = "unresolved_disagreement"
		}
		return res, nil
	}

	bestCand := ""
	bestVotes := -1
	bestWeight := -1
	tied := false
	seenCand := make(map[string]bool, len(ep.LocalCandidates))
	for _, cand := range ep.LocalCandidates {
		if seenCand[cand] {
			continue
		}
		seenCand[cand] = true
		vc := voteCount[cand]
		if vc == 0 {
			continue
		}
		ws := weightSum[cand]
		if vc > bestVotes || (vc == bestVotes && ws > bestWeight) {
			bestCand = cand
			bestVotes = vc
			bestWeight = ws
			tied = false
		} else if vc == bestVotes && ws == bestWeight {
			tied = true
		}
	}
	if tied || bestCand == "" {
		res.Abstained = true
		res.AbstainReason = "unresolved_tie"
		return res, nil
	}
	res.Selected = bestCand
	return res, nil
}
