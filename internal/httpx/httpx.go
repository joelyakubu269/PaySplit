// Package httpx holds small HTTP helpers shared by handlers: JSON decoding with
// field errors and reading the authenticated user ID from context.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

// Decode reads a JSON request body into dst. On failure it writes a 400 response
// and returns false, so callers can `if !httpx.Decode(...) { return }`.
func Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var syntax *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		switch {
		case errors.As(err, &syntax), errors.As(err, &typeErr):
			respond.Error(w, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		default:
			respond.Error(w, http.StatusBadRequest, "invalid_body", "could not parse request body")
		}
		return false
	}
	return true
}

type userIDKey struct{}

// WithUserID stores the authenticated user ID on the context.
func WithUserID(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, userIDKey{}, id)
}

// UserIDFrom returns the authenticated user ID, or uuid.Nil if unauthenticated.
func UserIDFrom(ctx context.Context) uuid.UUID {
	id, _ := ctx.Value(userIDKey{}).(uuid.UUID)
	return id
}
