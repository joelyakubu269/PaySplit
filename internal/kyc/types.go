// Package kyc performs identity verification through a provider-independent
// interface (ADR-008). The concrete adapter here is Smile ID; another provider can
// be swapped in without changing the service or handlers.
package kyc

import "context"

// ID types accepted by the API. Smile ID uses these codes for Nigeria.
const (
	IDTypeBVN = "BVN"
	IDTypeNIN = "NIN"
)

// Normalised verification outcomes.
const (
	StatusVerified = "verified"
	StatusRejected = "rejected"
	StatusReview   = "review" // needs manual review; stored as pending
)

// VerifyRequest is the normalised submission handed to a provider.
type VerifyRequest struct {
	IDType         string   // BVN or NIN
	IDNumber       string   // raw number; never logged or stored in recoverable form
	FirstName      string   // from the user's profile
	LastName       string   // from the user's profile
	SelfieImage    string   // base64 (data URI or raw); required for BVN
	LivenessImages []string // base64 frames, optional; enables biometric/liveness
	CallbackURL    string   // absolute https URL the provider posts the verdict to
}

// VerifyResult is the provider's acknowledgement of a submission.
type VerifyResult struct {
	ProviderRef string // provider job/session/request id, stored on the verification row
	Status      string // verified | rejected | review | pending
	URL         string // hosted URL the user opens to verify (empty if not hosted)
	Sandbox     bool   // true when the result came from a simulated sandbox response
}

// CallbackResult is a normalised verdict parsed from a provider callback.
type CallbackResult struct {
	ProviderRef string
	Verified    bool
	Reason      string
}

// Verifier is the provider-independent contract the service depends on.
type Verifier interface {
	// Submit sends a verification request and returns its pending reference.
	Submit(ctx context.Context, req VerifyRequest) (VerifyResult, error)
	// ParseCallback validates and normalises a provider callback body.
	ParseCallback(raw []byte) (CallbackResult, error)
}

// SignatureVerifier is implemented by providers that sign their callbacks. The
// handler verifies the signature before parsing when the verifier supports it.
type SignatureVerifier interface {
	VerifySignature(raw []byte, signature string) bool
}
