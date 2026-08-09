package storage

import (
	"context"

	"github.com/AVZotov/gophermart/internal/domain"
)

type PendingOrder struct {
	Number string
	UserID int64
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
	UpdateOrderResult(
		ctx context.Context, orderNumber string, status domain.OrderStatus, accrualCents *int64, userID int64,
	) error
	// GetPendingOrders fetches all orders still awaiting a final accrual
	// result (status NEW or PROCESSING), for polling.
	GetPendingOrders(ctx context.Context) ([]PendingOrder, error)
	// Close releases any resources held by the implementation.
	Close()
}
