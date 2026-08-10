package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AVZotov/gophermart/internal/auth"
	"github.com/AVZotov/gophermart/internal/domain"
	"github.com/AVZotov/gophermart/internal/service"
	"github.com/AVZotov/gophermart/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type noopLogger struct{}

func (noopLogger) Debug(msg string, args ...interface{}) {}
func (noopLogger) Info(msg string, args ...interface{})  {}
func (noopLogger) Warn(msg string, args ...interface{})  {}
func (noopLogger) Error(msg string, args ...interface{}) {}
func (noopLogger) Sync() error                           { return nil }

type fakeStorage struct {
	createOrderFunc       func(ctx context.Context, order *domain.Order, userID int64) error
	getOrdersByUserIDFunc func(ctx context.Context, userID int64) ([]*domain.Order, error)
	getBalanceFunc        func(ctx context.Context, userID int64) (*storage.Balance, error)
	debitFunc             func(ctx context.Context, userID int64, orderNumber string, sumCents int64) error
	getWithdrawalsFunc    func(ctx context.Context, userID int64) ([]storage.Withdrawal, error)
}

func (f *fakeStorage) GetBalance(ctx context.Context, userID int64) (*storage.Balance, error) {
	return f.getBalanceFunc(ctx, userID)
}

func (f *fakeStorage) Debit(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
	return f.debitFunc(ctx, userID, orderNumber, sumCents)
}

func (f *fakeStorage) GetWithdrawals(ctx context.Context, userID int64) ([]storage.Withdrawal, error) {
	return f.getWithdrawalsFunc(ctx, userID)
}

func (f *fakeStorage) CreateUserWithBalance(ctx context.Context, user *domain.User) (int64, error) {
	return 0, nil
}

func (f *fakeStorage) GetUserByLogin(ctx context.Context, login string) (*domain.User, error) {
	return nil, nil
}

func (f *fakeStorage) CreateOrder(ctx context.Context, order *domain.Order, userID int64) error {
	return f.createOrderFunc(ctx, order, userID)
}

func (f *fakeStorage) GetOrdersByUserID(ctx context.Context, userID int64) ([]*domain.Order, error) {
	return f.getOrdersByUserIDFunc(ctx, userID)
}

func (f *fakeStorage) UpdateOrderResult(
	ctx context.Context, orderNumber string, status domain.OrderStatus, accrualCents *int64, userID int64,
) error {
	panic("not implemented")
}

func (f *fakeStorage) GetPendingOrders(ctx context.Context) ([]storage.PendingOrder, error) {
	panic("not implemented")
}

func (f *fakeStorage) Close() {}

func newTestHandler(store *fakeStorage) *Handler {
	svc := service.NewService(store, []byte("test-secret"))
	return NewHandler(svc, noopLogger{})
}

func withUserID(req *http.Request, userID int64) *http.Request {
	return req.WithContext(auth.WithUserID(req.Context(), userID))
}

func TestHandler_UploadOrder_Success(t *testing.T) {
	store := &fakeStorage{
		createOrderFunc: func(ctx context.Context, order *domain.Order, userID int64) error {
			return nil
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodPost, "/api/user/orders", strings.NewReader("79927398713"))
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.uploadOrder(rec, req)

	assert.Equal(t, http.StatusAccepted, rec.Code)
}

func TestHandler_UploadOrder_AlreadyUploadedByOwner(t *testing.T) {
	store := &fakeStorage{
		createOrderFunc: func(ctx context.Context, order *domain.Order, userID int64) error {
			return domain.ErrOrderAlreadyUploaded
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodPost, "/api/user/orders", strings.NewReader("79927398713"))
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.uploadOrder(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestHandler_UploadOrder_OwnedByAnotherUser(t *testing.T) {
	store := &fakeStorage{
		createOrderFunc: func(ctx context.Context, order *domain.Order, userID int64) error {
			return domain.ErrOrderOwnedByAnotherUser
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodPost, "/api/user/orders", strings.NewReader("79927398713"))
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.uploadOrder(rec, req)

	assert.Equal(t, http.StatusConflict, rec.Code)
}

func TestHandler_UploadOrder_InvalidNumber(t *testing.T) {
	store := &fakeStorage{
		createOrderFunc: func(ctx context.Context, order *domain.Order, userID int64) error {
			t.Fatal("storage should not be called for an invalid order number")
			return nil
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodPost, "/api/user/orders", strings.NewReader("12345678900"))
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.uploadOrder(rec, req)

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
}

func TestHandler_UploadOrder_EmptyBody(t *testing.T) {
	store := &fakeStorage{}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodPost, "/api/user/orders", strings.NewReader(""))
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.uploadOrder(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestHandler_UploadOrder_MissingUserID(t *testing.T) {
	store := &fakeStorage{}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodPost, "/api/user/orders", strings.NewReader("79927398713"))
	rec := httptest.NewRecorder()

	h.uploadOrder(rec, req)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestHandler_GetOrders_Success(t *testing.T) {
	store := &fakeStorage{
		getOrdersByUserIDFunc: func(ctx context.Context, userID int64) ([]*domain.Order, error) {
			return []*domain.Order{{Number: "79927398713", Status: domain.OrderStatusNew}}, nil
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodGet, "/api/user/orders", nil)
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.getOrders(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "79927398713")
}

func TestHandler_GetOrders_NoContent(t *testing.T) {
	store := &fakeStorage{
		getOrdersByUserIDFunc: func(ctx context.Context, userID int64) ([]*domain.Order, error) {
			return nil, nil
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodGet, "/api/user/orders", nil)
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.getOrders(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
}

func TestHandler_GetOrders_MissingUserID(t *testing.T) {
	store := &fakeStorage{}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodGet, "/api/user/orders", nil)
	rec := httptest.NewRecorder()

	h.getOrders(rec, req)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestHandler_Withdraw_NonPositiveSum(t *testing.T) {
	for _, sum := range []string{"0", "-10"} {
		store := &fakeStorage{
			debitFunc: func(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
				t.Fatal("storage should not be called for a non-positive sum")
				return nil
			},
		}
		h := newTestHandler(store)

		req := httptest.NewRequest(
			http.MethodPost, "/api/user/balance/withdraw",
			strings.NewReader(`{"order":"79927398713","sum":`+sum+`}`),
		)
		req = withUserID(req, 1)
		rec := httptest.NewRecorder()

		h.withdraw(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	}
}

func TestHandler_Withdraw_Success(t *testing.T) {
	store := &fakeStorage{
		debitFunc: func(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
			return nil
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(
		http.MethodPost, "/api/user/balance/withdraw",
		strings.NewReader(`{"order":"79927398713","sum":123.45}`),
	)
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.withdraw(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestHandler_Withdraw_InvalidOrderID(t *testing.T) {
	store := &fakeStorage{
		debitFunc: func(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
			return domain.ErrInvalidOrderID
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(
		http.MethodPost, "/api/user/balance/withdraw",
		strings.NewReader(`{"order":"12345678900","sum":10}`),
	)
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.withdraw(rec, req)

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
}

func TestHandler_Withdraw_InsufficientFunds(t *testing.T) {
	store := &fakeStorage{
		debitFunc: func(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
			return domain.ErrInsufficientFunds
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(
		http.MethodPost, "/api/user/balance/withdraw",
		strings.NewReader(`{"order":"79927398713","sum":10}`),
	)
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.withdraw(rec, req)

	assert.Equal(t, http.StatusPaymentRequired, rec.Code)
}

func TestHandler_Withdraw_MalformedJSON(t *testing.T) {
	store := &fakeStorage{
		debitFunc: func(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
			t.Fatal("storage should not be called for a malformed body")
			return nil
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(
		http.MethodPost, "/api/user/balance/withdraw", strings.NewReader(`{"order":`),
	)
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.withdraw(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestHandler_GetBalance_ConversionCorrect(t *testing.T) {
	store := &fakeStorage{
		getBalanceFunc: func(ctx context.Context, userID int64) (*storage.Balance, error) {
			return &storage.Balance{CurrentCents: 12345, WithdrawnCents: 0}, nil
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodGet, "/api/user/balance", nil)
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.getBalance(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"current":123.45,"withdrawn":0}`, rec.Body.String())
}

func TestHandler_GetBalance_MissingUserID(t *testing.T) {
	store := &fakeStorage{}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodGet, "/api/user/balance", nil)
	rec := httptest.NewRecorder()

	h.getBalance(rec, req)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestHandler_GetWithdrawals_Empty(t *testing.T) {
	store := &fakeStorage{
		getWithdrawalsFunc: func(ctx context.Context, userID int64) ([]storage.Withdrawal, error) {
			return nil, nil
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodGet, "/api/user/withdrawals", nil)
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.getWithdrawals(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
}

func TestHandler_GetWithdrawals_NonEmpty(t *testing.T) {
	processedAt := time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC)
	store := &fakeStorage{
		getWithdrawalsFunc: func(ctx context.Context, userID int64) ([]storage.Withdrawal, error) {
			return []storage.Withdrawal{
				{OrderNumber: "79927398713", SumCents: 5000, ProcessedAt: processedAt},
			}, nil
		},
	}
	h := newTestHandler(store)

	req := httptest.NewRequest(http.MethodGet, "/api/user/withdrawals", nil)
	req = withUserID(req, 1)
	rec := httptest.NewRecorder()

	h.getWithdrawals(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(
		t,
		`[{"order":"79927398713","sum":50,"processed_at":"2026-01-02T15:04:05Z"}]`,
		rec.Body.String(),
	)
}
