package wallets

import (
	"net/http"

	"github.com/joelyakubu269/paysplit/internal/httpx"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

type createSavingsRequest struct {
	Name string `json:"name"`
}

type expectedSalaryRequest struct {
	ExpectedSalaryKobo int64 `json:"expected_salary_kobo"`
}

// List handles GET /v1/wallets.
func (s *Service) ListWallets(w http.ResponseWriter, r *http.Request) {
	userID := httpx.UserIDFrom(r.Context())
	views, err := s.List(r.Context(), userID)
	if err != nil {
		respond.Error(w, http.StatusInternalServerError, "internal_error", "could not load wallets")
		return
	}
	respond.JSON(w, http.StatusOK, views)
}

// CreateSavings handles POST /v1/wallets (savings).
func (s *Service) CreateSavingsWallet(w http.ResponseWriter, r *http.Request) {
	var req createSavingsRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	view, err := s.CreateSavings(r.Context(), userID, req.Name)
	if err != nil {
		respond.Error(w, http.StatusInternalServerError, "internal_error", "could not create wallet")
		return
	}
	respond.JSON(w, http.StatusCreated, view)
}

// SetExpectedSalary handles PUT /v1/wallets/expected-salary.
func (s *Service) SetExpectedSalaryHandler(w http.ResponseWriter, r *http.Request) {
	var req expectedSalaryRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	user, err := s.SetExpectedSalary(r.Context(), userID, req.ExpectedSalaryKobo)
	if err != nil {
		respond.Error(w, http.StatusBadRequest, "invalid_salary", err.Error())
		return
	}
	respond.JSON(w, http.StatusOK, map[string]any{
		"expected_salary_kobo": user.ExpectedSalaryKobo,
	})
}
