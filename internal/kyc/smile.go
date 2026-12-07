package kyc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"time"
)

// SmileID is the Smile ID implementation of Verifier. It targets the v3 REST API
// (sandbox host testapi.smileidentity.com by default).
type SmileID struct {
	baseURL    string
	partnerID  string
	apiKey     string
	httpClient *http.Client

	mu     sync.Mutex
	token  string
	expiry time.Time
}

// NewSmileID builds a Smile ID verifier.
func NewSmileID(baseURL, partnerID, apiKey string) *SmileID {
	return &SmileID{
		baseURL:    strings.TrimRight(baseURL, "/"),
		partnerID:  partnerID,
		apiKey:     apiKey,
		httpClient: &http.Client{Timeout: 20 * time.Second},
	}
}

// Submit sends an enhanced (ID-only) or biometric (with liveness) verification.
func (s *SmileID) Submit(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	token, err := s.accessToken(ctx)
	if err != nil {
		return VerifyResult{}, err
	}
	if len(req.LivenessImages) > 0 {
		return s.submitBiometric(ctx, token, req)
	}
	return s.submitEnhanced(ctx, token, req)
}

func (s *SmileID) submitEnhanced(ctx context.Context, token string, req VerifyRequest) (VerifyResult, error) {
	payload := map[string]any{
		"country":      "NG",
		"id_type":      req.IDType,
		"id_number":    req.IDNumber,
		"callback_url": req.CallbackURL,
		"user_details": map[string]any{
			"first_name": req.FirstName,
			"last_name":  req.LastName,
		},
		"consent": map[string]any{
			"first_name": req.FirstName,
			"last_name":  req.LastName,
			"consent":    true,
			"expires_at": time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
		},
	}
	body, _ := json.Marshal(payload)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/v3/enhanced_kyc", bytes.NewReader(body))
	if err != nil {
		return VerifyResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("SmileID-Token", token)
	return s.do(httpReq)
}

func (s *SmileID) submitBiometric(ctx context.Context, token string, req VerifyRequest) (VerifyResult, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := map[string]string{
		"country":      "NG",
		"id_type":      req.IDType,
		"id_number":    req.IDNumber,
		"callback_url": req.CallbackURL,
		"first_name":   req.FirstName,
		"last_name":    req.LastName,
		"consent":      "true",
	}
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	if req.SelfieImage != "" {
		fw, _ := w.CreateFormFile("selfie_image", "selfie.jpg")
		_, _ = fw.Write(decodeDataURI(req.SelfieImage))
	}
	for i, img := range req.LivenessImages {
		fw, _ := w.CreateFormFile(fmt.Sprintf("liveness_images[%d]", i), fmt.Sprintf("liveness_%d.jpg", i))
		_, _ = fw.Write(decodeDataURI(img))
	}
	_ = w.Close()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/v3/biometric_kyc", &buf)
	if err != nil {
		return VerifyResult{}, err
	}
	httpReq.Header.Set("Content-Type", w.FormDataContentType())
	httpReq.Header.Set("SmileID-Token", token)
	return s.do(httpReq)
}

// ParseCallback normalises a Smile ID result callback. The verdict is the
// top-level status: "success" means verified, anything else is a rejection.
func (s *SmileID) ParseCallback(raw []byte) (CallbackResult, error) {
	var body struct {
		JobID  string `json:"job_id"`
		Status string `json:"status"`
		Reason string `json:"reason"`
		Result struct {
			Reason string `json:"reason"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return CallbackResult{}, fmt.Errorf("parse smile callback: %w", err)
	}
	reason := body.Reason
	if reason == "" {
		reason = body.Result.Reason
	}
	return CallbackResult{
		ProviderRef: body.JobID,
		Verified:    strings.EqualFold(body.Status, "success"),
		Reason:      reason,
	}, nil
}

func (s *SmileID) do(req *http.Request) (VerifyResult, error) {
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("smile request: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return VerifyResult{}, fmt.Errorf("smile status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		JobID  string `json:"job_id"`
		UserID string `json:"user_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return VerifyResult{}, fmt.Errorf("decode smile response: %w", err)
	}
	if out.JobID == "" {
		return VerifyResult{}, fmt.Errorf("smile response missing job_id")
	}
	return VerifyResult{ProviderRef: out.JobID, Status: firstNonEmpty(out.Status, "pending")}, nil
}

// accessToken returns a cached v3 token or fetches a new one.
func (s *SmileID) accessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Now().Before(s.expiry) {
		return s.token, nil
	}
	body, _ := json.Marshal(map[string]string{"partner_id": s.partnerID, "api_key": s.apiKey})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/v3/token", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("smile token: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("smile token status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("decode smile token: %w", err)
	}
	tok := firstNonEmpty(out.Token, out.AccessToken)
	if tok == "" {
		return "", fmt.Errorf("smile token response missing token")
	}
	ttl := time.Duration(out.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 55 * time.Minute
	}
	s.token, s.expiry = tok, time.Now().Add(ttl-time.Minute)
	return tok, nil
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
