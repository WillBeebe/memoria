// Package mater integrates Memoria's immutable snapshot reader (bank.Open)
// with Mater's read-only Projection lifecycle under Design-B pin-only discipline.
// It never follows mutable <room>/current pointers, executes no model inference,
// and keeps root github.com/WillBeebe/memoria free of external dependencies.
package mater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync/atomic"
	"time"

	materrt "github.com/WillBeebe/mater"
	"github.com/WillBeebe/mater/projection"
	"github.com/WillBeebe/memoria/bank"
	"github.com/WillBeebe/memoria/mater/internal/faripolicy"
	"github.com/WillBeebe/memoria/pinned"
)

// SnapshotBound matches bank.Open's 4 KiB maximum canonical snapshot size.
const SnapshotBound = 4096

// Choice names the predicted symbol or empty for explicit abstention (null on JSON wire).
type Choice string

// MarshalJSON encodes abstention explicitly as JSON null rather than an empty string.
func (c Choice) MarshalJSON() ([]byte, error) {
	if c == "" {
		return []byte("null"), nil
	}
	return json.Marshal(string(c))
}

// Forecast is the immutable projection value published for a pinned snapshot query.
type Forecast struct {
	Pin           string     `json:"pin"`
	Room          string     `json:"room"`
	X             int        `json:"x"`
	Y             int        `json:"y"`
	Writers       int        `json:"writers"`
	Evidence      int        `json:"evidence"`
	Counts        [3]int     `json:"counts"`
	Probabilities [3]float64 `json:"probabilities"`
	Prediction    Choice     `json:"prediction"`
	Reason        string     `json:"reason"`
}

// Config configures a read-only Design-B pinned Memoria room Watcher.
type Config struct {
	Root    fs.FS
	Tenant  string
	Room    string
	X, Y    int
	Limits  materrt.Limits
	Options materrt.Options
}

// DefaultLimits returns conservative Mater projection limits bounded to SnapshotBound.
func DefaultLimits() materrt.Limits {
	return materrt.Limits{
		MaxItems:     1,
		MaxBytes:     SnapshotBound,
		PassTimeout:  time.Second,
		Reconcile:    time.Minute,
		Yield:        time.Millisecond,
		StaleRetries: 1,
	}
}

// WatcherConfigHooks provides deterministic test and policy hooks for Watcher construction.
type watcherHooks struct {
	hub          *projection.InvalidationHub[ViewKey]
	key          ViewKey
	beforeRead   func(ctx context.Context, pin string) error
	afterRead    func(ctx context.Context, pin string) error
	gateCheck    func(pin string, epoch uint64) (supportReconstructible bool, contested bool, allow bool)
	verifyReader func(reader *bank.Reader) bool
	extraEpoch   func() uint64 // must be lock-free and monotonically non-decreasing
	extraDetach  func()        // idempotent cleanup invoked alongside hub detach
	onGuard      func(materrt.Guard)
	onPublish    func(materrt.Guard, Forecast)
}

type queryInput struct {
	pin             string
	room            string
	x, y            int
	reader          *bank.Reader
	reconstructible bool
	contested       bool
	blocked         bool
}

// Watcher runs a single read-only Mater Projection over pinned Memoria snapshots.
type Watcher struct {
	materrt.Ada
	view       *projection.FencedView[queryInput, Forecast]
	hub        *projection.InvalidationHub[ViewKey]
	sub        *projection.Subscription
	subPtr     atomic.Pointer[projection.Subscription]
	extraEpoch func() uint64
}

// NewWatcher binds a read-only pinned Memoria room query to a Mater FencedView loop,
// attaching invalidation before any pin can be approved.
// It fails closed on missing filesystem root, invalid room/coordinates, or unsafe limits.
func NewWatcher(cfg Config) (*Watcher, error) {
	return newWatcherWithReducer(cfg, reduceForecast)
}

func newWatcherWithReducer(cfg Config, reduce func(queryInput) (Forecast, error)) (*Watcher, error) {
	return newWatcherWithHooks(cfg, reduce, watcherHooks{})
}

func newWatcherWithHooks(cfg Config, reduce func(queryInput) (Forecast, error), wh watcherHooks) (*Watcher, error) {
	if cfg.Root == nil {
		return nil, errors.New("memoria/mater: filesystem root is required")
	}
	if cfg.Room == "" || !pinned.DefaultRoomCheck(cfg.Room) {
		return nil, errors.New("memoria/mater: valid room is required")
	}
	if cfg.X < 0 || cfg.X > 2 || cfg.Y < 0 || cfg.Y > 2 {
		return nil, errors.New("memoria/mater: context coordinates must be in [0,2]")
	}
	if err := cfg.Limits.Validate(); err != nil {
		return nil, fmt.Errorf("memoria/mater: %w", err)
	}
	if cfg.Limits.MaxBytes < SnapshotBound {
		return nil, fmt.Errorf("memoria/mater: MaxBytes (%d) below SnapshotBound (%d)", cfg.Limits.MaxBytes, SnapshotBound)
	}
	if reduce == nil {
		return nil, errors.New("memoria/mater: reducer is required")
	}

	tenant := cfg.Tenant
	if tenant == "" {
		tenant = "memoria"
	} else if strings.TrimSpace(tenant) != tenant {
		return nil, errors.New("memoria/mater: tenant must not have surrounding whitespace")
	}
	scope := materrt.Scope{
		Tenant:      tenant,
		Application: "memoria-room",
		Subject:     fmt.Sprintf("%s:%d:%d", cfg.Room, cfg.X, cfg.Y),
		Kind:        materrt.Projection,
	}

	hub := wh.hub
	if hub == nil {
		hub = projection.NewInvalidationHub[ViewKey]()
	}
	key := wh.key
	if key == (ViewKey{}) {
		key = ViewKey{
			Tenant: tenant,
			Room:   cfg.Room,
			ViewID: scope.Subject,
		}
	}

	var subPtr atomic.Pointer[projection.Subscription]
	liveEpoch := func() uint64 {
		subLoaded := subPtr.Load()
		var ep uint64
		if subLoaded != nil {
			ep = subLoaded.Epoch()
		}
		if wh.extraEpoch != nil {
			ep += wh.extraEpoch()
		}
		return ep
	}
	load := func(ctx context.Context, pin string, _ materrt.Limits) (queryInput, int, error) {
		in := queryInput{
			pin:             pin,
			room:            cfg.Room,
			x:               cfg.X,
			y:               cfg.Y,
			reconstructible: true,
		}
		epochBefore := liveEpoch()
		if wh.beforeRead != nil {
			if err := wh.beforeRead(ctx, pin); err != nil {
				return in, 0, err
			}
		}
		if wh.gateCheck != nil {
			recon, contested, allow := wh.gateCheck(pin, epochBefore)
			in.reconstructible = recon
			in.contested = contested
			if !allow {
				in.blocked = true
				return in, SnapshotBound, nil
			}
		}
		// Reuse pinned.Read discipline (size/digest check, no <room>/current) via verifyPinnedBytes and bank.Open.
		var reader *bank.Reader
		if pinned.IsValidPin(pin) {
			if _, perr := pinned.Read(cfg.Root, cfg.Room, pin, pinned.Options{MaxBytes: SnapshotBound}); perr == nil {
				if r, err := bank.Open(cfg.Root, cfg.Room, pin); err == nil {
					reader = r
				}
			}
		}
		if wh.afterRead != nil {
			if err := wh.afterRead(ctx, pin); err != nil {
				return in, 0, err
			}
		}
		if wh.gateCheck != nil {
			recon, contested, allow := wh.gateCheck(pin, epochBefore)
			in.reconstructible = recon
			in.contested = contested
			if !allow || liveEpoch() != epochBefore {
				in.blocked = true
				reader = nil
			}
		}
		if reader != nil && wh.verifyReader != nil && !wh.verifyReader(reader) {
			in.reconstructible = false
			in.blocked = true
			reader = nil
		}
		in.reader = reader
		return in, SnapshotBound, nil
	}
	fopts := projection.FencedOptions[Forecast]{
		Mater:     cfg.Options,
		OnGuard:   wh.onGuard,
		OnPublish: wh.onPublish,
	}
	view, err := projection.NewFencedWithHooks(scope, cfg.Limits, fopts, load, reduce)
	if err != nil {
		return nil, err
	}
	var sub *projection.Subscription
	if wh.extraEpoch == nil && wh.extraDetach == nil {
		sub = projection.AttachToHub(hub, key, view)
	} else {
		sub = hub.Subscribe(key, view.Revoke)
		epochFn := func() uint64 {
			ep := sub.Epoch()
			if wh.extraEpoch != nil {
				ep += wh.extraEpoch()
			}
			return ep
		}
		detachFn := func() {
			sub.Detach()
			if wh.extraDetach != nil {
				wh.extraDetach()
			}
		}
		view.AttachInvalidation(epochFn, detachFn)
	}
	subPtr.Store(sub)
	w := &Watcher{Ada: view.Ada, view: view, hub: hub, sub: sub, extraEpoch: wh.extraEpoch}
	w.subPtr.Store(sub)
	return w, nil
}

func (w *Watcher) currentEpoch() uint64 {
	sub := w.subPtr.Load()
	var ep uint64
	if sub != nil {
		ep = sub.Epoch()
	}
	if w.extraEpoch != nil {
		ep += w.extraEpoch()
	}
	return ep
}

// Approve replaces the desired SHA-256 snapshot pin and synchronously invalidates
// any previously published Forecast before signaling the Mater loop.
// Passing an empty pin revokes access cleanly.
func (w *Watcher) Approve(pin string) {
	w.view.Approve(pin)
}

// Revoke synchronously clears the desired pin and any cached Forecast without waking the loop.
func (w *Watcher) Revoke() {
	w.view.Revoke()
}

// Close permanently closes the watcher, synchronously invalidates any cached Forecast,
// and idempotently detaches its hub subscription.
func (w *Watcher) Close() error {
	return w.view.Close()
}

// AttachedCount returns the number of active subscriptions on the underlying hub.
func (w *Watcher) AttachedCount() int {
	if w.hub == nil {
		return 0
	}
	return w.hub.Count()
}

// Current returns a point-in-time copy of the latest published Forecast, or false if unavailable/revoked.
func (w *Watcher) Current() (Forecast, bool) {
	return w.view.Current()
}

// Published returns a coalescing notification channel fired when a new Forecast commits.
// Always recheck Current after receiving a notice.
func (w *Watcher) Published() <-chan struct{} {
	return w.view.Published()
}

var outcomeChoices = [3]Choice{"A", "B", "C"}

func reduceForecast(in queryInput) (Forecast, error) {
	out := Forecast{
		Pin:    in.pin,
		Room:   in.room,
		X:      in.x,
		Y:      in.y,
		Reason: "unavailable",
	}
	if in.blocked || in.reader == nil || !in.reconstructible || in.contested {
		return out, nil
	}
	f, err := in.reader.Query(in.x, in.y)
	if err != nil {
		return out, err
	}
	out.Writers = f.Writers
	out.Evidence = f.Evidence
	out.Counts = f.Counts
	out.Probabilities = f.Probabilities

	dec, ferr := faripolicy.TryEvaluateSupport(
		in.reconstructible,
		in.contested,
		uint64(f.Counts[0]),
		uint64(f.Counts[1]),
		uint64(f.Counts[2]),
		maxLedgerEvents,
	)
	if ferr != nil || dec.Abstain {
		if ferr != nil || dec.Reason == "" {
			out.Reason = "unavailable"
		} else {
			out.Reason = dec.Reason
		}
		out.Prediction = ""
		return out, nil
	}
	out.Prediction = outcomeChoices[dec.Leader]
	out.Reason = dec.Reason
	return out, nil
}
