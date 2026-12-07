package ledger

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("LEDGER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LEDGER_TEST_DATABASE_URL not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	require.NoError(t, err)
	t.Cleanup(func() { pool.Close() })
	return pool
}

func fixture(t *testing.T, pool *pgxpool.Pool) (userID, collection, external uuid.UUID) {
	t.Helper()
	q := db.New(pool)
	user, err := q.CreateUser(context.Background(), db.CreateUserParams{
		ID:           uuid.New(),
		Email:        fmt.Sprintf("test+%s@example.com", uuid.New().String()),
		PasswordHash: "x",
		FullName:     "Test User",
	})
	require.NoError(t, err)
	userID = user.ID

	ew, err := q.GetExternalWallet(context.Background())
	require.NoError(t, err)
	external = ew.ID

	coll, err := q.GetWalletByUserAndKind(context.Background(), db.GetWalletByUserAndKindParams{
		UserID: userID, Kind: "collection",
	})
	if err != nil {
		coll, err = q.CreateWallet(context.Background(), db.CreateWalletParams{
			ID:     uuid.New(),
			UserID: uuid.NullUUID{UUID: userID, Valid: true},
			Name:   "Collection",
			Kind:   "collection",
		})
		require.NoError(t, err)
	}
	collection = coll.ID

	err = db.WithTx(context.Background(), pool, func(tx *db.Queries) error {
		return tx.LockWallets(context.Background(), []uuid.UUID{collection, external})
	})
	require.NoError(t, err)
	return
}

func postBalanced(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, ref string, entries ...Entry) {
	t.Helper()
	s := New()
	_, wasCreated, err := s.Post(context.Background(), pool, db.CreateLedgerTransactionParams{
		ID:        uuid.New(),
		UserID:    userID,
		Type:      "pay_in",
		Reference: ref,
	}, entries)
	require.NoError(t, err)
	require.True(t, wasCreated)
}

func TestIntegration_BalancedPosting(t *testing.T) {
	pool := testDB(t)
	userID, collection, external := fixture(t, pool)
	postBalanced(t, pool, userID, "bal-1",
		Entry{WalletID: external, Direction: Debit, AmountKobo: 1000},
		Entry{WalletID: collection, Direction: Credit, AmountKobo: 1000},
	)
}

func TestIntegration_UnbalancedRejected(t *testing.T) {
	pool := testDB(t)
	userID, collection, external := fixture(t, pool)
	_, _, err := (New()).Post(context.Background(), pool, db.CreateLedgerTransactionParams{
		ID:        uuid.New(),
		UserID:    userID,
		Type:      "pay_in",
		Reference: "unbal-1",
	}, []Entry{
		{WalletID: external, Direction: Debit, AmountKobo: 1000},
		{WalletID: collection, Direction: Credit, AmountKobo: 999},
	})
	require.Error(t, err)
}

func TestIntegration_ZeroAndNegativeRejected(t *testing.T) {
	pool := testDB(t)
	userID, collection, _ := fixture(t, pool)
	_, _, err := (New()).Post(context.Background(), pool, db.CreateLedgerTransactionParams{
		ID: uuid.New(), UserID: userID, Type: "pay_in", Reference: "zero-1",
	}, []Entry{{WalletID: collection, Direction: Debit, AmountKobo: 0}})
	require.Error(t, err)

	_, _, err = (New()).Post(context.Background(), pool, db.CreateLedgerTransactionParams{
		ID: uuid.New(), UserID: userID, Type: "pay_in", Reference: "neg-1",
	}, []Entry{{WalletID: collection, Direction: Debit, AmountKobo: -5}})
	require.Error(t, err)
}

func TestIntegration_IdempotentReference(t *testing.T) {
	pool := testDB(t)
	userID, collection, external := fixture(t, pool)
	tx := db.CreateLedgerTransactionParams{
		ID:        uuid.New(),
		UserID:    userID,
		Type:      "pay_in",
		Reference: "idem-1",
	}
	s := New()
	_, created1, err := s.Post(context.Background(), pool, tx, []Entry{
		{WalletID: external, Direction: Debit, AmountKobo: 100},
		{WalletID: collection, Direction: Credit, AmountKobo: 100},
	})
	require.NoError(t, err)
	require.True(t, created1)

	_, created2, err := s.Post(context.Background(), pool, tx, []Entry{
		{WalletID: external, Direction: Debit, AmountKobo: 100},
		{WalletID: collection, Direction: Credit, AmountKobo: 100},
	})
	require.NoError(t, err)
	require.False(t, created2)
}

func TestIntegration_ConcurrentDuplicateReference(t *testing.T) {
	pool := testDB(t)
	userID, collection, external := fixture(t, pool)
	tx := db.CreateLedgerTransactionParams{
		ID:        uuid.New(),
		UserID:    userID,
		Type:      "pay_in",
		Reference: "conc-1",
	}
	entries := []Entry{
		{WalletID: external, Direction: Debit, AmountKobo: 100},
		{WalletID: collection, Direction: Credit, AmountKobo: 100},
	}
	var wg sync.WaitGroup
	var created int
	var mu sync.Mutex
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, c, err := (New()).Post(context.Background(), pool, tx, entries)
			if err != nil {
				return
			}
			mu.Lock()
			if c {
				created++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	assert.Equal(t, 1, created)
}

func TestIntegration_ConcurrentDebitsOnlyAffordableSucceeds(t *testing.T) {
	pool := testDB(t)
	userID, collection, external := fixture(t, pool)

	postBalanced(t, pool, userID, "fund-wallet",
		Entry{WalletID: external, Direction: Debit, AmountKobo: 1000},
		Entry{WalletID: collection, Direction: Credit, AmountKobo: 1000},
	)

	debit := func(ref string) error {
		_, _, err := (New()).Post(context.Background(), pool, db.CreateLedgerTransactionParams{
			ID:        uuid.New(),
			UserID:    userID,
			Type:      "pay_in",
			Reference: ref,
		}, []Entry{
			{WalletID: collection, Direction: Debit, AmountKobo: 600},
			{WalletID: external, Direction: Credit, AmountKobo: 600},
		})
		return err
	}

	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = debit(fmt.Sprintf("compete-%d", i))
		}(i)
	}
	wg.Wait()

	successes := 0
	for _, err := range results {
		if err == nil {
			successes++
		}
	}
	assert.Equal(t, 1, successes, "only one of two competing 600 debits against a 1000 wallet may succeed")
}

func TestIntegration_RollbackLeavesNoPartialRecords(t *testing.T) {
	pool := testDB(t)
	userID, collection, external := fixture(t, pool)

	q := db.New(pool)
	err := db.WithTx(context.Background(), pool, func(tx *db.Queries) error {
		if err := tx.LockWallets(context.Background(), []uuid.UUID{collection, external}); err != nil {
			return err
		}
		_, _, err := (New()).PostTx(context.Background(), tx, db.CreateLedgerTransactionParams{
			ID: uuid.New(), UserID: userID, Type: "pay_in", Reference: "rollback-1",
		}, []Entry{
			{WalletID: external, Direction: Debit, AmountKobo: 100},
			{WalletID: collection, Direction: Credit, AmountKobo: 100},
		})
		if err != nil {
			return err
		}
		return fmt.Errorf("forced rollback")
	})
	require.Error(t, err)

	entries, err := q.GetLedgerEntriesByWallet(context.Background(), db.GetLedgerEntriesByWalletParams{WalletID: collection, Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestIntegration_Immutability(t *testing.T) {
	pool := testDB(t)
	userID, collection, external := fixture(t, pool)
	postBalanced(t, pool, userID, "imm-1",
		Entry{WalletID: external, Direction: Debit, AmountKobo: 100},
		Entry{WalletID: collection, Direction: Credit, AmountKobo: 100},
	)

	tx, err := pool.Begin(context.Background())
	require.NoError(t, err)
	defer tx.Rollback(context.Background())

	tq := db.New(tx)
	entries, err := tq.GetLedgerEntriesByWallet(context.Background(), db.GetLedgerEntriesByWalletParams{WalletID: collection, Limit: 10})
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	e := entries[0]

	_, err = tx.Exec(context.Background(), "UPDATE ledger_entries SET amount_kobo = amount_kobo + 1 WHERE id = $1", e.ID)
	require.Error(t, err)
	_, err = tx.Exec(context.Background(), "DELETE FROM ledger_entries WHERE id = $1", e.ID)
	require.Error(t, err)
}
