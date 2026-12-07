## Added 2026-12-06
- [ ] Confirm the pay-in via `transaction/initialize` and a test card fires a real
      `charge.success` webhook (ADR-009).
- [ ] Follow up with Paystack support on enabling dedicated virtual accounts.
- [ ] Update ADR-004 to name the algorithm: HMAC-SHA512.
- [ ] Replace the README "Known limitations" TODO with a link to docs/sandbox-findings.md.

## Added 2026-12-07 (continuation)
- [ ] Run migrations against a real Postgres (Neon) and `sqlc generate` to confirm
      the hand-written `*.sql.go` files match generated output.
- [ ] Exercise the Didit adapter end to end with a sandbox key (`DIDIT_*`). Sandbox
      returns a fixed full match (simulated, not a genuine registry check).
- [ ] Exercise the Paystack pay-in + transfer webhooks end to end with sandbox keys.
- [ ] Add integration tests that use a real database (the current suite is unit-only).
- [ ] Fill the README architecture/flow/ERD diagrams and Postman collection.
- [ ] KYC provider is Didit (Nigerian NIN/BVN database validation). Confirm BVN
      selfie capture in the client; disbursement is gated on `kyc_status=verified`.
- [x] Offline `MockVerifier` (`KYC_PROVIDER=mock`) added for tests/demos without
      Didit credentials; results are always flagged `sandbox:true`.