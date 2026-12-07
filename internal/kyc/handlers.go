package kyc

import (
	"errors"
	"io"
	"net/http"

	"github.com/joelyakubu269/paysplit/internal/httpx"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

type submitRequest struct {
	IDType         string   `json:"id_type"`
	IDNumber       string   `json:"id_number"`
	SelfieImage    string   `json:"selfie_image,omitempty"`
	LivenessImages []string `json:"liveness_images,omitempty"`
}

// Submit handles POST /v1/kyc/submit (authenticated).
func (s *Service) Submit(w http.ResponseWriter, r *http.Request) {
	var req submitRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	v, err := s.SubmitVerification(r.Context(), userID, req.IDType, req.IDNumber, req.SelfieImage, req.LivenessImages, s.callbackURL)
	if err != nil {
		writeKYCError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, map[string]any{
		"id":           v.ID,
		"status":       v.Status,
		"id_type":      v.IDType,
		"id_last4":     v.IDLast4,
		"provider":     v.Provider,
		"provider_ref": v.ProviderRef.String,
	})
}

// Callback handles POST /v1/kyc/callback (provider-to-server, no JWT).
func (s *Service) Callback(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		respond.Error(w, http.StatusBadRequest, "invalid_body", "could not read body")
		return
	}
	if sv, ok := s.verifier.(SignatureVerifier); ok {
		if !sv.VerifySignature(raw, r.Header.Get("X-Signature-V2")) {
			respond.Error(w, http.StatusUnauthorized, "invalid_signature", "bad signature")
			return
		}
	}
	if err := s.HandleCallback(r.Context(), raw); err != nil {
		writeKYCError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// List handles GET /v1/kyc (authenticated).
func (s *Service) List(w http.ResponseWriter, r *http.Request) {
	userID := httpx.UserIDFrom(r.Context())
	rows, err := s.ListVerifications(r.Context(), userID)
	if err != nil {
		writeKYCError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, v := range rows {
		out = append(out, map[string]any{
			"id":       v.ID,
			"status":   v.Status,
			"id_type":  v.IDType,
			"id_last4": v.IDLast4,
			"provider": v.Provider,
		})
	}
	respond.JSON(w, http.StatusOK, out)
}

func writeKYCError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidIDType):
		respond.Error(w, http.StatusBadRequest, "invalid_id_type", err.Error())
	case errors.Is(err, ErrAlreadyVerified):
		respond.Error(w, http.StatusConflict, "already_verified", err.Error())
	case errors.Is(err, ErrProviderMissing):
		respond.Error(w, http.StatusServiceUnavailable, "kyc_unavailable", "identity verification is not configured")
	case errors.Is(err, ErrSelfieRequired):
		respond.Error(w, http.StatusBadRequest, "selfie_required", err.Error())
	case errors.Is(err, ErrVerificationNotFound):
		respond.Error(w, http.StatusNotFound, "not_found", "verification not found")
	default:
		respond.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
	}
}
