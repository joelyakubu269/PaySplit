package kyc

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/audit"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/notify"
)

// Errors surfaced to handlers.
var (
	ErrInvalidIDType        = errors.New("id_type must be BVN or NIN")
	ErrAlreadyVerified      = errors.New("this identity is already verified on another account")
	ErrProviderMissing      = errors.New("kyc provider is not configured")
	ErrVerificationNotFound = errors.New("verification not found")
)

// Service is the provider-independent KYC business logic.
type Service struct {
	pool        *pgxpool.Pool
	verifier    Verifier
	hashKey     string
	audit       *audit.Service
	notify      *notify.Service
	callbackURL string
}

// New builds a KYC service. verifier may be nil when no provider is configured,
// in which case submissions fail with ErrProviderMissing.
func New(pool *pgxpool.Pool, verifier Verifier, hashKey string, aud *audit.Service, n *notify.Service) *Service {
	return &Service{pool: pool, verifier: verifier, hashKey: hashKey, audit: aud, notify: n}
}

// SetCallbackURL sets the absolute URL the provider posts verdicts to.
func (s *Service) SetCallbackURL(u string) { s.callbackURL = u }

// Submit records a verification request and forwards it to the provider.
func (s *Service) SubmitVerification(ctx context.Context, userID uuid.UUID, idType, idNumber, selfie string, liveness []string, callbackURL string) (db.KycVerification, error) {
	idType = strings.ToUpper(strings.TrimSpace(idType))
	if idType != IDTypeBVN && idType != IDTypeNIN {
		return db.KycVerification{}, ErrInvalidIDType
	}
	if s.verifier == nil {
		return db.KycVerification{}, ErrProviderMissing
	}
	idNumber = strings.TrimSpace(idNumber)
	if len(idNumber) < 4 {
		return db.KycVerification{}, ErrInvalidIDType
	}

	hash := s.hash(idNumber)
	q := db.New(s.pool)
	if existing, err := q.GetVerifiedKYCByHash(ctx, hash); err == nil && existing.UserID != userID {
		return db.KycVerification{}, ErrAlreadyVerified
	}

	user, err := q.GetUserByID(ctx, userID)
	if err != nil {
		return db.KycVerification{}, err
	}
	nameParts := strings.Fields(user.FullName)
	first, last := "", ""
	if len(nameParts) > 0 {
		first = nameParts[0]
	}
	if len(nameParts) > 1 {
		last = nameParts[len(nameParts)-1]
	}

	// Provider call outside any transaction (ADR-005).
	res, err := s.verifier.Submit(ctx, VerifyRequest{
		IDType:         idType,
		IDNumber:       idNumber,
		FirstName:      first,
		LastName:       last,
		SelfieImage:    selfie,
		LivenessImages: liveness,
		CallbackURL:    callbackURL,
	})
	if err != nil {
		return db.KycVerification{}, err
	}

	var created db.KycVerification
	err = db.WithTx(ctx, s.pool, func(tx *db.Queries) error {
		v, err := tx.CreateKYCVerification(ctx, db.CreateKYCVerificationParams{
			ID:          uuid.New(),
			UserID:      userID,
			IDType:      idType,
			IDHash:      hash,
			IDLast4:     idNumber[len(idNumber)-4:],
			Provider:    "smile",
			ProviderRef: pgtype.Text{String: res.ProviderRef, Valid: res.ProviderRef != ""},
			Status:      "pending",
		})
		if err != nil {
			return err
		}
		if _, err := tx.SetUserKYC(ctx, db.SetUserKYCParams{ID: userID, KycStatus: "pending", KycTier: user.KycTier}); err != nil {
			return err
		}
		s.audit.Log(ctx, tx, audit.Entry{
			UserID:     uuid.NullUUID{UUID: userID, Valid: true},
			Action:     "kyc.submit",
			EntityType: "kyc_verification",
			EntityID:   v.ID.String(),
		})
		created = v
		return nil
	})
	if err != nil {
		return db.KycVerification{}, err
	}
	s.notify.Create(ctx, db.New(s.pool), userID, "kyc_pending", "Verification in progress", "We are verifying your identity.")
	return created, nil
}

// HandleCallback processes a provider verdict. It is idempotent: a repeated
// callback for the same job simply re-applies the same terminal state.
func (s *Service) HandleCallback(ctx context.Context, raw []byte) error {
	if s.verifier == nil {
		return ErrProviderMissing
	}
	cb, err := s.verifier.ParseCallback(raw)
	if err != nil {
		return err
	}
	if cb.ProviderRef == "" {
		return ErrVerificationNotFound
	}
	return db.WithTx(ctx, s.pool, func(q *db.Queries) error {
		v, err := q.GetKYCVerificationByProviderRef(ctx, cb.ProviderRef)
		if err != nil {
			if db.IsNotFound(err) {
				return nil // unknown job; acknowledge without acting
			}
			return err
		}
		status := "rejected"
		if cb.Verified {
			status = "verified"
		}
		if v.Status == status {
			return nil // already applied
		}
		newTier := int16(0)
		if cb.Verified {
			if v.IDType == IDTypeNIN {
				newTier = 2
			} else {
				newTier = 1
			}
		}
		if _, err := q.UpdateKYCStatus(ctx, db.UpdateKYCStatusParams{
			ID:          v.ID,
			Status:      status,
			ProviderRef: pgtype.Text{String: cb.ProviderRef, Valid: true},
		}); err != nil {
			return err
		}
		if _, err := q.SetUserKYC(ctx, db.SetUserKYCParams{ID: v.UserID, KycStatus: status, KycTier: newTier}); err != nil {
			return err
		}
		s.audit.Log(ctx, q, audit.Entry{
			UserID:     uuid.NullUUID{UUID: v.UserID, Valid: true},
			Action:     "kyc.result",
			EntityType: "kyc_verification",
			EntityID:   v.ID.String(),
			Metadata:   []byte(`{"status":"` + status + `"}`),
		})
		return nil
	})
}

// List returns a user's verification history.
func (s *Service) ListVerifications(ctx context.Context, userID uuid.UUID) ([]db.KycVerification, error) {
	return db.New(s.pool).GetKYCVerificationsByUser(ctx, userID)
}

// hash is HMAC-SHA256 of the ID number with the configured key (ADR-008).
func (s *Service) hash(idNumber string) string {
	m := hmac.New(sha256.New, []byte(s.hashKey))
	m.Write([]byte(idNumber))
	return hex.EncodeToString(m.Sum(nil))
}
