package kyc

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// Didit is the Didit implementation of Verifier. It calls the standalone
// Database Validation API (POST /v3/database-validation/) for Nigerian NIN and
// BVN checks. Sandbox keys return a fixed full match and are never billed.
type Didit struct {
	baseURL    string
	apiKey     string
	webhookKey string
	sandbox    bool
	httpClient *http.Client
}

// NewDidit builds a Didit verifier. sandbox marks simulated responses.
func NewDidit(baseURL, apiKey, webhookKey string, sandbox bool) *Didit {
	return &Didit{
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiKey:     apiKey,
		webhookKey: webhookKey,
		sandbox:    sandbox,
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// Submit runs a synchronous database validation for NIN or BVN.
func (d *Didit) Submit(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := map[string]string{
		"issuing_state": "NGA",
		"vendor_data":   req.CallbackURL, // reused as a stable correlation hint; not required
	}
	if req.FirstName != "" {
		fields["first_name"] = req.FirstName
	}
	if req.LastName != "" {
		fields["last_name"] = req.LastName
	}
	switch req.IDType {
	case IDTypeNIN:
		fields["services"] = "nga_national_id"
		fields["national_id"] = req.IDNumber
	case IDTypeBVN:
		fields["services"] = "nga_bank_verification_number"
		fields["bvn"] = req.IDNumber
		if req.SelfieImage == "" {
			return VerifyResult{}, fmt.Errorf("%w: BVN verification requires a selfie", ErrInvalidIDType)
		}
	default:
		return VerifyResult{}, fmt.Errorf("%w: unsupported id_type %q", ErrInvalidIDType, req.IDType)
	}
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	if req.IDType == IDTypeBVN {
		fw, _ := w.CreateFormFile("selfie", "selfie.jpg")
		_, _ = fw.Write(decodeDataURI(req.SelfieImage))
	}
	_ = w.Close()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, d.baseURL+"/v3/database-validation/", &buf)
	if err != nil {
		return VerifyResult{}, err
	}
	httpReq.Header.Set("Content-Type", w.FormDataContentType())
	httpReq.Header.Set("x-api-key", d.apiKey)

	resp, err := d.httpClient.Do(httpReq)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("didit request: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return VerifyResult{}, fmt.Errorf("didit status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return parseDatabaseValidation(raw, d.sandbox)
}

// ParseCallback normalises a status.updated webhook (optional; the standalone
// API is synchronous, so this is only used when a webhook is configured).
func (d *Didit) ParseCallback(raw []byte) (CallbackResult, error) {
	var body struct {
		RequestID string `json:"request_id"`
		Data      struct {
			SessionID string `json:"session_id"`
			Status    string `json:"status"`
			MatchType string `json:"match_type"`
		} `json:"data"`
		SessionID string `json:"session_id"`
		Status    string `json:"status"`
		MatchType string `json:"match_type"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return CallbackResult{}, fmt.Errorf("parse didit callback: %w", err)
	}
	ref := firstNonEmpty(body.RequestID, body.Data.SessionID, body.SessionID)
	status := firstNonEmpty(body.Data.Status, body.Status)
	match := firstNonEmpty(body.Data.MatchType, body.MatchType)
	return CallbackResult{ProviderRef: ref, Verified: isVerified(match, status), Reason: match}, nil
}

// VerifySignature checks the X-Signature-V2 header (HMAC-SHA256 of the body).
func (d *Didit) VerifySignature(raw []byte, signature string) bool {
	if d.webhookKey == "" {
		return false
	}
	m := hmac.New(sha256.New, []byte(d.webhookKey))
	m.Write(raw)
	expected := hex.EncodeToString(m.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(strings.TrimSpace(signature)))
}

// parseDatabaseValidation maps Didit's response to a normalised result.
func parseDatabaseValidation(raw []byte, sandbox bool) (VerifyResult, error) {
	var resp struct {
		RequestID          string `json:"request_id"`
		DatabaseValidation struct {
			Status    string `json:"status"`
			MatchType string `json:"match_type"`
		} `json:"database_validation"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return VerifyResult{}, fmt.Errorf("decode didit response: %w", err)
	}
	status := normaliseStatus(resp.DatabaseValidation.MatchType, resp.DatabaseValidation.Status)
	return VerifyResult{
		ProviderRef: resp.RequestID,
		Status:      status,
		Sandbox:     sandbox,
	}, nil
}

// normaliseStatus maps match_type (preferred) or status to a normalised outcome.
func normaliseStatus(matchType, status string) string {
	switch strings.ToLower(matchType) {
	case "full_match":
		return StatusVerified
	case "partial_match":
		return StatusReview
	case "no_match":
		return StatusRejected
	}
	switch strings.ToLower(status) {
	case "approved":
		return StatusVerified
	case "declined":
		return StatusRejected
	case "in review", "in_review":
		return StatusReview
	}
	return StatusReview
}

func isVerified(matchType, status string) bool {
	return normaliseStatus(matchType, status) == StatusVerified
}

func decodeDataURI(s string) []byte {
	if i := strings.IndexByte(s, ','); i >= 0 && strings.HasPrefix(s, "data:") {
		return []byte(s[i+1:])
	}
	return []byte(s)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
