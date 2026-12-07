package payments

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/db"
)

// MaxWebhookAttempts is the maximum number of times a failed webhook event
// can be reclaimed and retried before it is moved to the exhausted state.
const MaxWebhookAttempts = 3

// Event is a normalised provider webhook.
type Event struct {
	Type      string         // e.g. charge.success, transfer.success
	Reference string         // our reference on the event's data
	Data      map[string]any // raw data object
}

// String returns a data field as a string.
func (e Event) String(key string) string {
	if v, ok := e.Data[key].(string); ok {
		return v
	}
	return ""
}

// Service handles provider webhooks and exposes provider calls to the splits
// package. Business reactions are injected as callbacks to avoid an import cycle.
type Service struct {
	pool             *pgxpool.Pool
	client           *Client
	onPayIn          func(ctx context.Context, e Event) error
	onTransfer       func(ctx context.Context, e Event) error
	emailFor         func(ctx context.Context, userID uuid.UUID) (string, error)
	payInCallbackURL string
	isProduction     bool
}

// New builds a payments service.
func New(pool *pgxpool.Pool, client *Client) *Service {
	return &Service{pool: pool, client: client}
}

// SetOnPayIn installs the handler for a successful pay-in (charge.success).
func (s *Service) SetOnPayIn(fn func(ctx context.Context, e Event) error) { s.onPayIn = fn }

// SetOnTransfer installs the handler for transfer outcome webhooks.
func (s *Service) SetOnTransfer(fn func(ctx context.Context, e Event) error) { s.onTransfer = fn }

// SetEmailLookup installs the function used to resolve a user's email for pay-in.
func (s *Service) SetEmailLookup(fn func(ctx context.Context, userID uuid.UUID) (string, error)) {
	s.emailFor = fn
}

// SetPayInCallbackURL sets the URL Paystack redirects to after a pay-in.
func (s *Service) SetPayInCallbackURL(u string) { s.payInCallbackURL = u }

// SetProduction marks the server as production, disabling sandbox endpoints.
func (s *Service) SetProduction(v bool) { s.isProduction = v }

func (s *Service) callbackURL() string { return s.payInCallbackURL }

// SandboxPayIn synthesises a successful charge.success for tests and demos
// (ADR-009). It is only reachable when the server is not in production.
func (s *Service) RunSandboxPayIn(ctx context.Context, userID uuid.UUID, amountKobo int64) error {
	ref := "payin:" + userID.String() + ":" + uuid.NewString()
	q := db.New(s.pool)
	if _, err := q.CreatePayIn(ctx, db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  ref,
		AmountKobo: amountKobo,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "sandbox",
	}); err != nil {
		return err
	}
	ev := Event{Type: "charge.success", Reference: ref, Data: map[string]any{"reference": ref, "amount": amountKobo}}
	if s.onPayIn == nil {
		return errors.New("pay-in handler not configured")
	}
	return s.onPayIn(ctx, ev)
}

// ParseEvent extracts the event type and data from a raw webhook body.
func (s *Service) ParseEvent(raw []byte) (Event, error) {
	var body struct {
		Event string         `json:"event"`
		Data  map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return Event{}, err
	}
	ref, _ := body.Data["reference"].(string)
	return Event{Type: body.Event, Reference: ref, Data: body.Data}, nil
}

// isDefinitivePaystackError reports whether a Paystack error is a definitive
// failure (4xx client errors, excluding 429) rather than an ambiguous
// network/timeout/5xx error that may succeed on retry.
func isDefinitivePaystackError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	// 4xx client errors are definitive; 429 (rate limit) is ambiguous.
	if strings.Contains(msg, "paystack status 4") && !strings.Contains(msg, "paystack status 429") {
		return true
	}
	return false
}

// InitializePayIn creates a pending pay_ins record before calling Paystack,
// then requests a payment link. The pending record is the source of truth for
// webhook verification; the webhook amount/currency/reference are validated
// against it, not against webhook-supplied values.
//
// On a definitive Paystack failure (4xx), the pay_ins record is marked failed.
// On an ambiguous failure (network, timeout, 5xx, 429), the pay_ins record is
// left pending so it can be recovered: verify the reference with Paystack
// before retrying, then either complete or fail the record accordingly.
// The local payment record is never deleted.
func (s *Service) InitializePayIn(ctx context.Context, email string, userID uuid.UUID, amountKobo int64, callbackURL string) (InitializedTransaction, error) {
	reference := "payin:" + userID.String() + ":" + uuid.NewString()

	// Create the pending pay_ins record BEFORE calling Paystack.
	q := db.New(s.pool)
	if _, err := q.CreatePayIn(ctx, db.CreatePayInParams{
		ID:         uuid.New(),
		UserID:     userID,
		Reference:  reference,
		AmountKobo: amountKobo,
		Currency:   "NGN",
		Status:     "pending",
		Provider:   "paystack",
	}); err != nil {
		return InitializedTransaction{}, err
	}

	// Call Paystack with our locally-generated reference.
	init, err := s.client.InitializeTransaction(ctx, email, amountKobo, reference, callbackURL)
	if err != nil {
		if isDefinitivePaystackError(err) {
			// Definitive failure: record the failure and do not retry blindly.
			_ = q.MarkPayInFailed(ctx, reference)
			return InitializedTransaction{}, err
		}
		// Ambiguous failure (network, timeout, 5xx, 429): leave pay_ins as
		// pending so it can be recovered. The caller should verify the
		// reference with Paystack (transaction/verify) before retrying.
		return InitializedTransaction{}, err
	}

	return init, nil
}

// CreateRecipient registers a beneficiary account with the provider.
func (s *Service) CreateRecipient(ctx context.Context, name, bankCode, accountNumber string) (string, error) {
	return s.client.CreateRecipient(ctx, name, bankCode, accountNumber)
}

// InitiateTransfer sends a payout using the transfer's idempotency key as reference.
func (s *Service) InitiateTransfer(ctx context.Context, amountKobo int64, recipientCode, reference, reason string) (TransferStatus, error) {
	return s.client.InitiateTransfer(ctx, amountKobo, recipientCode, reference, reason)
}

// VerifyTransfer confirms a transfer's status with the provider.
func (s *Service) VerifyTransfer(ctx context.Context, reference string) (string, error) {
	return s.client.VerifyTransfer(ctx, reference)
}

// VerifyPayIn confirms a pay-in's status and details with the provider.
func (s *Service) VerifyPayIn(ctx context.Context, reference string) (*VerifiedPayIn, error) {
	return s.client.VerifyPayIn(ctx, reference)
}

// HandleWebhook verifies, deduplicates and dispatches a provider webhook.
// It is concurrency-safe: simultaneous deliveries of the same event use an
// atomic claim so only one processes it. A business-processing failure is
// reported with HTTP 500 so Paystack retries; the event is marked failed and
// can be retried up to MaxWebhookAttempts times before exhaustion. Completed
// and exhausted events are never reprocessed.
func (s *Service) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid_body", "could not read body")
		return
	}
	if !s.client.VerifySignature(raw, r.Header.Get("x-paystack-signature")) {
		respondError(w, http.StatusUnauthorized, "invalid_signature", "bad signature")
		return
	}
	ev, err := s.ParseEvent(raw)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid_json", "could not parse event")
		return
	}

	eventID := ev.Type + ":" + ev.Reference
	q := db.New(s.pool)

	// Record the event. The first delivery wins the INSERT; duplicates hit the
	// unique constraint on (provider, event_id).
	if _, insertErr := q.CreateWebhookEvent(r.Context(), db.CreateWebhookEventParams{
		ID:        uuid.New(),
		Provider:  "paystack",
		EventID:   eventID,
		EventType: ev.Type,
		Payload:   raw,
	}); insertErr != nil && !db.IsUniqueViolation(insertErr) {
		respondError(w, http.StatusInternalServerError, "internal_error", "could not record event")
		return
	}

	// Fetch the row whether we just created it or it already existed.
	event, getErr := q.GetWebhookEvent(r.Context(), db.GetWebhookEventParams{Provider: "paystack", EventID: eventID})
	if getErr != nil {
		respondError(w, http.StatusInternalServerError, "internal_error", "could not look up event")
		return
	}

	// Terminal states are never reprocessed.
	if event.Status == "completed" || event.Status == "exhausted" {
		respondOK(w)
		return
	}

	// Atomically claim the event for processing. Only one delivery can
	// transition from 'received'/'failed' to 'processing', and only while
	// attempts remain below MaxWebhookAttempts.
	event, claimErr := q.ClaimWebhookEvent(r.Context(), db.ClaimWebhookEventParams{
		ID:          event.ID,
		MaxAttempts: MaxWebhookAttempts,
	})
	if claimErr != nil {
		if db.IsNotFound(claimErr) {
			// Either another delivery claimed it, or the event is at/exhausted
			// the retry limit and cannot be reclaimed. Fetch to distinguish.
			ev2, getErr2 := q.GetWebhookEvent(r.Context(), db.GetWebhookEventParams{Provider: "paystack", EventID: eventID})
			if getErr2 != nil {
				respondError(w, http.StatusInternalServerError, "internal_error", "could not look up event")
				return
			}
			if ev2.Status == "exhausted" {
				respondOK(w)
				return
			}
			// Another delivery owns it; let them handle it.
			respondOK(w)
			return
		}
		respondError(w, http.StatusInternalServerError, "internal_error", "could not claim event")
		return
	}

	// We own the event. Dispatch the business reaction.
	var processErr error
	switch {
	case ev.Type == "charge.success" && s.onPayIn != nil:
		processErr = s.onPayIn(r.Context(), ev)
	case len(ev.Type) >= 9 && ev.Type[:9] == "transfer." && s.onTransfer != nil:
		processErr = s.onTransfer(r.Context(), ev)
	default:
		// Unknown event type: acknowledge and complete without business action.
	}

	if processErr != nil {
		// If we've reached the retry limit, mark the event exhausted (terminal)
		// instead of failed, so it is not retried indefinitely.
		if event.Attempts >= MaxWebhookAttempts {
			_ = q.MarkWebhookExhausted(r.Context(), db.MarkWebhookExhaustedParams{
				ID:        event.ID,
				LastError: pgtype.Text{String: processErr.Error(), Valid: true},
			})
		} else {
			_ = q.MarkWebhookFailed(r.Context(), db.MarkWebhookFailedParams{
				ID:        event.ID,
				LastError: pgtype.Text{String: processErr.Error(), Valid: true},
			})
		}
		respondError(w, http.StatusInternalServerError, "processing_failed", processErr.Error())
		return
	}

	_ = q.MarkWebhookCompleted(r.Context(), event.ID)
	respondOK(w)
}

func respondOK(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func respondError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
}
