package payments

import (
	"net/http"

	"github.com/joelyakubu269/paysplit/internal/httpx"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

type payInRequest struct {
	AmountKobo int64 `json:"amount_kobo"`
}

// PayIn handles POST /v1/payments/pay-in (authenticated): it creates a Paystack
// payment link and returns the authorization URL for the user to pay with a test card.
func (s *Service) PayIn(w http.ResponseWriter, r *http.Request) {
	var req payInRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	email, err := s.emailFor(r.Context(), userID)
	if err != nil {
		respond.Error(w, http.StatusInternalServerError, "internal_error", "could not resolve account")
		return
	}
	init, err := s.InitializePayIn(r.Context(), email, userID, req.AmountKobo, s.callbackURL())
	if err != nil {
		respond.Error(w, http.StatusBadGateway, "provider_error", "could not start payment")
		return
	}
	respond.JSON(w, http.StatusOK, init)
}

// Webhook handles POST /v1/webhooks/paystack (no JWT, signature-verified).
func (s *Service) Webhook(w http.ResponseWriter, r *http.Request) {
	s.HandleWebhook(w, r)
}

// SandboxPayIn handles POST /v1/sandbox/pay-in (authenticated, non-production only).
func (s *Service) SandboxPayIn(w http.ResponseWriter, r *http.Request) {
	var req payInRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	if s.isProduction {
		respond.Error(w, http.StatusNotFound, "not_found", "sandbox endpoints are disabled in production")
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	if err := s.RunSandboxPayIn(r.Context(), userID, req.AmountKobo); err != nil {
		respond.Error(w, http.StatusInternalServerError, "internal_error", "could not process sandbox pay-in")
		return
	}
	respond.JSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}
