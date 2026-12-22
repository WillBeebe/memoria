package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Task binds a worker to its own immutable view. Work must respect
// cancellation and return any proposed update to its caller.
type Task struct {
	ID   string
	View View
	Work func(context.Context, View) ([]byte, error)
}

// Run dispatches all tasks concurrently and returns copied outputs in input
// order. A failure cancels siblings, waits for completion and discards the
// batch. Publication is always a separate decision by the caller.
func Run(ctx context.Context, tasks []Task) ([][]byte, error) {
	seen := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		if strings.TrimSpace(t.ID) == "" || seen[t.ID] || t.Work == nil {
			return nil, errors.New("engine: missing worker or invalid task ID")
		}
		seen[t.ID] = true
	}
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	results := make([][]byte, len(tasks))
	var group sync.WaitGroup
	for i, task := range tasks {
		group.Go(func() {
			if ctx.Err() != nil {
				return
			}
			data, err := task.Work(ctx, task.View)
			if err != nil {
				cancel(fmt.Errorf("engine task %q: %w", task.ID, err))
				return
			}
			results[i] = bytes.Clone(data)
		})
	}
	group.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	return results, nil
}
