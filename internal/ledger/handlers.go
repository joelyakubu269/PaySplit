package ledger

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/httpx"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

// History returns a user's ledger transactions with their entries.
func History(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, limit int32) ([]db.LedgerTransaction, map[uuid.UUID][]db.LedgerEntry, error) {
	q := db.New(pool)
	txs, err := q.GetLedgerTransactionsByUser(ctx, db.GetLedgerTransactionsByUserParams{UserID: userID, Limit: limit})
	if err != nil {
		return nil, nil, err
	}
	entries := make(map[uuid.UUID][]db.LedgerEntry, len(txs))
	for _, t := range txs {
		es, err := q.GetLedgerEntriesByTransaction(ctx, t.ID)
		if err != nil {
			return nil, nil, err
		}
		entries[t.ID] = es
	}
	return txs, entries, nil
}

// HistoryHandler handles GET /v1/transactions.
func HistoryHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := httpx.UserIDFrom(r.Context())
		txs, entries, err := History(r.Context(), pool, userID, 50)
		if err != nil {
			respond.Error(w, http.StatusInternalServerError, "internal_error", "could not load transactions")
			return
		}
		out := make([]map[string]any, 0, len(txs))
		for _, t := range txs {
			es := entries[t.ID]
			lines := make([]map[string]any, 0, len(es))
			for _, e := range es {
				lines = append(lines, map[string]any{
					"wallet_id":   e.WalletID,
					"direction":   e.Direction,
					"amount_kobo": e.AmountKobo,
				})
			}
			out = append(out, map[string]any{
				"id":         t.ID,
				"type":       t.Type,
				"reference":  t.Reference,
				"note":       t.Note.String,
				"created_at": t.CreatedAt.Time,
				"entries":    lines,
			})
		}
		respond.JSON(w, http.StatusOK, out)
	}
}
