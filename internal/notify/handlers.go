package notify

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/httpx"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

// ListHandler handles GET /v1/notifications.
func ListHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := httpx.UserIDFrom(r.Context())
		rows, err := New().List(r.Context(), db.New(pool), userID, 50)
		if err != nil {
			respond.Error(w, http.StatusInternalServerError, "internal_error", "could not load notifications")
			return
		}
		out := make([]map[string]any, 0, len(rows))
		for _, n := range rows {
			out = append(out, map[string]any{
				"id":         n.ID,
				"type":       n.Type,
				"title":      n.Title,
				"body":       n.Body,
				"read":       n.ReadAt.Valid,
				"created_at": n.CreatedAt.Time,
			})
		}
		respond.JSON(w, http.StatusOK, out)
	}
}

// ReadHandler handles POST /v1/notifications/{id}/read.
func ReadHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			respond.Error(w, http.StatusBadRequest, "invalid_id", "bad notification id")
			return
		}
		userID := httpx.UserIDFrom(r.Context())
		if err := New().MarkRead(r.Context(), db.New(pool), userID, id); err != nil {
			respond.Error(w, http.StatusInternalServerError, "internal_error", "could not update")
			return
		}
		respond.JSON(w, http.StatusOK, map[string]string{"status": "read"})
	}
}
