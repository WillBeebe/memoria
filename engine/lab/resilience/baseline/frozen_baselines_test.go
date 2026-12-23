package baseline_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab/resilience/baseline"
	"github.com/WillBeebe/memoria/engine/recall"
)

func openView(t *testing.T) (engine.View, []catalog.Note) {
	t.Helper()
	notes, groups := sampleCatalog()
	c := engine.New()
	if _, err := catalog.Publish(c, testScope, 0, notes, groups); err != nil {
		t.Fatal(err)
	}
	v, err := c.View(testScope)
	if err != nil {
		t.Fatal(err)
	}
	return v, notes
}

func TestPrivateLCFrozenSpecAndExecution(t *testing.T) {
	v, _ := openView(t)
	budget := baseline.DefaultBudget()
	p, err := baseline.OpenPrivateLC(v, testScope, budget)
	if err != nil {
		t.Fatal(err)
	}
	topo := p.Topology()
	wantActive := baseline.CheckStatus{D: false, N: false, L: true, C: true}
	if topo.Kind != baseline.ArmPrivateLC || topo.ReviewMode != baseline.ReviewPrivate ||
		topo.Active != wantActive || len(topo.UndirectedEdges) != 0 ||
		len(topo.DirectedEdges) != 0 || topo.Learning {
		t.Fatalf("unexpected private_LC topology: %+v", topo)
	}
	if !slices.Equal(topo.Active.ActiveList(), []baseline.CheckID{baseline.CheckLateral, baseline.CheckView360}) {
		t.Fatalf("unexpected active list: %v", topo.Active.ActiveList())
	}

	var seen []baseline.CheckID
	rep, err := p.Evaluate(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
		if len(in.PeerChecks) != 0 || in.Round != 1 {
			t.Fatalf("private_LC must never pass peer checks: %+v", in)
		}
		seen = append(seen, in.Check)
		return baseline.CheckOutcome{Check: in.Check, Passed: true, Score: 10, Bytes: 32}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, []baseline.CheckID{baseline.CheckLateral, baseline.CheckView360}) {
		t.Fatalf("unexpected checks executed: %v", seen)
	}
	if rep.CrossExchanges != 0 || len(rep.Challenges) != 0 || rep.CallsUsed != 2 || rep.BytesUsed != 64 || !rep.Passed {
		t.Fatalf("unexpected report: %+v", rep)
	}

	// Mutations are rejected.
	if _, err := p.Learn(t.Context(), 1, nil); !errors.Is(err, baseline.ErrFrozen) {
		t.Fatalf("expected ErrFrozen, got %v", err)
	}
	if err := p.InviteCheck(baseline.CheckDepth, baseline.DisagreeCrossRoom); !errors.Is(err, baseline.ErrFrozen) {
		t.Fatalf("expected ErrFrozen, got %v", err)
	}
	if err := p.DropCheck(baseline.CheckLateral); !errors.Is(err, baseline.ErrFrozen) {
		t.Fatalf("expected ErrFrozen, got %v", err)
	}
	// Ungranted ID rejected.
	if _, err := p.Evaluate(t.Context(), "Cobalt", []string{"foreign"}, 2, baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
}

func TestSparseGDNLCe05FrozenSpecAndChallengeGraph(t *testing.T) {
	v, _ := openView(t)
	budget := baseline.DefaultBudget()
	g, err := baseline.OpenSparseGDNLCe05(v, testScope, budget)
	if err != nil {
		t.Fatal(err)
	}
	topo := g.Topology()
	wantActive := baseline.CheckStatus{D: true, N: true, L: true, C: true}
	if topo.Kind != baseline.ArmSparseGDNLCe05 || topo.ReviewMode != baseline.ReviewSparseGraph ||
		topo.Active != wantActive || topo.Learning {
		t.Fatalf("unexpected g-DNLC-e05 topology: %+v", topo)
	}
	wantUndirected := []baseline.UndirectedCheckEdge{
		{A: baseline.CheckDepth, B: baseline.CheckNoise},
		{A: baseline.CheckDepth, B: baseline.CheckView360},
	}
	wantDirected := []baseline.DirectedCheckEdge{
		{From: baseline.CheckDepth, To: baseline.CheckNoise},
		{From: baseline.CheckNoise, To: baseline.CheckDepth},
		{From: baseline.CheckDepth, To: baseline.CheckView360},
		{From: baseline.CheckView360, To: baseline.CheckDepth},
	}
	if !reflect.DeepEqual(topo.UndirectedEdges, wantUndirected) || !reflect.DeepEqual(topo.DirectedEdges, wantDirected) {
		t.Fatalf("unexpected edges: undirected=%+v directed=%+v", topo.UndirectedEdges, topo.DirectedEdges)
	}
	if !g.HasUndirectedEdge(baseline.CheckNoise, baseline.CheckDepth) ||
		!g.HasUndirectedEdge(baseline.CheckView360, baseline.CheckDepth) ||
		g.HasUndirectedEdge(baseline.CheckNoise, baseline.CheckView360) ||
		g.HasUndirectedEdge(baseline.CheckDepth, baseline.CheckLateral) {
		t.Fatal("undirected adjacency check failed")
	}
	if !slices.Equal(g.Neighbors(baseline.CheckDepth), []baseline.CheckID{baseline.CheckView360, baseline.CheckNoise}) ||
		!slices.Equal(g.Neighbors(baseline.CheckLateral), nil) {
		t.Fatalf("unexpected neighbors: D=%v L=%v", g.Neighbors(baseline.CheckDepth), g.Neighbors(baseline.CheckLateral))
	}

	var round1 []baseline.CheckID
	var round2 []baseline.DirectedCheckEdge
	rep, err := g.Evaluate(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
		if in.Round == 1 {
			round1 = append(round1, in.Check)
			return baseline.CheckOutcome{Check: in.Check, Passed: true, Score: int(in.Check[0]), Bytes: 10}, nil
		}
		if len(in.PeerChecks) != 1 {
			t.Fatalf("expected 1 peer check in round 2, got %+v", in.PeerChecks)
		}
		round2 = append(round2, baseline.DirectedCheckEdge{From: in.PeerChecks[0].Check, To: in.Check})
		return baseline.CheckOutcome{Check: in.Check, Passed: true, Score: 5, Bytes: 10}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(round1, []baseline.CheckID{baseline.CheckDepth, baseline.CheckNoise, baseline.CheckLateral, baseline.CheckView360}) {
		t.Fatalf("unexpected round 1 checks: %v", round1)
	}
	if !reflect.DeepEqual(round2, wantDirected) {
		t.Fatalf("unexpected round 2 edges: %+v", round2)
	}
	if rep.CrossExchanges != 4 || rep.CallsUsed != 8 || rep.BytesUsed != 80 {
		t.Fatalf("unexpected report totals: %+v", rep)
	}

	// Budget exhaustion test.
	tightBudget := baseline.DefaultBudget()
	tightBudget.MaxCalls = 4
	gTight, err := baseline.OpenSparseGDNLCe05(v, testScope, tightBudget)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gTight.Evaluate(t.Context(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrBudget) {
		t.Fatalf("expected ErrBudget when calls<8, got %v", err)
	}

	// Mutations rejected.
	if _, err := g.Learn(t.Context(), 1, nil); !errors.Is(err, baseline.ErrFrozen) {
		t.Fatalf("expected ErrFrozen, got %v", err)
	}
	if err := g.InviteCheck(baseline.CheckDepth, baseline.DisagreeScoreTie); !errors.Is(err, baseline.ErrFrozen) {
		t.Fatalf("expected ErrFrozen, got %v", err)
	}
	if err := g.DropCheck(baseline.CheckDepth); !errors.Is(err, baseline.ErrFrozen) {
		t.Fatalf("expected ErrFrozen, got %v", err)
	}
}

func TestRepeatedReaderMajorityVoteAndIsolation(t *testing.T) {
	v, _ := openView(t)
	budget := baseline.DefaultBudget()
	budget.MaxCalls = 15

	rr, err := baseline.OpenRepeatedReader(v, testScope, 3, budget)
	if err != nil {
		t.Fatal(err)
	}
	topo := rr.Topology()
	if topo.Kind != baseline.ArmRepeatedReader || topo.ReviewMode != baseline.ReviewRepeated ||
		topo.Active != (baseline.CheckStatus{}) || len(topo.UndirectedEdges) != 0 || topo.Learning {
		t.Fatalf("unexpected repeated_reader topology: %+v", topo)
	}

	// 2/3 majority wins, whitespace/case normalized, mutations to borrowed evidence slice don't leak.
	res, err := rr.ReadVote(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, idx int, _ string, ev []catalog.Note) (baseline.ReaderResponse, error) {
		if len(ev) != 1 || ev[0].ID != "a1" || ev[0].Text != "Cobalt dispatch River Amber Common Harbor" {
			t.Fatalf("call %d observed mutated or wrong evidence: %+v", idx, ev)
		}
		ev[0].Text = "MUTATED"
		switch idx {
		case 0:
			return baseline.ReaderResponse{Answer: "River Amber", CitedIDs: []string{"a1"}, Bytes: 20}, nil
		case 1:
			return baseline.ReaderResponse{Answer: "  river   amber ", CitedIDs: []string{"a1"}, Bytes: 20}, nil
		default:
			return baseline.ReaderResponse{Answer: "Quartz", CitedIDs: []string{"a1"}, Bytes: 20}, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Abstain || res.Winner != "River Amber" || res.CanonicalWinner != "river amber" ||
		!slices.Equal(res.CitedIDs, []string{"a1"}) || res.CallsUsed != 3 || res.TotalBytes != 60 {
		t.Fatalf("unexpected majority vote result: %+v", res)
	}

	// Tie (1-1-1) abstains fail-safe.
	tieRes, err := rr.ReadVote(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, idx int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		answers := []string{"Alpha", "Beta", "Gamma"}
		return baseline.ReaderResponse{Answer: answers[idx], CitedIDs: []string{"a1"}, Bytes: 10}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !tieRes.Abstain || !tieRes.Tied || tieRes.Winner != "" {
		t.Fatalf("expected fail-safe abstention on tie, got %+v", tieRes)
	}

	// Majority abstention abstains cleanly.
	absRes, err := rr.ReadVote(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, idx int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		if idx < 2 {
			return baseline.ReaderResponse{Abstain: true, Bytes: 10}, nil
		}
		return baseline.ReaderResponse{Answer: "River Amber", CitedIDs: []string{"a1"}, Bytes: 10}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !absRes.Abstain || absRes.Tied || absRes.Winner != "" {
		t.Fatalf("expected majority abstention, got %+v", absRes)
	}

	// Foreign citation invalidates call (2 valid "River Amber" vs 1 invalidated call -> still 2/3 majority).
	citeRes, err := rr.ReadVote(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, idx int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		if idx == 2 {
			return baseline.ReaderResponse{Answer: "River Amber", CitedIDs: []string{"b3"}, Bytes: 10}, nil // b3 not in evidence!
		}
		return baseline.ReaderResponse{Answer: "River Amber", CitedIDs: []string{"a1"}, Bytes: 10}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if citeRes.FailedCalls != 1 || citeRes.ValidCalls != 2 || citeRes.Abstain || citeRes.Winner != "River Amber" {
		t.Fatalf("unexpected citation invalidation result: %+v", citeRes)
	}

	// 4 calls with 2-1-1 (no strict majority > 2): abstains with NoMajority.
	rr4, err := baseline.NewRepeatedReader(4, budget)
	if err != nil {
		t.Fatal(err)
	}
	noMaj, err := rr4.ReadVoteWithEvidence(t.Context(), "Cobalt", []catalog.Note{{ID: "a1", Text: "x"}}, func(_ context.Context, idx int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		ans := []string{"X", "X", "Y", "Z"}[idx]
		return baseline.ReaderResponse{Answer: ans, CitedIDs: []string{"a1"}, Bytes: 5}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !noMaj.Abstain || !noMaj.NoMajority || noMaj.Winner != "" {
		t.Fatalf("expected NoMajority abstention for 2/4, got %+v", noMaj)
	}

	// Budget exhaustion on 6th read (MaxCalls=15, 3 calls/read -> 5 reads allowed, 6th rejected).
	// We already ran 4 reads (12 calls) on rr, so 1 more succeeds and next fails with ErrBudget.
	if _, err := rr.ReadVote(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, _ int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		return baseline.ReaderResponse{Answer: "ok", CitedIDs: []string{"a1"}, Bytes: 5}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := rr.ReadVote(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, _ int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		return baseline.ReaderResponse{Answer: "ok", CitedIDs: []string{"a1"}, Bytes: 5}, nil
	}); !errors.Is(err, baseline.ErrBudget) {
		t.Fatalf("expected ErrBudget on exhausted calls, got %v", err)
	}

	// Reject mutations and invalid queries.
	if _, err := rr.Learn(t.Context(), 1, []adaptive.Review{}); !errors.Is(err, baseline.ErrFrozen) {
		t.Fatalf("expected ErrFrozen, got %v", err)
	}
	if err := rr.InviteCheck(baseline.CheckDepth, baseline.DisagreeScoreTie); !errors.Is(err, baseline.ErrFrozen) {
		t.Fatalf("expected ErrFrozen, got %v", err)
	}
	if err := rr.DropCheck(baseline.CheckDepth); !errors.Is(err, baseline.ErrFrozen) {
		t.Fatalf("expected ErrFrozen, got %v", err)
	}
	if _, err := rr4.ReadVoteWithEvidence(t.Context(), " ", nil, func(_ context.Context, _ int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		return baseline.ReaderResponse{}, nil
	}); !errors.Is(err, recall.ErrQuery) {
		t.Fatalf("expected ErrQuery for blank question, got %v", err)
	}
}

func TestFrozenBaselinesRace(t *testing.T) {
	v, _ := openView(t)
	budget := baseline.DefaultBudget()
	budget.MaxCalls = 1000
	budget.MaxBytes = 1 << 20

	plc, err := baseline.OpenPrivateLC(v, testScope, budget)
	if err != nil {
		t.Fatal(err)
	}
	gdn, err := baseline.OpenSparseGDNLCe05(v, testScope, budget)
	if err != nil {
		t.Fatal(err)
	}
	rr, err := baseline.OpenRepeatedReader(v, testScope, 3, budget)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 5 {
				if _, err := plc.Evaluate(context.Background(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); err != nil {
					t.Errorf("concurrent PrivateLC failed: %v", err)
				}
				if _, err := gdn.Evaluate(context.Background(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); err != nil {
					t.Errorf("concurrent SparseGDNLCe05 failed: %v", err)
				}
				res, err := rr.ReadVote(context.Background(), "Cobalt", allIDs(), 2, func(_ context.Context, _ int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
					return baseline.ReaderResponse{Answer: "River Amber", CitedIDs: []string{"a1"}, Bytes: 8}, nil
				})
				if err != nil || res.Winner != "River Amber" {
					t.Errorf("concurrent RepeatedReader failed: %+v %v", res, err)
				}
			}
		})
	}
	wg.Wait()
}

func TestFrozenBaselinesStandaloneAdaptiveBindingAndDeniedScope(t *testing.T) {
	notes, groups := sampleCatalog()
	budget := baseline.DefaultBudget()

	// Standalone EvaluateHits works when unbound, and rejects when view-bound.
	plcStandalone, err := baseline.NewPrivateLC(budget)
	if err != nil {
		t.Fatal(err)
	}
	if plcStandalone.Kind() != baseline.ArmPrivateLC {
		t.Fatalf("unexpected kind: %s", plcStandalone.Kind())
	}
	if _, err := plcStandalone.Evaluate(t.Context(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState on unbound PrivateLC.Evaluate, got %v", err)
	}
	repPLC, err := plcStandalone.EvaluateHits(t.Context(), "Cobalt", notes[:1], baseline.DefaultCheckEvaluator)
	if err != nil || !repPLC.Passed || repPLC.CallsUsed != 2 {
		t.Fatalf("unexpected standalone PrivateLC report: %+v (%v)", repPLC, err)
	}
	if plcStandalone.Usage().CallsUsed != 2 {
		t.Fatalf("unexpected PrivateLC usage: %+v", plcStandalone.Usage())
	}

	gStandalone, err := baseline.NewSparseGDNLCe05(budget)
	if err != nil {
		t.Fatal(err)
	}
	if gStandalone.Kind() != baseline.ArmSparseGDNLCe05 ||
		!gStandalone.HasDirectedEdge(baseline.CheckDepth, baseline.CheckNoise) ||
		gStandalone.HasDirectedEdge(baseline.CheckNoise, baseline.CheckView360) {
		t.Fatalf("unexpected SparseGDNLCe05 edge metadata")
	}
	repG, err := gStandalone.EvaluateHits(t.Context(), "Cobalt", notes[:1], baseline.DefaultCheckEvaluator)
	if err != nil || repG.CrossExchanges != 4 || gStandalone.Usage().CallsUsed != 8 {
		t.Fatalf("unexpected standalone SparseGDNLCe05 report: %+v usage=%+v (%v)", repG, gStandalone.Usage(), err)
	}

	// Opening frozen baselines on an adaptive (FixedArm) scope and checking ErrDenied on ungranted scopes.
	c := engine.New()
	if _, err := c.Publish("eval/keys", 0, []byte(`{"answer":"SECRET"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := adaptive.Start(c, testScope, notes, groups, true); err != nil {
		t.Fatal(err)
	}
	v, err := c.View(testScope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := baseline.OpenPrivateLC(v, "eval/keys", budget); !errors.Is(err, engine.ErrDenied) {
		t.Fatalf("expected ErrDenied opening PrivateLC on eval/keys, got %v", err)
	}
	if _, err := baseline.OpenSparseGDNLCe05(v, "eval/keys", budget); !errors.Is(err, engine.ErrDenied) {
		t.Fatalf("expected ErrDenied opening SparseGDNLCe05 on eval/keys, got %v", err)
	}
	if _, err := baseline.OpenRepeatedReader(v, "eval/keys", 3, budget); !errors.Is(err, engine.ErrDenied) {
		t.Fatalf("expected ErrDenied opening RepeatedReader on eval/keys, got %v", err)
	}

	plcAdaptive, err := baseline.OpenPrivateLC(v, testScope, budget)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plcAdaptive.EvaluateHits(t.Context(), "Cobalt", notes[:1], baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on view-bound PrivateLC.EvaluateHits, got %v", err)
	}
	repAdap, err := plcAdaptive.Evaluate(t.Context(), "Cobalt", allIDs(), 2, baseline.DefaultCheckEvaluator)
	if err != nil || len(repAdap.Hits) != 2 {
		t.Fatalf("expected 2 fixed-link hits via adaptive-bound PrivateLC, got %+v (%v)", repAdap.Hits, err)
	}

	gAdaptive, err := baseline.OpenSparseGDNLCe05(v, testScope, budget)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gAdaptive.EvaluateHits(t.Context(), "Cobalt", notes[:1], baseline.DefaultCheckEvaluator); !errors.Is(err, baseline.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on view-bound SparseGDNLCe05.EvaluateHits, got %v", err)
	}

	rrAdaptive, err := baseline.OpenRepeatedReader(v, testScope, 3, budget)
	if err != nil {
		t.Fatal(err)
	}
	if rrAdaptive.Kind() != baseline.ArmRepeatedReader || rrAdaptive.CallsPerRead() != 3 {
		t.Fatalf("unexpected RepeatedReader metadata: %s %d", rrAdaptive.Kind(), rrAdaptive.CallsPerRead())
	}
	if _, err := rrAdaptive.ReadVoteWithEvidence(t.Context(), "Cobalt", notes[:1], func(_ context.Context, _ int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		return baseline.ReaderResponse{Answer: "River Amber"}, nil
	}); !errors.Is(err, baseline.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on view-bound RepeatedReader.ReadVoteWithEvidence, got %v", err)
	}
	voteRes, err := rrAdaptive.ReadVote(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, _ int, _ string, ev []catalog.Note) (baseline.ReaderResponse, error) {
		return baseline.ReaderResponse{Answer: "River Amber", CitedIDs: []string{ev[0].ID, ev[1].ID}, Bytes: 12}, nil
	})
	if err != nil || voteRes.Abstain || rrAdaptive.Usage().CallsUsed != 3 || rrAdaptive.Usage().BytesUsed != 36 {
		t.Fatalf("unexpected RepeatedReader adaptive vote: %+v usage=%+v (%v)", voteRes, rrAdaptive.Usage(), err)
	}
}

func TestFrozenBaselinesConcurrentBudgetExhaustion(t *testing.T) {
	v, _ := openView(t)

	t.Run("PrivateLC atomic concurrent call cap", func(t *testing.T) {
		budget := baseline.DefaultBudget()
		budget.MaxCalls = 2 // Exactly 1 PrivateLC evaluation (L+C = 2 calls).
		plc, err := baseline.OpenPrivateLC(v, testScope, budget)
		if err != nil {
			t.Fatal(err)
		}
		var invocations atomic.Int32
		const workers = 8
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				<-start
				_, err := plc.Evaluate(context.Background(), "Cobalt", allIDs(), 2, func(ctx context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
					invocations.Add(1)
					return baseline.DefaultCheckEvaluator(ctx, in)
				})
				errs <- err
			})
		}
		close(start)
		wg.Wait()
		close(errs)

		wins := 0
		for err := range errs {
			if err == nil {
				wins++
			} else if !errors.Is(err, baseline.ErrBudget) {
				t.Fatalf("unexpected PrivateLC race error: %v", err)
			}
		}
		if wins != 1 || invocations.Load() != 2 || plc.Usage().CallsUsed != 2 {
			t.Fatalf("expected 1 win / 2 invocations / CallsUsed=2, got wins=%d inv=%d usage=%+v",
				wins, invocations.Load(), plc.Usage())
		}
	})

	t.Run("RepeatedReader atomic concurrent call cap", func(t *testing.T) {
		budget := baseline.DefaultBudget()
		budget.MaxCalls = 3 // Exactly 1 RepeatedReader vote of 3 calls.
		rr, err := baseline.OpenRepeatedReader(v, testScope, 3, budget)
		if err != nil {
			t.Fatal(err)
		}
		var invocations atomic.Int32
		const workers = 8
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				<-start
				_, err := rr.ReadVote(context.Background(), "Cobalt", allIDs(), 2, func(_ context.Context, _ int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
					invocations.Add(1)
					return baseline.ReaderResponse{Answer: "River Amber", CitedIDs: []string{"a1"}, Bytes: 8}, nil
				})
				errs <- err
			})
		}
		close(start)
		wg.Wait()
		close(errs)

		wins := 0
		for err := range errs {
			if err == nil {
				wins++
			} else if !errors.Is(err, baseline.ErrBudget) {
				t.Fatalf("unexpected RepeatedReader race error: %v", err)
			}
		}
		if wins != 1 || invocations.Load() != 3 || rr.Usage().CallsUsed != 3 {
			t.Fatalf("expected 1 win / 3 invocations / CallsUsed=3, got wins=%d inv=%d usage=%+v",
				wins, invocations.Load(), rr.Usage())
		}
	})

	t.Run("SparseGDNLCe05 atomic concurrent call cap", func(t *testing.T) {
		budget := baseline.DefaultBudget()
		budget.MaxCalls = 8 // Exactly 1 SparseGDNLCe05 evaluation (4 checks + 4 challenges = 8 calls).
		gdn, err := baseline.OpenSparseGDNLCe05(v, testScope, budget)
		if err != nil {
			t.Fatal(err)
		}
		var invocations atomic.Int32
		const workers = 8
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				<-start
				_, err := gdn.Evaluate(context.Background(), "Cobalt", allIDs(), 2, func(ctx context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
					invocations.Add(1)
					return baseline.DefaultCheckEvaluator(ctx, in)
				})
				errs <- err
			})
		}
		close(start)
		wg.Wait()
		close(errs)

		wins := 0
		for err := range errs {
			if err == nil {
				wins++
			} else if !errors.Is(err, baseline.ErrBudget) {
				t.Fatalf("unexpected SparseGDNLCe05 race error: %v", err)
			}
		}
		if wins != 1 || invocations.Load() != 8 || gdn.Usage().CallsUsed != 8 {
			t.Fatalf("expected 1 win / 8 invocations / CallsUsed=8, got wins=%d inv=%d usage=%+v",
				wins, invocations.Load(), gdn.Usage())
		}
	})
}

func TestFrozenBaselinesByteAndCallOverflowProtection(t *testing.T) {
	v, _ := openView(t)

	// PrivateLC: Bytes=1 then Bytes=math.MaxInt on 50-byte budget returns ErrBudget and keeps BytesUsed=1.
	b := baseline.DefaultBudget()
	b.MaxCalls = 10
	b.MaxBytes = 50
	plc, err := baseline.OpenPrivateLC(v, testScope, b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plc.Evaluate(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
		bytesVal := 0
		if in.Check == baseline.CheckLateral {
			bytesVal = 1
		}
		return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: bytesVal}, nil
	}); err != nil {
		t.Fatalf("PrivateLC call 1 failed: %v", err)
	}
	if _, err := plc.Evaluate(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, in baseline.CheckInput) (baseline.CheckOutcome, error) {
		return baseline.CheckOutcome{Check: in.Check, Passed: true, Bytes: math.MaxInt}, nil
	}); !errors.Is(err, baseline.ErrBudget) {
		t.Fatalf("PrivateLC expected ErrBudget on math.MaxInt after Bytes=1, got %v", err)
	}
	if u := plc.Usage(); u.BytesUsed != 1 {
		t.Fatalf("PrivateLC expected BytesUsed=1, got %+v", u)
	}

	// RepeatedReader: Bytes=1 then Bytes=math.MaxInt on 50-byte budget returns ErrBudget and preserves non-overflowed BytesUsed.
	rr, err := baseline.OpenRepeatedReader(v, testScope, 2, b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rr.ReadVote(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, idx int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		bytesVal := 0
		if idx == 0 {
			bytesVal = 1
		}
		return baseline.ReaderResponse{Answer: "River Amber", CitedIDs: []string{"a1"}, Bytes: bytesVal}, nil
	}); err != nil {
		t.Fatalf("RepeatedReader call 1 failed: %v", err)
	}
	if _, err := rr.ReadVote(t.Context(), "Cobalt", allIDs(), 2, func(_ context.Context, idx int, _ string, _ []catalog.Note) (baseline.ReaderResponse, error) {
		return baseline.ReaderResponse{Answer: "River Amber", CitedIDs: []string{"a1"}, Bytes: math.MaxInt}, nil
	}); !errors.Is(err, baseline.ErrBudget) {
		t.Fatalf("RepeatedReader expected ErrBudget on math.MaxInt after Bytes=1, got %v", err)
	}
	if u := rr.Usage(); u.BytesUsed != 1 {
		t.Fatalf("RepeatedReader expected BytesUsed=1, got %+v", u)
	}
}
