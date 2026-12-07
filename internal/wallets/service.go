// Package wallets manages a user's wallets (collection, savings, clearing) and
// reports their balances. Wallets are the accounts the ledger posts against.
package wallets

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/ledger"
)

// Wallet kinds.
const (
	KindCollection = "collection"
	KindSavings    = "savings"
	KindClearing   = "clearing"
)

// Errors.
var (
	ErrWalletNotFound = errors.New("wallet not found")
	ErrInvalidKind    = errors.New("unknown wallet kind")
)

// Service manages wallets.
type Service struct {
	pool   *pgxpool.Pool
	ledger *ledger.Service
}

// New builds a wallet service.
func New(pool *pgxpool.Pool, led *ledger.Service) *Service {
	return &Service{pool: pool, ledger: led}
}

// EnsureUserWallets creates the collection, savings and clearing wallets for a
// user if they do not already exist. It is safe to call repeatedly and runs
// inside the caller's transaction (used on registration).
func (s *Service) EnsureUserWallets(ctx context.Context, q *db.Queries, userID uuid.UUID) error {
	for _, kind := range []string{KindCollection, KindSavings, KindClearing} {
		if _, err := q.GetWalletByUserAndKind(ctx, db.GetWalletByUserAndKindParams{UserID: userID, Kind: kind}); err == nil {
			continue
		} else if !db.IsNotFound(err) {
			return err
		}
		if _, err := q.CreateWallet(ctx, db.CreateWalletParams{
			ID:     uuid.New(),
			UserID: uuid.NullUUID{UUID: userID, Valid: true},
			Name:   kind,
			Kind:   kind,
		}); err != nil {
			return err
		}
	}
	return nil
}

// WalletView is a wallet with its derived balance.
type WalletView struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
	BalanceKobo int64     `json:"balance_kobo"`
}

// List returns a user's wallets with balances.
func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]WalletView, error) {
	q := db.New(s.pool)
	rows, err := q.GetWalletsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := make([]WalletView, 0, len(rows))
	for _, w := range rows {
		bal, err := s.ledger.Balance(ctx, q, w.ID)
		if err != nil {
			return nil, err
		}
		views = append(views, WalletView{ID: w.ID, Name: w.Name, Kind: w.Kind, BalanceKobo: bal})
	}
	return views, nil
}

// CreateSavings creates an additional named savings wallet for a user.
func (s *Service) CreateSavings(ctx context.Context, userID uuid.UUID, name string) (WalletView, error) {
	if name == "" {
		name = "Savings"
	}
	w, err := db.New(s.pool).CreateWallet(ctx, db.CreateWalletParams{
		ID:     uuid.New(),
		UserID: uuid.NullUUID{UUID: userID, Valid: true},
		Name:   name,
		Kind:   KindSavings,
	})
	if err != nil {
		return WalletView{}, err
	}
	return WalletView{ID: w.ID, Name: w.Name, Kind: w.Kind, BalanceKobo: 0}, nil
}

// Collection returns the user's collection wallet.
func (s *Service) Collection(ctx context.Context, userID uuid.UUID) (db.Wallet, error) {
	w, err := db.New(s.pool).GetWalletByUserAndKind(ctx, db.GetWalletByUserAndKindParams{UserID: userID, Kind: KindCollection})
	if err != nil {
		return db.Wallet{}, ErrWalletNotFound
	}
	return w, nil
}

// SetExpectedSalary updates the user's expected salary gate (ADR-007).
func (s *Service) SetExpectedSalary(ctx context.Context, userID uuid.UUID, kobo int64) (db.User, error) {
	if kobo < 0 {
		return db.User{}, errors.New("expected salary cannot be negative")
	}
	return db.New(s.pool).SetExpectedSalary(ctx, db.SetExpectedSalaryParams{ID: userID, ExpectedSalaryKobo: kobo})
}
