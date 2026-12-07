package splits

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/engine"
	"github.com/joelyakubu269/paysplit/internal/ledger"
	"github.com/joelyakubu269/paysplit/internal/payments"
)

// HandlePayIn processes a verified charge.success: it verifies the pay-in with
// Paystack before crediting the collection wallet, then (once per period) runs
// the split and queues payouts (ADR-005/006).
func (s *Service) HandlePayIn(ctx context.Context, ev payments.Event) error {
	userID, err := parsePayInRef(ev.Reference)
	if err != nil {
		return err
	}

	q := db.New(s.pool)

	// Look up our pending pay-in record to get the expected amount and currency.
	// Never trust webhook-supplied values alone.
	payIn, err := q.GetPayInByReference(ctx, ev.Reference)
	if err != nil {
		if db.IsNotFound(err) {
			return fmt.Errorf("no pending pay-in for reference %q", ev.Reference)
		}
		return err
	}
	if payIn.Status != "pending" {
		// Already completed or failed: idempotent no-op.
		return nil
	}

	// Verify with Paystack OUTSIDE any database transaction.
	// Sandbox pay-ins are simulated locally and skip provider verification.
	if payIn.Provider != "sandbox" {
		verified, err := s.payments.VerifyPayIn(ctx, ev.Reference)
		if err != nil {
			// Temporary provider/network error: retryable by the webhook layer.
			return err
		}
		if verified.Status != "success" {
			return fmt.Errorf("pay-in not successful: %s", verified.Status)
		}
		// Validate against our own record, not webhook-supplied values.
		if verified.AmountKobo != payIn.AmountKobo {
			return fmt.Errorf("amount mismatch: expected %d kobo, got %d kobo", payIn.AmountKobo, verified.AmountKobo)
		}
		if verified.Currency != payIn.Currency {
			return fmt.Errorf("currency mismatch: expected %s, got %s", payIn.Currency, verified.Currency)
		}
		if verified.Reference != payIn.Reference {
			return fmt.Errorf("reference mismatch")
		}
	}

	income := payIn.AmountKobo
	if income <= 0 {
		return nil
	}

	jobID := uuid.New()
	var alreadyProcessed bool

	// Resolve wallet IDs before the transaction (they are read-only lookups).
	externalWallet, err := q.GetExternalWallet(context.Background())
	if err != nil {
		return err
	}
	collectionWallet, err := q.GetWalletByUserAndKind(context.Background(), db.GetWalletByUserAndKindParams{UserID: userID, Kind: "collection"})
	if err != nil {
		return err
	}
	clearingWallet, err := q.GetWalletByUserAndKind(context.Background(), db.GetWalletByUserAndKindParams{UserID: userID, Kind: "clearing"})
	if err != nil {
		return err
	}

	// Phase 1: record the pay-in and the allocation in one transaction.
	err = db.WithTx(ctx, s.pool, func(tx *db.Queries) error {
		// Money is always recorded, even if a cycle for this period already ran.
		_, created, err := s.ledger.PostTx(ctx, tx, db.CreateLedgerTransactionParams{
			ID: uuid.New(), UserID: userID, Type: "pay_in",
			Reference: ev.Reference, Note: ledger.Note("salary pay-in"),
		}, []ledger.Entry{
			{WalletID: externalWallet.ID, Direction: ledger.Debit, AmountKobo: income},
			{WalletID: collectionWallet.ID, Direction: ledger.Credit, AmountKobo: income},
		})
		if err != nil {
			return err
		}
		if !created {
			// Pay-in already posted by reference: idempotent no-op (ADR-003).
			alreadyProcessed = true
			_ = tx.MarkPayInCompleted(ctx, ev.Reference)
			return nil
		}

		// Mark the pay-in as completed inside the same transaction.
		if err := tx.MarkPayInCompleted(ctx, ev.Reference); err != nil {
			return err
		}

		// One split per user per period (ADR-003). A repeat is a no-op.
		if _, err := tx.CreatePayCycleJob(ctx, db.CreatePayCycleJobParams{
			ID: jobID, UserID: userID, CyclePeriod: cyclePeriod(time.Now()),
			IncomeKobo: income, Trigger: "webhook",
			SourceRef: pgtype.Text{String: ev.Reference, Valid: true},
		}); err != nil {
			if db.IsUniqueViolation(err) {
				return nil
			}
			return err
		}

		user, err := tx.GetUserByID(ctx, userID)
		if err != nil {
			return err
		}

		rules, err := tx.GetSplitRulesByUser(ctx, userID)
		if err != nil {
			return err
		}
		res, splitErr := engine.Split(income, user.ExpectedSalaryKobo, toEngineRules(rules))
		if splitErr != nil {
			// Money stays in the collection wallet; nothing is lost (ADR-007).
			status := "failed"
			note := "split failed: " + splitErr.Error()
			if errors.Is(splitErr, engine.ErrBelowExpected) {
				status = "completed"
				note = "income below expected salary; funds held in collection wallet"
			}
			_, _ = tx.FinishPayCycleJob(ctx, db.FinishPayCycleJobParams{ID: jobID, Status: status, LastError: pgtype.Text{String: note, Valid: true}})
			s.notify.Create(ctx, tx, userID, "split_skipped", "Deposit received", note)
			return nil
		}

		entries := make([]ledger.Entry, 0, len(res.Allocations)+1)
		var allocated int64
		var heldForKYC int64
		for _, a := range res.Allocations {
			ruleID, _ := uuid.Parse(a.RuleID)
			rule, err := tx.GetSplitRuleByID(ctx, ruleID)
			if err != nil {
				return err
			}
			if rule.DestinationWalletID.Valid {
				allocated += a.AmountKobo
				entries = append(entries, ledger.Entry{WalletID: rule.DestinationWalletID.UUID, Direction: ledger.Credit, AmountKobo: a.AmountKobo})
				continue
			}
			// Disbursement to a beneficiary is blocked until KYC is verified
			// (ADR-008). The money stays in the collection wallet.
			if user.KycStatus != "verified" {
				heldForKYC += a.AmountKobo
				continue
			}
			allocated += a.AmountKobo
			// Beneficiary payout: money moves to clearing and a pending transfer is queued.
			entries = append(entries, ledger.Entry{WalletID: clearingWallet.ID, Direction: ledger.Credit, AmountKobo: a.AmountKobo})
			key := transferKey(jobID, ruleID)
			if _, err := tx.CreateTransfer(ctx, db.CreateTransferParams{
				ID: uuid.New(), UserID: userID, JobID: jobID,
				RuleID: uuid.NullUUID{UUID: ruleID, Valid: true}, BeneficiaryID: rule.BeneficiaryID.UUID,
				AmountKobo: a.AmountKobo, IdempotencyKey: key,
			}); err != nil {
				return err
			}
		}
		if allocated > 0 {
			entries = append(entries, ledger.Entry{WalletID: collectionWallet.ID, Direction: ledger.Debit, AmountKobo: allocated})
			if _, _, err := s.ledger.PostTx(ctx, tx, db.CreateLedgerTransactionParams{
				ID: uuid.New(), UserID: userID, Type: "allocation",
				Reference: "alloc:" + jobID.String(), Note: ledger.Note("salary split"),
			}, entries); err != nil {
				return err
			}
		}
		if heldForKYC > 0 {
			s.notify.Create(ctx, tx, userID, "payout_held", "Payout held pending verification",
				"Complete identity verification to send beneficiary payouts. Funds remain in your collection wallet.")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if alreadyProcessed {
		return nil
	}

	// Phase 2: send the queued transfers outside any transaction (ADR-005).
	if err := s.dispatchTransfers(ctx, jobID); err != nil {
		return err
	}

	// Phase 3: mark the cycle complete.
	_, err = db.New(s.pool).FinishPayCycleJob(ctx, db.FinishPayCycleJobParams{ID: jobID, Status: "completed"})
	return err
}

// HandleTransfer finalises a transfer when its provider webhook arrives.
// The provider's transfer verification endpoint is consulted before recording
// success or failure; the webhook's status field is never trusted alone.
func (s *Service) HandleTransfer(ctx context.Context, ev payments.Event) error {
	q := db.New(s.pool)
	transfer, err := q.GetTransferByIdempotencyKey(ctx, ev.Reference)
	if err != nil {
		if db.IsNotFound(err) {
			return nil
		}
		return err
	}

	// Verify with Paystack OUTSIDE any database transaction.
	verifiedStatus, err := s.payments.VerifyTransfer(ctx, ev.Reference)
	if err != nil {
		// Temporary provider/network error: retryable by the webhook layer.
		return err
	}

	// Map verified provider status explicitly. Pending or ambiguous statuses
	// remain pending; they are not treated as failures.
	switch verifiedStatus {
	case "success":
		// fall through to settlement
	case "failed", "reversed":
		// fall through to reversal
	default:
		// "pending" or any unknown status: leave the transfer as-is.
		return nil
	}

	external, err := q.GetExternalWallet(ctx)
	if err != nil {
		return err
	}
	clearing, err := q.GetWalletByUserAndKind(ctx, db.GetWalletByUserAndKindParams{UserID: transfer.UserID, Kind: "clearing"})
	if err != nil {
		return err
	}
	collection, err := q.GetWalletByUserAndKind(ctx, db.GetWalletByUserAndKindParams{UserID: transfer.UserID, Kind: "collection"})
	if err != nil {
		return err
	}

	return db.WithTx(ctx, s.pool, func(tx *db.Queries) error {
		switch verifiedStatus {
		case "success":
			if _, err := tx.MarkTransferSuccess(ctx, db.MarkTransferSuccessParams{ID: transfer.ID, ProviderCode: pgtype.Text{String: ev.String("transfer_code"), Valid: true}}); err != nil {
				return err
			}
			if _, _, err := s.ledger.PostTx(ctx, tx, db.CreateLedgerTransactionParams{
				ID: uuid.New(), UserID: transfer.UserID, Type: "settlement",
				Reference: "settle:" + transfer.ID.String(),
			}, []ledger.Entry{
				{WalletID: clearing.ID, Direction: ledger.Debit, AmountKobo: transfer.AmountKobo},
				{WalletID: external.ID, Direction: ledger.Credit, AmountKobo: transfer.AmountKobo},
			}); err != nil {
				return err
			}
			s.notify.Create(ctx, tx, transfer.UserID, "payout_success", "Transfer successful", "A beneficiary transfer completed.")
		default: // failed or reversed: return the money to the collection wallet
			if _, err := tx.MarkTransferFailed(ctx, db.MarkTransferFailedParams{ID: transfer.ID, FailureReason: pgtype.Text{String: ev.String("reason"), Valid: true}}); err != nil {
				return err
			}
			if _, _, err := s.ledger.PostTx(ctx, tx, db.CreateLedgerTransactionParams{
				ID: uuid.New(), UserID: transfer.UserID, Type: "reversal",
				Reference: "reverse:" + transfer.ID.String(),
			}, []ledger.Entry{
				{WalletID: clearing.ID, Direction: ledger.Debit, AmountKobo: transfer.AmountKobo},
				{WalletID: collection.ID, Direction: ledger.Credit, AmountKobo: transfer.AmountKobo},
			}); err != nil {
				return err
			}
			s.notify.Create(ctx, tx, transfer.UserID, "payout_failed", "Transfer failed", "A beneficiary transfer failed and the funds were returned.")
		}
		return nil
	})
}

// dispatchTransfers sends every pending transfer for a job, creating a provider
// recipient on first use. It is safe to call again for recovery.
func (s *Service) dispatchTransfers(ctx context.Context, jobID uuid.UUID) error {
	q := db.New(s.pool)
	transfers, err := q.GetTransfersByJob(ctx, jobID)
	if err != nil {
		return err
	}
	for _, t := range transfers {
		if t.Status != "pending" {
			continue
		}
		ben, err := q.GetBeneficiaryByID(ctx, t.BeneficiaryID)
		if err != nil {
			return err
		}
		recipient := ben.RecipientCode.String
		if recipient == "" {
			recipient, err = s.payments.CreateRecipient(ctx, ben.Name, ben.BankCode, ben.AccountNumber)
			if err != nil {
				return fmt.Errorf("create recipient: %w", err)
			}
			if err := q.SetBeneficiaryRecipientCode(ctx, db.SetBeneficiaryRecipientCodeParams{
				ID: ben.ID, RecipientCode: pgtype.Text{String: recipient, Valid: true},
			}); err != nil {
				return err
			}
		}
		if _, err := s.payments.InitiateTransfer(ctx, t.AmountKobo, recipient, t.IdempotencyKey, "PaySplit salary split"); err != nil {
			return fmt.Errorf("initiate transfer: %w", err)
		}
	}
	return nil
}

// RunRecovery re-sends any pending transfers (ADR-005 recovery pass).
func (s *Service) RunRecovery(ctx context.Context) error {
	q := db.New(s.pool)
	pending, err := q.ListPendingTransfers(ctx, 100)
	if err != nil {
		return err
	}
	for _, t := range pending {
		ben, err := q.GetBeneficiaryByID(ctx, t.BeneficiaryID)
		if err != nil {
			continue
		}
		recipient := ben.RecipientCode.String
		if recipient == "" {
			continue
		}
		_, _ = s.payments.InitiateTransfer(ctx, t.AmountKobo, recipient, t.IdempotencyKey, "PaySplit recovery")
	}
	return nil
}

// parsePayInRef extracts the user ID from "payin:<userID>:<nonce>".
func parsePayInRef(ref string) (uuid.UUID, error) {
	parts := strings.Split(ref, ":")
	if len(parts) < 2 || parts[0] != "payin" {
		return uuid.Nil, fmt.Errorf("bad pay-in reference %q", ref)
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return uuid.Nil, fmt.Errorf("bad pay-in user id: %w", err)
	}
	return id, nil
}

// transferKey is the deterministic idempotency key for a rule's transfer.
func transferKey(jobID, ruleID uuid.UUID) string {
	return "transfer:" + jobID.String() + ":" + ruleID.String()
}
