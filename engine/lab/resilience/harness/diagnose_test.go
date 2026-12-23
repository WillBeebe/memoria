package harness_test

import (
	"slices"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
	"github.com/WillBeebe/memoria/engine/links"
)

func TestClassifierDistinguishesAllModes(t *testing.T) {
	cases := []struct {
		name    string
		outcome harness.PracticeOutcome
		want    harness.DiagnosisKind
	}{
		{
			name: "unobserved",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q1",
				Question:        "What depth hit rock?",
				ExpectedAnswer:  "61 metres",
				RequiredSources: []string{"x524", "x496"},
				Observed:        false,
			},
			want: harness.DiagUnobserved,
		},
		{
			name: "late_answer_deadline",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q2",
				Question:        "How long is cheese aged?",
				ExpectedAnswer:  "seven weeks",
				RequiredSources: []string{"x273", "x694"},
				RetrievedIDs:    []string{"x273", "x694"},
				CitedIDs:        []string{"x273", "x694"},
				ReleasedAnswer:  "seven weeks",
				Observed:        true,
				SettledTick:     15,
				DeadlineTick:    12,
			},
			want: harness.DiagLateAnswer,
		},
		{
			name: "late_answer_flag",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q2b",
				Question:        "How long?",
				ExpectedAnswer:  "nine days",
				RequiredSources: []string{"x921", "x183"},
				RetrievedIDs:    []string{"x921"},
				Observed:        true,
				Late:            true,
			},
			want: harness.DiagLateAnswer,
		},
		{
			name: "missed_retrieval_single",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q3",
				Question:        "Who illustrated the Moon?",
				ExpectedAnswer:  "Risa Vale",
				RequiredSources: []string{"x375"},
				RetrievedIDs:    []string{"x054", "x983"},
				Observed:        true,
			},
			want: harness.DiagMissedRetrieval,
		},
		{
			name: "missed_retrieval_join_both_missing",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q4",
				Question:        "Which mineral forms the deposit?",
				ExpectedAnswer:  "native sulfur",
				RequiredSources: []string{"x704", "x503"},
				RetrievedIDs:    []string{"n001", "n002"},
				Observed:        true,
			},
			want: harness.DiagMissedRetrieval,
		},
		{
			name: "failed_join_anchor_only",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q5",
				Question:        "How long does the dairy age its all-sheep cheese?",
				ExpectedAnswer:  "seven weeks",
				RequiredSources: []string{"x273", "x694"},
				RetrievedIDs:    []string{"x273", "x375"},
				Observed:        true,
			},
			want: harness.DiagFailedJoin,
		},
		{
			name: "wrong_field_span_mismatch",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q6",
				Question:        "Flow rate at Marble Otter?",
				ExpectedAnswer:  "14 litres per minute",
				RequiredSources: []string{"x376", "x964"},
				RetrievedIDs:    []string{"x376", "x964"},
				CitedIDs:        []string{"x376", "x964"},
				ReleasedAnswer:  "14",
				Observed:        true,
			},
			want: harness.DiagWrongField,
		},
		{
			name: "wrong_field_incomplete_citation",
			outcome: harness.PracticeOutcome{
				QuestionID:       "q7",
				Question:         "How long does the dairy age its all-sheep cheese?",
				ExpectedAnswer:   "seven weeks",
				RequiredSources:  []string{"x273", "x694"},
				RetrievedIDs:     []string{"x273", "x694"},
				CitedIDs:         []string{"x694"},
				ReleasedAnswer:   "seven weeks",
				Observed:         true,
				RequireCitations: true,
			},
			want: harness.DiagWrongField,
		},
		{
			name: "ok_full_grounded",
			outcome: harness.PracticeOutcome{
				QuestionID:       "q8",
				Question:         "What coating is on Garnet Lark?",
				ExpectedAnswer:   "protected silver",
				RequiredSources:  []string{"x314", "x929"},
				RetrievedIDs:     []string{"x314", "x929"},
				CitedIDs:         []string{"x929", "x314"},
				ReleasedAnswer:   "  Protected   Silver ",
				Observed:         true,
				SettledTick:      4,
				DeadlineTick:     12,
				RequireCitations: true,
			},
			want: harness.DiagOK,
		},
		{
			name: "ok_retrieval_only_mode",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q8b",
				Question:        "Which locker held Jon's camera?",
				RequiredSources: []string{"n049", "n164"},
				RetrievedIDs:    []string{"n049", "n164"},
				Observed:        true,
			},
			want: harness.DiagOK,
		},
		{
			name: "wrong_field_retrieval_only_missing_required_citation",
			outcome: harness.PracticeOutcome{
				QuestionID:       "q8c",
				Question:         "Which locker held Jon's camera?",
				RequiredSources:  []string{"n049", "n164"},
				RetrievedIDs:     []string{"n049", "n164"},
				Observed:         true,
				RequireCitations: true,
			},
			want: harness.DiagWrongField,
		},
		{
			name: "abstained_safe",
			outcome: harness.PracticeOutcome{
				QuestionID: "q9",
				Question:   "Which species of moth visits the orchid?",
				Observed:   true,
			},
			want: harness.DiagAbstainedSafe,
		},
		{
			name: "false_answer_on_unsupported",
			outcome: harness.PracticeOutcome{
				QuestionID:     "q10",
				Question:       "Which species of moth visits the orchid?",
				RetrievedIDs:   []string{"x135", "x779"},
				CitedIDs:       []string{"x135"},
				ReleasedAnswer: "Briar Bell",
				Observed:       true,
			},
			want: harness.DiagFalseAnswer,
		},
		{
			name: "failed_reader_with_sources_retrieved",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q11",
				Question:        "How long is cheese aged?",
				ExpectedAnswer:  "seven weeks",
				RequiredSources: []string{"x273", "x694"},
				RetrievedIDs:    []string{"x273", "x694"},
				CitedIDs:        []string{"x273", "x694"},
				ReleasedAnswer:  "seven weeks",
				Observed:        true,
				Failed:          true,
			},
			want: harness.DiagWrongField,
		},
		{
			name: "failed_reader_retrieval_only",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q12",
				Question:        "Retrieval only fail",
				RequiredSources: []string{"x273", "x694"},
				RetrievedIDs:    []string{"x273", "x694"},
				Observed:        true,
				Failed:          true,
			},
			want: harness.DiagWrongField,
		},
		{
			name: "three_source_partial_join",
			outcome: harness.PracticeOutcome{
				QuestionID:      "q13",
				Question:        "Three source question",
				ExpectedAnswer:  "ans",
				RequiredSources: []string{"n1", "n2", "n3"},
				RetrievedIDs:    []string{"n1", "n2"},
				Observed:        true,
			},
			want: harness.DiagFailedJoin,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := harness.ClassifyOne(tc.outcome)
			if got.Kind != tc.want {
				t.Fatalf("ClassifyOne(%s) = %q, want %q (full=%+v)", tc.name, got.Kind, tc.want, got)
			}
			if got.QuestionHash == "" || len(got.QuestionHash) != 16 {
				t.Fatalf("expected 16-hex QuestionHash, got %q", got.QuestionHash)
			}
		})
	}
}

func TestClassifierDeterministicSuccessSamplingAndConcurrency(t *testing.T) {
	var wave []harness.PracticeOutcome
	for i := range 20 {
		if i%5 == 0 {
			wave = append(wave, harness.PracticeOutcome{
				QuestionID:      string(rune('a' + i)),
				Question:        "miss query",
				ExpectedAnswer:  "ans",
				RequiredSources: []string{"n1", "n2"},
				RetrievedIDs:    []string{"n1"},
				Observed:        true,
			})
		} else if i%2 == 0 {
			wave = append(wave, harness.PracticeOutcome{
				QuestionID:   string(rune('a' + i)),
				Question:     "unsupported query",
				Observed:     true,
				SettledTick:  2,
				DeadlineTick: 12,
			})
		} else {
			wave = append(wave, harness.PracticeOutcome{
				QuestionID:      string(rune('a' + i)),
				Question:        "ok query",
				ExpectedAnswer:  "exact",
				RequiredSources: []string{"n1"},
				RetrievedIDs:    []string{"n1"},
				CitedIDs:        []string{"n1"},
				ReleasedAnswer:  "exact",
				Observed:        true,
			})
		}
	}

	c1 := harness.NewClassifier(0.5, 1, 2)
	c2 := harness.NewClassifier(0.5, 1, 2)
	cOther := harness.NewClassifier(0.5, 99, 100)
	cZero := harness.NewClassifier(0.0, 1, 2)
	cAll := harness.NewClassifier(1.0, 1, 2)

	r1 := c1.ClassifyWave(wave)
	r2 := c2.ClassifyWave(wave)
	rOther := cOther.ClassifyWave(wave)
	rZero := cZero.ClassifyWave(wave)
	rAll := cAll.ClassifyWave(wave)

	if len(r1.Misses) != 4 || len(rZero.Misses) != 4 || len(rAll.Misses) != 4 {
		t.Fatalf("all misses must always be retained: r1=%d rZero=%d rAll=%d", len(r1.Misses), len(rZero.Misses), len(rAll.Misses))
	}
	if len(rZero.SampledSuccesses) != 0 || len(rAll.SampledSuccesses) != 16 {
		t.Fatalf("boundary sample rates failed: zero=%d all=%d", len(rZero.SampledSuccesses), len(rAll.SampledSuccesses))
	}
	if len(r1.SampledSuccesses) == 0 || len(r1.SampledSuccesses) == 16 {
		t.Fatalf("expected partial success sample at rate=0.5, got %d", len(r1.SampledSuccesses))
	}
	var ids1, ids2, idsOther []string
	for _, d := range r1.SampledSuccesses {
		ids1 = append(ids1, d.QuestionID)
	}
	for _, d := range r2.SampledSuccesses {
		ids2 = append(ids2, d.QuestionID)
	}
	for _, d := range rOther.SampledSuccesses {
		idsOther = append(idsOther, d.QuestionID)
	}
	if !slices.Equal(ids1, ids2) {
		t.Fatalf("identical seeds diverged: %v vs %v", ids1, ids2)
	}
	if slices.Equal(ids1, idsOther) {
		t.Fatalf("distinct seeds produced identical sample: %v", ids1)
	}

	// Race test concurrent ClassifyWave calls on a shared Classifier.
	shared := harness.NewClassifier(0.5, 7, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			rep := shared.ClassifyWave(wave)
			if rep.Total != len(wave) || len(rep.Misses) != 4 {
				t.Errorf("unexpected concurrent report: %+v", rep)
			}
		})
	}
	wg.Wait()
}

func TestSuggestEditsFromDiagnosis(t *testing.T) {
	notes, groups := testNotesAndGroups()
	host, err := harness.NewWaveHost("resilience/suggest", notes, groups, harness.WithInitialLinks([]harness.Link{
		{Edge: links.Edge{A: "a1", B: "a2", Kind: "direct", DF: 2}, Confirmed: true},
		{Edge: links.Edge{A: "a2", B: "b3", Kind: "direct", DF: 2}, Confirmed: false},
	}))
	if err != nil {
		t.Fatal(err)
	}
	state := host.State()
	misses := []harness.Diagnosis{
		{Kind: harness.DiagUnobserved, RequiredSources: []string{"a3", "b3"}},
		{Kind: harness.DiagFailedJoin, RequiredSources: []string{"a1", "b1"}, RetrievedIDs: []string{"a1", "a2"}, MissingSources: []string{"b1"}},
		{Kind: harness.DiagMissedRetrieval, RequiredSources: []string{"a3", "b3"}},
		{Kind: harness.DiagLateAnswer},
		{Kind: harness.DiagFalseAnswer, RetrievedIDs: []string{"a2", "b3"}},
	}
	edits := harness.SuggestEdits(state, misses)
	// Expected: redirect_link (a1: a2->b1), add_link (a3,b3), set_stale_ttl (24), delete_link (a1,a2). Unobserved skipped.
	var ops []harness.EditOp
	for _, e := range edits {
		ops = append(ops, e.Op)
	}
	want := []harness.EditOp{harness.OpRedirectLink, harness.OpAddLink, harness.OpSetStaleTTL, harness.OpDeleteLink}
	if !slices.Equal(ops, want) {
		t.Fatalf("SuggestEdits ops = %v, want %v (edits=%+v)", ops, want, edits)
	}
}
