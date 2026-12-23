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
	"time"

	materrt "github.com/WillBeebe/mater"
	"github.com/WillBeebe/mater/projection"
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
	view *projection.View[queryInput, Forecast]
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
	load := func(_ context.Context, pin string, _ materrt.Limits) (queryInput, int, error) {
		// Never follow current or fall back to an older snapshot on failure.
		reader, err := bank.Open(cfg.Root, cfg.Room, pin)
		if err != nil {
			reader = nil
		}
		return queryInput{pin: pin, room: cfg.Room, x: cfg.X, y: cfg.Y, reader: reader}, SnapshotBound, nil
	}
	view, err := projection.NewWithOptions(scope, cfg.Limits, cfg.Options, load, reduce)
	if err != nil {
		return nil, err
	}
	return &Watcher{Ada: view.Ada, view: view}, nil
}

// Approve replaces the desired SHA-256 snapshot pin and synchronously invalidates
// any previously published Forecast before signaling the Mater loop.
// Passing an empty pin revokes access cleanly.
func (w *Watcher) Approve(pin string) {
	w.view.Approve(pin)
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
