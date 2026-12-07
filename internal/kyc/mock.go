package kyc

import "context"

// MockVerifier is a deterministic, offline Verifier for tests and local demos
// when no Didit sandbox key is configured (or when KYC_PROVIDER=mock). It never
// performs network calls and always marks its results Sandbox=true so simulated
// outcomes are never mistaken for genuine Nigerian registry checks.
type MockVerifier struct {
	Status string // verified | rejected | review
	Ref    string // provider reference to return; defaults to a stable mock id
}

// NewMockVerifier builds a mock verifier with the given normalised status.
func NewMockVerifier(status string) *MockVerifier {
	if status == "" {
		status = StatusVerified
	}
	return &MockVerifier{Status: status}
}

// Submit returns a simulated result without any network call.
func (m *MockVerifier) Submit(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	ref := m.Ref
	if ref == "" {
		ref = "mock-" + req.IDType
	}
	return VerifyResult{ProviderRef: ref, Status: m.Status, Sandbox: true}, nil
}

// ParseCallback accepts any callback body and reports the mock's configured status.
func (m *MockVerifier) ParseCallback(raw []byte) (CallbackResult, error) {
	ref := m.Ref
	if ref == "" {
		ref = "mock-callback"
	}
	return CallbackResult{ProviderRef: ref, Verified: m.Status == StatusVerified, Reason: "mock"}, nil
}

// VerifySignature accepts all signatures so the callback path works offline.
func (m *MockVerifier) VerifySignature(raw []byte, signature string) bool { return true }
