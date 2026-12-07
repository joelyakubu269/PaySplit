package auth

import (
	"net/http"
	"strings"

	"github.com/joelyakubu269/paysplit/internal/httpx"
	"github.com/joelyakubu269/paysplit/internal/middleware"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

// Authenticate is middleware that requires a valid access token and puts the
// user ID on the context (read with httpx.UserIDFrom).
func (s *Service) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if header == "" || !strings.HasPrefix(header, "Bearer ") {
			respond.Error(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			return
		}
		userID, err := s.ParseAccessToken(strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			respond.Error(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}
		ctx := httpx.WithUserID(r.Context(), userID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Middleware returns the Authenticate middleware in the standard shape.
func (s *Service) Middleware() middleware.Middleware { return s.Authenticate }
