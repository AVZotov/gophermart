package accrual

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClient_GetOrderStatus_OK(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"order":"12345","status":"PROCESSED","accrual":500.5}`))
		}),
	)
	defer server.Close()

	client := NewClient(server.URL, &RateLimiter{})

	result, err := client.GetOrderStatus(context.Background(), "12345")

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, "12345", result.Order)
	assert.Equal(t, "PROCESSED", result.Status)
	assert.Equal(t, 500.5, result.Accrual)
}

func TestClient_GetOrderStatus_NoContent(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}),
	)
	defer server.Close()

	client := NewClient(server.URL, &RateLimiter{})

	result, err := client.GetOrderStatus(context.Background(), "12345")

	require.NoError(t, err)
	assert.Nil(t, result)
}

func TestClient_GetOrderStatus_TooManyRequests_PausesLimiter(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusTooManyRequests)
		}),
	)
	defer server.Close()

	limiter := &RateLimiter{}
	client := NewClient(server.URL, limiter)

	_, err := client.GetOrderStatus(context.Background(), "12345")

	require.ErrorIs(t, err, ErrRateLimited)

	waitCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	waitErr := limiter.Wait(waitCtx)
	assert.ErrorIs(t, waitErr, context.DeadlineExceeded, "limiter should still be paused shortly after a 429")
}

func TestClient_GetOrderStatus_UnexpectedStatus(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}),
	)
	defer server.Close()

	client := NewClient(server.URL, &RateLimiter{})

	_, err := client.GetOrderStatus(context.Background(), "12345")

	assert.Error(t, err)
}

func TestParseRetryAfter(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   time.Duration
	}{
		{"valid seconds", "5", 5 * time.Second},
		{"non-numeric", "not-a-number", time.Second},
		{"zero", "0", time.Second},
		{"negative", "-1", time.Second},
		{"empty", "", time.Second},
	}
	for _, tt := range tests {
		t.Run(
			tt.name, func(t *testing.T) {
				assert.Equal(t, tt.want, parseRetryAfter(tt.header))
			},
		)
	}
}
