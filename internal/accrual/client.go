package accrual

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type orderResponse struct {
	Order   string  `json:"order"`
	Status  string  `json:"status"`
	Accrual float64 `json:"accrual"`
}

// client is an HTTP client for the external accrual calculation system.
type client struct {
	baseURL string
	limiter *RateLimiter
	http    *http.Client
}

// NewClient constructs a client targeting baseURL, sharing limiter to
// coordinate rate-limit backpressure across all callers.
func NewClient(baseURL string, limiter *RateLimiter) *client {
	return &client{
		baseURL: baseURL,
		limiter: limiter,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// GetOrderStatus queries the accrual system for order's current accrual
// status. It returns (nil, nil) if the order is not registered in the
// accrual system (204). It returns ErrRateLimited if the accrual system
// responded 429; the shared RateLimiter has already been paused by the
// time this returns, so callers should treat it as expected backpressure.
func (c *client) GetOrderStatus(ctx context.Context, order string) (*orderResponse, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}

	reqURL := fmt.Sprintf("%s/api/orders/%s", c.baseURL, url.PathEscape(order))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		var result orderResponse
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			return nil, fmt.Errorf("decode response: %w", err)
		}
		return &result, nil

	case http.StatusNoContent:
		return nil, nil

	case http.StatusTooManyRequests:
		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
		c.limiter.Pause(retryAfter)
		return nil, ErrRateLimited

	default:
		return nil, fmt.Errorf("accrual: unexpected status %d", resp.StatusCode)
	}
}

func parseRetryAfter(header string) time.Duration {
	seconds, err := strconv.Atoi(header)
	if err != nil || seconds <= 0 {
		return time.Second
	}
	return time.Duration(seconds) * time.Second
}
