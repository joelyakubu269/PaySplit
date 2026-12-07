package beneficiaries

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/httpx"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

// Create handles POST /v1/beneficiaries.
func (s *Service) CreateHandler(w http.ResponseWriter, r *http.Request) {
	var in Input
	if !httpx.Decode(w, r, &in) {
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	b, err := s.Create(r.Context(), userID, in)
	if err != nil {
		respond.Error(w, http.StatusBadRequest, "invalid_beneficiary", err.Error())
		return
	}
	respond.JSON(w, http.StatusCreated, view(b))
}

// List handles GET /v1/beneficiaries.
func (s *Service) ListHandler(w http.ResponseWriter, r *http.Request) {
	userID := httpx.UserIDFrom(r.Context())
	rows, err := s.List(r.Context(), userID)
	if err != nil {
		respond.Error(w, http.StatusInternalServerError, "internal_error", "could not load beneficiaries")
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, b := range rows {
		out = append(out, view(b))
	}
	respond.JSON(w, http.StatusOK, out)
}

// Delete handles DELETE /v1/beneficiaries/{id}.
func (s *Service) DeleteHandler(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		respond.Error(w, http.StatusBadRequest, "invalid_id", "bad beneficiary id")
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	if err := s.Delete(r.Context(), userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			respond.Error(w, http.StatusNotFound, "not_found", "beneficiary not found")
			return
		}
		respond.Error(w, http.StatusInternalServerError, "internal_error", "could not delete")
		return
	}
	respond.JSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func view(b db.Beneficiary) map[string]any {
	return map[string]any{
		"id":             b.ID,
		"name":           b.Name,
		"bank_code":      b.BankCode,
		"account_number": b.AccountNumber,
		"account_name":   b.AccountName.String,
	}
}
