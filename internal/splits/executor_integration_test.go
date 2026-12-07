package splits

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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

// paystackMock impersonates Paystack for CreateRecipient, InitiateTransfer,
// transaction/initialize, transaction/verify and transfer/verify.
type paystackMock struct {
	mu                   sync.Mutex
	recipients           map[string]string
	transfers            map[string]string
	verifyStatus         map[string]string
	verifyTransferStatus map[string]string
	verifyAmounts        map[string]int64
	verifyCurrencies     map[string]string
	failInitiate         bool
	initializeStatus     int
	server               *httptest.Server
}

func newPaystackMock() *paystackMock {
	m := &paystackMock{
		recipients:           make(map[string]string),
		transfers:            make(map[string]string),
		verifyStatus:         make(map[string]string),
		verifyTransferStatus: make(map[string]string),
		verifyAmounts:        make(map[string]int64),
		verifyCurrencies:     make(map[string]string),
		initializeStatus:     200,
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
	case "/transaction/initialize":
		w.WriteHeader(m.initializeStatus)
		w.Header().Set("Content-Type", "application/json")
		if m.initializeStatus >= 200 && m.initializeStatus < 300 {
			var body struct {
				Reference string `json:"reference"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			ref := body.Reference
			if ref == "" {
				ref = "payin-ref-" + uuid.NewString()[:8]
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  true,
				"message": "Authorization URL created",
				"data": map[string]any{
					"authorization_url": "https://checkout.paystack.com/" + uuid.NewString()[:8],
					"access_code":       "AC_" + uuid.NewString()[:8],
					"reference":         ref,
				},
			})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message": "initialization failed",
			})
		}
	default:
		if strings.HasPrefix(r.URL.Path, "/transfer/verify/") {
			ref := strings.TrimPrefix(r.URL.Path, "/transfer/verify/")
			m.mu.Lock()
			status, ok := m.verifyTransferStatus[ref]
			if !ok {
				status = "success"
			}
			m.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"status": status,
				},
			})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/transaction/verify/") {
			ref := strings.TrimPrefix(r.URL.Path, "/transaction/verify/")
			m.mu.Lock()
			status, ok := m.verifyStatus[ref]
			if !ok {
				status = "success"
			}
			amount, ok := m.verifyAmounts[ref]
			if !ok {
				amount = int64(100_000)
			}
			currency, ok := m.verifyCurrencies[ref]
			if !ok {
				currency = "NGN"
			}
			m.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": true,
				"data": map[string]any{
					"status":   status,
					"amount":   amount,
					"currency": currency,
				},
			})
			return
		}
		http.NotFound(w, r)
	}
}

func (m *paystackMock) baseURL() string { return m.server.URL }

func (m *paystackMock) setFailInitiate(v bool) { m.mu.Lock(); m.failInitiate = v; m.mu.Unlock() }

func (m *paystackMock) setVerifyStatus(ref, status string) {
	m.mu.Lock()
	m.verifyStatus[ref] = status
	m.mu.Unlock()
}

func (m *paystackMock) setVerifyTransferStatus(ref, status string) {
	m.mu.Lock()
	m.verifyTransferStatus[ref] = status
	m.mu.Unlock()
}

func (m *paystackMock) setInitializeStatus(status int) {
	m.mu.Lock()
	m.initializeStatus = status
	m.mu.Unlock()
}

func (m *paystackMock) setVerifyAmount(ref string, amount int64) {
	m.mu.Lock()
	m.verifyAmounts[ref] = amount
	m.mu.Unlock()
}

func (m *paystackMock) setVerifyCurrency(ref, currency string) {
	m.mu.Lock()
	m.verifyCurrencies[ref] = currency
	m.mu.Unlock()
}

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

// resetExternalWallet brings the external settlement wallet back to zero by
// posting a balanced compensating transaction. The ledger is append-only, so we
// cannot delete historical entries; we offset them instead. This is needed
// because the disposable Neon branch accumulates state across test runs.
func resetExternalWallet(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) {
	t.Helper()
	err := db.WithTx(context.Background(), pool, func(tx *db.Queries) error {
		ext, err := tx.GetExternalWallet(context.Background())
		if err != nil {
			return err
		}
		bal, err := ledger.New().Balance(context.Background(), tx, ext.ID)
		if err != nil {
			return err
		}
		if bal == 0 {
			return nil
		}

		// Get or create a test reset wallet for the offsetting entry.
		const testResetWalletID = "00000000-0000-0000-0000-0000000000e2"
		resetWallet, err := tx.GetWalletByID(context.Background(), uuid.MustParse(testResetWalletID))
		if err != nil {
			if db.IsNotFound(err) {
				resetWallet, err = tx.CreateWallet(context.Background(), db.CreateWalletParams{
					ID:     uuid.MustParse(testResetWalletID),
					UserID: uuid.NullUUID{Valid: false},
					Name:   "Test Reset",
					Kind:   "external",
				})
				if err != nil {
					return err
				}
			} else {
				return err
			}
		}

		var entries []ledger.Entry
		if bal < 0 {
			// External wallet is negative (debited more than credited): credit it, debit reset wallet
			entries = []ledger.Entry{
				{WalletID: ext.ID, Direction: ledger.Credit, AmountKobo: -bal},
				{WalletID: resetWallet.ID, Direction: ledger.Debit, AmountKobo: -bal},
			}
		} else {
			// External wallet is positive (credited more than debited): debit it, credit reset wallet
			entries = []ledger.Entry{
				{WalletID: ext.ID, Direction: ledger.Debit, AmountKobo: bal},
				{WalletID: resetWallet.ID, Direction: ledger.Credit, AmountKobo: bal},
			}
		}

		_, _, err = ledger.New().PostTx(context.Background(), tx, db.CreateLedgerTransactionParams{
			ID:        uuid.New(),
			UserID:    userID,
			Type:      "test_reset",
			Reference: "reset:external",
		}, entries)
		return err
	})
	require.NoError(t, err)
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
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "sandbox",
	})
	require.NoError(t, err)
	err = splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": income},
	})
	require.NoError(t, err)

	assert.Equal(t, int64(0), balance(t, pool, coll))
	assert.Equal(t, income, balance(t, pool, sav))
	assert.Equal(t, int64(0), balance(t, pool, clr))

	q = db.New(pool)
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
	q := db.New(pool)
	_, err = q.CreatePayIn(context.Background(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	})
	require.NoError(t, err)
	mock.setVerifyAmount(ref, income)
	mock.setVerifyCurrency(ref, "NGN")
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
	q = db.New(pool)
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

	resetExternalWallet(t, pool, userID)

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
	q := db.New(pool)
	_, err = q.CreatePayIn(context.Background(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	})
	require.NoError(t, err)
	mock.setVerifyAmount(ref, income)
	mock.setVerifyCurrency(ref, "NGN")
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": income},
	}))

	q = db.New(pool)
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
	mock.setVerifyTransferStatus(key, "success")
	require.NoError(t, splitSvc.HandleTransfer(context.Background(), payments.Event{
		Type:      "transfer.success",
		Reference: key,
		Data:      map[string]any{"status": "success", "transfer_code": "TRC_123"},
	}))

	// Clearing debited, external credited; collection unchanged (0).
	assert.Equal(t, int64(0), balance(t, pool, coll))
	assert.Equal(t, int64(0), balance(t, pool, clr))
	assert.Equal(t, int64(0), balance(t, pool, ext))

	upd, err := q.GetTransferByID(context.Background(), tx.ID)
	require.NoError(t, err)
	assert.Equal(t, "success", upd.Status)
	_ = sav
}

func TestIntegration_TransferFailureReversal(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, clr, ext := fixtureUser2(t, pool)
	income := int64(100_000)

	resetExternalWallet(t, pool, userID)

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
	q := db.New(pool)
	_, err = q.CreatePayIn(context.Background(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	})
	require.NoError(t, err)
	mock.setVerifyAmount(ref, income)
	mock.setVerifyCurrency(ref, "NGN")
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": income},
	}))

	q = db.New(pool)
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
	assert.Equal(t, -income, balance(t, pool, ext))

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
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "sandbox",
	})
	require.NoError(t, err)
	ev := payments.Event{Type: "charge.success", Reference: ref, Data: map[string]any{"reference": ref, "amount": income}}
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), ev))
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), ev)) // duplicate

	q = db.New(pool)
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
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "sandbox",
	})
	require.NoError(t, err)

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

	q = db.New(pool)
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
	// Amount comes from the pay_ins record (CHECK amount_kobo > 0), not event data.
	splitSvc := New(pool, ledger.New(), &payments.Service{}, nil, nil)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: 100_000,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "sandbox",
	})
	require.NoError(t, err)
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"amount": 0},
	}))
	// Pay-in processed using amount from pay_ins record, not event data.
	payIn, err := q.GetPayInByReference(context.Background(), ref)
	require.NoError(t, err)
	assert.Equal(t, "completed", payIn.Status)
	assert.Equal(t, int64(100_000), payIn.AmountKobo)
}

// signPaystackWebhook computes the HMAC-SHA512 signature used by Paystack webhooks.
func signPaystackWebhook(secret string, body []byte) string {
	m := hmac.New(sha512.New, []byte(secret))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// webhookRequest builds an HTTP request with a valid Paystack signature.
func webhookRequest(method, path string, body []byte, secret string) (*http.Request, *httptest.ResponseRecorder) {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-paystack-signature", signPaystackWebhook(secret, body))
	return req, httptest.NewRecorder()
}

// TestIntegration_PayInAmountMismatch verifies that HandlePayIn rejects a
// charge.success webhook when the verified amount differs from the pending
// pay_ins record.
func TestIntegration_PayInAmountMismatch(t *testing.T) {
	pool := testPool(t)
	userID, _, _, _, _ := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	// Create a pending pay_in record with amount 50000.
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: 50_000,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	})
	require.NoError(t, err)

	// Mock returns amount 100000 for verification → mismatch.
	mock.setVerifyAmount(ref, 100_000)

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
	err = splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": 50_000},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "amount mismatch")

	// Pay-in must remain pending (not completed).
	payIn, err := q.GetPayInByReference(context.Background(), ref)
	require.NoError(t, err)
	assert.Equal(t, "pending", payIn.Status)
}

// TestIntegration_PayInCurrencyMismatch verifies that HandlePayIn rejects a
// charge.success webhook when the verified currency differs from the pending
// pay_ins record.
func TestIntegration_PayInCurrencyMismatch(t *testing.T) {
	pool := testPool(t)
	userID, _, _, _, _ := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: 100_000,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	})
	require.NoError(t, err)

	// Mock returns currency "USD" for verification → mismatch.
	mock.setVerifyCurrency(ref, "USD")

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
	err = splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": 100_000},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "currency mismatch")

	payIn, err := q.GetPayInByReference(context.Background(), ref)
	require.NoError(t, err)
	assert.Equal(t, "pending", payIn.Status)
}

// TestIntegration_PayInReferenceMatch verifies that HandlePayIn accepts a
// charge.success webhook when amount, currency, and reference all match.
func TestIntegration_PayInReferenceMatch(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, _, _ := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	income := int64(100_000)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	})
	require.NoError(t, err)

	// Mock returns matching values for verification.
	mock.setVerifyAmount(ref, income)
	mock.setVerifyCurrency(ref, "NGN")

	makeRule(t, pool, userID, "percent", 0, 10000, sav, "wallet")

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
	require.NoError(t, splitSvc.HandlePayIn(context.Background(), payments.Event{
		Type:      "charge.success",
		Reference: ref,
		Data:      map[string]any{"reference": ref, "amount": income},
	}))

	assert.Equal(t, int64(0), balance(t, pool, coll))
	assert.Equal(t, income, balance(t, pool, sav))

	payIn, err := q.GetPayInByReference(context.Background(), ref)
	require.NoError(t, err)
	assert.Equal(t, "completed", payIn.Status)
}

// ctx returns a background context for test use.
func ctx() context.Context {
	return context.Background()
}

// TestIntegration_InitializePayInCreatesPendingRecord verifies that
// InitializePayIn creates a pending pay_ins record before calling Paystack.
func TestIntegration_InitializePayInCreatesPendingRecord(t *testing.T) {
	pool := testPool(t)
	userID, _, _, _, _ := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	init, err := paySvc.InitializePayIn(context.Background(), "user@example.com", userID, 100_000, "https://example.com/callback")
	require.NoError(t, err)
	assert.NotEmpty(t, init.AuthorizationURL)
	assert.NotEmpty(t, init.Reference)

	q := db.New(pool)
	payIn, err := q.GetPayInByReference(context.Background(), init.Reference)
	require.NoError(t, err)
	assert.Equal(t, "pending", payIn.Status)
	assert.Equal(t, userID, payIn.UserID)
	assert.Equal(t, int64(100_000), payIn.AmountKobo)
	assert.Equal(t, "paystack", payIn.Provider)
	assert.Equal(t, init.Reference, payIn.Reference)
}

// TestIntegration_InitializePayInDefinitiveFailure verifies that on a
// definitive Paystack failure (4xx), the pay_ins record is marked failed.
func TestIntegration_InitializePayInDefinitiveFailure(t *testing.T) {
	pool := testPool(t)
	userID, _, _, _, _ := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	mock.setInitializeStatus(400) // definitive client error
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	_, err := paySvc.InitializePayIn(context.Background(), "user@example.com", userID, 100_000, "https://example.com/callback")
	require.Error(t, err)

	q := db.New(pool)
	// Find the pay_in record that was created before the Paystack call.
	txs, err := q.GetLedgerTransactionsByUser(context.Background(), db.GetLedgerTransactionsByUserParams{UserID: userID, Limit: 10})
	require.NoError(t, err)
	_ = txs

	// The pay_in record should exist with status "failed".
	// We look it up by scanning recent pay_ins; find by user_id and amount.
	payIns, err := pool.Query(context.Background(),
		"SELECT reference, status FROM pay_ins WHERE user_id = $1 AND amount_kobo = $2 ORDER BY created_at DESC LIMIT 1",
		userID, 100_000)
	require.NoError(t, err)
	defer payIns.Close()
	require.True(t, payIns.Next())
	var reference, status string
	require.NoError(t, payIns.Scan(&reference, &status))
	assert.Equal(t, "failed", status)
}

// TestIntegration_InitializePayInAmbiguousFailure verifies that on an
// ambiguous Paystack failure (5xx/network/timeout), the pay_ins record is
// left pending for recovery.
func TestIntegration_InitializePayInAmbiguousFailure(t *testing.T) {
	pool := testPool(t)
	userID, _, _, _, _ := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	mock.setInitializeStatus(500) // ambiguous server error
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	_, err := paySvc.InitializePayIn(context.Background(), "user@example.com", userID, 100_000, "https://example.com/callback")
	require.Error(t, err)

	payIns, err := pool.Query(context.Background(),
		"SELECT reference, status FROM pay_ins WHERE user_id = $1 AND amount_kobo = $2 ORDER BY created_at DESC LIMIT 1",
		userID, 100_000)
	require.NoError(t, err)
	defer payIns.Close()
	require.True(t, payIns.Next())
	var reference, status string
	require.NoError(t, payIns.Scan(&reference, &status))
	assert.Equal(t, "pending", status)

	// Recovery: verify the reference with Paystack before retrying.
	verified, err := paySvc.VerifyPayIn(context.Background(), reference)
	require.NoError(t, err)
	assert.Equal(t, "success", verified.Status)
}

// TestIntegration_ConcurrentDuplicateWebhookDeliveries verifies that only one
// of several concurrent deliveries of the same webhook event processes it.
func TestIntegration_ConcurrentDuplicateWebhookDeliveries(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, _, _ := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	income := int64(100_000)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	})
	require.NoError(t, err)

	mock.setVerifyAmount(ref, income)
	mock.setVerifyCurrency(ref, "NGN")
	makeRule(t, pool, userID, "percent", 0, 10000, sav, "wallet")

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
	paySvc.SetOnPayIn(splitSvc.HandlePayIn)

	// Build the webhook payload.
	payload, _ := json.Marshal(map[string]any{
		"event": "charge.success",
		"data":  map[string]any{"reference": ref, "amount": income},
	})

	var wg sync.WaitGroup
	successes := 0
	var mu sync.Mutex
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, rec := webhookRequest("POST", "/v1/webhooks/paystack", payload, "test-secret")
			paySvc.HandleWebhook(rec, req)
			if rec.Code == http.StatusOK {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	// All 5 deliveries return 200 (one processed, 4 deduplicated).
	assert.Equal(t, 5, successes)

	// Only one pay-in ledger transaction must exist.
	txs, err := q.GetLedgerTransactionsByUser(context.Background(), db.GetLedgerTransactionsByUserParams{UserID: userID, Limit: 10})
	require.NoError(t, err)
	count := 0
	for _, t := range txs {
		if t.Reference == ref {
			count++
		}
	}
	assert.Equal(t, 1, count, "exactly one pay-in ledger transaction must exist")

	// Money was credited exactly once.
	assert.Equal(t, income, balance(t, pool, sav))
	assert.Equal(t, int64(0), balance(t, pool, coll))
}

// TestIntegration_WebhookRetryThenSuccess verifies that a failed webhook is
// retried and eventually completes.
func TestIntegration_WebhookRetryThenSuccess(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, _, _ := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	income := int64(100_000)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	})
	require.NoError(t, err)

	mock.setVerifyAmount(ref, income)
	mock.setVerifyCurrency(ref, "NGN")
	mock.setVerifyStatus(ref, "failed") // first delivery fails
	makeRule(t, pool, userID, "percent", 0, 10000, sav, "wallet")

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
	paySvc.SetOnPayIn(splitSvc.HandlePayIn)

	payload, _ := json.Marshal(map[string]any{
		"event": "charge.success",
		"data":  map[string]any{"reference": ref, "amount": income},
	})

	// First delivery: verify returns "failed" → HandlePayIn fails → webhook marked failed.
	req, rec := webhookRequest("POST", "/v1/webhooks/paystack", payload, "test-secret")
	paySvc.HandleWebhook(rec, req)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)

	// Second delivery: verify returns "success" → HandlePayIn succeeds → webhook completed.
	mock.setVerifyStatus(ref, "success")
	req, rec = webhookRequest("POST", "/v1/webhooks/paystack", payload, "test-secret")
	paySvc.HandleWebhook(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	// Pay-in completed and money credited.
	payIn, err := q.GetPayInByReference(context.Background(), ref)
	require.NoError(t, err)
	assert.Equal(t, "completed", payIn.Status)
	assert.Equal(t, income, balance(t, pool, sav))
	assert.Equal(t, int64(0), balance(t, pool, coll))
}

// TestIntegration_WebhookRetryExhaustion verifies that after MaxWebhookAttempts
// failures, the event is moved to exhausted and cannot be reclaimed.
func TestIntegration_WebhookRetryExhaustion(t *testing.T) {
	pool := testPool(t)
	userID, coll, sav, _, _ := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	income := int64(100_000)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	q := db.New(pool)
	_, err := q.CreatePayIn(ctx(), db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: income,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	})
	require.NoError(t, err)

	mock.setVerifyAmount(ref, income)
	mock.setVerifyCurrency(ref, "NGN")
	mock.setVerifyStatus(ref, "failed") // always fails
	makeRule(t, pool, userID, "percent", 0, 10000, sav, "wallet")

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
	paySvc.SetOnPayIn(splitSvc.HandlePayIn)

	payload, _ := json.Marshal(map[string]any{
		"event": "charge.success",
		"data":  map[string]any{"reference": ref, "amount": income},
	})

	// First 3 deliveries all fail, attempts increase each time.
	for i := 0; i < payments.MaxWebhookAttempts; i++ {
		req, rec := webhookRequest("POST", "/v1/webhooks/paystack", payload, "test-secret")
		paySvc.HandleWebhook(rec, req)
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
	}

	// Event should now be exhausted.
	event, err := q.GetWebhookEvent(context.Background(), db.GetWebhookEventParams{
		Provider: "paystack",
		EventID:  "charge.success:" + ref,
	})
	require.NoError(t, err)
	assert.Equal(t, "exhausted", event.Status)
	assert.Equal(t, int32(payments.MaxWebhookAttempts), event.Attempts)
	assert.NotEmpty(t, event.LastError)

	// 4th delivery: event is exhausted, cannot be reclaimed, returns 200.
	req, rec := webhookRequest("POST", "/v1/webhooks/paystack", payload, "test-secret")
	paySvc.HandleWebhook(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	// Money was NOT credited (all deliveries failed).
	assert.Equal(t, int64(0), balance(t, pool, sav))
	assert.Equal(t, int64(0), balance(t, pool, coll))
}

// TestIntegration_TransferPendingStatus verifies that a transfer with a
// "pending" verified status stays pending and no ledger entry is posted.
func TestIntegration_TransferPendingStatus(t *testing.T) {
	pool := testPool(t)
	userID, coll, _, clr, ext := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	income := int64(100_000)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()

	beneficiary, err := db.New(pool).CreateBeneficiary(context.Background(), db.CreateBeneficiaryParams{
		ID:            uuid.New(),
		UserID:        userID,
		Name:          "Ben Pending",
		BankCode:      "058",
		AccountNumber: "0000000000",
	})
	require.NoError(t, err)
	ruleID := makeRule(t, pool, userID, "percent", 0, 10000, beneficiary.ID, "beneficiary")
	verifyKYC(t, pool, userID)

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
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

	// Mock returns "pending" for transfer verification.
	mock.setVerifyTransferStatus(tx.IdempotencyKey, "pending")

	// HandleTransfer with pending status should leave transfer unchanged.
	require.NoError(t, splitSvc.HandleTransfer(context.Background(), payments.Event{
		Type:      "transfer.pending",
		Reference: tx.IdempotencyKey,
		Data:      map[string]any{"status": "pending"},
	}))

	// Transfer still pending, no ledger changes.
	upd, err := q.GetTransferByID(context.Background(), tx.ID)
	require.NoError(t, err)
	assert.Equal(t, "pending", upd.Status)
	assert.Equal(t, income, balance(t, pool, clr))
	assert.Equal(t, -income, balance(t, pool, ext))
	assert.Equal(t, int64(0), balance(t, pool, coll))
	_ = ruleID
}

// TestIntegration_TransferSuccessStatus verifies that a successful transfer
// debits clearing and credits external.
func TestIntegration_TransferSuccessStatus(t *testing.T) {
	pool := testPool(t)
	userID, coll, _, clr, ext := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	income := int64(100_000)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()

	beneficiary, err := db.New(pool).CreateBeneficiary(context.Background(), db.CreateBeneficiaryParams{
		ID:            uuid.New(),
		UserID:        userID,
		Name:          "Ben Success",
		BankCode:      "058",
		AccountNumber: "0000000000",
	})
	require.NoError(t, err)
	ruleID := makeRule(t, pool, userID, "percent", 0, 10000, beneficiary.ID, "beneficiary")
	verifyKYC(t, pool, userID)

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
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

	// Mock returns "success" for transfer verification.
	mock.setVerifyTransferStatus(tx.IdempotencyKey, "success")

	require.NoError(t, splitSvc.HandleTransfer(context.Background(), payments.Event{
		Type:      "transfer.success",
		Reference: tx.IdempotencyKey,
		Data:      map[string]any{"status": "success", "transfer_code": "TRC_123"},
	}))

	assert.Equal(t, int64(0), balance(t, pool, coll))
	assert.Equal(t, int64(0), balance(t, pool, clr))
	assert.Equal(t, int64(0), balance(t, pool, ext))

	upd, err := q.GetTransferByID(context.Background(), tx.ID)
	require.NoError(t, err)
	assert.Equal(t, "success", upd.Status)
	_ = ruleID
}

// TestIntegration_TransferFailureStatus verifies that a failed transfer
// reverses funds from clearing back to collection.
func TestIntegration_TransferFailureStatus(t *testing.T) {
	pool := testPool(t)
	userID, coll, _, clr, ext := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	income := int64(100_000)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()

	beneficiary, err := db.New(pool).CreateBeneficiary(context.Background(), db.CreateBeneficiaryParams{
		ID:            uuid.New(),
		UserID:        userID,
		Name:          "Ben Failure",
		BankCode:      "058",
		AccountNumber: "0000000000",
	})
	require.NoError(t, err)
	ruleID := makeRule(t, pool, userID, "percent", 0, 10000, beneficiary.ID, "beneficiary")
	verifyKYC(t, pool, userID)

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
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

	// Mock returns "failed" for transfer verification.
	mock.setVerifyTransferStatus(tx.IdempotencyKey, "failed")

	require.NoError(t, splitSvc.HandleTransfer(context.Background(), payments.Event{
		Type:      "transfer.failed",
		Reference: tx.IdempotencyKey,
		Data:      map[string]any{"status": "failed", "reason": "insufficient funds"},
	}))

	assert.Equal(t, income, balance(t, pool, coll))
	assert.Equal(t, int64(0), balance(t, pool, clr))
	assert.Equal(t, -income, balance(t, pool, ext))

	upd, err := q.GetTransferByID(context.Background(), tx.ID)
	require.NoError(t, err)
	assert.Equal(t, "failed", upd.Status)
	_ = ruleID
}

// TestIntegration_TransferReversedStatus verifies that a reversed transfer
// reverses funds from clearing back to collection.
func TestIntegration_TransferReversedStatus(t *testing.T) {
	pool := testPool(t)
	userID, coll, _, clr, ext := fixtureUser2(t, pool)

	mock := newPaystackMock()
	defer mock.server.Close()
	payClient := payments.NewClient(mock.baseURL(), "test-secret")
	paySvc := payments.New(pool, payClient)

	income := int64(100_000)
	ref := "payin:" + userID.String() + ":" + uuid.NewString()

	beneficiary, err := db.New(pool).CreateBeneficiary(context.Background(), db.CreateBeneficiaryParams{
		ID:            uuid.New(),
		UserID:        userID,
		Name:          "Ben Reversed",
		BankCode:      "058",
		AccountNumber: "0000000000",
	})
	require.NoError(t, err)
	ruleID := makeRule(t, pool, userID, "percent", 0, 10000, beneficiary.ID, "beneficiary")
	verifyKYC(t, pool, userID)

	splitSvc := New(pool, ledger.New(), paySvc, nil, nil)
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

	// Mock returns "reversed" for transfer verification.
	mock.setVerifyTransferStatus(tx.IdempotencyKey, "reversed")

	require.NoError(t, splitSvc.HandleTransfer(context.Background(), payments.Event{
		Type:      "transfer.reversed",
		Reference: tx.IdempotencyKey,
		Data:      map[string]any{"status": "reversed", "reason": "reversed by sender"},
	}))

	assert.Equal(t, income, balance(t, pool, coll))
	assert.Equal(t, int64(0), balance(t, pool, clr))
	assert.Equal(t, -income, balance(t, pool, ext))

	upd, err := q.GetTransferByID(context.Background(), tx.ID)
	require.NoError(t, err)
	assert.Equal(t, "failed", upd.Status) // reversed transfers are marked failed
	_ = ruleID
	_ = ext
}
