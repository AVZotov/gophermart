package accrual

import "errors"

// ErrRateLimited is returned when the accrual system responds with 429,
// indicating the shared RateLimiter has been paused. Callers should treat
// this as expected backpressure, not a failure requiring investigation.
var ErrRateLimited = errors.New("accrual: rate limited")
