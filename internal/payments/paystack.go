// Package payments wraps the Paystack sandbox REST API and verifies webhooks.
// Provider calls are kept outside database transactions (ADR-005); the service
// layer commits pending rows first and confirms outcomes on the webhook (ADR-004).
package payments

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client is a minimal Paystack REST client.
type Client struct {
	baseURL string
	secret  string
	http    *http.Client
}

// NewClient builds a Paystack client.
func NewClient(baseURL, secret string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), secret: secret, http: &http.Client{Timeout: 25 * time.Second}}
}

// InitializedTransaction is the result of transaction/initialize.
type InitializedTransaction struct {
	AuthorizationURL string `json:"authorization_url"`
	AccessCode       string `json:"access_code"`
	Reference        string `json:"reference"`
}

// InitializeTransaction creates a payment link the user pays with a test card.
func (c *Client) InitializeTransaction(ctx context.Context, email string, amountKobo int64, reference, callbackURL string) (InitializedTransaction, error) {
	payload := map[string]any{
		"email":        email,
		"amount":       amountKobo,
		"reference":    reference,
		"callback_url": callbackURL,
	}
	var out InitializedTransaction
	if err := c.post(ctx, "/transaction/initialize", payload, &out); err != nil {
		return InitializedTransaction{}, err
	}
	return out, nil
}

// TransactionStatus is the verified state of a pay-in.
type TransactionStatus struct {
	Status     string
	AmountKobo int64
	Currency   string
}

// VerifyTransaction confirms a pay-in's final status.
func (c *Client) VerifyTransaction(ctx context.Context, reference string) (TransactionStatus, error) {
	var resp struct {
		Status bool `json:"status"`
		Data   struct {
			Status   string `json:"status"`
			Amount   int64  `json:"amount"`
			Currency string `json:"currency"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/transaction/verify/"+reference, nil, &resp); err != nil {
		return TransactionStatus{}, err
	}
	return TransactionStatus{Status: resp.Data.Status, AmountKobo: resp.Data.Amount, Currency: resp.Data.Currency}, nil
}

// VerifiedPayIn is the result of verifying a pay-in with Paystack.
type VerifiedPayIn struct {
	Reference string
	AmountKobo  int64
	Currency    string
	Status      string
}

// VerifyPayIn confirms a pay-in's status with Paystack and returns the verified
// fields. It must be called outside any database transaction.
func (c *Client) VerifyPayIn(ctx context.Context, reference string) (*VerifiedPayIn, error) {
	ts, err := c.VerifyTransaction(ctx, reference)
	if err != nil {
		return nil, err
	}
	return &VerifiedPayIn{
		Reference:  reference,
		AmountKobo: ts.AmountKobo,
		Currency:   ts.Currency,
		Status:     ts.Status,
	}, nil
}

// CreateRecipient registers a beneficiary bank account and returns its recipient code.
func (c *Client) CreateRecipient(ctx context.Context, name, bankCode, accountNumber string) (string, error) {
	payload := map[string]any{
		"type":           "nuban",
		"name":           name,
		"account_number": accountNumber,
		"bank_code":      bankCode,
		"currency":       "NGN",
	}
	var resp struct {
		Data struct {
			RecipientCode string `json:"recipient_code"`
		} `json:"data"`
	}
	if err := c.post(ctx, "/transferrecipient", payload, &resp); err != nil {
		return "", err
	}
	if resp.Data.RecipientCode == "" {
		return "", fmt.Errorf("paystack: missing recipient_code")
	}
	return resp.Data.RecipientCode, nil
}

// TransferStatus is the initiated transfer's initial state.
type TransferStatus struct {
	TransferCode string `json:"transfer_code"`
	Status       string `json:"status"`
}

// InitiateTransfer sends money to a recipient using the idempotency key as reference.
func (c *Client) InitiateTransfer(ctx context.Context, amountKobo int64, recipientCode, reference, reason string) (TransferStatus, error) {
	payload := map[string]any{
		"source":    "balance",
		"amount":    amountKobo,
		"recipient": recipientCode,
		"reference": reference,
		"reason":    reason,
	}
	var out TransferStatus
	if err := c.post(ctx, "/transfer", payload, &out); err != nil {
		return TransferStatus{}, err
	}
	return out, nil
}

// VerifyTransfer confirms a transfer's final status.
func (c *Client) VerifyTransfer(ctx context.Context, reference string) (string, error) {
	var resp struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/transfer/verify/"+reference, nil, &resp); err != nil {
		return "", err
	}
	return resp.Data.Status, nil
}

// VerifySignature checks the x-paystack-signature HMAC-SHA512 over the raw body.
func (c *Client) VerifySignature(raw []byte, signature string) bool {
	m := hmac.New(sha512.New, []byte(c.secret))
	m.Write(raw)
	expected := hex.EncodeToString(m.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}

func (c *Client) post(ctx context.Context, path string, body any, out any) error {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.secret)
	return c.do(req, out)
}

func (c *Client) get(ctx context.Context, path string, query map[string]string, out any) error {
	u := c.baseURL + path
	if len(query) > 0 {
		parts := make([]string, 0, len(query))
		for k, v := range query {
			parts = append(parts, k+"="+v)
		}
		u += "?" + strings.Join(parts, "&")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("paystack request: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("paystack status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode paystack response: %w", err)
		}
	}
	return nil
}
