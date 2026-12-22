// Command memoria-watch runs a read-only Design-B pinned Memoria room watcher
// on Mater's Projection lifecycle, writing JSON forecasts for explicitly passed pins.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	materrt "github.com/WillBeebe/mater"
	mmater "github.com/WillBeebe/memoria/mater"
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("memoria-watch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "bank/testdata", "directory containing immutable room snapshots")
	tenant := fs.String("tenant", "memoria", "stable tenant namespace")
	room := fs.String("room", "test", "room name")
	x := fs.Int("x", 1, "first context symbol [0..2]")
	y := fs.Int("y", 2, "second context symbol [0..2]")
	pinsFlag := fs.String("pin", "", "comma-separated 64-hex snapshot pin(s); Design-B never reads <room>/current")
	reconcile := fs.Duration("reconcile", time.Minute, "periodic reconcile interval")
	timeout := fs.Duration("timeout", 5*time.Second, "overall execution timeout")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	var pins []string
	for _, p := range strings.Split(*pinsFlag, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			pins = append(pins, p)
		}
	}
	for _, arg := range fs.Args() {
		if a := strings.TrimSpace(arg); a != "" {
			pins = append(pins, a)
		}
	}
	if len(pins) == 0 {
		fmt.Fprintln(stderr, "memoria-watch: at least one -pin (or positional pin) is required")
		return 2
	}

	lim := mmater.DefaultLimits()
	if *reconcile > 0 {
		lim.Reconcile = *reconcile
	}
	cfg := mmater.Config{
		Root:   os.DirFS(*root),
		Tenant: *tenant,
		Room:   *room,
		X:      *x,
		Y:      *y,
		Limits: lim,
	}
	if err := watchPins(context.Background(), cfg, pins, *timeout, stdout); err != nil {
		fmt.Fprintf(stderr, "memoria-watch: %v\n", err)
		return 1
	}
	return 0
}

func watchPins(parent context.Context, cfg mmater.Config, pins []string, timeout time.Duration, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	w, err := mmater.NewWatcher(cfg)
	if err != nil {
		return err
	}
	runCtx, stopRun := context.WithCancel(ctx)
	defer stopRun()

	finished := make(chan error, 1)
	go func() {
		finished <- w.Run(runCtx)
	}()

	enc := json.NewEncoder(out)
	for _, pin := range pins {
		f, err := awaitPin(ctx, w, pin, finished)
		if err != nil {
			return err
		}
		if err := enc.Encode(f); err != nil {
			return errors.Join(err, w.Drain(ctx))
		}
	}

	if err := w.Drain(ctx); err != nil {
		return err
	}
	err = <-finished
	if err != nil && !errors.Is(err, context.Canceled) && w.State() != materrt.StateStopped {
		return err
	}
	return nil
}

func awaitPin(ctx context.Context, w *mmater.Watcher, pin string, finished <-chan error) (mmater.Forecast, error) {
	w.Approve(pin)
	for {
		select {
		case <-w.Published():
			f, ok := w.Current()
			if !ok || f.Pin != pin {
				continue
			}
			return f, nil
		case err := <-finished:
			return mmater.Forecast{}, fmt.Errorf("watcher exited early: %w", err)
		case <-ctx.Done():
			return mmater.Forecast{}, ctx.Err()
		}
	}
}
