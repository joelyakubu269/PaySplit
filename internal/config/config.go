// Package config loads settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strings"
)

// Config is the fully resolved application configuration. Provider secrets are
// optional so the server can still start (and serve /health) without them; a
// provider whose key is empty reports itself as disabled at call time.
type Config struct {
	Port        string
	Env         string
	DatabaseURL string
	JWTSecret   string

	// KYC (Smile ID) — provider-independent at the call site, Smile ID here.
	KYCProvider      string // "smile" (default) or "disabled"
	KYCWebhookKey    string // HMAC key (KYC_HASH_KEY) used to hash BVN/NIN
	SmilePartnerID   string
	SmileAPIKey      string
	SmileBaseURL     string // sandbox: https://testapi.smileidentity.com
	SmileCallbackURL string

	// Payments (Paystack).
	PaystackSecretKey   string
	PaystackBaseURL     string // default https://api.paystack.co
	PaystackCallbackURL string

	// Email (Resend).
	ResendAPIKey    string
	ResendFromEmail string

	// PublicBaseURL is used to build absolute callback URLs when a specific
	// callback URL is not set (e.g. https://api.paysplit.app).
	PublicBaseURL string
}

// Load reads configuration and fails fast if a required value is missing.
// Go does not read .env by itself: locally run `set -a; source .env; set +a`
// first, and on Render set the variables in the dashboard.
func Load() (Config, error) {
	cfg := Config{
		Port:                getenv("PORT", "8080"),
		Env:                 getenv("PAYSPLIT_ENV", "development"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		JWTSecret:           os.Getenv("JWT_SECRET"),
		KYCProvider:         getenv("KYC_PROVIDER", "smile"),
		KYCWebhookKey:       os.Getenv("KYC_HASH_KEY"),
		SmilePartnerID:      os.Getenv("SMILE_PARTNER_ID"),
		SmileAPIKey:         os.Getenv("SMILE_API_KEY"),
		SmileBaseURL:        getenv("SMILE_BASE_URL", "https://testapi.smileidentity.com"),
		SmileCallbackURL:    os.Getenv("SMILE_CALLBACK_URL"),
		PaystackSecretKey:   os.Getenv("PAYSTACK_SECRET_KEY"),
		PaystackBaseURL:     getenv("PAYSTACK_BASE_URL", "https://api.paystack.co"),
		PaystackCallbackURL: os.Getenv("PAYSTACK_CALLBACK_URL"),
		ResendAPIKey:        os.Getenv("RESEND_API_KEY"),
		ResendFromEmail:     getenv("RESEND_FROM_EMAIL", "PaySplit <no-reply@paysplit.app>"),
		PublicBaseURL:       strings.TrimRight(os.Getenv("PUBLIC_BASE_URL"), "/"),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.JWTSecret == "" {
		return Config{}, fmt.Errorf("JWT_SECRET is required")
	}
	if cfg.IsProduction() && cfg.Env == "" {
		return Config{}, fmt.Errorf("PAYSPLIT_ENV must be set in production")
	}
	return cfg, nil
}

// IsProduction reports whether the server is running in production, which gates
// sandbox-only endpoints (ADR-009).
func (c Config) IsProduction() bool {
	return strings.EqualFold(c.Env, "production")
}

// KYCHashKey returns the key used to HMAC-hash BVN/NIN values (ADR-008).
func (c Config) KYCHashKey() string { return c.KYCWebhookKey }

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
