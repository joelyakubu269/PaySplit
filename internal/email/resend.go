// Package email sends transactional email through Resend. When no API key is
// configured, Send is a no-op so the server still runs (the caller logs instead).
package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Sender posts to the Resend API.
type Sender struct {
	apiKey   string
	from     string
	baseURL  string
	http     *http.Client
}

// New builds a Resend sender. An empty apiKey disables sending.
func New(apiKey, from string) *Sender {
	return &Sender{apiKey: apiKey, from: from, baseURL: "https://api.resend.com", http: &http.Client{Timeout: 15 * time.Second}}
}

// Enabled reports whether sending is configured.
func (s *Sender) Enabled() bool { return s.apiKey != "" }

// Send delivers a plain-text email. It returns nil (no-op) when disabled.
func (s *Sender) Send(ctx context.Context, to, subject, body string) error {
	if !s.Enabled() {
		return nil
	}
	payload := map[string]any{
		"from":    s.from,
		"to":      []string{to},
		"subject": subject,
		"text":    body,
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/emails", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("resend: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("resend status %d", resp.StatusCode)
	}
	return nil
}

// TrimForLog is a helper for safe logging of an address.
func TrimForLog(to string) string {
	if i := strings.IndexByte(to, '@'); i > 0 {
		return to[:2] + "***" + to[i:]
	}
	return "***"
}