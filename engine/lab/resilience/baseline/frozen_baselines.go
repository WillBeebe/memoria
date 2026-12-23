package baseline

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/recall"
)

// CheckInput supplies one isolated check invocation with retrieved evidence and
// (only along active directed challenge edges) incoming neighbor outcomes.
// It never carries answer keys or held-out evaluation transcripts.
type CheckInput struct {
	Check      CheckID        `json:"check"`
	Question   string         `json:"question"`
	Hits       []catalog.Note `json:"hits"`
	PeerChecks []CheckOutcome `json:"peer_checks,omitempty"`
	Round      int            `json:"round"`
}

// CheckOutcome records the result of evaluating one control check.
type CheckOutcome struct {
	Check   CheckID `json:"check"`
	Passed  bool    `json:"passed"`
	Flagged bool    `json:"flagged"`
	Score   int     `json:"score"`
	Detail  string  `json:"detail,omitempty"`
	Bytes   int     `json:"bytes"`
}

// ChallengeExchange records one directed challenge message along From -> To.
type ChallengeExchange struct {
	Edge    DirectedCheckEdge `json:"edge"`
	Outcome CheckOutcome      `json:"outcome"`
}

// CheckReport summarizes one bounded non-learning evaluation across active checks.
type CheckReport struct {
	Kind           ArmKind             `json:"kind"`
	ReviewMode     ReviewMode          `json:"review_mode"`
	Version        uint64              `json:"version,omitempty"`
	Hits           []catalog.Note      `json:"hits"`
	Outcomes       []CheckOutcome      `json:"outcomes"`
	Challenges     []ChallengeExchange `json:"challenges,omitempty"`
	CrossExchanges int                 `json:"cross_exchanges"`
	CallsUsed      int                 `json:"calls_used"`
	BytesUsed      int                 `json:"bytes_used"`
	Passed         bool                `json:"passed"`
	Flagged        bool                `json:"flagged"`
}

// CheckEvaluator executes a single verification check against retrieved evidence.
type CheckEvaluator func(context.Context, CheckInput) (CheckOutcome, error)

// DefaultCheckEvaluator provides a deterministic pure-Go local check evaluator
// for tests and offline verification without model calls.
func DefaultCheckEvaluator(_ context.Context, in CheckInput) (CheckOutcome, error) {
	flagged := len(in.Hits) == 0
	score := len(in.Hits) * 10
	for _, p := range in.PeerChecks {
		if p.Flagged {
			flagged = true
		}
		score += p.Score / 2
	}
	return CheckOutcome{
		Check:   in.Check,
		Passed:  !flagged,
		Flagged: flagged,
		Score:   score,
		Bytes:   len(in.Question) + len(in.Hits)*16 + len(in.PeerChecks)*16,
	}, nil
}

type frozenCheckRunner struct {
	mu       sync.Mutex
	topology CheckTopology
	budget   Budget
	usage    BudgetUsage
	reader   pinnedReader
	allowed  map[string]bool
	scope    string
	version  uint64
}

func newFrozenCheckRunner(topo CheckTopology, budget Budget) (*frozenCheckRunner, error) {
	if err := budget.Validate(); err != nil {
		return nil, err
	}
	return &frozenCheckRunner{
		topology: topo,
		budget:   budget,
	}, nil
}

func (f *frozenCheckRunner) bindView(v engine.View, scope string) error {
	r, ids, err := openPinnedReader(v, scope)
	if err != nil {
		return err
	}
	allowed := make(map[string]bool, len(ids))
	for _, id := range ids {
		allowed[id] = true
	}
	_, ver := r.Inventory()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reader = r
	f.allowed = allowed
	f.scope = scope
	f.version = ver
	return nil
}

func (f *frozenCheckRunner) cloneTopology() CheckTopology {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.topology
	t.UndirectedEdges = slices.Clone(f.topology.UndirectedEdges)
	t.DirectedEdges = slices.Clone(f.topology.DirectedEdges)
	return t
}

func (f *frozenCheckRunner) cloneUsage() BudgetUsage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usage
}

func (f *frozenCheckRunner) evaluate(ctx context.Context, question string, ids []string, limit int, hits []catalog.Note, evalFn CheckEvaluator) (CheckReport, error) {
	if f == nil {
		return CheckReport{}, ErrInvalidState
	}
	if err := ctx.Err(); err != nil {
		return CheckReport{}, err
	}
	if evalFn == nil {
		return CheckReport{}, fmt.Errorf("%w: nil check evaluator", ErrInvalidState)
	}
	if strings.TrimSpace(question) == "" {
		return CheckReport{}, recall.ErrQuery
	}

	f.mu.Lock()
	reader := f.reader
	allowed := f.allowed
	topo := f.topology
	f.mu.Unlock()

	var evidence []catalog.Note
	if reader != nil {
		if err := validateAllowedSubset(ids, allowed); err != nil {
			return CheckReport{}, err
		}
		found, err := reader.Search(question, ids, limit)
		if err != nil {
			return CheckReport{}, err
		}
		evidence = found
	} else {
		evidence = slices.Clone(hits)
	}

	active := topo.Active.ActiveList()
	neededCalls := len(active) + len(topo.DirectedEdges)

	// Atomically reserve call budget before invoking evalFn so concurrent
	// evaluations cannot over-execute external checks past MaxCalls.
	f.mu.Lock()
	if exceedsBudget(f.usage.CallsUsed, neededCalls, f.budget.MaxCalls) {
		used, maxCalls := f.usage.CallsUsed, f.budget.MaxCalls
		f.mu.Unlock()
		return CheckReport{}, fmt.Errorf("%w: check calls %d+%d exceed MaxCalls %d", ErrBudget, used, neededCalls, maxCalls)
	}
	if f.usage.BytesUsed < 0 || f.usage.BytesUsed > f.budget.MaxBytes {
		f.mu.Unlock()
		return CheckReport{}, ErrInvalidState
	}
	f.usage.CallsUsed += neededCalls
	bytesBaseline := f.usage.BytesUsed
	budget := f.budget
	f.mu.Unlock()

	phase1 := make(map[CheckID]CheckOutcome, len(active))
	outcomes := make([]CheckOutcome, 0, len(active))
	invokedCalls := 0
	totalBytes := 0
	allPassed := true
	anyFlagged := false

	rollbackReserved := func(uninvoked, acceptedBytes int) {
		f.mu.Lock()
		if uninvoked > 0 && f.usage.CallsUsed >= uninvoked {
			f.usage.CallsUsed -= uninvoked
		}
		if acceptedBytes > 0 {
			avail := max(0, f.budget.MaxBytes-f.usage.BytesUsed)
			f.usage.BytesUsed += min(acceptedBytes, avail)
		}
		f.mu.Unlock()
	}

	for _, chk := range active {
		if err := ctx.Err(); err != nil {
			rollbackReserved(neededCalls-invokedCalls, totalBytes)
			return CheckReport{}, err
		}
		invokedCalls++
		out, err := evalFn(ctx, CheckInput{
			Check:    chk,
			Question: question,
			Hits:     slices.Clone(evidence),
			Round:    1,
		})
		if err != nil {
			rollbackReserved(neededCalls-invokedCalls, totalBytes)
			return CheckReport{}, err
		}
		if out.Bytes < 0 {
			rollbackReserved(neededCalls-invokedCalls, totalBytes)
			return CheckReport{}, fmt.Errorf("%w: negative check bytes", ErrInvalidState)
		}
		out.Check = chk
		if curUsed, ok := checkCumulativeBudget(bytesBaseline, totalBytes, out.Bytes, budget.MaxBytes); !ok {
			rollbackReserved(neededCalls-invokedCalls, totalBytes)
			return CheckReport{}, fmt.Errorf("%w: check bytes %d+%d exceed MaxBytes %d", ErrBudget, curUsed, out.Bytes, budget.MaxBytes)
		}
		totalBytes += out.Bytes
		phase1[chk] = out
		outcomes = append(outcomes, out)
		if !out.Passed {
			allPassed = false
		}
		if out.Flagged {
			anyFlagged = true
		}
	}

	var challenges []ChallengeExchange
	if len(topo.DirectedEdges) > 0 {
		challenges = make([]ChallengeExchange, 0, len(topo.DirectedEdges))
		for _, edge := range topo.DirectedEdges {
			if err := ctx.Err(); err != nil {
				rollbackReserved(neededCalls-invokedCalls, totalBytes)
				return CheckReport{}, err
			}
			peerOut, ok := phase1[edge.From]
			if !ok {
				rollbackReserved(neededCalls-invokedCalls, totalBytes)
				return CheckReport{}, fmt.Errorf("%w: edge source %s inactive", ErrInvalidState, edge.From)
			}
			invokedCalls++
			out, err := evalFn(ctx, CheckInput{
				Check:      edge.To,
				Question:   question,
				Hits:       slices.Clone(evidence),
				PeerChecks: []CheckOutcome{peerOut},
				Round:      2,
			})
			if err != nil {
				rollbackReserved(neededCalls-invokedCalls, totalBytes)
				return CheckReport{}, err
			}
			if out.Bytes < 0 {
				rollbackReserved(neededCalls-invokedCalls, totalBytes)
				return CheckReport{}, fmt.Errorf("%w: negative challenge bytes", ErrInvalidState)
			}
			out.Check = edge.To
			if curUsed, ok := checkCumulativeBudget(bytesBaseline, totalBytes, out.Bytes, budget.MaxBytes); !ok {
				rollbackReserved(neededCalls-invokedCalls, totalBytes)
				return CheckReport{}, fmt.Errorf("%w: challenge bytes %d+%d exceed MaxBytes %d", ErrBudget, curUsed, out.Bytes, budget.MaxBytes)
			}
			totalBytes += out.Bytes
			challenges = append(challenges, ChallengeExchange{Edge: edge, Outcome: out})
			if !out.Passed {
				allPassed = false
			}
			if out.Flagged {
				anyFlagged = true
			}
		}
	}

	f.mu.Lock()
	if exceedsBudget(f.usage.BytesUsed, totalBytes, f.budget.MaxBytes) {
		f.mu.Unlock()
		return CheckReport{}, fmt.Errorf("%w: concurrent evaluation exceeded byte budget", ErrBudget)
	}
	f.usage.Wave++
	f.usage.BytesUsed += totalBytes
	f.mu.Unlock()

	return CheckReport{
		Kind:           topo.Kind,
		ReviewMode:     topo.ReviewMode,
		Hits:           evidence,
		Outcomes:       outcomes,
		Challenges:     challenges,
		CrossExchanges: len(challenges),
		CallsUsed:      neededCalls,
		BytesUsed:      totalBytes,
		Passed:         allPassed,
		Flagged:        anyFlagged,
	}, nil
}

// PrivateLC implements the frozen Pkg 05/08 private_LC baseline:
// controls {L, C} active (D=false, N=false), review_mode=private (zero cross-check
// edges), and strictly non-learning.
type PrivateLC struct {
	core *frozenCheckRunner
}

// NewPrivateLC creates a frozen private_LC baseline with the given matched budget.
func NewPrivateLC(budget Budget) (*PrivateLC, error) {
	topo := CheckTopology{
		Kind:            ArmPrivateLC,
		ReviewMode:      ReviewPrivate,
		Active:          CheckStatus{D: false, N: false, L: true, C: true},
		UndirectedEdges: []UndirectedCheckEdge{},
		DirectedEdges:   []DirectedCheckEdge{},
		Learning:        false,
	}
	core, err := newFrozenCheckRunner(topo, budget)
	if err != nil {
		return nil, err
	}
	return &PrivateLC{core: core}, nil
}

// OpenPrivateLC creates a frozen private_LC baseline bound to a pinned engine.View.
func OpenPrivateLC(v engine.View, scope string, budget Budget) (*PrivateLC, error) {
	p, err := NewPrivateLC(budget)
	if err != nil {
		return nil, err
	}
	if err := p.core.bindView(v, scope); err != nil {
		return nil, err
	}
	return p, nil
}

// Kind returns ArmPrivateLC.
func (p *PrivateLC) Kind() ArmKind { return ArmPrivateLC }

// Topology returns a defensive copy of private_LC's frozen check topology.
func (p *PrivateLC) Topology() CheckTopology {
	if p == nil || p.core == nil {
		return CheckTopology{}
	}
	return p.core.cloneTopology()
}

// Usage returns cumulative resource consumption.
func (p *PrivateLC) Usage() BudgetUsage {
	if p == nil || p.core == nil {
		return BudgetUsage{}
	}
	return p.core.cloneUsage()
}

// Evaluate retrieves authorized notes from the bound view and runs {L, C} privately.
func (p *PrivateLC) Evaluate(ctx context.Context, question string, ids []string, limit int, evalFn CheckEvaluator) (CheckReport, error) {
	if p == nil || p.core == nil {
		return CheckReport{}, ErrInvalidState
	}
	p.core.mu.Lock()
	hasReader := p.core.reader != nil
	p.core.mu.Unlock()
	if !hasReader {
		return CheckReport{}, fmt.Errorf("%w: no pinned view bound; use OpenPrivateLC or EvaluateHits", ErrInvalidState)
	}
	return p.core.evaluate(ctx, question, ids, limit, nil, evalFn)
}

// EvaluateHits runs {L, C} privately over caller-provided notes without view lookup.
func (p *PrivateLC) EvaluateHits(ctx context.Context, question string, hits []catalog.Note, evalFn CheckEvaluator) (CheckReport, error) {
	if p == nil || p.core == nil {
		return CheckReport{}, ErrInvalidState
	}
	p.core.mu.Lock()
	hasReader := p.core.reader != nil
	p.core.mu.Unlock()
	if hasReader {
		return CheckReport{}, fmt.Errorf("%w: view-bound PrivateLC must use Evaluate with explicit IDs", ErrUnauthorized)
	}
	return p.core.evaluate(ctx, question, nil, 0, hits, evalFn)
}

// Learn rejects mutations on the frozen private_LC baseline.
func (p *PrivateLC) Learn(context.Context, uint64, []adaptive.Review) (adaptive.Revision, error) {
	return adaptive.Revision{}, fmt.Errorf("%w: private_LC is non-learning", ErrFrozen)
}

// InviteCheck rejects check mutations on the frozen private_LC baseline.
func (p *PrivateLC) InviteCheck(CheckID, DisagreementClass) error {
	return fmt.Errorf("%w: private_LC forbids check invitations", ErrFrozen)
}

// DropCheck rejects check mutations on the frozen private_LC baseline.
func (p *PrivateLC) DropCheck(CheckID) error {
	return fmt.Errorf("%w: private_LC forbids check drops", ErrFrozen)
}

// SparseGDNLCe05 implements the frozen Pkg 05/08 sparse g-DNLC-e05 baseline:
// all 4 controls {D, N, L, C} active with exactly 2 undirected challenge edges
// {D-N, D-C} (directed D->N, N->D, D->C, C->D), strictly non-learning.
type SparseGDNLCe05 struct {
	core *frozenCheckRunner
}

// NewSparseGDNLCe05 creates a frozen g-DNLC-e05 baseline with the given matched budget.
func NewSparseGDNLCe05(budget Budget) (*SparseGDNLCe05, error) {
	topo := CheckTopology{
		Kind:       ArmSparseGDNLCe05,
		ReviewMode: ReviewSparseGraph,
		Active:     CheckStatus{D: true, N: true, L: true, C: true},
		UndirectedEdges: []UndirectedCheckEdge{
			{A: CheckDepth, B: CheckNoise},
			{A: CheckDepth, B: CheckView360},
		},
		DirectedEdges: []DirectedCheckEdge{
			{From: CheckDepth, To: CheckNoise},
			{From: CheckNoise, To: CheckDepth},
			{From: CheckDepth, To: CheckView360},
			{From: CheckView360, To: CheckDepth},
		},
		Learning: false,
	}
	core, err := newFrozenCheckRunner(topo, budget)
	if err != nil {
		return nil, err
	}
	return &SparseGDNLCe05{core: core}, nil
}

// OpenSparseGDNLCe05 creates a frozen g-DNLC-e05 baseline bound to a pinned engine.View.
func OpenSparseGDNLCe05(v engine.View, scope string, budget Budget) (*SparseGDNLCe05, error) {
	g, err := NewSparseGDNLCe05(budget)
	if err != nil {
		return nil, err
	}
	if err := g.core.bindView(v, scope); err != nil {
		return nil, err
	}
	return g, nil
}

// Kind returns ArmSparseGDNLCe05.
func (g *SparseGDNLCe05) Kind() ArmKind { return ArmSparseGDNLCe05 }

// Topology returns a defensive copy of g-DNLC-e05's frozen check topology.
func (g *SparseGDNLCe05) Topology() CheckTopology {
	if g == nil || g.core == nil {
		return CheckTopology{}
	}
	return g.core.cloneTopology()
}

// Usage returns cumulative resource consumption.
func (g *SparseGDNLCe05) Usage() BudgetUsage {
	if g == nil || g.core == nil {
		return BudgetUsage{}
	}
	return g.core.cloneUsage()
}

// HasUndirectedEdge reports whether the frozen sparse graph contains undirected edge {a, b}.
func (g *SparseGDNLCe05) HasUndirectedEdge(a, b CheckID) bool {
	if g == nil || g.core == nil || a == b {
		return false
	}
	for _, e := range g.core.topology.UndirectedEdges {
		if (e.A == a && e.B == b) || (e.A == b && e.B == a) {
			return true
		}
	}
	return false
}

// HasDirectedEdge reports whether the frozen sparse graph contains directed edge from -> to.
func (g *SparseGDNLCe05) HasDirectedEdge(from, to CheckID) bool {
	if g == nil || g.core == nil {
		return false
	}
	for _, e := range g.core.topology.DirectedEdges {
		if e.From == from && e.To == to {
			return true
		}
	}
	return false
}

// Neighbors returns the sorted challenge neighbors of c in g-DNLC-e05.
func (g *SparseGDNLCe05) Neighbors(c CheckID) []CheckID {
	if g == nil || g.core == nil {
		return nil
	}
	var out []CheckID
	for _, e := range g.core.topology.UndirectedEdges {
		if e.A == c {
			out = append(out, e.B)
		} else if e.B == c {
			out = append(out, e.A)
		}
	}
	slices.Sort(out)
	return out
}

// Evaluate retrieves authorized notes from the bound view and evaluates {D, N, L, C}
// plus the 4 directed challenge edges D->N, N->D, D->C, C->D.
func (g *SparseGDNLCe05) Evaluate(ctx context.Context, question string, ids []string, limit int, evalFn CheckEvaluator) (CheckReport, error) {
	if g == nil || g.core == nil {
		return CheckReport{}, ErrInvalidState
	}
	g.core.mu.Lock()
	hasReader := g.core.reader != nil
	g.core.mu.Unlock()
	if !hasReader {
		return CheckReport{}, fmt.Errorf("%w: no pinned view bound; use OpenSparseGDNLCe05 or EvaluateHits", ErrInvalidState)
	}
	return g.core.evaluate(ctx, question, ids, limit, nil, evalFn)
}

// EvaluateHits evaluates {D, N, L, C} and the 4 directed challenge edges over caller-provided notes.
func (g *SparseGDNLCe05) EvaluateHits(ctx context.Context, question string, hits []catalog.Note, evalFn CheckEvaluator) (CheckReport, error) {
	if g == nil || g.core == nil {
		return CheckReport{}, ErrInvalidState
	}
	g.core.mu.Lock()
	hasReader := g.core.reader != nil
	g.core.mu.Unlock()
	if hasReader {
		return CheckReport{}, fmt.Errorf("%w: view-bound SparseGDNLCe05 must use Evaluate with explicit IDs", ErrUnauthorized)
	}
	return g.core.evaluate(ctx, question, nil, 0, hits, evalFn)
}

// Learn rejects mutations on the frozen g-DNLC-e05 baseline.
func (g *SparseGDNLCe05) Learn(context.Context, uint64, []adaptive.Review) (adaptive.Revision, error) {
	return adaptive.Revision{}, fmt.Errorf("%w: g-DNLC-e05 is non-learning", ErrFrozen)
}

// InviteCheck rejects check mutations on the frozen g-DNLC-e05 baseline.
func (g *SparseGDNLCe05) InviteCheck(CheckID, DisagreementClass) error {
	return fmt.Errorf("%w: g-DNLC-e05 forbids check invitations", ErrFrozen)
}

// DropCheck rejects check mutations on the frozen g-DNLC-e05 baseline.
func (g *SparseGDNLCe05) DropCheck(CheckID) error {
	return fmt.Errorf("%w: g-DNLC-e05 forbids check drops", ErrFrozen)
}

// ReaderResponse represents a single isolated fresh reader call output.
type ReaderResponse struct {
	Answer   string   `json:"answer"`
	CitedIDs []string `json:"cited_ids,omitempty"`
	Abstain  bool     `json:"abstain"`
	Failed   bool     `json:"failed"`
	Bytes    int      `json:"bytes"`
}

// FreshCallFunc executes one stateless reader call on isolated evidence.
type FreshCallFunc func(ctx context.Context, callIndex int, question string, evidence []catalog.Note) (ReaderResponse, error)

// VoteResult summarizes a majority vote across independent repeated reader calls.
type VoteResult struct {
	Winner          string         `json:"winner"`
	CanonicalWinner string         `json:"canonical_winner"`
	CitedIDs        []string       `json:"cited_ids,omitempty"`
	Abstain         bool           `json:"abstain"`
	Tied            bool           `json:"tied"`
	NoMajority      bool           `json:"no_majority"`
	CallsUsed       int            `json:"calls_used"`
	ValidCalls      int            `json:"valid_calls"`
	FailedCalls     int            `json:"failed_calls"`
	TotalBytes      int            `json:"total_bytes"`
	VoteCounts      map[string]int `json:"vote_counts"`
	Evidence        []catalog.Note `json:"evidence,omitempty"`
}

// RepeatedReader implements the frozen Pkg 05/08 repeated_reader baseline:
// zero D/N/L/C checks active; repeats fresh reader calls within the matched
// call budget and aggregates by strict majority vote, strictly non-learning.
type RepeatedReader struct {
	mu           sync.Mutex
	callsPerRead int
	budget       Budget
	usage        BudgetUsage
	reader       pinnedReader
	allowed      map[string]bool
	topology     CheckTopology
}

// NewRepeatedReader creates a frozen repeated_reader baseline repeating callsPerRead
// independent reader calls within budget.
func NewRepeatedReader(callsPerRead int, budget Budget) (*RepeatedReader, error) {
	if err := budget.Validate(); err != nil {
		return nil, err
	}
	if callsPerRead < 1 || callsPerRead > budget.MaxCalls {
		return nil, fmt.Errorf("%w: callsPerRead %d out of [1,%d]", ErrBudget, callsPerRead, budget.MaxCalls)
	}
	return &RepeatedReader{
		callsPerRead: callsPerRead,
		budget:       budget,
		topology: CheckTopology{
			Kind:            ArmRepeatedReader,
			ReviewMode:      ReviewRepeated,
			Active:          CheckStatus{},
			UndirectedEdges: []UndirectedCheckEdge{},
			DirectedEdges:   []DirectedCheckEdge{},
			Learning:        false,
		},
	}, nil
}

// OpenRepeatedReader creates a repeated_reader baseline bound to a pinned engine.View.
func OpenRepeatedReader(v engine.View, scope string, callsPerRead int, budget Budget) (*RepeatedReader, error) {
	rr, err := NewRepeatedReader(callsPerRead, budget)
	if err != nil {
		return nil, err
	}
	r, ids, err := openPinnedReader(v, scope)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(ids))
	for _, id := range ids {
		allowed[id] = true
	}
	rr.reader = r
	rr.allowed = allowed
	return rr, nil
}

// Kind returns ArmRepeatedReader.
func (r *RepeatedReader) Kind() ArmKind { return ArmRepeatedReader }

// CallsPerRead returns the configured number of repeated calls per vote.
func (r *RepeatedReader) CallsPerRead() int {
	if r == nil {
		return 0
	}
	return r.callsPerRead
}

// Topology returns a defensive copy of repeated_reader's topology (zero checks active).
func (r *RepeatedReader) Topology() CheckTopology {
	if r == nil {
		return CheckTopology{}
	}
	t := r.topology
	t.UndirectedEdges = []UndirectedCheckEdge{}
	t.DirectedEdges = []DirectedCheckEdge{}
	return t
}

// Usage returns cumulative resource consumption.
func (r *RepeatedReader) Usage() BudgetUsage {
	if r == nil {
		return BudgetUsage{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.usage
}

// ReadVote retrieves authorized evidence from the bound view and aggregates
// CallsPerRead fresh independent reader calls via majority vote.
func (r *RepeatedReader) ReadVote(ctx context.Context, question string, ids []string, limit int, callFn FreshCallFunc) (VoteResult, error) {
	if r == nil {
		return VoteResult{}, ErrInvalidState
	}
	r.mu.Lock()
	hasReader := r.reader != nil
	r.mu.Unlock()
	if !hasReader {
		return VoteResult{}, fmt.Errorf("%w: no pinned view bound; use OpenRepeatedReader or ReadVoteWithEvidence", ErrInvalidState)
	}
	return r.readVote(ctx, question, ids, limit, nil, callFn)
}

// ReadVoteWithEvidence aggregates CallsPerRead independent calls over caller-supplied
// notes when no engine.View reader is bound.
func (r *RepeatedReader) ReadVoteWithEvidence(ctx context.Context, question string, evidence []catalog.Note, callFn FreshCallFunc) (VoteResult, error) {
	if r == nil {
		return VoteResult{}, ErrInvalidState
	}
	r.mu.Lock()
	hasReader := r.reader != nil
	r.mu.Unlock()
	if hasReader {
		return VoteResult{}, fmt.Errorf("%w: view-bound RepeatedReader must use ReadVote with explicit IDs", ErrUnauthorized)
	}
	return r.readVote(ctx, question, nil, 0, evidence, callFn)
}

func (r *RepeatedReader) readVote(ctx context.Context, question string, ids []string, limit int, directEvidence []catalog.Note, callFn FreshCallFunc) (VoteResult, error) {
	if err := ctx.Err(); err != nil {
		return VoteResult{}, err
	}
	if callFn == nil {
		return VoteResult{}, fmt.Errorf("%w: nil call function", ErrInvalidState)
	}
	if strings.TrimSpace(question) == "" {
		return VoteResult{}, recall.ErrQuery
	}

	r.mu.Lock()
	reader := r.reader
	allowed := r.allowed
	calls := r.callsPerRead
	r.mu.Unlock()

	var evidence []catalog.Note
	evidenceIDs := make(map[string]bool)
	if reader != nil {
		if err := validateAllowedSubset(ids, allowed); err != nil {
			return VoteResult{}, err
		}
		found, err := reader.Search(question, ids, limit)
		if err != nil {
			return VoteResult{}, err
		}
		evidence = found
		for _, n := range evidence {
			evidenceIDs[n.ID] = true
		}
	} else {
		evidence = slices.Clone(directEvidence)
		for _, n := range evidence {
			evidenceIDs[n.ID] = true
		}
	}

	// Atomically reserve call budget before invoking callFn so concurrent
	// repeated reads cannot exceed MaxCalls.
	r.mu.Lock()
	if exceedsBudget(r.usage.CallsUsed, calls, r.budget.MaxCalls) {
		used, maxCalls := r.usage.CallsUsed, r.budget.MaxCalls
		r.mu.Unlock()
		return VoteResult{}, fmt.Errorf("%w: repeated calls %d+%d exceed MaxCalls %d", ErrBudget, used, calls, maxCalls)
	}
	if r.usage.BytesUsed < 0 || r.usage.BytesUsed > r.budget.MaxBytes {
		r.mu.Unlock()
		return VoteResult{}, ErrInvalidState
	}
	r.usage.CallsUsed += calls
	bytesBaseline := r.usage.BytesUsed
	budget := r.budget
	r.mu.Unlock()

	type voteGroup struct {
		count     int
		firstRaw  string
		citeFreqs map[string]int
	}
	groups := make(map[string]*voteGroup)
	counts := make(map[string]int)
	validCalls := 0
	failedCalls := 0
	invokedCalls := 0
	totalBytes := 0

	rollbackReserved := func(uninvoked, acceptedBytes int) {
		r.mu.Lock()
		if uninvoked > 0 && r.usage.CallsUsed >= uninvoked {
			r.usage.CallsUsed -= uninvoked
		}
		if acceptedBytes > 0 {
			avail := max(0, r.budget.MaxBytes-r.usage.BytesUsed)
			r.usage.BytesUsed += min(acceptedBytes, avail)
		}
		r.mu.Unlock()
	}

	for i := range calls {
		if err := ctx.Err(); err != nil {
			rollbackReserved(calls-invokedCalls, totalBytes)
			return VoteResult{}, err
		}
		invokedCalls++
		resp, err := callFn(ctx, i, question, slices.Clone(evidence))
		if resp.Bytes < 0 {
			rollbackReserved(calls-invokedCalls, totalBytes)
			return VoteResult{}, fmt.Errorf("%w: negative response bytes", ErrInvalidState)
		}
		if curUsed, ok := checkCumulativeBudget(bytesBaseline, totalBytes, resp.Bytes, budget.MaxBytes); !ok {
			rollbackReserved(calls-invokedCalls, totalBytes)
			return VoteResult{}, fmt.Errorf("%w: repeated bytes %d+%d exceed MaxBytes %d", ErrBudget, curUsed, resp.Bytes, budget.MaxBytes)
		}
		totalBytes += resp.Bytes
		if err != nil || resp.Failed {
			failedCalls++
			continue
		}
		// Reject/invalidate responses citing foreign or duplicate IDs outside evidence.
		cited, citeOK := validateCitations(resp.CitedIDs, evidenceIDs, allowed)
		if !citeOK {
			failedCalls++
			continue
		}
		validCalls++
		canon := ""
		if !resp.Abstain {
			canon = normalizeAnswer(resp.Answer)
		}
		counts[canon]++
		g := groups[canon]
		if g == nil {
			g = &voteGroup{firstRaw: strings.TrimSpace(resp.Answer), citeFreqs: make(map[string]int)}
			groups[canon] = g
		}
		g.count++
		if len(cited) > 0 {
			citeKey := strings.Join(cited, "\x00")
			g.citeFreqs[citeKey]++
		}
	}

	r.mu.Lock()
	if exceedsBudget(r.usage.BytesUsed, totalBytes, r.budget.MaxBytes) {
		r.mu.Unlock()
		return VoteResult{}, fmt.Errorf("%w: concurrent repeated reads exceeded byte budget", ErrBudget)
	}
	r.usage.Wave++
	r.usage.BytesUsed += totalBytes
	r.mu.Unlock()

	res := VoteResult{
		CallsUsed:   calls,
		ValidCalls:  validCalls,
		FailedCalls: failedCalls,
		TotalBytes:  totalBytes,
		VoteCounts:  maps.Clone(counts),
		Evidence:    evidence,
	}

	bestKey := ""
	bestCount := 0
	tied := false
	for _, key := range slices.Sorted(maps.Keys(counts)) {
		c := counts[key]
		if c > bestCount {
			bestKey = key
			bestCount = c
			tied = false
		} else if c == bestCount && c > 0 {
			tied = true
		}
	}

	// Require strict majority (> calls/2) and no tie; fail safe to abstention otherwise.
	if tied || bestCount <= calls/2 {
		res.Abstain = true
		res.Tied = tied
		res.NoMajority = !tied
		return res, nil
	}
	if bestKey == "" {
		res.Abstain = true
		return res, nil
	}

	winGroup := groups[bestKey]
	res.CanonicalWinner = bestKey
	res.Winner = winGroup.firstRaw
	res.CitedIDs = bestCitations(winGroup.citeFreqs)
	return res, nil
}

func validateCitations(cited []string, evidenceIDs, allowed map[string]bool) ([]string, bool) {
	if len(cited) == 0 {
		return nil, true
	}
	seen := make(map[string]bool, len(cited))
	out := make([]string, 0, len(cited))
	for _, id := range cited {
		if id == "" || seen[id] || !evidenceIDs[id] {
			return nil, false
		}
		if allowed != nil && !allowed[id] {
			return nil, false
		}
		seen[id] = true
		out = append(out, id)
	}
	slices.Sort(out)
	return out, true
}

func bestCitations(freqs map[string]int) []string {
	if len(freqs) == 0 {
		return nil
	}
	bestKey := ""
	bestFreq := 0
	for _, k := range slices.Sorted(maps.Keys(freqs)) {
		if f := freqs[k]; f > bestFreq {
			bestKey = k
			bestFreq = f
		}
	}
	if bestKey == "" {
		return nil
	}
	return strings.Split(bestKey, "\x00")
}

// Learn rejects mutations on the frozen repeated_reader baseline.
func (r *RepeatedReader) Learn(context.Context, uint64, []adaptive.Review) (adaptive.Revision, error) {
	return adaptive.Revision{}, fmt.Errorf("%w: repeated_reader is non-learning", ErrFrozen)
}

// InviteCheck rejects check mutations on the frozen repeated_reader baseline.
func (r *RepeatedReader) InviteCheck(CheckID, DisagreementClass) error {
	return fmt.Errorf("%w: repeated_reader has zero checks and is non-learning", ErrFrozen)
}

// DropCheck rejects check mutations on the frozen repeated_reader baseline.
func (r *RepeatedReader) DropCheck(CheckID) error {
	return fmt.Errorf("%w: repeated_reader has zero checks and is non-learning", ErrFrozen)
}
