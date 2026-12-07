package payments

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVerifySignature(t *testing.T) {
	secret := "sk_test_123"
	body := []byte(`{"event":"charge.success","data":{"reference":"ref"}}`)
	m := hmac.New(sha512.New, []byte(secret))
	m.Write(body)
	sig := hex.EncodeToString(m.Sum(nil))

	c := NewClient("https://api.paystack.co", secret)
	assert.True(t, c.VerifySignature(body, sig))
	assert.False(t, c.VerifySignature(body, "deadbeef"))
	assert.False(t, c.VerifySignature([]byte("tampered"), sig))
}

func TestParseEvent(t *testing.T) {
	s := New(nil, nil)
	ev, err := s.ParseEvent([]byte(`{"event":"charge.success","data":{"reference":"payin:u:1","amount":60000000}}`))
	assert.NoError(t, err)
	assert.Equal(t, "charge.success", ev.Type)
	assert.Equal(t, "payin:u:1", ev.Reference)
	assert.Equal(t, float64(60000000), ev.Data["amount"])
}
