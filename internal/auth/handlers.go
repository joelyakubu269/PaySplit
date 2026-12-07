package auth

import (
	"errors"
	"net/http"

	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/httpx"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	FullName string `json:"full_name"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type forgotRequest struct {
	Email string `json:"email"`
}

type resetRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

// Register handles POST /v1/auth/register.
func (s *Service) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	user, pair, err := s.RegisterUser(r.Context(), req.Email, req.Password, req.FullName)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	respond.JSON(w, http.StatusCreated, map[string]any{"user": publicUser(user), "tokens": pair})
}

// Login handles POST /v1/auth/login.
func (s *Service) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	user, pair, err := s.LoginUser(r.Context(), req.Email, req.Password)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, map[string]any{"user": publicUser(user), "tokens": pair})
}

// Refresh handles POST /v1/auth/refresh.
func (s *Service) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	pair, err := s.RefreshTokens(r.Context(), req.RefreshToken)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, pair)
}

// Logout handles POST /v1/auth/logout.
func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	if err := s.LogoutUser(r.Context(), req.RefreshToken); err != nil {
		writeAuthError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

// ForgotPassword handles POST /v1/auth/forgot-password.
func (s *Service) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req forgotRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	if err := s.RequestPasswordReset(r.Context(), req.Email); err != nil {
		writeAuthError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, map[string]string{"status": "if_the_email_exists_a_reset_link_was_sent"})
}

// ResetPassword handles POST /v1/auth/reset-password.
func (s *Service) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req resetRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	if err := s.ResetPasswordUser(r.Context(), req.Token, req.Password); err != nil {
		writeAuthError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, map[string]string{"status": "password_reset"})
}

// Me handles GET /v1/auth/me.
func (s *Service) Me(w http.ResponseWriter, r *http.Request) {
	userID := httpx.UserIDFrom(r.Context())
	user, err := s.GetUser(r.Context(), userID)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, publicUser(user))
}

func publicUser(u db.User) map[string]any {
	return map[string]any{
		"id":                   u.ID,
		"email":                u.Email,
		"full_name":            u.FullName,
		"kyc_status":           u.KycStatus,
		"kyc_tier":             u.KycTier,
		"expected_salary_kobo": u.ExpectedSalaryKobo,
	}
}

func writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		respond.Error(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
	case errors.Is(err, ErrEmailTaken):
		respond.Error(w, http.StatusConflict, "email_taken", "email already registered")
	case errors.Is(err, ErrWeakPassword):
		respond.Error(w, http.StatusBadRequest, "weak_password", err.Error())
	case errors.Is(err, ErrInvalidEmail):
		respond.Error(w, http.StatusBadRequest, "invalid_email", "invalid email address")
	case errors.Is(err, ErrInvalidToken):
		respond.Error(w, http.StatusBadRequest, "invalid_token", "invalid or expired token")
	default:
		respond.Error(w, http.StatusInternalServerError, "internal_error", "something went wrong")
	}
}
