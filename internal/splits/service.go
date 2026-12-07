// Package splits owns split rules and the pay-cycle executor that turns an
// incoming salary into ledger allocations and provider transfers.
//
// The executor follows the two-phase flow in ADR-005: it commits ledger entries
// and pending transfer rows first, calls the provider outside any transaction,
// and finalises each transfer when its webhook arrives (ADR-004). The pure split
// maths lives in internal/engine and is not duplicated here.
package splits

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/audit"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/engine"
	"github.com/joelyakubu269/paysplit/internal/ledger"
	"github.com/joelyakubu269/paysplit/internal/notify"
	"github.com/joelyakubu269/paysplit/internal/payments"
	"github.com/jackc/pgx/v5/pgtype"
)

// Errors surfaced to handlers.
var (
	ErrRuleInvalid      = errors.New("invalid rule")
	ErrRuleNotFound     = errors.New("rule not found")
	ErrDestinationReq   = errors.New("a rule needs exactly one destination")
	ErrNotOwner         = errors.New("resource does not belong to the user")
)

// Service holds the splits dependencies.
type Service struct {
	pool     *pgxpool.Pool
	ledger   *ledger.Service
	payments *payments.Service
	audit    *audit.Service
	notify   *notify.Service
}

// New builds a splits service.
func New(pool *pgxpool.Pool, led *ledger.Service, pay *payments.Service, aud *audit.Service, n *notify.Service) *Service {
	return &Service{pool: pool, ledger: led, payments: pay, audit: aud, notify: n}
}

// RuleInput is the API-level rule payload.
type RuleInput struct {
	Label               string `json:"label"`
	RuleType            string `json:"rule_type"`
	AmountKobo          int64  `json:"amount_kobo"`
	BasisPoints         int64  `json:"basis_points"`
	Priority            int    `json:"priority"`
	DestinationWalletID string `json:"destination_wallet_id"`
	BeneficiaryID       string `json:"beneficiary_id"`
}

// CreateRule validates and stores a split rule.
func (s *Service) CreateRule(ctx context.Context, userID uuid.UUID, in RuleInput) (db.SplitRule, error) {
	ruleType := strings.ToLower(strings.TrimSpace(in.RuleType))
	if ruleType != "fixed" && ruleType != "percent" {
		return db.SplitRule{}, fmt.Errorf("%w: rule_type must be fixed or percent", ErrRuleInvalid)
	}
	if in.Priority < 1 {
		return db.SplitRule{}, fmt.Errorf("%w: priority must be 1 or more", ErrRuleInvalid)
	}

	params := db.CreateSplitRuleParams{
		ID:       uuid.New(),
		UserID:   userID,
		Label:    strings.TrimSpace(in.Label),
		RuleType: ruleType,
		Priority: int32(in.Priority),
		Active:   true,
	}
	switch ruleType {
	case "fixed":
		if in.AmountKobo <= 0 {
			return db.SplitRule{}, fmt.Errorf("%w: fixed rule needs a positive amount_kobo", ErrRuleInvalid)
		}
		params.AmountKobo = pgtype.Int8{Int64: in.AmountKobo, Valid: true}
	case "percent":
		if in.BasisPoints < 1 || in.BasisPoints > 10000 {
			return db.SplitRule{}, fmt.Errorf("%w: basis_points must be 1..10000", ErrRuleInvalid)
		}
		params.BasisPoints = pgtype.Int4{Int32: int32(in.BasisPoints), Valid: true}
	}

	// Exactly one destination (ADR-006 / schema CHECK).
	hasWallet := strings.TrimSpace(in.DestinationWalletID) != ""
	hasBen := strings.TrimSpace(in.BeneficiaryID) != ""
	if hasWallet == hasBen {
		return db.SplitRule{}, ErrDestinationReq
	}
	q := db.New(s.pool)
	if hasWallet {
		wid, err := uuid.Parse(in.DestinationWalletID)
		if err != nil {
			return db.SplitRule{}, fmt.Errorf("%w: bad wallet id", ErrRuleInvalid)
		}
		w, err := q.GetWalletByID(ctx, wid)
		if err != nil || !w.UserID.Valid || w.UserID.UUID != userID || w.Kind != "savings" {
			return db.SplitRule{}, ErrDestinationReq
		}
		params.DestinationWalletID = uuid.NullUUID{UUID: wid, Valid: true}
	} else {
		bid, err := uuid.Parse(in.BeneficiaryID)
		if err != nil {
			return db.SplitRule{}, fmt.Errorf("%w: bad beneficiary id", ErrRuleInvalid)
		}
		b, err := q.GetBeneficiaryByID(ctx, bid)
		if err != nil || b.UserID != userID {
			return db.SplitRule{}, ErrDestinationReq
		}
		params.BeneficiaryID = uuid.NullUUID{UUID: bid, Valid: true}
	}

	created, err := q.CreateSplitRule(ctx, params)
	if err != nil {
		return db.SplitRule{}, err
	}
	s.audit.Log(ctx, q, audit.Entry{
		UserID: uuid.NullUUID{UUID: userID, Valid: true}, Action: "rule.create",
		EntityType: "split_rule", EntityID: created.ID.String(),
	})
	return created, nil
}

// ListRules returns a user's active rules.
func (s *Service) ListRules(ctx context.Context, userID uuid.UUID) ([]db.SplitRule, error) {
	return db.New(s.pool).GetSplitRulesByUser(ctx, userID)
}

// DeleteRule soft-deletes a rule owned by the user.
func (s *Service) DeleteRule(ctx context.Context, userID, ruleID uuid.UUID) error {
	q := db.New(s.pool)
	r, err := q.GetSplitRuleByID(ctx, ruleID)
	if err != nil {
		return ErrRuleNotFound
	}
	if r.UserID != userID {
		return ErrNotOwner
	}
	if err := q.SoftDeleteSplitRule(ctx, ruleID); err != nil {
		return err
	}
	s.audit.Log(ctx, q, audit.Entry{
		UserID: uuid.NullUUID{UUID: userID, Valid: true}, Action: "rule.delete",
		EntityType: "split_rule", EntityID: ruleID.String(),
	})
	return nil
}

// SetRuleActive enables or disables a rule.
func (s *Service) SetRuleActive(ctx context.Context, userID, ruleID uuid.UUID, active bool) error {
	q := db.New(s.pool)
	r, err := q.GetSplitRuleByID(ctx, ruleID)
	if err != nil {
		return ErrRuleNotFound
	}
	if r.UserID != userID {
		return ErrNotOwner
	}
	return q.SetSplitRuleActive(ctx, db.SetSplitRuleActiveParams{ID: ruleID, Active: active})
}

// toEngineRules converts stored rules into the pure engine's input.
func toEngineRules(rows []db.SplitRule) []engine.Rule {
	out := make([]engine.Rule, 0, len(rows))
	for _, r := range rows {
		er := engine.Rule{ID: r.ID.String(), Priority: int(r.Priority)}
		if r.RuleType == "fixed" {
			er.Type = engine.RuleFixed
			er.AmountKobo = r.AmountKobo.Int64
		} else {
			er.Type = engine.RulePercent
			er.BasisPoints = int64(r.BasisPoints.Int32)
		}
		out = append(out, er)
	}
	return out
}

// cyclePeriod returns the current pay period, e.g. "2026-12".
func cyclePeriod(t time.Time) string { return t.Format("2006-01") }

// toInt64 converts a JSON number (float64) or string to int64.
func toInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case string:
		i, _ := strconv.ParseInt(n, 10, 64)
		return i
	}
	return 0
}