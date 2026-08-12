package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/AVZotov/gophermart/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStorage is a pgx/v5-backed implementation of Storage.
type PostgresStorage struct {
	pool *pgxpool.Pool
}

var _ Storage = (*PostgresStorage)(nil)

// New creates a PostgresStorage connected to dsn, verifying connectivity
// with a ping before returning.
func New(ctx context.Context, dsn string) (*PostgresStorage, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &PostgresStorage{pool: pool}, nil
}

// Close closes the underlying connection pool.
func (s *PostgresStorage) Close() {
	s.pool.Close()
}

// CreateUserWithBalance inserts user (login and password hash) and returns its
// generated ID. It returns domain.ErrUserExists if the login already exists
// (unique constraint violation, pgerrcode 23505).
// It creates initial record in balance table. Both operations performed in one transaction
func (s *PostgresStorage) CreateUserWithBalance(ctx context.Context, user *domain.User) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	userQuery := `INSERT INTO users (login, password_hash) VALUES ($1, $2) RETURNING id`
	row := tx.QueryRow(ctx, userQuery, user.Login, user.PasswordHash)

	var id int64
	if err := row.Scan(&id); err != nil {
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
			return 0, domain.ErrUserExists
		}
		return 0, err
	}

	balanceQuery := `INSERT INTO balances (user_id) VALUES ($1)`
	if _, err := tx.Exec(ctx, balanceQuery, id); err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return id, nil
}

// GetUserByLogin fetches the user with the given login. It returns
// domain.ErrUserNotFound if no such user exists.
func (s *PostgresStorage) GetUserByLogin(ctx context.Context, login string) (*domain.User, error) {
	query := `SELECT id, login, password_hash FROM users WHERE login = $1`
	row := s.pool.QueryRow(ctx, query, login)

	var user domain.User
	if err := row.Scan(&user.ID, &user.Login, &user.PasswordHash); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrUserNotFound
		}
		return nil, err
	}
	return &user, nil
}

// CreateOrder inserts order for userID, relying on the unique constraint on
// order_number to detect duplicates atomically. On a unique violation (pgerrcode 23505)
// it looks up the existing owner to distinguish domain.ErrOrderAlreadyUploaded
// (same user) from domain.ErrOrderOwnedByAnotherUser (different user).
func (s *PostgresStorage) CreateOrder(ctx context.Context, order *domain.Order, userID int64) error {
	insertQuery := `INSERT INTO orders (order_number, user_id) VALUES ($1, $2)`

	_, err := s.pool.Exec(ctx, insertQuery, order.Number, userID)
	if err == nil {
		return nil
	}

	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok || pgErr.Code != "23505" {
		return err
	}

	selectQuery := `SELECT user_id FROM orders WHERE order_number = $1`
	row := s.pool.QueryRow(ctx, selectQuery, order.Number)

	var existingUserID int64
	if err := row.Scan(&existingUserID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("order %q vanished after unique violation: %w", order.Number, err)
		}
		return err
	}

	if existingUserID != userID {
		return domain.ErrOrderOwnedByAnotherUser
	}
	return domain.ErrOrderAlreadyUploaded
}

// GetOrdersByUserID fetches all orders uploaded by userID, ordered by
// upload time descending. It returns a nil slice (not an error) if the
// user has no orders.
func (s *PostgresStorage) GetOrdersByUserID(ctx context.Context, userID int64) ([]*domain.Order, error) {
	query := `SELECT order_number, status, accrual_cents, uploaded_at FROM orders WHERE user_id = $1 ORDER BY uploaded_at DESC`

	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var orders []*domain.Order
	for rows.Next() {
		var o domain.Order
		if err := rows.Scan(&o.Number, &o.Status, &o.AccrualCents, &o.UploadedAt); err != nil {
			return nil, err
		}
		orders = append(orders, &o)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return orders, nil
}

// UpdateOrderResult sets the final status (and, when PROCESSED with a
// positive accrual, credits the balance) for orderNumber, in a single
// transaction. It is a no-op if the order is no longer NEW or PROCESSING.
func (s *PostgresStorage) UpdateOrderResult(
	ctx context.Context, orderNumber string, status domain.OrderStatus, accrualCents *int64, userID int64,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	updateQuery := `UPDATE orders SET status = $1, accrual_cents = $2
		WHERE order_number = $3 AND status IN ('NEW', 'PROCESSING')`
	tag, err := tx.Exec(ctx, updateQuery, status, accrualCents, orderNumber)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return tx.Commit(ctx)
	}

	if status == domain.OrderStatusProcessed && accrualCents != nil && *accrualCents > 0 {
		creditQuery := `UPDATE balances SET current_cents = current_cents + $1 WHERE user_id = $2`
		if _, err := tx.Exec(ctx, creditQuery, *accrualCents, userID); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

// GetPendingOrders fetches all orders still awaiting a final accrual
// result (status NEW or PROCESSING), for polling by the accrual worker.
func (s *PostgresStorage) GetPendingOrders(ctx context.Context) ([]PendingOrder, error) {
	query := `SELECT order_number, user_id FROM orders WHERE status IN ('NEW', 'PROCESSING')`

	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var orders []PendingOrder
	for rows.Next() {
		var o PendingOrder
		if err := rows.Scan(&o.Number, &o.UserID); err != nil {
			return nil, err
		}
		orders = append(orders, o)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return orders, nil
}

// GetBalance fetches the balance for userID. balances are created
// alongside the user (see CreateUserWithBalance), so a missing row here
// means something is wrong with the data, not a valid "user has no
// balance" case — any error is surfaced to the caller as-is (maps to 500).
func (s *PostgresStorage) GetBalance(ctx context.Context, userID int64) (*Balance, error) {
	query := `SELECT current_cents, withdrawn_cents FROM balances WHERE user_id = $1`
	row := s.pool.QueryRow(ctx, query, userID)
	var balance Balance
	if err := row.Scan(&balance.CurrentCents, &balance.WithdrawnCents); err != nil {
		return nil, err
	}
	return &balance, nil
}

// Debit atomically deducts sumCents from userID's balance and records the
// withdrawal, in a single transaction. It returns domain.ErrInsufficientFunds
// if the balance is too low (condition checked atomically via the UPDATE,
// not a separate pre-check).
func (s *PostgresStorage) Debit(ctx context.Context, userID int64, orderNumber string, sumCents int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	debitQuery := `UPDATE balances SET current_cents = current_cents - $1, withdrawn_cents = withdrawn_cents + $1 WHERE user_id = $2 AND current_cents >= $1`
	tag, err := tx.Exec(ctx, debitQuery, sumCents, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrInsufficientFunds
	}

	insertQuery := `INSERT INTO withdrawals (user_id, order_number, sum_cents) VALUES ($1, $2, $3)`
	if _, err := tx.Exec(ctx, insertQuery, userID, orderNumber, sumCents); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// GetWithdrawals fetches all withdrawals made by userID, ordered by
// processing time descending.
func (s *PostgresStorage) GetWithdrawals(ctx context.Context, userID int64) ([]Withdrawal, error) {
	query := `SELECT order_number, sum_cents, processed_at FROM withdrawals WHERE user_id = $1 ORDER BY processed_at DESC`
	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var withdrawals []Withdrawal
	for rows.Next() {
		var o Withdrawal
		if err := rows.Scan(&o.OrderNumber, &o.SumCents, &o.ProcessedAt); err != nil {
			return nil, err
		}
		withdrawals = append(withdrawals, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return withdrawals, nil
}
