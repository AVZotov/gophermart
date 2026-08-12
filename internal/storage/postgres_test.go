package storage_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/AVZotov/gophermart/internal/domain"
	"github.com/AVZotov/gophermart/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	postgrescontainer "github.com/testcontainers/testcontainers-go/modules/postgres"
)

func setupStorage(t *testing.T) *storage.PostgresStorage {
	t.Helper()
	store, _ := setupStorageWithDSN(t)
	return store
}

func setupStorageWithDSN(t *testing.T) (*storage.PostgresStorage, string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	container, err := postgrescontainer.Run(
		ctx,
		"postgres:16-alpine",
		postgrescontainer.WithDatabase("gophermart"),
		postgrescontainer.WithUsername("gophermart"),
		postgrescontainer.WithPassword("gophermart"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(30*time.Second),
		),
	)
	require.NoError(t, err)
	t.Cleanup(
		func() {
			require.NoError(t, container.Terminate(context.Background()))
		},
	)

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)

	require.NoError(t, storage.RunMigrations(ctx, dsn))

	store, err := storage.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(store.Close)

	return store, dsn
}

func TestPostgresStorage_CreateUser_Success(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	user := &domain.User{Login: "alice", PasswordHash: "hash"}
	id, err := store.CreateUserWithBalance(ctx, user)

	require.NoError(t, err)
	require.Greater(t, id, int64(0))
}

func TestPostgresStorage_CreateUser_DuplicateLogin(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	_, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "bob", PasswordHash: "hash1"})
	require.NoError(t, err)

	_, err = store.CreateUserWithBalance(ctx, &domain.User{Login: "bob", PasswordHash: "hash2"})
	require.ErrorIs(t, err, domain.ErrUserExists)
}

func TestPostgresStorage_GetUserByLogin_NotFound(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	user, err := store.GetUserByLogin(ctx, "ghost")

	require.ErrorIs(t, err, domain.ErrUserNotFound)
	require.Nil(t, user)
}

func TestPostgresStorage_GetUserByLogin_Success(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	id, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "carol", PasswordHash: "hash"})
	require.NoError(t, err)

	user, err := store.GetUserByLogin(ctx, "carol")

	require.NoError(t, err)
	require.Equal(t, id, user.ID)
	require.Equal(t, "carol", user.Login)
	require.Equal(t, "hash", user.PasswordHash)
}

func TestPostgresStorage_CreateOrder_Success(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "dave", PasswordHash: "hash"})
	require.NoError(t, err)

	order, err := domain.NewOrder("79927398713")
	require.NoError(t, err)

	err = store.CreateOrder(ctx, order, userID)

	require.NoError(t, err)
}

func TestPostgresStorage_CreateOrder_AlreadyUploadedBySameUser(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "erin", PasswordHash: "hash"})
	require.NoError(t, err)

	order, err := domain.NewOrder("79927398713")
	require.NoError(t, err)

	require.NoError(t, store.CreateOrder(ctx, order, userID))

	err = store.CreateOrder(ctx, order, userID)

	require.ErrorIs(t, err, domain.ErrOrderAlreadyUploaded)
}

func TestPostgresStorage_CreateOrder_OwnedByAnotherUser(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID1, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "frank", PasswordHash: "hash"})
	require.NoError(t, err)
	userID2, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "grace", PasswordHash: "hash"})
	require.NoError(t, err)

	order, err := domain.NewOrder("79927398713")
	require.NoError(t, err)

	require.NoError(t, store.CreateOrder(ctx, order, userID1))

	err = store.CreateOrder(ctx, order, userID2)

	require.ErrorIs(t, err, domain.ErrOrderOwnedByAnotherUser)
}

func TestPostgresStorage_GetOrdersByUserID_Success(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "heidi", PasswordHash: "hash"})
	require.NoError(t, err)

	order1, err := domain.NewOrder("79927398713")
	require.NoError(t, err)
	order2, err := domain.NewOrder("12345678903")
	require.NoError(t, err)

	require.NoError(t, store.CreateOrder(ctx, order1, userID))
	require.NoError(t, store.CreateOrder(ctx, order2, userID))

	orders, err := store.GetOrdersByUserID(ctx, userID)

	require.NoError(t, err)
	require.Len(t, orders, 2)
	numbers := []string{orders[0].Number, orders[1].Number}
	require.ElementsMatch(t, []string{"79927398713", "12345678903"}, numbers)
	require.Equal(t, domain.OrderStatusNew, orders[0].Status)
}

func TestPostgresStorage_GetOrdersByUserID_Empty(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "ivan", PasswordHash: "hash"})
	require.NoError(t, err)

	orders, err := store.GetOrdersByUserID(ctx, userID)

	require.NoError(t, err)
	require.Empty(t, orders)
}

// TestPostgresStorage_CreateOrder_ConcurrentRace uploads the same order
// number for two different users concurrently, verifying that the unique
// constraint on order_number (not an in-Go check-then-write) is what
// arbitrates the race: exactly one caller must succeed and the other must
// observe domain.ErrOrderOwnedByAnotherUser. Run with -race to also confirm
// there is no data race in the storage implementation itself.
func TestPostgresStorage_CreateOrder_ConcurrentRace(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID1, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "judy", PasswordHash: "hash"})
	require.NoError(t, err)
	userID2, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "karl", PasswordHash: "hash"})
	require.NoError(t, err)

	order, err := domain.NewOrder("79927398713")
	require.NoError(t, err)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	userIDs := []int64{userID1, userID2}

	for i := range 2 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = store.CreateOrder(ctx, order, userIDs[i])
		}(i)
	}
	wg.Wait()

	successes, conflicts := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, domain.ErrOrderOwnedByAnotherUser):
			conflicts++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}

	require.Equal(t, 1, successes)
	require.Equal(t, 1, conflicts)
}

// TestPostgresStorage_UpdateOrderResult_DoesNotDoubleCredit simulates a
// duplicate/late polling job delivering a result for an order that has
// already been finalized: UpdateOrderResult must be a no-op the second
// time, not credit the balance again.
func TestPostgresStorage_UpdateOrderResult_DoesNotDoubleCredit(t *testing.T) {
	store, dsn := setupStorageWithDSN(t)
	ctx := context.Background()

	userID, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "leo", PasswordHash: "hash"})
	require.NoError(t, err)

	order, err := domain.NewOrder("79927398713")
	require.NoError(t, err)
	require.NoError(t, store.CreateOrder(ctx, order, userID))

	accrual := int64(500)
	require.NoError(t, store.UpdateOrderResult(ctx, order.Number, domain.OrderStatusProcessed, &accrual, userID))
	require.NoError(t, store.UpdateOrderResult(ctx, order.Number, domain.OrderStatusProcessed, &accrual, userID))

	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	defer pool.Close()

	var currentCents int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT current_cents FROM balances WHERE user_id = $1`, userID).Scan(&currentCents))

	require.Equal(t, accrual, currentCents)
}

func TestPostgresStorage_Debit_Success(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "mallory", PasswordHash: "hash"})
	require.NoError(t, err)

	order, err := domain.NewOrder("79927398713")
	require.NoError(t, err)
	require.NoError(t, store.CreateOrder(ctx, order, userID))

	accrual := int64(1000)
	require.NoError(t, store.UpdateOrderResult(ctx, order.Number, domain.OrderStatusProcessed, &accrual, userID))

	err = store.Debit(ctx, userID, order.Number, 400)
	require.NoError(t, err)

	balance, err := store.GetBalance(ctx, userID)
	require.NoError(t, err)
	require.Equal(t, int64(600), balance.CurrentCents)
	require.Equal(t, int64(400), balance.WithdrawnCents)

	withdrawals, err := store.GetWithdrawals(ctx, userID)
	require.NoError(t, err)
	require.Len(t, withdrawals, 1)
	require.Equal(t, order.Number, withdrawals[0].OrderNumber)
	require.Equal(t, int64(400), withdrawals[0].SumCents)
}

func TestPostgresStorage_Debit_InsufficientFunds(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "niaj", PasswordHash: "hash"})
	require.NoError(t, err)

	order, err := domain.NewOrder("79927398713")
	require.NoError(t, err)

	err = store.Debit(ctx, userID, order.Number, 100)
	require.ErrorIs(t, err, domain.ErrInsufficientFunds)

	balance, err := store.GetBalance(ctx, userID)
	require.NoError(t, err)
	require.Equal(t, int64(0), balance.CurrentCents)
	require.Equal(t, int64(0), balance.WithdrawnCents)

	withdrawals, err := store.GetWithdrawals(ctx, userID)
	require.NoError(t, err)
	require.Empty(t, withdrawals)
}

// TestPostgresStorage_Debit_ConcurrentRace fires two concurrent withdrawals
// of the same amount against a balance that covers exactly one of them,
// verifying that the atomic conditional UPDATE in Debit (not any
// application-level locking) arbitrates the race: exactly one caller must
// succeed and the other must observe domain.ErrInsufficientFunds, with the
// final balance left in a fully-consistent (not double-debited, not
// partial) state. Run with -race to also confirm there is no data race in
// the storage implementation itself.
func TestPostgresStorage_Debit_ConcurrentRace(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "olivia", PasswordHash: "hash"})
	require.NoError(t, err)

	order, err := domain.NewOrder("79927398713")
	require.NoError(t, err)
	require.NoError(t, store.CreateOrder(ctx, order, userID))

	accrual := int64(100)
	require.NoError(t, store.UpdateOrderResult(ctx, order.Number, domain.OrderStatusProcessed, &accrual, userID))

	var wg sync.WaitGroup
	errs := make([]error, 2)

	for i := range 2 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = store.Debit(ctx, userID, order.Number, 100)
		}(i)
	}
	wg.Wait()

	successes, insufficientFunds := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, domain.ErrInsufficientFunds):
			insufficientFunds++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}

	require.Equal(t, 1, successes)
	require.Equal(t, 1, insufficientFunds)

	balance, err := store.GetBalance(ctx, userID)
	require.NoError(t, err)
	require.Equal(t, int64(0), balance.CurrentCents)
	require.Equal(t, int64(100), balance.WithdrawnCents)

	withdrawals, err := store.GetWithdrawals(ctx, userID)
	require.NoError(t, err)
	require.Len(t, withdrawals, 1)
}

// TestPostgresStorage_GetPendingOrders_ExcludesFinalStatuses verifies the
// query backing the accrual polling loop only returns NEW/PROCESSING
// orders, never PROCESSED/INVALID ones (the loop would otherwise poll
// finalized orders forever).
func TestPostgresStorage_GetPendingOrders_ExcludesFinalStatuses(t *testing.T) {
	store := setupStorage(t)
	ctx := context.Background()

	userID, err := store.CreateUserWithBalance(ctx, &domain.User{Login: "peggy", PasswordHash: "hash"})
	require.NoError(t, err)

	newOrder, err := domain.NewOrder("79927398713")
	require.NoError(t, err)
	require.NoError(t, store.CreateOrder(ctx, newOrder, userID))

	processingOrder, err := domain.NewOrder("12345678903")
	require.NoError(t, err)
	require.NoError(t, store.CreateOrder(ctx, processingOrder, userID))
	require.NoError(t, store.UpdateOrderResult(ctx, processingOrder.Number, domain.OrderStatusProcessing, nil, userID))

	processedOrder, err := domain.NewOrder("346436439")
	require.NoError(t, err)
	require.NoError(t, store.CreateOrder(ctx, processedOrder, userID))
	accrual := int64(100)
	require.NoError(t, store.UpdateOrderResult(ctx, processedOrder.Number, domain.OrderStatusProcessed, &accrual, userID))

	invalidOrder, err := domain.NewOrder("4561261212345467")
	require.NoError(t, err)
	require.NoError(t, store.CreateOrder(ctx, invalidOrder, userID))
	require.NoError(t, store.UpdateOrderResult(ctx, invalidOrder.Number, domain.OrderStatusInvalid, nil, userID))

	pending, err := store.GetPendingOrders(ctx)

	require.NoError(t, err)
	numbers := make([]string, len(pending))
	for i, o := range pending {
		numbers[i] = o.Number
	}
	require.ElementsMatch(t, []string{newOrder.Number, processingOrder.Number}, numbers)
}

// TestPostgresStorage_New_PingFailure verifies New surfaces a connectivity
// error (and closes the pool it created) when the database is unreachable,
// rather than returning a storage that will fail on first use.
func TestPostgresStorage_New_PingFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := storage.New(ctx, "postgresql://postgres:postgres@localhost:1/nonexistent?sslmode=disable")

	require.Error(t, err)
}
