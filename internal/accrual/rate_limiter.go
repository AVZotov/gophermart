package accrual

import (
	"context"
	"sync/atomic"
	"time"
)

// RateLimiter coordinates all workers polling the accrual system so that,
// after a 429 response, no worker issues another request until Retry-After
// has elapsed. State is a single atomic unix-timestamp shared across workers
type RateLimiter struct {
	notBefore atomic.Int64
}

// Wait blocks until the current pause window (if any) has elapsed, or
// until ctx is canceled, whichever comes first.
func (r *RateLimiter) Wait(ctx context.Context) error {
	for {
		notBefore := r.notBefore.Load()
		if notBefore == 0 {
			return nil
		}

		wait := time.Until(time.UnixMilli(notBefore))
		if wait <= 0 {
			return nil
		}

		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
			// re-check notBefore: another worker may have extended the
			// pause window (via Pause) while this timer was running
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

// Pause sets the shared pause window to now + retryAfter, causing all
// subsequent Wait calls (from any worker) to block until it elapses.
func (r *RateLimiter) Pause(retryAfter time.Duration) {
	notBefore := time.Now().Add(retryAfter).UnixMilli()
	r.notBefore.Store(notBefore)
}
