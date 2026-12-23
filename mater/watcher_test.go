package mater

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	materrt "github.com/WillBeebe/mater"
)

const (
	pinFirst  = "7cd14ecc0c8ea67696f491fdfcd4a08654ec0b91e50cb087bff6e51477417dbf"
	pinSecond = "798280f7923e1fa61cb5ec0323d2cb353987d81cbd773138079f26da4bc3b023"
)

func testdataRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "bank", "testdata")
}

func startWatcher(t *testing.T, w *Watcher) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		done <- w.Run(context.Background())
	}()
	synctest.Wait()
	t.Cleanup(func() {
		if err := w.Drain(context.Background()); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}

func TestConfigValidationErrorPath(t *testing.T) {
	lim := DefaultLimits()
	bad := []Config{
		{Room: "test", X: 1, Y: 2, Limits: lim},
		{Root: os.DirFS(testdataRoot(t)), Room: "", X: 1, Y: 2, Limits: lim},
		{Root: os.DirFS(testdataRoot(t)), Room: "test", X: -1, Y: 2, Limits: lim},
		{Root: os.DirFS(testdataRoot(t)), Room: "test", X: 1, Y: 3, Limits: lim},
		{Root: os.DirFS(testdataRoot(t)), Room: "test", X: 1, Y: 2, Limits: materrt.Limits{MaxItems: 1, MaxBytes: 128, PassTimeout: time.Second, Reconcile: time.Minute, Yield: time.Millisecond}},
	}
	for i, cfg := range bad {
		if _, err := NewWatcher(cfg); err == nil {
			t.Fatalf("case %d: expected validation error", i)
		}
	}
}

func TestP01StaleForecastRejectedWith100CoalescedSignals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lim := DefaultLimits()
		cfg := Config{
			Root:   os.DirFS(testdataRoot(t)),
			Tenant: "demo",
			Room:   "test",
			X:      1,
			Y:      2,
			Limits: lim,
		}
		resume := make(chan struct{})
		passes := 0
		w, err := newWatcherWithReducer(cfg, func(in queryInput) (Forecast, error) {
			f, err := reduceForecast(in)
			passes++
			if passes == 1 {
				if f.Prediction != "C" || f.Counts != [3]int{0, 0, 12} {
					t.Errorf("unexpected pass 1 forecast: %+v", f)
				}
				<-resume
			}
			return f, err
		})
		if err != nil {
			t.Fatal(err)
		}

		w.Approve(pinFirst)
		startWatcher(t, w)

		// Replace approval mid-pass and fire 99 more coalesced signals (100 total).
		w.Approve(pinSecond)
		for range 99 {
			go w.Signal()
		}
		synctest.Wait()
		if passes != 1 {
			t.Fatalf("expected serialized pass count 1 while blocked, got %d", passes)
		}

		close(resume)
		synctest.Wait()
		if _, ok := w.Current(); ok || len(w.Published()) != 0 {
			t.Fatal("stale pass 1 forecast must never publish")
		}

		time.Sleep(2 * lim.Yield)
		synctest.Wait()

		got, ok := w.Current()
		if !ok || got.Pin != pinSecond || got.Counts != [3]int{0, 12, 12} || got.Reason != "tie" || got.Prediction != "" || passes != 2 {
			t.Fatalf("unexpected converged forecast: %+v ok=%v passes=%d", got, ok, passes)
		}
		rawJSON, err := json.Marshal(got)
		if err != nil || !strings.Contains(string(rawJSON), `"prediction":null`) {
			t.Fatalf("expected null prediction in JSON, got %s err=%v", rawJSON, err)
		}
	})
}

func TestP02DamagedSnapshotAbstentionAndPinOnlyDiscipline(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(testdataRoot(t), "test", pinFirst+".json"))
	if err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		// MapFS intentionally embeds an altered snapshot under pinSecond and a mutable test/current pointer.
		tampered := strings.Replace(string(raw), ",12,0,", ",0,12,", 1)
		root := fstest.MapFS{
			"test/" + pinFirst + ".json":  {Data: raw},
			"test/" + pinSecond + ".json": {Data: []byte(tampered)},
			"test/current":                {Data: []byte(pinFirst)},
		}
		w, err := NewWatcher(Config{
			Root:   root,
			Tenant: "demo",
			Room:   "test",
			X:      1,
			Y:      2,
			Limits: DefaultLimits(),
		})
		if err != nil {
			t.Fatal(err)
		}

		// Design-B: approving "current" must fail closed as unavailable, never reading test/current.
		w.Approve("current")
		startWatcher(t, w)
		gotCur, ok := w.Current()
		if !ok || gotCur.Reason != "unavailable" || gotCur.Prediction != "" {
			t.Fatalf("watcher followed mutable current pointer: %+v ok=%v", gotCur, ok)
		}

		// Approve valid snapshot first.
		w.Approve(pinFirst)
		synctest.Wait()
		gotA, ok := w.Current()
		if !ok || gotA.Prediction != "C" || gotA.Reason != "leader" {
			t.Fatalf("expected valid forecast C, got %+v ok=%v", gotA, ok)
		}

		// Switch to damaged snapshot: must synchronously clear C and abstain explicitly.
		w.Approve(pinSecond)
		if _, cleared := w.Current(); cleared {
			t.Fatal("Approve must clear old forecast synchronously before refresh")
		}
		synctest.Wait()
		gotDamaged, ok := w.Current()
		if !ok || gotDamaged.Pin != pinSecond || gotDamaged.Reason != "unavailable" || gotDamaged.Prediction != "" {
			t.Fatalf("damaged snapshot must yield explicit abstention, got %+v ok=%v", gotDamaged, ok)
		}

		// Empty pin revokes access synchronously and stays idle.
		w.Approve("")
		synctest.Wait()
		if f, ok := w.Current(); ok || f != (Forecast{}) {
			t.Fatalf("empty pin revocation failed to clear forecast: %+v ok=%v", f, ok)
		}
	})
}

func TestP03ReconcileRecoversMissedSignal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lim := DefaultLimits()
		lim.Reconcile = 5 * time.Second
		w, err := NewWatcher(Config{
			Root:   os.DirFS(testdataRoot(t)),
			Tenant: "demo",
			Room:   "test",
			X:      1,
			Y:      2,
			Limits: lim,
		})
		if err != nil {
			t.Fatal(err)
		}
		startWatcher(t, w)

		// Set desired pin without calling Signal() to simulate a missed wakeup hint.
		w.view.ApproveSilent(pinFirst)
		synctest.Wait()
		if _, ok := w.Current(); ok {
			t.Fatal("forecast appeared before missed-signal reconciliation")
		}

		// Periodic reconciliation recovers the missed hint once Reconcile elapses.
		time.Sleep(lim.Reconcile)
		synctest.Wait()
		got, ok := w.Current()
		if !ok || got.Pin != pinFirst || got.Prediction != "C" || got.Reason != "leader" {
			t.Fatalf("reconcile did not recover missed signal: %+v ok=%v", got, ok)
		}
	})
}

func TestWatcherRaceAndZeroModelCalls(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	lim := DefaultLimits()
	lim.Reconcile = 50 * time.Millisecond
	w, err := NewWatcher(Config{
		Root:   os.DirFS(testdataRoot(t)),
		Tenant: "demo",
		Room:   "test",
		X:      1,
		Y:      2,
		Limits: lim,
	})
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		done <- w.Run(ctx)
	}()

	pins := []string{pinFirst, pinSecond, "", pinFirst, "0000000000000000000000000000000000000000000000000000000000000000", pinSecond}
	for _, p := range pins {
		w.Approve(p)
		_, _ = w.Current()
		w.Signal()
		time.Sleep(2 * time.Millisecond)
	}

	if err := w.Drain(ctx); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("Run: %v", err)
	}
}
