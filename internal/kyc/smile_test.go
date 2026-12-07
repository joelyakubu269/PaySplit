package kyc

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSmileParseCallback_Success(t *testing.T) {
	s := NewSmileID("https://testapi.smileidentity.com", "p", "k")
	cb, err := s.ParseCallback([]byte(`{"job_id":"job_1","status":"success","result":{"reason":"ok"}}`))
	require.NoError(t, err)
	assert.Equal(t, "job_1", cb.ProviderRef)
	assert.True(t, cb.Verified)
}

func TestSmileParseCallback_Failure(t *testing.T) {
	s := NewSmileID("https://testapi.smileidentity.com", "p", "k")
	cb, err := s.ParseCallback([]byte(`{"job_id":"job_2","status":"failure","reason":"no_match"}`))
	require.NoError(t, err)
	assert.Equal(t, "job_2", cb.ProviderRef)
	assert.False(t, cb.Verified)
	assert.Equal(t, "no_match", cb.Reason)
}

func TestSmileParseCallback_Invalid(t *testing.T) {
	s := NewSmileID("https://testapi.smileidentity.com", "p", "k")
	_, err := s.ParseCallback([]byte(`not json`))
	assert.Error(t, err)
}
