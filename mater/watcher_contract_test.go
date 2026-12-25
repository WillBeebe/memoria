package mater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	materrt "github.com/WillBeebe/mater"
	"github.com/WillBeebe/mater/contracttest"
	"github.com/WillBeebe/memoria/bank"
)

func buildCanonicalBankSnapshot(t *testing.T, room string, prev *string, writers int, counts [27]int) (string, []byte) {
	t.Helper()
	ids := make([]string, writers)
	for i := range ids {
		ids[i] = fmt.Sprintf("writer-%06d", i)
	}
	regRaw, err := json.Marshal(ids)
	if err != nil {
		t.Fatalf("marshal registry: %v", err)
	}
	regSum := sha256.Sum256(regRaw)

	snap := struct {
		Schema   string  `json:"schema"`
		Group    string  `json:"group"`
		Previous *string `json:"previous"`
		Writers  int     `json:"writers"`
		Counts   [27]int `json:"counts"`
		Registry string  `json:"registry"`
	}{
		Schema:   bank.Schema,
		Group:    room,
		Previous: prev,
		Writers:  writers,
		Counts:   counts,
		Registry: hex.EncodeToString(regSum[:]),
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), raw
}

type watcherContractView struct {
	*Watcher
	realToLogical map[string]string
	logicalToReal map[string]string
	validPins     map[string]string
}

func (v *watcherContractView) Approve(pin string) {
	if realPin, ok := v.logicalToReal[pin]; ok {
		v.Watcher.Approve(realPin)
		return
	}
	v.Watcher.Approve(pin)
}

func (v *watcherContractView) ApproveSilent(pin string) {
	if realPin, ok := v.logicalToReal[pin]; ok {
		v.view.ApproveSilent(realPin)
		return
	}
	v.view.ApproveSilent(pin)
}

func (v *watcherContractView) Current() (string, string, bool, bool) {
	f, ok := v.Watcher.Current()
	if !ok {
		return "", "", false, false
	}
	logicalPin := f.Pin
	if lp, exists := v.realToLogical[f.Pin]; exists {
		logicalPin = lp
	}
	unavail := f.Reason == "unavailable"
	val := string(f.Prediction)
	if !unavail {
		if mapped, exists := v.validPins[logicalPin]; exists {
			val = mapped
		}
	}
	return logicalPin, val, unavail, true
}

// TestWatcherContractProjections verifies memoria/mater.Watcher against Mater's
// standard Projection conformance checks (P01-P04) while loading real canonical
// bank snapshots via bank.Open (backed by memoria/pinned in candidate mode).
func TestWatcherContractProjections(t *testing.T) {
	contracttest.Projections(t, contracttest.ProjectionHarness{
		NewView: func(t *testing.T, hooks contracttest.ProjectionHooks) contracttest.ProjectionView {
			t.Helper()
			const room = "contract-room"
			fs := fstest.MapFS{}
			logicalToReal := make(map[string]string)
			realToLogical := make(map[string]string)

			i := 0
			for logicalPin := range hooks.ValidPins {
				var counts [27]int
				counts[17] = 12 // X=1, Y=2 -> C leader
				if i%2 == 1 {
					counts[16] = 12 // X=1, Y=2 -> B/C tie
				}
				realPin, raw := buildCanonicalBankSnapshot(t, room, nil, 1+i%2, counts)
				fs[room+"/"+realPin+".json"] = &fstest.MapFile{Data: raw}
				logicalToReal[logicalPin] = realPin
				realToLogical[realPin] = logicalPin
				i++
			}
			dIdx := 0
			for damagedPin := range hooks.DamagedPins {
				var counts [27]int
				counts[15+dIdx%2] = 12 // distinct counts from ValidPins so realPin never collides
				realPin, raw := buildCanonicalBankSnapshot(t, room, nil, 1, counts)
				tampered := strings.Replace(string(raw), ",12,0,", ",0,12,", 1)
				fs[room+"/"+realPin+".json"] = &fstest.MapFile{Data: []byte(tampered)}
				logicalToReal[damagedPin] = realPin
				realToLogical[realPin] = damagedPin
				dIdx++
			}

			limits := hooks.Limits
			if limits.MaxBytes < SnapshotBound {
				limits.MaxBytes = SnapshotBound
			}
			cfg := Config{
				Root:   fs,
				Tenant: "contracttest",
				Room:   room,
				X:      1,
				Y:      2,
				Limits: limits,
			}

			var passes atomic.Int32
			w, err := newWatcherWithReducer(cfg, func(in queryInput) (Forecast, error) {
				p := int(passes.Add(1))
				logicalPin := in.pin
				if lp, ok := realToLogical[in.pin]; ok {
					logicalPin = lp
				}
				if hooks.OnCompute != nil {
					hooks.OnCompute(logicalPin, p)
				}
				if p == 1 {
					if hooks.PassOneReady != nil {
						select {
						case hooks.PassOneReady <- struct{}{}:
						default:
						}
					}
					if hooks.BlockPassOne != nil {
						<-hooks.BlockPassOne
					}
				}
				return reduceForecast(in)
			})
			if err != nil {
				t.Fatalf("newWatcherWithReducer: %v", err)
			}
			return &watcherContractView{
				Watcher:       w,
				realToLogical: realToLogical,
				logicalToReal: logicalToReal,
				validPins:     hooks.ValidPins,
			}
		},
	})
}

func awaitWatcherPublish(t *testing.T, label string, w *Watcher, runErr <-chan error) Forecast {
	t.Helper()
	select {
	case <-w.Published():
	case err := <-runErr:
		t.Fatalf("%s: Run exited before publish: %v", label, err)
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: timed out waiting for Published()", label)
	}
	f, ok := w.Current()
	if !ok {
		t.Fatalf("%s: Current() = (_, false) immediately after Published()", label)
	}
	return f
}

func drainWatcher(t *testing.T, label string, w *Watcher, runErr <-chan error, cancel context.CancelFunc) {
	t.Helper()
	defer cancel()
	if err := w.Drain(t.Context()); err != nil {
		t.Fatalf("%s: Drain: %v", label, err)
	}
	select {
	case err := <-runErr:
		if err != nil {
			t.Fatalf("%s: Run returned error: %v", label, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: timed out joining Run after Drain", label)
	}
}

// TestWatcherContractBadPinClearingNoStaleFallbackAndReapproval verifies every
// bad-pin / damaged-snapshot failure class synchronously clears prior forecasts,
// never falls back to a prior snapshot or mutable <room>/current, encodes explicit
// unavailable/null abstention, and recovers cleanly on valid reapproval.
func TestWatcherContractBadPinClearingNoStaleFallbackAndReapproval(t *testing.T) {
	rawFirst, err := os.ReadFile(filepath.Join(testdataRoot(t), "test", pinFirst+".json"))
	if err != nil {
		t.Fatalf("read pinFirst: %v", err)
	}
	rawSecond, err := os.ReadFile(filepath.Join(testdataRoot(t), "test", pinSecond+".json"))
	if err != nil {
		t.Fatalf("read pinSecond: %v", err)
	}

	missingPin := strings.Repeat("a", 64)
	tamperedPin := strings.Repeat("b", 64)
	oversizePin := strings.Repeat("c", 64)
	nonCanonicalPin := strings.Repeat("d", 64)
	wrongRoomPin, wrongRoomRaw := buildCanonicalBankSnapshot(t, "other-room", nil, 1, [27]int{17: 12})

	oversizePayload := append([]byte{}, rawFirst...)
	for len(oversizePayload) <= SnapshotBound {
		oversizePayload = append(oversizePayload, ' ')
	}
	nonCanonicalPayload := append(append([]byte{}, rawFirst...), ' ')

	root := fstest.MapFS{
		"test/" + pinFirst + ".json":        {Data: rawFirst},
		"test/" + pinSecond + ".json":       {Data: rawSecond},
		"test/" + tamperedPin + ".json":     {Data: []byte(strings.Replace(string(rawFirst), ",12,0,", ",0,12,", 1))},
		"test/" + oversizePin + ".json":     {Data: oversizePayload},
		"test/" + nonCanonicalPin + ".json": {Data: nonCanonicalPayload},
		"test/" + wrongRoomPin + ".json":    {Data: wrongRoomRaw},
		"test/current":                      {Data: []byte(pinFirst)},
	}

	lim := DefaultLimits()
	lim.Reconcile = time.Hour

	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var gateMu sync.Mutex
	var gate chan struct{}
	armGate := func() chan struct{} {
		ch := make(chan struct{})
		gateMu.Lock()
		gate = ch
		gateMu.Unlock()
		return ch
	}

	w, err := newWatcherWithReducer(Config{
		Root:   root,
		Tenant: "demo",
		Room:   "test",
		X:      1,
		Y:      2,
		Limits: lim,
	}, func(in queryInput) (Forecast, error) {
		gateMu.Lock()
		g := gate
		gateMu.Unlock()
		if g != nil {
			select {
			case <-g:
			case <-runCtx.Done():
				return Forecast{}, runCtx.Err()
			}
		}
		return reduceForecast(in)
	})
	if err != nil {
		t.Fatalf("newWatcherWithReducer: %v", err)
	}

	runErr := make(chan error, 1)
	go func() { runErr <- w.Run(runCtx) }()

	// Prime with valid leader snapshot pinFirst.
	w.Approve(pinFirst)
	f0 := awaitWatcherPublish(t, "initial leader", w, runErr)
	if f0.Pin != pinFirst || f0.Prediction != "C" || f0.Reason != "leader" || f0.Writers != 1 || f0.Evidence != 12 {
		t.Fatalf("initial leader forecast = %+v", f0)
	}

	badPins := []struct {
		name string
		pin  string
	}{
		{name: "missing_hex_pin", pin: missingPin},
		{name: "digest_mismatch", pin: tamperedPin},
		{name: "oversize_4097_bytes", pin: oversizePin},
		{name: "noncanonical_trailing_space", pin: nonCanonicalPin},
		{name: "wrong_room_snapshot", pin: wrongRoomPin},
		{name: "mutable_current_pointer", pin: "current"},
		{name: "path_traversal", pin: "../test/" + pinFirst},
		{name: "short_malformed_pin", pin: "not-a-64-hex-pin"},
	}

	for i, tc := range badPins {
		t.Run(tc.name, func(t *testing.T) {
			// Ensure we start from a published valid forecast before every bad pin.
			if _, ok := w.Current(); !ok {
				t.Fatalf("precondition failed: expected published forecast before %s", tc.name)
			}
			// Gate reduction until after w.Current() confirms synchronous clearing.
			g1 := armGate()
			w.Approve(tc.pin)
			if stale, ok := w.Current(); ok {
				close(g1)
				t.Fatalf("%s: Approve did not synchronously clear prior forecast: %+v", tc.name, stale)
			}
			close(g1)
			got := awaitWatcherPublish(t, tc.name, w, runErr)
			if got.Pin != tc.pin || got.Reason != "unavailable" || got.Prediction != "" || got.Writers != 0 || got.Evidence != 0 {
				t.Fatalf("%s: expected unavailable abstention with zero stale fallback, got %+v", tc.name, got)
			}
			wire, err := json.Marshal(got)
			if err != nil || !strings.Contains(string(wire), `"prediction":null`) || !strings.Contains(string(wire), `"reason":"unavailable"`) {
				t.Fatalf("%s: wire JSON = %s err=%v, want prediction:null & reason:unavailable", tc.name, wire, err)
			}

			// Reapprove alternates between leader (pinFirst) and tie (pinSecond).
			reapprovePin := pinSecond
			wantReason, wantChoice := "tie", Choice("")
			if i%2 == 1 {
				reapprovePin = pinFirst
				wantReason, wantChoice = "leader", Choice("C")
			}
			g2 := armGate()
			w.Approve(reapprovePin)
			if stale, ok := w.Current(); ok {
				close(g2)
				t.Fatalf("%s reapprove: Approve did not clear unavailable forecast synchronously: %+v", tc.name, stale)
			}
			close(g2)
			recovered := awaitWatcherPublish(t, tc.name+"/reapprove", w, runErr)
			if recovered.Pin != reapprovePin || recovered.Reason != wantReason || recovered.Prediction != wantChoice {
				t.Fatalf("%s reapprove: got %+v, want pin=%s reason=%s pred=%q", tc.name, recovered, reapprovePin, wantReason, wantChoice)
			}
		})
	}

	// Empty pin revokes synchronously and drains cleanly.
	w.Approve("")
	if stale, ok := w.Current(); ok || stale != (Forecast{}) {
		t.Fatalf("empty pin must clear synchronously: got (%+v, %v)", stale, ok)
	}
	drainWatcher(t, "bad-pin-contract", w, runErr, cancel)
	if w.State() != materrt.StateStopped {
		t.Fatalf("final State = %v, want StateStopped", w.State())
	}
	if _, ok := w.Current(); ok {
		t.Fatal("Current() after Drain must be false")
	}
}

// TestWatcherContractTieNullUnseenLeaderStability verifies stable, deterministic
// outputs across unseen, leader, tie (JSON null), and unavailable states under
// repeated reads and pin transitions.
func TestWatcherContractTieNullUnseenLeaderStability(t *testing.T) {
	rawFirst, err := os.ReadFile(filepath.Join(testdataRoot(t), "test", pinFirst+".json"))
	if err != nil {
		t.Fatalf("read pinFirst: %v", err)
	}
	rawSecond, err := os.ReadFile(filepath.Join(testdataRoot(t), "test", pinSecond+".json"))
	if err != nil {
		t.Fatalf("read pinSecond: %v", err)
	}
	missingPin := strings.Repeat("e", 64)
	root := fstest.MapFS{
		"test/" + pinFirst + ".json":  {Data: rawFirst},
		"test/" + pinSecond + ".json": {Data: rawSecond},
	}

	lim := DefaultLimits()
	lim.Reconcile = time.Hour

	// (1) Unseen context (X=0, Y=0 has [0,0,0] counts in pinFirst & pinSecond).
	wUnseen, err := NewWatcher(Config{Root: root, Tenant: "demo", Room: "test", X: 0, Y: 0, Limits: lim})
	if err != nil {
		t.Fatalf("NewWatcher unseen: %v", err)
	}
	uCtx, uCancel := context.WithCancel(t.Context())
	defer uCancel()
	uErr := make(chan error, 1)
	go func() { uErr <- wUnseen.Run(uCtx) }()

	for _, pin := range []string{pinFirst, pinSecond, pinFirst} {
		wUnseen.Approve(pin)
		got := awaitWatcherPublish(t, "unseen/"+pin[:8], wUnseen, uErr)
		if got.Pin != pin || got.Reason != "unseen" || got.Prediction != "" || got.Evidence != 0 || got.Counts != [3]int{} {
			t.Fatalf("unseen %s: got %+v", pin[:8], got)
		}
		wire, err := json.Marshal(got)
		if err != nil || !strings.Contains(string(wire), `"prediction":null`) || !strings.Contains(string(wire), `"reason":"unseen"`) {
			t.Fatalf("unseen JSON = %s err=%v", wire, err)
		}
		// Repeated Current() calls remain identical.
		for range 3 {
			again, ok := wUnseen.Current()
			if !ok || again != got {
				t.Fatalf("unseen Current() unstable: again=%+v ok=%v vs %+v", again, ok, got)
			}
		}
	}
	drainWatcher(t, "unseen", wUnseen, uErr, uCancel)

	// (2) Leader <-> Tie(null) <-> Unavailable stability at (X=1, Y=2).
	w, err := NewWatcher(Config{Root: root, Tenant: "demo", Room: "test", X: 1, Y: 2, Limits: lim})
	if err != nil {
		t.Fatalf("NewWatcher (1,2): %v", err)
	}
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- w.Run(runCtx) }()

	steps := []struct {
		pin      string
		reason   string
		pred     Choice
		wireSub  string
		evidence int
	}{
		{pin: pinFirst, reason: "leader", pred: "C", wireSub: `"prediction":"C"`, evidence: 12},
		{pin: pinSecond, reason: "tie", pred: "", wireSub: `"prediction":null`, evidence: 24},
		{pin: missingPin, reason: "unavailable", pred: "", wireSub: `"prediction":null`, evidence: 0},
		{pin: pinSecond, reason: "tie", pred: "", wireSub: `"prediction":null`, evidence: 24},
		{pin: pinFirst, reason: "leader", pred: "C", wireSub: `"prediction":"C"`, evidence: 12},
	}
	for i, step := range steps {
		w.Approve(step.pin)
		got := awaitWatcherPublish(t, fmt.Sprintf("step-%d-%s", i, step.reason), w, runErr)
		if got.Pin != step.pin || got.Reason != step.reason || got.Prediction != step.pred || got.Evidence != step.evidence {
			t.Fatalf("step %d (%s): got %+v, want pin=%s reason=%s pred=%q ev=%d",
				i, step.reason, got, step.pin, step.reason, step.pred, step.evidence)
		}
		wire, err := json.Marshal(got)
		if err != nil || !strings.Contains(string(wire), step.wireSub) {
			t.Fatalf("step %d (%s) JSON = %s err=%v, want %s", i, step.reason, wire, err, step.wireSub)
		}
		for range 3 {
			again, ok := w.Current()
			if !ok || again != got {
				t.Fatalf("step %d Current() unstable: %+v ok=%v vs %+v", i, again, ok, got)
			}
		}
	}
	drainWatcher(t, "stability", w, runErr, cancel)
}

// TestWatcherContractLifecycleAndABAFencing verifies deterministic lifecycle
// transitions, pre-Run/post-Stop guards, and ABA (A -> B -> A) staleness fencing
// without time.Sleep.
func TestWatcherContractLifecycleAndABAFencing(t *testing.T) {
	var trMu sync.Mutex
	var transitions []materrt.LifecycleState

	lim := DefaultLimits()
	lim.Reconcile = time.Hour
	lim.Yield = time.Millisecond
	lim.StaleRetries = 2

	cfg := Config{
		Root:   os.DirFS(testdataRoot(t)),
		Tenant: "demo",
		Room:   "test",
		X:      1,
		Y:      2,
		Limits: lim,
		Options: materrt.Options{
			OnTransition: func(s materrt.LifecycleState) {
				trMu.Lock()
				transitions = append(transitions, s)
				trMu.Unlock()
			},
		},
	}

	pass1Entered := make(chan struct{})
	releasePass1 := make(chan struct{})
	var passes atomic.Int32
	w, err := newWatcherWithReducer(cfg, func(in queryInput) (Forecast, error) {
		if passes.Add(1) == 1 {
			close(pass1Entered)
			<-releasePass1
		}
		return reduceForecast(in)
	})
	if err != nil {
		t.Fatalf("newWatcherWithReducer: %v", err)
	}

	if w.State() != materrt.StateIdle {
		t.Fatalf("initial State = %v, want StateIdle", w.State())
	}
	if err := w.Drain(t.Context()); err == nil {
		t.Fatal("pre-Run Drain succeeded, want error")
	}

	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- w.Run(runCtx) }()

	// Start pass 1 on pinFirst and pause inside reducer.
	w.Approve(pinFirst)
	select {
	case <-pass1Entered:
	case err := <-runErr:
		t.Fatalf("Run exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for pass 1")
	}

	// Perform A -> B -> A while pass 1 is paused.
	w.Approve(pinSecond)
	w.Approve(pinFirst)
	if _, ok := w.Current(); ok {
		t.Fatal("Current() must be false during blocked ABA reload")
	}

	close(releasePass1)
	got := awaitWatcherPublish(t, "ABA recovery", w, runErr)
	if got.Pin != pinFirst || got.Reason != "leader" || got.Prediction != "C" {
		t.Fatalf("ABA recovery Current() = %+v, want pinFirst leader C", got)
	}
	if passes.Load() != 2 {
		t.Fatalf("ABA passes = %d, want 2 (pass 1 fenced as stale)", passes.Load())
	}

	drainWatcher(t, "ABA", w, runErr, cancel)
	if w.State() != materrt.StateStopped {
		t.Fatalf("State after Drain = %v, want StateStopped", w.State())
	}
	if _, ok := w.Current(); ok {
		t.Fatal("Current() after Drain must be false")
	}
	if err := w.Run(t.Context()); err == nil {
		t.Fatal("second Run after Stop succeeded, want error")
	}

	trMu.Lock()
	gotTr := slices.Clone(transitions)
	trMu.Unlock()
	wantTr := []materrt.LifecycleState{materrt.StateRecovering, materrt.StateReady, materrt.StateDraining, materrt.StateStopped}
	if !slices.Equal(gotTr, wantTr) {
		t.Fatalf("OnTransition = %v, want %v", gotTr, wantTr)
	}
}
