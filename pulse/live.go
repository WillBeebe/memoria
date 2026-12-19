package pulse

import (
	"context"
	"errors"
	"time"
)

// Response carries a count for the prefix on an original ticket.
type Response struct {
	Ticket     Ticket
	Agreements int
}

// Run drives a new scheduler from a monotonic clock with a single reusable
// timer. Start and observe must return promptly. Start hands work to an
// asynchronous transport that must stop at deadline or cancellation. If a
// job is lost, send nothing. Late and repeated deliveries are discarded.
// Closing replies ends the session. Closing wakes disables external nudges.
//
// The scheduler bounds outstanding tickets. The caller owns transport
// resources and cancellation of remote work. Observe runs on the event loop.
func Run(ctx context.Context, c Config, edges []Edge, tick time.Duration, wakes <-chan int, replies <-chan Response, start func(Ticket, time.Time), observe func(Ticket, bool)) error {
	if tick <= 0 || start == nil || replies == nil || int64(tick) > int64(1<<63-1)/max(3, c.Timeout, c.Start) {
		return errors.New("invalid clock or transport")
	}
	s, err := New(c, edges)
	if err != nil {
		return err
	}
	origin := time.Now()
	now := func() int64 { return int64(time.Since(origin) / tick) }
	instant := func(t int64) time.Time { return origin.Add(time.Duration(t) * tick) }
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		job, next, ok, err := s.Take(now())
		if err != nil {
			return err
		}
		if ok {
			start(job, instant(job.Deadline))
			continue
		}
		timer.Reset(time.Until(instant(next)))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case id, ok := <-wakes:
			if !ok {
				wakes = nil
				continue
			}
			if err := s.Wake(now(), id); err != nil {
				return err
			}
		case response, ok := <-replies:
			if !ok {
				return nil
			}
			vote, err := s.Reply(now(), response.Ticket, response.Agreements)
			if errors.Is(err, ErrReply) {
				continue
			}
			if err != nil {
				return err
			}
			if observe != nil {
				observe(response.Ticket, vote)
			}
		case <-timer.C:
		}
	}
}
