// Package notify records in-app notifications for important events. Email delivery
// is handled separately (Resend); this package persists the notification feed.
package notify

import (
	"context"

	"github.com/google/uuid"
	"github.com/joelyakubu269/paysplit/internal/db"
)

// Service creates notifications using the caller's queries.
type Service struct{}

// New returns a notification service.
func New() *Service { return &Service{} }

// Create appends a notification for a user.
func (s *Service) Create(ctx context.Context, q *db.Queries, userID uuid.UUID, kind, title, body string) (db.Notification, error) {
	return q.CreateNotification(ctx, db.CreateNotificationParams{
		ID:     uuid.New(),
		UserID: userID,
		Type:   kind,
		Title:  title,
		Body:   body,
	})
}

// List returns a user's most recent notifications.
func (s *Service) List(ctx context.Context, q *db.Queries, userID uuid.UUID, limit int32) ([]db.Notification, error) {
	return q.GetNotificationsByUser(ctx, db.GetNotificationsByUserParams{UserID: userID, Limit: limit})
}

// MarkRead marks one notification read, scoped to its owner.
func (s *Service) MarkRead(ctx context.Context, q *db.Queries, userID, notificationID uuid.UUID) error {
	return q.MarkNotificationRead(ctx, db.MarkNotificationReadParams{ID: notificationID, UserID: userID})
}
