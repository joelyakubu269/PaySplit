// Package beneficiaries manages a user's payout destinations (bank accounts).
package beneficiaries

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/audit"
	"github.com/joelyakubu269/paysplit/internal/db"
)

// Errors.
var (
	ErrInvalid  = errors.New("invalid beneficiary")
	ErrNotFound = errors.New("beneficiary not found")
)

// Service manages beneficiaries.
type Service struct {
	pool  *pgxpool.Pool
	audit *audit.Service
}

// New builds a beneficiary service.
func New(pool *pgxpool.Pool, aud *audit.Service) *Service {
	return &Service{pool: pool, audit: aud}
}

// Input is the create payload.
type Input struct {
	Name          string `json:"name"`
	BankCode      string `json:"bank_code"`
	AccountNumber string `json:"account_number"`
	AccountName   string `json:"account_name"`
}

// Create stores a beneficiary for a user.
func (s *Service) Create(ctx context.Context, userID uuid.UUID, in Input) (db.Beneficiary, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.BankCode = strings.TrimSpace(in.BankCode)
	in.AccountNumber = strings.TrimSpace(in.AccountNumber)
	if in.Name == "" || in.BankCode == "" || in.AccountNumber == "" {
		return db.Beneficiary{}, ErrInvalid
	}
	q := db.New(s.pool)
	b, err := q.CreateBeneficiary(ctx, db.CreateBeneficiaryParams{
		ID: uuid.New(), UserID: userID, Name: in.Name,
		BankCode: in.BankCode, AccountNumber: in.AccountNumber,
		AccountName: pgtype.Text{String: strings.TrimSpace(in.AccountName), Valid: strings.TrimSpace(in.AccountName) != ""},
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return db.Beneficiary{}, ErrInvalid
		}
		return db.Beneficiary{}, err
	}
	s.audit.Log(ctx, q, audit.Entry{
		UserID: uuid.NullUUID{UUID: userID, Valid: true}, Action: "beneficiary.create",
		EntityType: "beneficiary", EntityID: b.ID.String(),
	})
	return b, nil
}

// List returns a user's beneficiaries.
func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]db.Beneficiary, error) {
	return db.New(s.pool).GetBeneficiariesByUser(ctx, userID)
}

// Delete soft-deletes a beneficiary owned by the user.
func (s *Service) Delete(ctx context.Context, userID, id uuid.UUID) error {
	q := db.New(s.pool)
	b, err := q.GetBeneficiaryByID(ctx, id)
	if err != nil || b.UserID != userID {
		return ErrNotFound
	}
	if err := q.SoftDeleteBeneficiary(ctx, id); err != nil {
		return err
	}
	s.audit.Log(ctx, q, audit.Entry{
		UserID: uuid.NullUUID{UUID: userID, Valid: true}, Action: "beneficiary.delete",
		EntityType: "beneficiary", EntityID: id.String(),
	})
	return nil
}
