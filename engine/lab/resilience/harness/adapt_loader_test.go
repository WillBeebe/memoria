package harness_test

import (
	"os"
	"testing"
	"testing/fstest"

	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
	"github.com/WillBeebe/memoria/engine/model"
)

func TestLoadAdaptFromRepoFSAndClassifyObserved(t *testing.T) {
	root := os.DirFS("../../adapt")
	ds, err := harness.LoadAdapt(root)
	if err != nil {
		t.Fatalf("LoadAdapt(../../adapt): %v", err)
	}
	if len(ds.Notes) != 168 {
		t.Fatalf("notes = %d, want 168", len(ds.Notes))
	}
	if len(ds.InitialRevisions) != 4 || len(ds.InitialGroups) != 162 {
		t.Fatalf("initial revisions=%d groups=%d, want 4/162", len(ds.InitialRevisions), len(ds.InitialGroups))
	}
	if len(ds.Practice) != 4 || len(ds.ParaphrasePractice) != 4 {
		t.Fatalf("practice waves: %d / %d", len(ds.Practice), len(ds.ParaphrasePractice))
	}
	if len(ds.Probes) != 5 || len(ds.ParaphraseProbes) != 5 {
		t.Fatalf("probe panels: %d / %d", len(ds.Probes), len(ds.ParaphraseProbes))
	}
	if len(ds.ChallengeNotes) != 48 || len(ds.ChallengeProbes) != 32 {
		t.Fatalf("challenge notes=%d probes=%d, want 48/32", len(ds.ChallengeNotes), len(ds.ChallengeProbes))
	}
	if ds.ChallengeIntake == nil || len(ds.ChallengeRooms["step4"]) == 0 {
		t.Fatalf("missing optional challenge extended fixtures")
	}

	// SanitizeQuestions must strip answer keys and sources.
	sanitized := harness.SanitizeQuestions(ds.Practice[0])
	if len(sanitized) != 14 || sanitized[0] == "" {
		t.Fatalf("unexpected sanitized batch: %d", len(sanitized))
	}

	// End-to-end WaveHost + fixed-links equal-cost control + Classifier + SelectionGate on paraphrase practice.
	flatHost, err := harness.NewWaveHost("resilience/adapt-flat", ds.Notes, ds.InitialGroups)
	if err != nil {
		t.Fatal(err)
	}
	fixedControl, err := harness.NewWaveHost("resilience/adapt-fixed", ds.Notes, ds.InitialGroups, harness.WithFixedLinks())
	if err != nil {
		t.Fatal(err)
	}

	fv, err := flatHost.View("resilience/adapt-flat")
	if err != nil {
		t.Fatal(err)
	}
	flatReader, err := flatHost.Open(fv, "resilience/adapt-flat")
	if err != nil {
		t.Fatal(err)
	}

	cv, err := fixedControl.View("resilience/adapt-fixed")
	if err != nil {
		t.Fatal(err)
	}
	ctrlReader, err := fixedControl.Open(cv, "resilience/adapt-fixed")
	if err != nil {
		t.Fatal(err)
	}

	// Run paraphrase practice wave 1 through flatReader and classify misses.
	var wave1Outcomes []harness.PracticeOutcome
	for i, q := range ds.ParaphrasePractice[0] {
		hits, err := flatReader.Search(q.Question, flatReader.AllIDs(), 2)
		if err != nil {
			t.Fatal(err)
		}
		var ret []string
		for _, h := range hits {
			ret = append(ret, h.ID)
		}
		wave1Outcomes = append(wave1Outcomes, harness.PracticeOutcome{
			QuestionID:      string(rune('0' + i)),
			Question:        q.Question,
			RequiredSources: q.Sources,
			RetrievedIDs:    ret,
			Observed:        true,
		})
	}
	clf := harness.NewClassifier(0.5, 1, 2)
	rep := clf.ClassifyWave(wave1Outcomes)
	if rep.Counts[harness.DiagFailedJoin] == 0 {
		t.Fatalf("expected failed_join misses on paraphrase wave 1 under flat search, got %+v", rep.Counts)
	}
	edits := harness.SuggestEdits(flatHost.State(), rep.Misses)
	if len(edits) == 0 {
		t.Fatal("expected suggested edits from paraphrase wave 1 misses")
	}

	// Evaluate candidate vs parent vs equal-cost control on probe panel 1.
	parentMetrics, err := harness.EvaluateRetrieval(flatReader, "probe-1", ds.ParaphraseProbes[0], flatReader.AllIDs(), 2)
	if err != nil {
		t.Fatal(err)
	}
	ctrlMetrics, err := harness.EvaluateRetrieval(ctrlReader, "probe-1", ds.ParaphraseProbes[0], ctrlReader.AllIDs(), 2)
	if err != nil {
		t.Fatal(err)
	}

	// Apply suggested edits directly on a clone / WaveHost and inspect gate behavior.
	candState, _, err := harness.ApplyEdits(flatHost.State(), edits)
	if err != nil {
		t.Fatal(err)
	}
	candHost, err := harness.NewWaveHost("resilience/cand", candState.Notes, candState.Rooms, harness.WithInitialLinks(candState.Links))
	if err != nil {
		t.Fatal(err)
	}
	candView, _ := candHost.View("resilience/cand")
	candReader, err := candHost.Open(candView, "resilience/cand")
	if err != nil {
		t.Fatal(err)
	}
	candMetrics, err := harness.EvaluateRetrieval(candReader, "probe-1", ds.ParaphraseProbes[0], candReader.AllIDs(), 2)
	if err != nil {
		t.Fatal(err)
	}

	gate := harness.NewSelectionGate(harness.GateConfig{MaxPanelReuse: 1, MaxEditReuse: 2})
	dec := gate.Validate(harness.SelectionRequest{
		Before:      flatHost.State(),
		Edits:       edits,
		Parent:      parentMetrics,
		Control:     ctrlMetrics,
		Candidate:   candMetrics,
		Oscillation: flatHost.OscillationTracker(),
	})
	// In paraphrase wave 1 with direct pair edits only (no generalization yet), candidate improves over flat
	// parent but typically stays below fixed-links equal-cost control -> gate must zero-claim abstain!
	if candMetrics.JoinsRecalled <= ctrlMetrics.JoinsRecalled {
		if dec.Accepted || dec.Action != harness.OpNoop || dec.ClaimedGain != 0 {
			t.Fatalf("expected zero-claim abstention when candidate (%d) <= control (%d), got %+v",
				candMetrics.JoinsRecalled, ctrlMetrics.JoinsRecalled, dec)
		}
		if _, err := flatHost.RecordAbstention(dec.Reason); err != nil {
			t.Fatal(err)
		}
	}

	// Verify real recorded observations in paraphrase/observed/reader.json yield ok, abstained_safe, false_answer, wrong_field, failed_join, missed_retrieval!
	obs, err := harness.LoadObserved(root, "paraphrase/observed/reader.json")
	if err != nil {
		t.Fatal(err)
	}
	probeByQ := map[string]harness.Question{}
	for _, panel := range ds.ParaphraseProbes {
		for _, q := range panel {
			probeByQ[q.Question] = q
		}
	}
	seenKinds := map[harness.DiagnosisKind]int{}
	for _, o := range obs {
		p := probeByQ[o.Question]
		var ret []string
		for _, h := range o.Hits {
			ret = append(ret, h.ID)
		}
		var ans model.Answer
		if o.Raw != nil && !o.Failed {
			ans = o.Raw.Supported(o.Hits)
		}
		d := harness.ClassifyOne(harness.PracticeOutcome{
			Question:         o.Question,
			ExpectedAnswer:   p.Answer,
			RequiredSources:  p.Sources,
			RetrievedIDs:     ret,
			CitedIDs:         ans.Sources,
			ReleasedAnswer:   ans.Text,
			Observed:         true,
			Failed:           o.Failed,
			RequireCitations: true,
		})
		seenKinds[d.Kind]++
	}
	for _, wantKind := range []harness.DiagnosisKind{
		harness.DiagAbstainedSafe,
		harness.DiagWrongField,
		harness.DiagFailedJoin,
		harness.DiagMissedRetrieval,
	} {
		if seenKinds[wantKind] == 0 {
			t.Fatalf("expected non-zero %s in paraphrase/observed/reader.json, got %+v", wantKind, seenKinds)
		}
	}
	t.Logf("paraphrase observed diagnoses: %+v", seenKinds)

	// Verify challenge observed has false_answer (from adapt README: orchid answer on moth question).
	chObs, err := harness.LoadObserved(root, "challenge/observed/reader.json")
	if err != nil {
		t.Fatal(err)
	}
	chProbeByQ := map[string]harness.Question{}
	for _, q := range ds.ChallengeProbes {
		chProbeByQ[q.Question] = q
	}
	chKinds := map[harness.DiagnosisKind]int{}
	for _, o := range chObs {
		p := chProbeByQ[o.Question]
		var ret []string
		for _, h := range o.Hits {
			ret = append(ret, h.ID)
		}
		var ans model.Answer
		if o.Raw != nil && !o.Failed {
			ans = o.Raw.Supported(o.Hits)
		} else if o.Proposal != nil && !o.Failed {
			ans = o.Proposal.Supported(o.Hits)
		}
		d := harness.ClassifyOne(harness.PracticeOutcome{
			Question:         o.Question,
			ExpectedAnswer:   p.Answer,
			RequiredSources:  p.Sources,
			RetrievedIDs:     ret,
			CitedIDs:         ans.Sources,
			ReleasedAnswer:   ans.Text,
			Observed:         true,
			RequireCitations: true,
		})
		chKinds[d.Kind]++
	}
	if chKinds[harness.DiagFalseAnswer] == 0 {
		t.Fatalf("expected false_answer in challenge/observed/reader.json, got %+v", chKinds)
	}

	reviews, err := harness.LoadReviews(root, "paraphrase/trained/reviews.json")
	if err != nil {
		t.Fatalf("LoadReviews(paraphrase/trained/reviews.json): %v", err)
	}
	if len(reviews) != 4 {
		t.Fatalf("reviews waves = %d, want 4", len(reviews))
	}
}

func TestLoadAdaptPortableMapFS(t *testing.T) {
	memFS := fstest.MapFS{
		"data/notes.json": &fstest.MapFile{
			Data: []byte(`[{"id":"n001","text":"Alpha River Bridge"},{"id":"n002","text":"River Bridge 1901"}]`),
		},
		"initial/rooms.json": &fstest.MapFile{
			Data: []byte(`[{"version":1,"proposals":[],"rooms":[{"name":"alpha","ids":["n001"]},{"name":"beta","ids":["n002"]}]}]`),
		},
		"data/practice.json": &fstest.MapFile{
			Data: []byte(`[[{"question":"When was Alpha's bridge built?","answer":"1901","sources":["n001","n002"]}]]`),
		},
		"data/probes.json": &fstest.MapFile{
			Data: []byte(`[[{"question":"Unknown?","answer":"","sources":[]}]]`),
		},
		"paraphrase/practice.json": &fstest.MapFile{
			Data: []byte(`[[{"question":"Year of Alpha's bridge?","answer":"1901","sources":["n001","n002"]}]]`),
		},
		"paraphrase/probes.json": &fstest.MapFile{
			Data: []byte(`[[{"question":"Unknown paraphrase?","answer":"","sources":[]}]]`),
		},
		"challenge/data/notes.json": &fstest.MapFile{
			Data: []byte(`[{"id":"x001","text":"Cedar Lake Ferry"}]`),
		},
		"challenge/data/probes.json": &fstest.MapFile{
			Data: []byte(`[{"question":"What is at Cedar Lake?","answer":"Ferry","sources":["x001"]}]`),
		},
	}

	ds, err := harness.LoadAdapt(memFS)
	if err != nil {
		t.Fatalf("LoadAdapt(MapFS): %v", err)
	}
	if len(ds.Notes) != 2 || len(ds.InitialGroups) != 2 || len(ds.ChallengeNotes) != 1 || len(ds.ChallengeProbes) != 1 {
		t.Fatalf("unexpected MapFS dataset dimensions: %+v", ds)
	}
	if _, err := harness.LoadAdapt(nil); err == nil {
		t.Fatal("expected error for nil fs.FS")
	}

	// Reject unknown source IDs in probes.
	badProbes := fstest.MapFS{}
	for k, v := range memFS {
		badProbes[k] = v
	}
	badProbes["data/probes.json"] = &fstest.MapFile{
		Data: []byte(`[[{"question":"Missing?","answer":"x","sources":["missing_id"]}]]`),
	}
	if _, err := harness.LoadAdapt(badProbes); err == nil {
		t.Fatal("expected error for unknown source ID in probes")
	}

	badDup := fstest.MapFS{}
	for k, v := range memFS {
		badDup[k] = v
	}
	badDup["data/probes.json"] = &fstest.MapFile{
		Data: []byte(`[[{"question":"Dup?","answer":"x","sources":["n001","n001"]}]]`),
	}
	if _, err := harness.LoadAdapt(badDup); err == nil {
		t.Fatal("expected error for duplicate source ID in probes")
	}

	badBlank := fstest.MapFS{}
	for k, v := range memFS {
		badBlank[k] = v
	}
	badBlank["data/probes.json"] = &fstest.MapFile{
		Data: []byte(`[[{"question":"  ","answer":"x","sources":["n001"]}]]`),
	}
	if _, err := harness.LoadAdapt(badBlank); err == nil {
		t.Fatal("expected error for blank question in probes")
	}

	if _, err := harness.LoadObserved(nil, "x"); err == nil {
		t.Fatal("expected error for nil fs.FS in LoadObserved")
	}
	if _, err := harness.LoadReviews(nil, "x"); err == nil {
		t.Fatal("expected error for nil fs.FS in LoadReviews")
	}
}
