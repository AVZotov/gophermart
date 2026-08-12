package service

import (
	"context"
	"testing"

	"github.com/AVZotov/gophermart/internal/domain"
	"github.com/AVZotov/gophermart/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

type fakeStorage struct {
	createUserFunc        func(ctx context.Context, user *domain.User) (int64, error)
	getUserByLoginFunc    func(ctx context.Context, login string) (*domain.User, error)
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
	return f.createUserFunc(ctx, user)
}

func (f *fakeStorage) GetUserByLogin(ctx context.Context, login string) (*domain.User, error) {
	return f.getUserByLoginFunc(ctx, login)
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

var testSecret = []byte("test-secret")

func TestService_Register_Success(t *testing.T) {
	store := &fakeStorage{
		createUserFunc: func(ctx context.Context, user *domain.User) (int64, error) {
			assert.Equal(t, "alice", user.Login)
			assert.NotEmpty(t, user.PasswordHash)
			return 1, nil
		},
	}
	svc := NewService(store, testSecret)

	token, err := svc.Register(context.Background(), "alice", "password123")

	require.NoError(t, err)
	assert.NotEmpty(t, token)
}

func TestService_Register_DuplicateLogin(t *testing.T) {
	store := &fakeStorage{
		createUserFunc: func(ctx context.Context, user *domain.User) (int64, error) {
			return 0, domain.ErrUserExists
		},
	}
	svc := NewService(store, testSecret)

	token, err := svc.Register(context.Background(), "alice", "password123")

	require.ErrorIs(t, err, domain.ErrUserExists)
	assert.Empty(t, token)
}

func TestService_Register_PasswordTooLong(t *testing.T) {
	store := &fakeStorage{
		createUserFunc: func(ctx context.Context, user *domain.User) (int64, error) {
			t.Fatal("storage should not be called when the password exceeds bcrypt's limit")
			return 0, nil
		},
	}
	svc := NewService(store, testSecret)

	longPassword := string(make([]byte, 73))
	token, err := svc.Register(context.Background(), "alice", longPassword)

	require.ErrorIs(t, err, domain.ErrPasswordTooLong)
	assert.Empty(t, token)
}

func TestService_Login_Success(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	require.NoError(t, err)

	store := &fakeStorage{
		getUserByLoginFunc: func(ctx context.Context, login string) (*domain.User, error) {
			assert.Equal(t, "alice", login)
			return &domain.User{ID: 1, Login: "alice", PasswordHash: string(hash)}, nil
		},
	}
	svc := NewService(store, testSecret)

	token, err := svc.Login(context.Background(), "alice", "password123")

	require.NoError(t, err)
	assert.NotEmpty(t, token)
}

func TestService_Login_WrongPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	require.NoError(t, err)

	store := &fakeStorage{
		getUserByLoginFunc: func(ctx context.Context, login string) (*domain.User, error) {
			return &domain.User{ID: 1, Login: "alice", PasswordHash: string(hash)}, nil
		},
	}
	svc := NewService(store, testSecret)

	token, err := svc.Login(context.Background(), "alice", "wrong-password")

	require.ErrorIs(t, err, domain.ErrInvalidCredentials)
	assert.Empty(t, token)
}

func TestService_Login_UserNotFound(t *testing.T) {
	store := &fakeStorage{
		getUserByLoginFunc: func(ctx context.Context, login string) (*domain.User, error) {
			return nil, domain.ErrUserNotFound
		},
	}
	svc := NewService(store, testSecret)

	token, err := svc.Login(context.Background(), "ghost", "password123")

	require.ErrorIs(t, err, domain.ErrInvalidCredentials)
	assert.Empty(t, token)
}

func TestService_UploadOrder_Success(t *testing.T) {
	store := &fakeStorage{
		createOrderFunc: func(ctx context.Context, order *domain.Order, userID int64) error {
			assert.Equal(t, "79927398713", order.Number)
			assert.Equal(t, int64(1), userID)
			return nil
		},
	}
	svc := NewService(store, testSecret)

	err := svc.UploadOrder(context.Background(), 1, "79927398713")

	require.NoError(t, err)
}

func TestService_UploadOrder_InvalidNumber(t *testing.T) {
	store := &fakeStorage{
		createOrderFunc: func(ctx context.Context, order *domain.Order, userID int64) error {
			t.Fatal("storage should not be called for an invalid order number")
			return nil
		},
	}
	svc := NewService(store, testSecret)

	err := svc.UploadOrder(context.Background(), 1, "12345678900")

	require.ErrorIs(t, err, domain.ErrInvalidOrderID)
}

func TestService_UploadOrder_AlreadyUploadedByOwner(t *testing.T) {
	store := &fakeStorage{
		createOrderFunc: func(ctx context.Context, order *domain.Order, userID int64) error {
			return domain.ErrOrderAlreadyUploaded
		},
	}
	svc := NewService(store, testSecret)

	err := svc.UploadOrder(context.Background(), 1, "79927398713")

	require.ErrorIs(t, err, domain.ErrOrderAlreadyUploaded)
}

func TestService_UploadOrder_OwnedByAnotherUser(t *testing.T) {
	store := &fakeStorage{
		createOrderFunc: func(ctx context.Context, order *domain.Order, userID int64) error {
			return domain.ErrOrderOwnedByAnotherUser
		},
	}
	svc := NewService(store, testSecret)

	err := svc.UploadOrder(context.Background(), 1, "79927398713")

	require.ErrorIs(t, err, domain.ErrOrderOwnedByAnotherUser)
}

func TestService_GetOrders_Success(t *testing.T) {
	want := []*domain.Order{
		{Number: "79927398713", Status: domain.OrderStatusNew},
	}
	store := &fakeStorage{
		getOrdersByUserIDFunc: func(ctx context.Context, userID int64) ([]*domain.Order, error) {
			assert.Equal(t, int64(1), userID)
			return want, nil
		},
	}
	svc := NewService(store, testSecret)

	orders, err := svc.GetOrders(context.Background(), 1)

	require.NoError(t, err)
	assert.Equal(t, want, orders)
}

func TestService_GetOrders_StorageError(t *testing.T) {
	store := &fakeStorage{
		getOrdersByUserIDFunc: func(ctx context.Context, userID int64) ([]*domain.Order, error) {
			return nil, assert.AnError
		},
	}
	svc := NewService(store, testSecret)

	orders, err := svc.GetOrders(context.Background(), 1)

	require.ErrorIs(t, err, assert.AnError)
	assert.Nil(t, orders)
}

func TestService_Withdraw_Success(t *testing.T) {
	store := &fakeStorage{
		debitFunc: func(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
			assert.Equal(t, int64(1), userID)
			assert.Equal(t, "79927398713", orderNumber)
			assert.Equal(t, int64(12345), sumCents)
			return nil
		},
	}
	svc := NewService(store, testSecret)

	err := svc.Withdraw(context.Background(), 1, "79927398713", 12345)

	require.NoError(t, err)
}

func TestService_Withdraw_InvalidOrderNumber(t *testing.T) {
	store := &fakeStorage{
		debitFunc: func(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
			t.Fatal("storage should not be called for an invalid order number")
			return nil
		},
	}
	svc := NewService(store, testSecret)

	err := svc.Withdraw(context.Background(), 1, "12345678900", 100)

	require.ErrorIs(t, err, domain.ErrInvalidOrderID)
}

func TestService_Withdraw_InsufficientFunds(t *testing.T) {
	store := &fakeStorage{
		debitFunc: func(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
			return domain.ErrInsufficientFunds
		},
	}
	svc := NewService(store, testSecret)

	err := svc.Withdraw(context.Background(), 1, "79927398713", 100)

	require.ErrorIs(t, err, domain.ErrInsufficientFunds)
}

func TestService_GetBalance_Success(t *testing.T) {
	store := &fakeStorage{
		getBalanceFunc: func(ctx context.Context, userID int64) (*storage.Balance, error) {
			assert.Equal(t, int64(1), userID)
			return &storage.Balance{CurrentCents: 12345, WithdrawnCents: 678}, nil
		},
	}
	svc := NewService(store, testSecret)

	current, withdrawn, err := svc.GetBalance(context.Background(), 1)

	require.NoError(t, err)
	assert.Equal(t, int64(12345), current)
	assert.Equal(t, int64(678), withdrawn)
}

func TestService_GetBalance_StorageError(t *testing.T) {
	store := &fakeStorage{
		getBalanceFunc: func(ctx context.Context, userID int64) (*storage.Balance, error) {
			return nil, assert.AnError
		},
	}
	svc := NewService(store, testSecret)

	current, withdrawn, err := svc.GetBalance(context.Background(), 1)

	require.ErrorIs(t, err, assert.AnError)
	assert.Zero(t, current)
	assert.Zero(t, withdrawn)
}

func TestService_GetWithdrawals_Success(t *testing.T) {
	want := []storage.Withdrawal{{OrderNumber: "79927398713", SumCents: 500}}
	store := &fakeStorage{
		getWithdrawalsFunc: func(ctx context.Context, userID int64) ([]storage.Withdrawal, error) {
			assert.Equal(t, int64(1), userID)
			return want, nil
		},
	}
	svc := NewService(store, testSecret)

	withdrawals, err := svc.GetWithdrawals(context.Background(), 1)

	require.NoError(t, err)
	assert.Equal(t, want, withdrawals)
}

func TestService_GetWithdrawals_StorageError(t *testing.T) {
	store := &fakeStorage{
		getWithdrawalsFunc: func(ctx context.Context, userID int64) ([]storage.Withdrawal, error) {
			return nil, assert.AnError
		},
	}
	svc := NewService(store, testSecret)

	withdrawals, err := svc.GetWithdrawals(context.Background(), 1)

	require.ErrorIs(t, err, assert.AnError)
	assert.Nil(t, withdrawals)
}
