// Package ledger posts double-entry transactions and derives balances.
//
// Every movement is recorded as one transaction (a group) with two or more
// entries (one debit or credit per wallet). Debits and credits must be equal, so
// the books always balance and no money is created or lost (ADR-001, ADR-002).
//
// The service is stateless and takes a *db.Queries bound to a transaction, so the
// caller owns the transaction boundary (ADR-005). Rows are append-only; the
// database rejects UPDATE and DELETE.
package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/db"
)

// Directions.
const (
	Credit = "credit"
	Debit  = "debit"
)

// Errors.
var (
	ErrNotBalanced = errors.New("ledger entries do not balance")
	ErrNoEntries   = errors.New("ledger transaction needs at least one entry")
	ErrBadAmount   = errors.New("ledger entry amount must be positive")
	ErrBadWallet   = errors.New("ledger entry wallet is required")
)

// Entry is one side of a posting.
type Entry struct {
	WalletID   uuid.UUID
	Direction  string
	AmountKobo int64
}

// Service posts transactions. It holds no state.
type Service struct{}

// New returns a ledger service.
func New() *Service { return &Service{} }

// PostTx writes tx and its entries inside the caller's transaction. reference is
// the deterministic idempotency key: if a transaction with that reference already
// exists, Post returns it and created=false without inserting anything (ADR-003).
func (s *Service) PostTx(ctx context.Context, q *db.Queries, tx db.CreateLedgerTransactionParams, entries []Entry) (db.LedgerTransaction, bool, error) {
	if err := validate(entries); err != nil {
		return db.LedgerTransaction{}, false, err
	}
	ids := make([]uuid.UUID, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.WalletID)
	}
	if err := q.LockWallets(ctx, ids); err != nil {
		return db.LedgerTransaction{}, false, err
	}

	// Idempotency: a repeated post returns the original without a second insert.
	if existing, err := q.GetLedgerTransactionByReference(ctx, tx.Reference); err == nil {
		return existing, false, nil
	} else if !db.IsNotFound(err) {
		return db.LedgerTransaction{}, false, err
	}

	created, err := q.CreateLedgerTransaction(ctx, tx)
	if err != nil {
		// A concurrent insert of the same reference is also "already done".
		if db.IsUniqueViolation(err) {
			existing, getErr := q.GetLedgerTransactionByReference(ctx, tx.Reference)
			if getErr == nil {
				return existing, false, nil
			}
		}
		return db.LedgerTransaction{}, false, err
	}

	for _, e := range entries {
		if _, err := q.CreateLedgerEntry(ctx, db.CreateLedgerEntryParams{
			TransactionID: created.ID,
			WalletID:      e.WalletID,
			Direction:     e.Direction,
			AmountKobo:    e.AmountKobo,
		}); err != nil {
			return db.LedgerTransaction{}, false, err
		}
	}
	return created, true, nil
}

// Post begins, commits and rolls back its own transaction for a standalone posting.
// Use PostTx when the posting must share a transaction with other writes.
func (s *Service) Post(ctx context.Context, pool *pgxpool.Pool, tx db.CreateLedgerTransactionParams, entries []Entry) (db.LedgerTransaction, bool, error) {
	var created db.LedgerTransaction
	var wasCreated bool
	err := db.WithTx(ctx, pool, func(q *db.Queries) error {
		c, createdFlag, err := s.PostTx(ctx, q, tx, entries)
		if err != nil {
			return err
		}
		created = c
		wasCreated = createdFlag
		return nil
	})
	if err != nil {
		return db.LedgerTransaction{}, false, err
	}
	return created, wasCreated, nil
}

// Balance returns a wallet's current balance in kobo: credits minus debits.
func (s *Service) Balance(ctx context.Context, q *db.Queries, walletID uuid.UUID) (int64, error) {
	return q.GetWalletBalance(ctx, walletID)
}

// Note builds the nullable note parameter.
func Note(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func validate(entries []Entry) error {
	if len(entries) == 0 {
		return ErrNoEntries
	}
	var debit, credit int64
	for _, e := range entries {
		if e.WalletID == uuid.Nil {
			return fmt.Errorf("%w: %s", ErrBadWallet, e.Direction)
		}
		if e.AmountKobo <= 0 {
			return fmt.Errorf("%w: %d", ErrBadAmount, e.AmountKobo)
		}
		switch e.Direction {
		case Debit:
			debit += e.AmountKobo
		case Credit:
			credit += e.AmountKobo
		default:
			return fmt.Errorf("%w: unknown direction %q", ErrNotBalanced, e.Direction)
		}
	}
	if debit != credit {
		return fmt.Errorf("%w: debits %d, credits %d", ErrNotBalanced, debit, credit)
	}
	return nil
}
