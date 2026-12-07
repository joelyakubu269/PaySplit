// Package audit writes an append-only audit trail of security-relevant actions
// (ADR-008). It never records secrets or raw BVN/NIN values.
package audit

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/joelyakubu269/paysplit/internal/db"
)

// Service writes audit rows using the caller's queries (which may be bound to a
// transaction so the audit row commits with the action it describes).
type Service struct{}

// New returns an audit service.
func New() *Service { return &Service{} }

// Entry is one audit record. Metadata must never contain secrets or ID numbers.
type Entry struct {
	UserID     uuid.NullUUID
	Action     string
	EntityType string
	EntityID   string
	IPAddress  string
	RequestID  string
	Metadata   []byte
}

// Log appends an entry. Failures are returned so a caller can decide whether the
// action should fail with its audit trail.
func (s *Service) Log(ctx context.Context, q *db.Queries, e Entry) error {
	return q.CreateAuditLog(ctx, db.CreateAuditLogParams{
		UserID:     e.UserID,
		Action:     e.Action,
		EntityType: text(e.EntityType),
		EntityID:   text(e.EntityID),
		IpAddress:  text(e.IPAddress),
		RequestID:  text(e.RequestID),
		Metadata:   e.Metadata,
	})
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
