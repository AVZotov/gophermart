package accrual

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/AVZotov/gophermart/internal/domain"
	"github.com/AVZotov/gophermart/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeAccrualClient struct {
	getOrderStatusFunc func(ctx context.Context, order string) (*orderResponse, error)
}

func (f *fakeAccrualClient) GetOrderStatus(ctx context.Context, order string) (*orderResponse, error) {
	return f.getOrderStatusFunc(ctx, order)
}

type updateOrderResultCall struct {
	orderNumber  string
	status       domain.OrderStatus
	accrualCents *int64
	userID       int64
}

type fakePoolStorage struct {
	mu                sync.Mutex
	updateCalls       []updateOrderResultCall
	updateOrderResult func(ctx context.Context, orderNumber string, status domain.OrderStatus, accrualCents *int64, userID int64) error
	getPendingOrders  func(ctx context.Context) ([]storage.PendingOrder, error)
}

func (f *fakePoolStorage) GetBalance(ctx context.Context, userID int64) (*storage.Balance, error) {
	panic("not implemented")
}

func (f *fakePoolStorage) CreateUserWithBalance(ctx context.Context, user *domain.User) (int64, error) {
	panic("not implemented")
}

func (f *fakePoolStorage) GetUserByLogin(ctx context.Context, login string) (*domain.User, error) {
	panic("not implemented")
}

func (f *fakePoolStorage) CreateOrder(ctx context.Context, order *domain.Order, userID int64) error {
	panic("not implemented")
}

func (f *fakePoolStorage) GetOrdersByUserID(ctx context.Context, userID int64) ([]*domain.Order, error) {
	panic("not implemented")
}

func (f *fakePoolStorage) UpdateOrderResult(
	ctx context.Context, orderNumber string, status domain.OrderStatus, accrualCents *int64, userID int64,
) error {
	f.mu.Lock()
	f.updateCalls = append(f.updateCalls, updateOrderResultCall{
		orderNumber: orderNumber, status: status, accrualCents: accrualCents, userID: userID,
	})
	f.mu.Unlock()
	if f.updateOrderResult != nil {
		return f.updateOrderResult(ctx, orderNumber, status, accrualCents, userID)
	}
	return nil
}

func (f *fakePoolStorage) GetPendingOrders(ctx context.Context) ([]storage.PendingOrder, error) {
	if f.getPendingOrders != nil {
		return f.getPendingOrders(ctx)
	}
	return nil, nil
}

func (f *fakePoolStorage) Debit(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
	panic("not implemented")
}

func (f *fakePoolStorage) GetWithdrawals(ctx context.Context, userID int64) ([]storage.Withdrawal, error) {
	panic("not implemented")
}

func (f *fakePoolStorage) Close() {}

func (f *fakePoolStorage) calls() []updateOrderResultCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]updateOrderResultCall(nil), f.updateCalls...)
}

type logCall struct {
	level string
	msg   string
}

type fakeLogger struct {
	mu    sync.Mutex
	calls []logCall
}

func (f *fakeLogger) Debug(msg string, args ...any) { f.record("debug", msg) }
func (f *fakeLogger) Info(msg string, args ...any)  { f.record("info", msg) }
func (f *fakeLogger) Warn(msg string, args ...any)  { f.record("warn", msg) }
func (f *fakeLogger) Error(msg string, args ...any) { f.record("error", msg) }
func (f *fakeLogger) Sync() error                   { return nil }

func (f *fakeLogger) record(level, msg string) {
	f.mu.Lock()
	f.calls = append(f.calls, logCall{level: level, msg: msg})
	f.mu.Unlock()
}

func (f *fakeLogger) errorCalls() []logCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []logCall
	for _, c := range f.calls {
		if c.level == "error" {
			out = append(out, c)
		}
	}
	return out
}

func TestPool_Process_ProcessedWithNonzeroAccrual(t *testing.T) {
	store := &fakePoolStorage{}
	client := &fakeAccrualClient{
		getOrderStatusFunc: func(ctx context.Context, order string) (*orderResponse, error) {
			return &orderResponse{Order: order, Status: "PROCESSED", Accrual: 12.34}, nil
		},
	}
	p := NewPool(store, client, &fakeLogger{})

	p.process(context.Background(), storage.PendingOrder{Number: "12345", UserID: 1})

	calls := store.calls()
	require.Len(t, calls, 1)
	assert.Equal(t, "12345", calls[0].orderNumber)
	assert.Equal(t, domain.OrderStatusProcessed, calls[0].status)
	require.NotNil(t, calls[0].accrualCents)
	assert.Equal(t, int64(1234), *calls[0].accrualCents)
	assert.Equal(t, int64(1), calls[0].userID)
}

func TestPool_Process_ProcessedWithZeroAccrual(t *testing.T) {
	store := &fakePoolStorage{}
	client := &fakeAccrualClient{
		getOrderStatusFunc: func(ctx context.Context, order string) (*orderResponse, error) {
			return &orderResponse{Order: order, Status: "PROCESSED", Accrual: 0}, nil
		},
	}
	p := NewPool(store, client, &fakeLogger{})

	p.process(context.Background(), storage.PendingOrder{Number: "12345", UserID: 1})

	calls := store.calls()
	require.Len(t, calls, 1)
	assert.Equal(t, domain.OrderStatusProcessed, calls[0].status)
	require.NotNil(t, calls[0].accrualCents)
	assert.Equal(t, int64(0), *calls[0].accrualCents)
}

func TestPool_Process_Invalid(t *testing.T) {
	store := &fakePoolStorage{}
	client := &fakeAccrualClient{
		getOrderStatusFunc: func(ctx context.Context, order string) (*orderResponse, error) {
			return &orderResponse{Order: order, Status: "INVALID"}, nil
		},
	}
	p := NewPool(store, client, &fakeLogger{})

	p.process(context.Background(), storage.PendingOrder{Number: "12345", UserID: 1})

	calls := store.calls()
	require.Len(t, calls, 1)
	assert.Equal(t, domain.OrderStatusInvalid, calls[0].status)
	assert.Nil(t, calls[0].accrualCents)
}

func TestPool_Process_NonFinalStatus(t *testing.T) {
	store := &fakePoolStorage{}
	client := &fakeAccrualClient{
		getOrderStatusFunc: func(ctx context.Context, order string) (*orderResponse, error) {
			return &orderResponse{Order: order, Status: "REGISTERED"}, nil
		},
	}
	p := NewPool(store, client, &fakeLogger{})

	p.process(context.Background(), storage.PendingOrder{Number: "12345", UserID: 1})

	assert.Empty(t, store.calls())
}

func TestPool_Process_ProcessingStatus(t *testing.T) {
	store := &fakePoolStorage{}
	client := &fakeAccrualClient{
		getOrderStatusFunc: func(ctx context.Context, order string) (*orderResponse, error) {
			return &orderResponse{Order: order, Status: "PROCESSING"}, nil
		},
	}
	p := NewPool(store, client, &fakeLogger{})

	p.process(context.Background(), storage.PendingOrder{Number: "12345", UserID: 1})

	calls := store.calls()
	require.Len(t, calls, 1)
	assert.Equal(t, domain.OrderStatusProcessing, calls[0].status)
	assert.Nil(t, calls[0].accrualCents)
}

func TestPool_Process_NilResponse(t *testing.T) {
	store := &fakePoolStorage{}
	client := &fakeAccrualClient{
		getOrderStatusFunc: func(ctx context.Context, order string) (*orderResponse, error) {
			return nil, nil
		},
	}
	p := NewPool(store, client, &fakeLogger{})

	p.process(context.Background(), storage.PendingOrder{Number: "12345", UserID: 1})

	assert.Empty(t, store.calls())
}

func TestPool_Process_RateLimited(t *testing.T) {
	store := &fakePoolStorage{}
	log := &fakeLogger{}
	client := &fakeAccrualClient{
		getOrderStatusFunc: func(ctx context.Context, order string) (*orderResponse, error) {
			return nil, ErrRateLimited
		},
	}
	p := NewPool(store, client, log)

	p.process(context.Background(), storage.PendingOrder{Number: "12345", UserID: 1})

	assert.Empty(t, store.calls())
	assert.Empty(t, log.errorCalls())
}

func TestPool_Process_OtherError(t *testing.T) {
	store := &fakePoolStorage{}
	log := &fakeLogger{}
	client := &fakeAccrualClient{
		getOrderStatusFunc: func(ctx context.Context, order string) (*orderResponse, error) {
			return nil, errors.New("boom")
		},
	}
	p := NewPool(store, client, log)

	p.process(context.Background(), storage.PendingOrder{Number: "12345", UserID: 1})

	assert.Empty(t, store.calls())
	assert.NotEmpty(t, log.errorCalls())
}

// TestPool_Produce_DeliversPendingOrders waits out one real pollInterval
// tick to verify produce actually queries the store and forwards results
// onto the jobs channel — not just that it respects cancellation.
func TestPool_Produce_DeliversPendingOrders(t *testing.T) {
	order := storage.PendingOrder{Number: "12345", UserID: 1}
	store := &fakePoolStorage{
		getPendingOrders: func(ctx context.Context) ([]storage.PendingOrder, error) {
			return []storage.PendingOrder{order}, nil
		},
	}
	p := NewPool(store, &fakeAccrualClient{}, &fakeLogger{})

	ctx := t.Context()
	jobs := make(chan storage.PendingOrder, 1)
	go p.produce(ctx, jobs)

	select {
	case got := <-jobs:
		assert.Equal(t, order, got)
	case <-time.After(3 * time.Second):
		t.Fatal("expected a pending order on jobs channel within one poll interval")
	}
}

// TestPool_Produce_ContinuesAfterGetPendingOrdersError verifies a failed
// poll is logged and does not stop the producer loop.
func TestPool_Produce_ContinuesAfterGetPendingOrdersError(t *testing.T) {
	store := &fakePoolStorage{
		getPendingOrders: func(ctx context.Context) ([]storage.PendingOrder, error) {
			return nil, errors.New("db down")
		},
	}
	log := &fakeLogger{}
	p := NewPool(store, &fakeAccrualClient{}, log)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	jobs := make(chan storage.PendingOrder, 1)

	done := make(chan struct{})
	go func() {
		p.produce(ctx, jobs)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("produce did not return after context timeout")
	}
	assert.NotEmpty(t, log.errorCalls())
}

func TestPool_Run_RespectsContextCancellation(t *testing.T) {
	store := &fakePoolStorage{
		getPendingOrders: func(ctx context.Context) ([]storage.PendingOrder, error) {
			return nil, nil
		},
	}
	client := &fakeAccrualClient{
		getOrderStatusFunc: func(ctx context.Context, order string) (*orderResponse, error) {
			return nil, nil
		},
	}
	p := NewPool(store, client, &fakeLogger{})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		p.Run(ctx)
		close(done)
	}()

	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Pool.Run did not return after context cancellation")
	}
}
