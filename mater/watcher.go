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
	"sync"
	"time"

	materrt "github.com/WillBeebe/mater"
	"github.com/WillBeebe/memoria/bank"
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

type queryInput struct {
	pin    string
	room   string
	x, y   int
	reader *bank.Reader
}

// Watcher runs a single read-only Mater Projection over pinned Memoria snapshots.
type Watcher struct {
	materrt.Ada
	state *watcherState
}

type watcherState struct {
	mu        sync.Mutex
	active    bool
	owner     materrt.Owner
	revision  uint64
	pin       string
	ready     bool
	value     Forecast
	published chan struct{}
}

type watcherHost struct {
	*watcherState
	root fs.FS
	room string
	x, y int
}

// NewWatcher binds a read-only pinned Memoria room query to a Mater Projection loop.
// It fails closed on missing filesystem root, invalid room/coordinates, or unsafe limits.
func NewWatcher(cfg Config) (*Watcher, error) {
	return newWatcherWithReducer(cfg, reduceForecast)
}

func newWatcherWithReducer(cfg Config, reduce func(queryInput) (Forecast, error)) (*Watcher, error) {
	if cfg.Root == nil {
		return nil, errors.New("memoria/mater: filesystem root is required")
	}
	if cfg.Room == "" {
		return nil, errors.New("memoria/mater: room is required")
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
	}
	scope := materrt.Scope{
		Tenant:      tenant,
		Application: "memoria-room",
		Subject:     fmt.Sprintf("%s:%d:%d", cfg.Room, cfg.X, cfg.Y),
		Kind:        materrt.Projection,
	}
	st := &watcherState{
		published: make(chan struct{}, 1),
	}
	host := &watcherHost{
		watcherState: st,
		root:         cfg.Root,
		room:         cfg.Room,
		x:            cfg.X,
		y:            cfg.Y,
	}
	ada, err := materrt.NewWithOptions(scope, host, reduce, cfg.Limits, cfg.Options)
	if err != nil {
		return nil, err
	}
	return &Watcher{Ada: ada, state: st}, nil
}

// Approve replaces the desired SHA-256 snapshot pin and synchronously invalidates
// any previously published Forecast before signaling the Mater loop.
// Passing an empty pin revokes access cleanly.
func (w *Watcher) Approve(pin string) {
	w.state.setPin(pin)
	w.Signal()
}

// Current returns a point-in-time copy of the latest published Forecast, or false if unavailable/revoked.
func (w *Watcher) Current() (Forecast, bool) {
	s := w.state
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value, s.ready
}

// Published returns a coalescing notification channel fired when a new Forecast commits.
// Always recheck Current after receiving a notice.
func (w *Watcher) Published() <-chan struct{} {
	return w.state.published
}

func (s *watcherState) setPin(pin string) {
	s.mu.Lock()
	s.revision++
	s.pin = pin
	s.invalidate()
	s.mu.Unlock()
}

func (s *watcherState) invalidate() {
	s.ready = false
	s.value = Forecast{}
}

func (s *watcherState) Recover(_ context.Context, scope materrt.Scope) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active || scope.Kind != materrt.Projection {
		return 0, errors.New("memoria/mater: projection ownership unavailable")
	}
	s.active = true
	s.owner = materrt.Owner{Scope: scope, Epoch: s.owner.Epoch + 1}
	return s.owner.Epoch, nil
}

func (s *watcherState) Release(_ context.Context, owner materrt.Owner) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active || s.owner != owner {
		return errors.New("memoria/mater: owner changed before release")
	}
	s.active = false
	s.invalidate()
	return nil
}

func (h *watcherHost) Next(_ context.Context, owner materrt.Owner, _ materrt.Limits) (materrt.Snapshot[queryInput], bool, error) {
	var snap materrt.Snapshot[queryInput]
	h.mu.Lock()
	if !h.active || h.owner != owner {
		h.mu.Unlock()
		return snap, false, errors.New("memoria/mater: no longer active owner")
	}
	if h.ready || h.pin == "" {
		h.mu.Unlock()
		return snap, false, nil
	}
	snap.Guard = materrt.Guard{
		Owner:    owner,
		Revision: h.revision,
		Trigger:  "refresh",
		Version:  h.pin,
	}
	h.mu.Unlock()

	// Design-B pin-only open outside mutex: never follow <room>/current, never reuse stale fallback on error.
	reader, err := bank.Open(h.root, h.room, snap.Guard.Version)
	if err != nil {
		reader = nil
	}
	snap.Input = queryInput{
		pin:    snap.Guard.Version,
		room:   h.room,
		x:      h.x,
		y:      h.y,
		reader: reader,
	}
	snap.Items = 1
	snap.Bytes = SnapshotBound
	return snap, true, nil
}

func (s *watcherState) Commit(ctx context.Context, guard materrt.Guard, forecast Forecast) (materrt.Result, error) {
	if err := ctx.Err(); err != nil {
		return materrt.Result{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active || s.owner != guard.Owner || s.revision != guard.Revision || s.pin == "" || s.pin != guard.Version {
		return materrt.Result{Status: materrt.Stale}, nil
	}
	if s.ready {
		return materrt.Result{Status: materrt.AlreadyApplied}, nil
	}
	s.value = forecast
	s.ready = true
	select {
	case s.published <- struct{}{}:
	default:
	}
	return materrt.Result{Status: materrt.Applied}, nil
}

func reduceForecast(in queryInput) (Forecast, error) {
	out := Forecast{
		Pin:    in.pin,
		Room:   in.room,
		X:      in.x,
		Y:      in.y,
		Reason: "unavailable",
	}
	if in.reader == nil {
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
	switch {
	case f.Evidence == 0:
		out.Reason = "unseen"
	case f.Prediction == nil:
		out.Reason = "tie"
	default:
		out.Prediction = Choice(*f.Prediction)
		out.Reason = "leader"
	}
	return out, nil
}
