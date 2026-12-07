package splits

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/ledger"
	"github.com/joelyakubu269/paysplit/internal/payments"
	"github.com/joelyakubu269/paysplit/internal/wallets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testPool(t *testing.T) *pgxpool.Pool {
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

// paystackMock impersonates Paystack for CreateRecipient and InitiateTransfer.
type paystackMock struct {
	mu           sync.Mutex
	recipients   map[string]string
	transfers    map[string]string
	failInitiate bool
	server       *httptest.Server
}

func newPaystackMock() *paystackMock {
	m := &paystackMock{
		recipients: make(map[string]string),
		transfers:  make(map[string]string),
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handler))
	return m
}

func (m *paystackMock) handler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/transferrecipient":
		var body struct {
			Name          string `json:"name"`
			BankCode      string `json:"bank_code"`
			AccountNumber string `json:"account_number"`
			Currency      string `json:"currency"`
			Type          string `json:"type"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		key := body.Name + "|" + body.BankCode + "|" + body.AccountNumber
		m.mu.Lock()
		code, ok := m.recipients[key]
		if !ok {
			code = "RCP_" + uuid.NewString()[:8]
			m.recipients[key] = code
		}
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"recipient_code": code}})
	case "/transfer":
		var body struct {
			Source    string `json:"source"`
			Amount    int64  `json:"amount"`
			Recipient string `json:"recipient"`
			Reference string `json:"reference"`
			Reason    string `json:"reason"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		if m.failInitiate {
			m.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "initiate failed"})
			return
		}
		m.transfers[body.Reference] = "success"
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"transfer_code": "TRC_" + uuid.NewString()[:8], "status": "success"}})
	default:
		http.NotFound(w, r)
	}
}

func (m *paystackMock) baseURL() string { return m.server.URL }

func (m *paystackMock) setFailInitiate(v bool) { m.mu.Lock(); m.failInitiate = v; m.mu.Unlock() }

func (m *paystackMock) transferStatus(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.transfers[key]
}

// fixtureUser2 creates a user + collection/savings/clearing wallets and returns ids.
func fixtureUser2(t *testing.T, pool *pgxpool.Pool) (userID, coll, sav, clr, ext uuid.UUID) {
	t.Helper()
	q := db.New(pool)
	user, err := q.CreateUser(context.Background(), db.CreateUserParams{
		ID:           uuid.New(),
		Email:        fmt.Sprintf("test+%s@example.com", uuid.New().String()),
		PasswordHash: "x",
		FullName:     "Fixture User",
	})
	require.NoError(t, err)
	userID = user.ID
	wsvc := wallets.New(pool, ledger.New())
	require.NoError(t, wsvc.EnsureUserWallets(context.Background(), q, userID))
	coll = mustWallet(t, pool, userID, "collection")
	sav = mustWallet(t, pool, userID, "savings")
	clr = mustWallet(t, pool, userID, "clearing")
	ext = mustExternal(t, pool)
	return
}

func verifyKYC(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) {
	t.Helper()
	_, err := pool.Exec(context.Background(), "UPDATE users SET kyc_status = 'verified' WHERE id = $1", userID)
	require.NoError(t, err)
}

func mustWallet(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, kind string) uuid.UUID {
	t.Helper()
	q := db.New(pool)
	w, err := q.GetWalletByUserAndKind(context.Background(), db.GetWalletByUserAndKindParams{UserID: userID, Kind: kind})
	require.NoError(t, err)
	return w.ID
}

func mustExternal(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	q := db.New(pool)
	w, err := q.GetExternalWallet(context.Background())
	require.NoError(t, err)
	return w.ID
}

func balance(t *testing.T, pool *pgxpool.Pool, walletID uuid.UUID) int64 {
	t.Helper()
	bal, err := ledger.New().Balance(context.Background(), db.New(pool), walletID)
	require.NoError(t, err)
	return bal
}

// makeRule creates a split rule owned by the user.
func makeRule(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, ruleType string, amount int64, bps int64, destID uuid.UUID, destKind string) uuid.UUID {
	t.Helper()
	q := db.New(pool)
	params := db.CreateSplitRuleParams{
		ID:       uuid.New(),
		UserID:   userID,
		Label:    "test rule",
		RuleType: ruleType,
		Priority: 1,
		Active:   true,
	}
	if ruleType == "fixed" {
		params.AmountKobo = pgtype.Int8{Int64: amount, Valid: true}
	} else {
		params.BasisPoints = pgtype.Int4{Int32: int32(bps), Valid: true}
	}
	if destKind == "wallet" {
		params.DestinationWalletID = uuid.NullUUID{UUID: destID, Valid: true}
	} else {
		params.BeneficiaryID = uuid.NullUUID{UUID: destID, Valid: true}
	}
	r, err := q.CreateSplitRule(context.Background(), params)
	require.NoError(t, err)
	return r.ID
}

func TestIntegration_PayInSplitToSavings(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, clr, ext := fixtureUser2(t, pool)
	income := int64(100_000)

	ruleID := makeRule(t, pool, userID, "percent", 0, 10000, sav, "wallet")

	splitSvc := New(pool, ledger.New(), &payments.Service{}, nil, nil)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	err := splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": income},
	})
	require.NoError(t, err)

	assert.Equal(t, int64(0), balance(t, pool, coll))
	assert.Equal(t, income, balance(t, pool, sav))
	assert.Equal(t, int64(0), balance(t, pool, clr))

	q := db.New(pool)
	job, err := q.GetPayCycleJobByUserPeriod(context.Background(), db.GetPayCycleJobByUserPeriodParams{
		UserID:      userID,
		CyclePeriod: cyclePeriod(time.Now()),
	})
	require.NoError(t, err)
	assert.Equal(t, "completed", job.Status)
	assert.Equal(t, income, job.IncomeKobo)
	_ = ruleID
	_ = ext
}

func TestIntegration_PayInSplitToBeneficiary(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, clr, ext := fixtureUser2(t, pool)
	income := int64(100_000)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	beneficiary, err := db.New(pool).CreateBeneficiary(context.Background(), db.CreateBeneficiaryParams{
		ID:            uuid.New(),
		UserID:        userID,
		Name:          "Ben One",
		BankCode:      "058",
		AccountNumber: "0000000000",
	})
	require.NoError(t, err)

	ruleID := makeRule(t, pool, userID, "percent", 0, 10000, beneficiary.ID, "beneficiary")

	verifyKYC(t, pool, userID)

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": income},
	}))

	// All income moved to clearing; collection drained.
	assert.Equal(t, int64(0), balance(t, pool, coll))
	assert.Equal(t, int64(0), balance(t, pool, sav))
	assert.Equal(t, income, balance(t, pool, clr))

	// A pending transfer was queued.
	q := db.New(pool)
	job, err := q.GetPayCycleJobByUserPeriod(context.Background(), db.GetPayCycleJobByUserPeriodParams{
		UserID:      userID,
		CyclePeriod: cyclePeriod(time.Now()),
	})
	require.NoError(t, err)
	transfers, err := q.GetTransfersByJob(context.Background(), job.ID)
	require.NoError(t, err)
	require.Len(t, transfers, 1)
	assert.Equal(t, "pending", transfers[0].Status)
	assert.Equal(t, beneficiary.ID, transfers[0].BeneficiaryID)
	assert.Equal(t, income, transfers[0].AmountKobo)
	_ = ruleID
	_ = ext
}

func TestIntegration_TransferSuccessSettlement(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, clr, ext := fixtureUser2(t, pool)
	income := int64(100_000)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	beneficiary, err := db.New(pool).CreateBeneficiary(context.Background(), db.CreateBeneficiaryParams{
		ID:            uuid.New(),
		UserID:        userID,
		Name:          "Ben Two",
		BankCode:      "058",
		AccountNumber: "0000000000",
	})
	require.NoError(t, err)
	makeRule(t, pool, userID, "percent", 0, 10000, beneficiary.ID, "beneficiary")

	verifyKYC(t, pool, userID)

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": income},
	}))

	q := db.New(pool)
	job, err := q.GetPayCycleJobByUserPeriod(context.Background(), db.GetPayCycleJobByUserPeriodParams{
		UserID:      userID,
		CyclePeriod: cyclePeriod(time.Now()),
	})
	require.NoError(t, err)
	transfers, err := q.GetTransfersByJob(context.Background(), job.ID)
	require.NoError(t, err)
	require.Len(t, transfers, 1)
	tx := transfers[0]

	// Webhook: transfer success.
	key := tx.IdempotencyKey
	require.NoError(t, splitSvc.HandleTransfer(context.Background(), payments.Event{
		Type:      "transfer.success",
		Reference: key,
		Data:      map[string]any{"status": "success", "transfer_code": "TRC_123"},
	}))

	// Clearing debited, external credited; collection unchanged (0).
	assert.Equal(t, int64(0), balance(t, pool, coll))
	assert.Equal(t, int64(0), balance(t, pool, clr))
	assert.Equal(t, income, balance(t, pool, ext))

	upd, err := q.GetTransferByID(context.Background(), tx.ID)
	require.NoError(t, err)
	assert.Equal(t, "success", upd.Status)
	_ = sav
}

func TestIntegration_TransferFailureReversal(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, clr, ext := fixtureUser2(t, pool)
	income := int64(100_000)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	beneficiary, err := db.New(pool).CreateBeneficiary(context.Background(), db.CreateBeneficiaryParams{
		ID:            uuid.New(),
		UserID:        userID,
		Name:          "Ben Three",
		BankCode:      "058",
		AccountNumber: "0000000000",
	})
	require.NoError(t, err)
	makeRule(t, pool, userID, "percent", 0, 10000, beneficiary.ID, "beneficiary")

	verifyKYC(t, pool, userID)

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": income},
	}))

	q := db.New(pool)
	job, err := q.GetPayCycleJobByUserPeriod(context.Background(), db.GetPayCycleJobByUserPeriodParams{
		UserID:      userID,
		CyclePeriod: cyclePeriod(time.Now()),
	})
	require.NoError(t, err)
	transfers, err := q.GetTransfersByJob(context.Background(), job.ID)
	require.NoError(t, err)
	require.Len(t, transfers, 1)
	tx := transfers[0]

	// Webhook: transfer failed -> funds return to collection.
	require.NoError(t, splitSvc.HandleTransfer(context.Background(), payments.Event{
		Type:      "transfer.failed",
		Reference: tx.IdempotencyKey,
		Data:      map[string]any{"status": "failed", "reason": "insufficient funds"},
	}))

	assert.Equal(t, income, balance(t, pool, coll))
	assert.Equal(t, int64(0), balance(t, pool, clr))
	assert.Equal(t, int64(0), balance(t, pool, ext))

	upd, err := q.GetTransferByID(context.Background(), tx.ID)
	require.NoError(t, err)
	assert.Equal(t, "failed", upd.Status)
	_ = sav
}

func TestIntegration_PayInIdempotentReference(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, clr, ext := fixtureUser2(t, pool)
	income := int64(100_000)

	makeRule(t, pool, userID, "percent", 0, 10000, sav, "wallet")

	splitSvc := New(pool, ledger.New(), &payments.Service{}, nil, nil)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	ev := payments.Event{Type: "charge.success", Reference: ref, Data: map[string]any{"reference": ref, "amount": income}}
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), ev))
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), ev)) // duplicate

	q := db.New(pool)
	txs, err := q.GetLedgerTransactionsByUser(context.Background(), db.GetLedgerTransactionsByUserParams{UserID: userID, Limit: 10})
	require.NoError(t, err)
	count := 0
	for _, t := range txs {
		if t.Reference == ref {
			count++
		}
	}
	assert.Equal(t, 1, count, "pay-in ledger transaction must be idempotent by reference")
	_ = coll
	_ = sav
	_ = clr
	_ = ext
}

func TestIntegration_ConcurrentPayInSameReference(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, clr, ext := fixtureUser2(t, pool)
	income := int64(100_000)

	makeRule(t, pool, userID, "percent", 0, 10000, sav, "wallet")

	splitSvc := New(pool, ledger.New(), &payments.Service{}, nil, nil)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()

	var wg sync.WaitGroup
	successes := 0
	var mu sync.Mutex
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := splitSvc.HandlePayIn(context.Background(), payments.Event{
				Type:      "charge.success",
				Reference: ref,
				Data:      map[string]any{"reference": ref, "amount": income},
			})
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	// All 5 concurrent calls succeed: one creates the pay-in, the rest are
	// idempotent no-ops (ADR-003). Only one ledger transaction must exist.
	assert.Equal(t, 5, successes)
	assert.Equal(t, income, balance(t, pool, sav))
	assert.Equal(t, int64(0), balance(t, pool, coll))

	q := db.New(pool)
	txs, err := q.GetLedgerTransactionsByUser(context.Background(), db.GetLedgerTransactionsByUserParams{UserID: userID, Limit: 10})
	require.NoError(t, err)
	count := 0
	for _, t := range txs {
		if t.Reference == ref {
			count++
		}
	}
	assert.Equal(t, 1, count, "exactly one pay-in ledger transaction must exist")
	_ = clr
	_ = ext
}

func TestIntegration_RejectsUnverifiedPayInAmount(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, clr, ext := fixtureUser2(t, pool)
	_ = coll
	_ = sav
	_ = clr
	_ = ext
	// A non-positive amount is a no-op (money never credited).
	splitSvc := New(pool, ledger.New(), &payments.Service{}, nil, nil)
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: "payin:" + userID.String() + ":" + uuid.NewString(),
		Data:      map[string]any{"amount": 0},
	}))
	q := db.New(pool)
	count, err := q.GetLedgerTransactionsByUser(context.Background(), db.GetLedgerTransactionsByUserParams{UserID: userID, Limit: 10})
	require.NoError(t, err)
	assert.Zero(t, count)
}
