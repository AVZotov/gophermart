package storage

import (
	"context"
	"time"

	"github.com/AVZotov/gophermart/internal/domain"
)

// PendingOrder identifies an order awaiting a final accrual result.
type PendingOrder struct {
	Number string
	UserID int64
}

// Balance holds a user's current and withdrawn point totals, in cents.
type Balance struct {
	CurrentCents   int64
	WithdrawnCents int64
}

// Withdrawal is a single point withdrawal record.
type Withdrawal struct {
	OrderNumber string
	SumCents    int64
	ProcessedAt time.Time
}

// Storage is the persistence interface required by the service layer. It
// performs CRUD operations only; business logic and validation in
// internal/service.
type Storage interface {
	// CreateUserWithBalance inserts user and initial balance and returns its generated ID. It returns
	// domain.ErrUserExists if the login is already taken.
	CreateUserWithBalance(ctx context.Context, user *domain.User) (int64, error)
	// GetUserByLogin fetches the user with the given login. It returns
	// domain.ErrUserNotFound if no such user exists.
	GetUserByLogin(ctx context.Context, login string) (*domain.User, error)
	// CreateOrder inserts order for userID. It returns
	// domain.ErrOrderAlreadyUploaded if userID already uploaded this order
	// number, or domain.ErrOrderOwnedByAnotherUser if another user did.
	CreateOrder(ctx context.Context, order *domain.Order, userID int64) error
	// GetOrdersByUserID fetches all orders uploaded by userID, ordered by
	// upload time descending.
	GetOrdersByUserID(ctx context.Context, userID int64) ([]*domain.Order, error)
	// UpdateOrderResult sets the final status (and accrual amount, if any)
	// for orderNumber belonging to userID.
	UpdateOrderResult(
		ctx context.Context, orderNumber string, status domain.OrderStatus, accrualCents *int64, userID int64,
	) error
	// GetPendingOrders fetches all orders still awaiting a final accrual
	// result (status NEW or PROCESSING), for polling.
	GetPendingOrders(ctx context.Context) ([]PendingOrder, error)
	// Close releases any resources held by the implementation.
	Close()
	// GetBalance fetches the current balance for userID.
	GetBalance(ctx context.Context, userID int64) (*Balance, error)
	// Debit atomically deducts sumCents from userID's balance and records the
	// withdrawal, in a single transaction. It returns domain.ErrInsufficientFunds
	// if the balance is too low (condition checked atomically via the UPDATE,
	// not a separate pre-check).
	Debit(ctx context.Context, userID int64, orderNumber string, sumCents int64) error
	// GetWithdrawals fetches all withdrawals made by userID, ordered by
	// processing time descending.
	GetWithdrawals(ctx context.Context, userID int64) ([]Withdrawal, error)
}
