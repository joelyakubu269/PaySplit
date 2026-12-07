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
	ErrSelfieRequired       = errors.New("selfie is required for BVN verification")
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

// SubmitVerification records a verification request, calls the provider, and
// applies the (synchronous) result. The full ID number is never stored or logged.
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
	if idType == IDTypeBVN && strings.TrimSpace(selfie) == "" {
		return db.KycVerification{}, ErrSelfieRequired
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
	first, last := splitName(user.FullName)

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

	dbStatus := dbStatus(res.Status)
	tier := tierFor(idType, dbStatus)

	var created db.KycVerification
	err = db.WithTx(ctx, s.pool, func(tx *db.Queries) error {
		v, err := tx.CreateKYCVerification(ctx, db.CreateKYCVerificationParams{
			ID:          uuid.New(),
			UserID:      userID,
			IDType:      idType,
			IDHash:      hash,
			IDLast4:     idNumber[len(idNumber)-4:],
			Provider:    "didit",
			ProviderRef: pgtype.Text{String: res.ProviderRef, Valid: res.ProviderRef != ""},
			Status:      dbStatus,
		})
		if err != nil {
			return err
		}
		if _, err := tx.SetUserKYC(ctx, db.SetUserKYCParams{ID: userID, KycStatus: dbStatus, KycTier: tier}); err != nil {
			return err
		}
		meta := `{"status":"` + dbStatus + `","sandbox":` + boolStr(res.Sandbox) + `}`
		s.audit.Log(ctx, tx, audit.Entry{
			UserID:     uuid.NullUUID{UUID: userID, Valid: true},
			Action:     "kyc.submit",
			EntityType: "kyc_verification",
			EntityID:   v.ID.String(),
			Metadata:   []byte(meta),
		})
		created = v
		return nil
	})
	if err != nil {
		return db.KycVerification{}, err
	}
	s.notifyUser(ctx, userID, dbStatus, res.Sandbox)
	return created, nil
}

// HandleCallback processes a provider webhook verdict (optional; idempotent).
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
				return nil
			}
			return err
		}
		status := "rejected"
		if cb.Verified {
			status = "verified"
		}
		if v.Status == status {
			return nil
		}
		if _, err := q.UpdateKYCStatus(ctx, db.UpdateKYCStatusParams{
			ID:          v.ID,
			Status:      status,
			ProviderRef: pgtype.Text{String: cb.ProviderRef, Valid: true},
		}); err != nil {
			return err
		}
		tier := tierFor(v.IDType, status)
		if _, err := q.SetUserKYC(ctx, db.SetUserKYCParams{ID: v.UserID, KycStatus: status, KycTier: tier}); err != nil {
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

// ListVerifications returns a user's verification history.
func (s *Service) ListVerifications(ctx context.Context, userID uuid.UUID) ([]db.KycVerification, error) {
	return db.New(s.pool).GetKYCVerificationsByUser(ctx, userID)
}

func (s *Service) notifyUser(ctx context.Context, userID uuid.UUID, status string, sandbox bool) {
	prefix := ""
	if sandbox {
		prefix = "[sandbox] "
	}
	switch status {
	case "verified":
		s.notify.Create(ctx, db.New(s.pool), userID, "kyc_verified", prefix+"Verification successful", "Your identity was verified.")
	case "rejected":
		s.notify.Create(ctx, db.New(s.pool), userID, "kyc_rejected", prefix+"Verification failed", "Your identity could not be verified.")
	default:
		s.notify.Create(ctx, db.New(s.pool), userID, "kyc_review", prefix+"Verification in review", "Your verification needs manual review.")
	}
}

// dbStatus maps a normalised outcome to the kyc_verifications.status CHECK value.
func dbStatus(normalised string) string {
	switch normalised {
	case StatusVerified:
		return "verified"
	case StatusRejected:
		return "rejected"
	default:
		return "pending"
	}
}

// tierFor sets the user's KYC tier: NIN is a stronger check than BVN.
func tierFor(idType, status string) int16 {
	if status != "verified" {
		return 0
	}
	if idType == IDTypeNIN {
		return 2
	}
	return 1
}

func splitName(full string) (string, string) {
	parts := strings.Fields(full)
	if len(parts) == 0 {
		return "", ""
	}
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], parts[len(parts)-1]
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// hash is HMAC-SHA256 of the ID number with the configured key (ADR-008).
func (s *Service) hash(idNumber string) string {
	m := hmac.New(sha256.New, []byte(s.hashKey))
	m.Write([]byte(idNumber))
	return hex.EncodeToString(m.Sum(nil))
}
