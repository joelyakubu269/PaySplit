package kyc

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormaliseStatus(t *testing.T) {
	assert.Equal(t, StatusVerified, normaliseStatus("full_match", ""))
	assert.Equal(t, StatusReview, normaliseStatus("partial_match", ""))
	assert.Equal(t, StatusRejected, normaliseStatus("no_match", ""))
	assert.Equal(t, StatusVerified, normaliseStatus("", "Approved"))
	assert.Equal(t, StatusRejected, normaliseStatus("", "Declined"))
	assert.Equal(t, StatusReview, normaliseStatus("", "In Review"))
}

func TestParseDatabaseValidation_FullMatch(t *testing.T) {
	raw := []byte(`{"request_id":"req_1","database_validation":{"status":"Approved","match_type":"full_match"}}`)
	res, err := parseDatabaseValidation(raw, true)
	require.NoError(t, err)
	assert.Equal(t, "req_1", res.ProviderRef)
	assert.Equal(t, StatusVerified, res.Status)
	assert.True(t, res.Sandbox)
}

func TestParseDatabaseValidation_NoMatch(t *testing.T) {
	raw := []byte(`{"request_id":"req_2","database_validation":{"status":"Declined","match_type":"no_match"}}`)
	res, err := parseDatabaseValidation(raw, false)
	require.NoError(t, err)
	assert.Equal(t, StatusRejected, res.Status)
	assert.False(t, res.Sandbox)
}

func TestDiditVerifySignature(t *testing.T) {
	body := []byte(`{"session_id":"s1","status":"Approved"}`)
	m := hmac.New(sha256.New, []byte("whsec"))
	m.Write(body)
	sig := hex.EncodeToString(m.Sum(nil))

	d := NewDidit("https://verification.didit.me", "key", "whsec", true)
	assert.True(t, d.VerifySignature(body, sig))
	assert.False(t, d.VerifySignature(body, "bad"))
}

func TestDiditParseCallback(t *testing.T) {
	d := NewDidit("https://verification.didit.me", "key", "", false)
	cb, err := d.ParseCallback([]byte(`{"request_id":"req_9","data":{"status":"Approved","match_type":"full_match"}}`))
	require.NoError(t, err)
	assert.Equal(t, "req_9", cb.ProviderRef)
	assert.True(t, cb.Verified)
}
