package accrual

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRateLimiter_Wait_NoPause(t *testing.T) {
	r := &RateLimiter{}

	start := time.Now()
	err := r.Wait(context.Background())

	require.NoError(t, err)
	assert.Less(t, time.Since(start), 20*time.Millisecond)
}

func TestRateLimiter_Wait_BlocksUntilWindowElapses(t *testing.T) {
	r := &RateLimiter{}
	r.Pause(50 * time.Millisecond)

	start := time.Now()
	err := r.Wait(context.Background())
	elapsed := time.Since(start)

	require.NoError(t, err)
	assert.GreaterOrEqual(t, elapsed, 40*time.Millisecond)
	assert.Less(t, elapsed, 200*time.Millisecond)
}

func TestRateLimiter_Wait_ContextCancelledBeforeWindowElapses(t *testing.T) {
	r := &RateLimiter{}
	r.Pause(500 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := r.Wait(ctx)
	elapsed := time.Since(start)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, elapsed, 200*time.Millisecond)
}

func TestRateLimiter_Pause_SetsWindowRelativeToNow(t *testing.T) {
	r := &RateLimiter{}
	before := time.Now()
	r.Pause(100 * time.Millisecond)
	after := time.Now()

	notBefore := time.UnixMilli(r.notBefore.Load())

	assert.WithinDuration(t, before.Add(100*time.Millisecond), notBefore, after.Sub(before)+time.Second)
}

func TestRateLimiter_Wait_ConcurrentCallsRespectSharedPause(t *testing.T) {
	r := &RateLimiter{}
	const goroutines = 10

	var wg sync.WaitGroup
	unblockedAt := make([]time.Time, goroutines)

	var pauseWG sync.WaitGroup
	pauseWG.Add(1)

	for i := range goroutines {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			pauseWG.Wait()
			_ = r.Wait(context.Background())
			unblockedAt[idx] = time.Now()
		}(i)
	}

	// Give goroutines a moment to reach Wait before the pause is set, so
	// they all observe the same in-flight pause window.
	time.Sleep(10 * time.Millisecond)
	pauseStart := time.Now()
	r.Pause(80 * time.Millisecond)
	pauseWG.Done()

	wg.Wait()

	deadline := pauseStart.Add(80 * time.Millisecond)
	for i, ts := range unblockedAt {
		assert.False(t, ts.Before(deadline), "goroutine %d unblocked before pause window elapsed", i)
	}
}
