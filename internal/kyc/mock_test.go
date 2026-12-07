package kyc

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The mock must satisfy the provider-independent interface and the optional
// signature-verifier interface, so the app can run without Didit credentials.
var (
	_ Verifier          = (*MockVerifier)(nil)
	_ SignatureVerifier = (*MockVerifier)(nil)
)

func TestMockVerifier_ReturnsSandboxResult(t *testing.T) {
	m := NewMockVerifier(StatusVerified)
	res, err := m.Submit(context.Background(), VerifyRequest{IDType: IDTypeNIN, IDNumber: "12345678901"})
	require.NoError(t, err)
	assert.Equal(t, StatusVerified, res.Status)
	assert.True(t, res.Sandbox, "mock results must be flagged as simulated")
	assert.Equal(t, "mock-NIN", res.ProviderRef)
}

func TestMockVerifier_ConfiguredStatus(t *testing.T) {
	for _, st := range []string{StatusVerified, StatusRejected, StatusReview} {
		m := NewMockVerifier(st)
		res, err := m.Submit(context.Background(), VerifyRequest{IDType: IDTypeBVN})
		require.NoError(t, err)
		assert.Equal(t, st, res.Status)
		assert.True(t, res.Sandbox)
	}
}
