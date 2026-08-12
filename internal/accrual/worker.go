package accrual

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/AVZotov/gophermart/internal/domain"
	"github.com/AVZotov/gophermart/internal/logger"
	"github.com/AVZotov/gophermart/internal/storage"
)

const (
	pollInterval = 2 * time.Second
	workerCount  = 5
)

// accrualClient is the subset of Client's API the Pool depends on, extracted
// so tests can substitute a mock without hitting the real accrual system.
type accrualClient interface {
	GetOrderStatus(ctx context.Context, order string) (*orderResponse, error)
}

// pool periodically polls the accrual system for pending orders and
// updates their status (and balance, on credit) through a fixed-size
// worker pool.
type pool struct {
	store  storage.Storage
	client accrualClient
	logger logger.Logger
}

// NewPool constructs a pool that reads pending orders from store, queries
// their status via client, and logs through l.
func NewPool(store storage.Storage, client accrualClient, l logger.Logger) *pool {
	return &pool{store: store, client: client, logger: l}
}

// Run starts the polling producer and worker goroutines. It blocks until
// ctx is canceled, then waits for in-flight work to finish before
// returning.
func (p *pool) Run(ctx context.Context) {
	jobs := make(chan storage.PendingOrder, workerCount)

	var wg sync.WaitGroup
	for range workerCount {
		wg.Go(func() {
			p.worker(ctx, jobs)
		})
	}

	p.produce(ctx, jobs)
	close(jobs)
	wg.Wait()
}

func (p *pool) produce(ctx context.Context, jobs chan<- storage.PendingOrder) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			orders, err := p.store.GetPendingOrders(ctx)
			if err != nil {
				p.logger.Error("get pending orders failed", "err", err)
				continue
			}
			for _, o := range orders {
				select {
				case jobs <- o:
				case <-ctx.Done():
					return
				}
			}
		case <-ctx.Done():
			return
		}
	}
}

func (p *pool) worker(ctx context.Context, jobs <-chan storage.PendingOrder) {
	for {
		select {
		case job, ok := <-jobs:
			if !ok {
				return
			}
			p.process(ctx, job)
		case <-ctx.Done():
			return
		}
	}
}

func (p *pool) process(ctx context.Context, job storage.PendingOrder) {
	result, err := p.client.GetOrderStatus(ctx, job.Number)
	if err != nil {
		if errors.Is(err, ErrRateLimited) {
			p.logger.Warn("accrual rate limited, pausing", "order", job.Number)
			return
		}
		p.logger.Error("get order status failed", "order", job.Number, "err", err)
		return
	}

	if result == nil {
		return
	}

	status, accrualCents := mapAccrualResult(result)
	if status == "" {
		return
	}

	if err := p.store.UpdateOrderResult(ctx, job.Number, status, accrualCents, job.UserID); err != nil {
		p.logger.Error("update order result failed", "order", job.Number, "err", err)
		return
	}

	p.logger.Info("order status updated", "order", job.Number, "status", status, "accrual_cents", accrualCents)
}

func mapAccrualResult(r *orderResponse) (domain.OrderStatus, *int64) {
	switch r.Status {
	case "PROCESSED":
		cents := int64(math.Round(r.Accrual * 100))
		return domain.OrderStatusProcessed, &cents
	case "INVALID":
		return domain.OrderStatusInvalid, nil
	case "PROCESSING":
		return domain.OrderStatusProcessing, nil
	default: // REGISTERED — не финальный статус
		return "", nil
	}
}
