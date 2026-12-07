// Package auth implements registration, login, JWT issuance and rotation, and
// password reset. Passwords are hashed with bcrypt; refresh tokens are stored only
// as a SHA-256 hash (ADR-008 data-minimisation applied to credentials).
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joelyakubu269/paysplit/internal/audit"
	"github.com/joelyakubu269/paysplit/internal/db"
	"golang.org/x/crypto/bcrypt"
)

// Errors surfaced to callers (mapped to HTTP status by the handler).
var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrEmailTaken         = errors.New("email already registered")
	ErrWeakPassword       = errors.New("password must be at least 8 characters")
	ErrInvalidEmail       = errors.New("invalid email address")
)

// TokenPair is issued on register, login and refresh.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"` // seconds
}

// Service owns authentication. onRegister runs inside the registration
// transaction (used to create the user's wallets); it may be nil. emailer sends
// password-reset messages; when nil it falls back to logging.
type Service struct {
	pool       *pgxpool.Pool
	secret     string
	accessTTL  time.Duration
	refreshTTL time.Duration
	audit      *audit.Service
	onRegister func(ctx context.Context, q *db.Queries, userID uuid.UUID) error
	emailer    func(ctx context.Context, to, subject, body string) error
}

// New builds an auth service.
func New(pool *pgxpool.Pool, secret string, accessTTL, refreshTTL time.Duration, aud *audit.Service) *Service {
	return &Service{pool: pool, secret: secret, accessTTL: accessTTL, refreshTTL: refreshTTL, audit: aud}
}

// SetOnRegister installs the hook run after a user row is created.
func (s *Service) SetOnRegister(fn func(ctx context.Context, q *db.Queries, userID uuid.UUID) error) {
	s.onRegister = fn
}

// SetEmailer installs the password-reset email sender.
func (s *Service) SetEmailer(fn func(ctx context.Context, to, subject, body string) error) {
	s.emailer = fn
}

// Register creates a user, runs the onRegister hook, and returns tokens.
func (s *Service) RegisterUser(ctx context.Context, email, password, fullName string) (db.User, TokenPair, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if _, err := mail.ParseAddress(email); err != nil {
		return db.User{}, TokenPair{}, ErrInvalidEmail
	}
	if len(password) < 8 {
		return db.User{}, TokenPair{}, ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return db.User{}, TokenPair{}, err
	}

	var user db.User
	var pair TokenPair
	err = db.WithTx(ctx, s.pool, func(q *db.Queries) error {
		created, err := q.CreateUser(ctx, db.CreateUserParams{
			ID:           uuid.New(),
			Email:        email,
			PasswordHash: string(hash),
			FullName:     strings.TrimSpace(fullName),
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return ErrEmailTaken
			}
			return err
		}
		if s.onRegister != nil {
			if err := s.onRegister(ctx, q, created.ID); err != nil {
				return err
			}
		}
		pair, err = s.issueTokens(ctx, q, created.ID)
		if err != nil {
			return err
		}
		s.audit.Log(ctx, q, audit.Entry{
			UserID: uuid.NullUUID{UUID: created.ID, Valid: true},
			Action: "auth.register",
		})
		user = created
		return nil
	})
	return user, pair, err
}

// Login verifies credentials and returns tokens.
func (s *Service) LoginUser(ctx context.Context, email, password string) (db.User, TokenPair, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var user db.User
	var pair TokenPair
	err := db.WithTx(ctx, s.pool, func(q *db.Queries) error {
		u, err := q.GetUserByEmail(ctx, email)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrInvalidCredentials
			}
			return err
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
			return ErrInvalidCredentials
		}
		pair, err = s.issueTokens(ctx, q, u.ID)
		if err != nil {
			return err
		}
		s.audit.Log(ctx, q, audit.Entry{
			UserID: uuid.NullUUID{UUID: u.ID, Valid: true},
			Action: "auth.login",
		})
		user = u
		return nil
	})
	return user, pair, err
}

// Refresh rotates a refresh token: the old one is revoked and a new pair issued.
func (s *Service) RefreshTokens(ctx context.Context, refreshToken string) (TokenPair, error) {
	var pair TokenPair
	err := db.WithTx(ctx, s.pool, func(q *db.Queries) error {
		stored, err := q.GetRefreshToken(ctx, hashToken(refreshToken))
		if err != nil {
			return ErrInvalidToken
		}
		if stored.RevokedAt.Valid || stored.ExpiresAt.Time.Before(time.Now()) {
			return ErrInvalidToken
		}
		if err := q.RevokeRefreshToken(ctx, hashToken(refreshToken)); err != nil {
			return err
		}
		pair, err = s.issueTokens(ctx, q, stored.UserID)
		return err
	})
	return pair, err
}

// Logout revokes a refresh token.
func (s *Service) LogoutUser(ctx context.Context, refreshToken string) error {
	return db.WithTx(ctx, s.pool, func(q *db.Queries) error {
		return q.RevokeRefreshToken(ctx, hashToken(refreshToken))
	})
}

// issueTokens signs an access token and stores a hashed refresh token.
func (s *Service) issueTokens(ctx context.Context, q *db.Queries, userID uuid.UUID) (TokenPair, error) {
	now := time.Now()
	access, err := signJWT(Claims{
		Sub: userID.String(),
		Typ: tokenAccess,
		Iat: now.Unix(),
		Exp: now.Add(s.accessTTL).Unix(),
	}, s.secret)
	if err != nil {
		return TokenPair{}, err
	}
	refresh, err := randomToken()
	if err != nil {
		return TokenPair{}, err
	}
	if err := q.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		ID:        uuid.New(),
		UserID:    userID,
		TokenHash: hashToken(refresh),
		ExpiresAt: now.Add(s.refreshTTL),
	}); err != nil {
		return TokenPair{}, err
	}
	return TokenPair{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    int64(s.accessTTL.Seconds()),
	}, nil
}

// GetUser fetches a user by ID.
func (s *Service) GetUser(ctx context.Context, id uuid.UUID) (db.User, error) {
	return db.New(s.pool).GetUserByID(ctx, id)
}

// ParseAccessToken validates an access token and returns its user ID.
func (s *Service) ParseAccessToken(token string) (uuid.UUID, error) {
	claims, err := parseJWT(token, s.secret)
	if err != nil || claims.Typ != tokenAccess {
		return uuid.Nil, ErrInvalidToken
	}
	id, err := uuid.Parse(claims.Sub)
	if err != nil {
		return uuid.Nil, ErrInvalidToken
	}
	return id, nil
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// RequestPasswordReset creates a single-use reset token and emails it. To avoid
// leaking which emails are registered, it always returns nil.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	return db.WithTx(ctx, s.pool, func(q *db.Queries) error {
		u, err := q.GetUserByEmail(ctx, email)
		if err != nil {
			return nil // do not reveal whether the email exists
		}
		token, err := randomToken()
		if err != nil {
			return err
		}
		if err := q.CreatePasswordResetToken(ctx, db.CreatePasswordResetTokenParams{
			ID:        uuid.New(),
			UserID:    u.ID,
			TokenHash: hashToken(token),
			ExpiresAt: time.Now().Add(1 * time.Hour),
		}); err != nil {
			return err
		}
		s.audit.Log(ctx, q, audit.Entry{
			UserID: uuid.NullUUID{UUID: u.ID, Valid: true},
			Action: "auth.password_reset_requested",
		})
		body := "Reset your PaySplit password with this token: " + token
		if s.emailer != nil {
			return s.emailer(ctx, email, "Reset your PaySplit password", body)
		}
		slog.Info("password reset requested (no emailer configured)", "email", email)
		return nil
	})
}

// ResetPassword consumes a reset token and sets a new password.
func (s *Service) ResetPasswordUser(ctx context.Context, token, newPassword string) error {
	if len(newPassword) < 8 {
		return ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return db.WithTx(ctx, s.pool, func(q *db.Queries) error {
		stored, err := q.GetPasswordResetToken(ctx, hashToken(token))
		if err != nil {
			return ErrInvalidToken
		}
		if stored.UsedAt.Valid || stored.ExpiresAt.Time.Before(time.Now()) {
			return ErrInvalidToken
		}
		if err := q.SetPasswordHash(ctx, db.SetPasswordHashParams{ID: stored.UserID, PasswordHash: string(hash)}); err != nil {
			return err
		}
		if err := q.ConsumePasswordResetToken(ctx, hashToken(token)); err != nil {
			return err
		}
		s.audit.Log(ctx, q, audit.Entry{
			UserID: uuid.NullUUID{UUID: stored.UserID, Valid: true},
			Action: "auth.password_reset",
		})
		return nil
	})
}
