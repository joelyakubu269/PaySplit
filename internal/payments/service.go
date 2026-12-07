package payments

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/db"
)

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

// InitializePayIn creates a Paystack payment link for a user's salary.
func (s *Service) InitializePayIn(ctx context.Context, email string, userID uuid.UUID, amountKobo int64, callbackURL string) (InitializedTransaction, error) {
	reference := "payin:" + userID.String() + ":" + uuid.NewString()
	return s.client.InitializeTransaction(ctx, email, amountKobo, reference, callbackURL)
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

// HandleWebhook verifies, deduplicates and dispatches a provider webhook. It
// always returns 200 for a well-formed, correctly signed event so the provider
// does not retry (ADR-004).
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
	// Deduplicate on (provider, event_id). A duplicate is acknowledged and skipped.
	eventID := ev.Type + ":" + ev.Reference
	q := db.New(s.pool)
	if _, err := q.GetWebhookEvent(r.Context(), db.GetWebhookEventParams{Provider: "paystack", EventID: eventID}); err == nil {
		respondOK(w)
		return
	} else if !db.IsNotFound(err) {
		respondError(w, http.StatusInternalServerError, "internal_error", "lookup failed")
		return
	}
	if _, err := q.CreateWebhookEvent(r.Context(), db.CreateWebhookEventParams{
		ID:        uuid.New(),
		Provider:  "paystack",
		EventID:   eventID,
		EventType: ev.Type,
		Payload:   raw,
	}); err != nil {
		if !db.IsUniqueViolation(err) {
			respondError(w, http.StatusInternalServerError, "internal_error", "insert failed")
			return
		}
		respondOK(w)
		return
	}

	switch {
	case ev.Type == "charge.success" && s.onPayIn != nil:
		err = s.onPayIn(r.Context(), ev)
	case len(ev.Type) >= 9 && ev.Type[:9] == "transfer." && s.onTransfer != nil:
		err = s.onTransfer(r.Context(), ev)
	}
	if err != nil {
		// The event is stored; a retry is a no-op. Log and acknowledge.
		respondOK(w)
		return
	}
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
