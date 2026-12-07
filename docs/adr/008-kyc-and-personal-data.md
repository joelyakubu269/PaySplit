# ADR-008: Minimise and protect KYC personal data

- Status: Accepted
- Date: 2026-12-06

## Context
BVN and NIN are sensitive identifiers. The brief requires a real KYC sandbox with a
liveness check, a verification gate before any disbursement, tiered limits for
unverified users, and careful handling of personal data.

## Options considered
1. **Store the number in plaintext.** Simple, but a database leak exposes identities.
2. **Store nothing but the provider's result.** Least data, but no way to detect one
   ID verified under several accounts.
3. **Store a keyed hash and the last four digits (chosen).** Duplicate detection and a
   displayable hint, without keeping the number.
4. **Also store the number encrypted.** Allows recovering it, but adds key management
   and risk with no feature that needs it today.

## Decision
- Keep an HMAC hash of the ID, the last four digits, the provider reference and the
  status. Do not store the full number in any recoverable form unless a concrete need
  appears. (The initial migration includes an `id_encrypted` column; remove it or
  justify it before building the KYC module.)
- Never log the number. API responses never include the full number or the hash.
- A unique index on the hash for verified records stops one ID verifying several users.
- Disbursement is blocked unless `kyc_status = 'verified'`. Unverified users face lower
  limits and may still configure wallets and rules.
- Submissions and results are written to the audit log without the ID number, and each
  result raises a notification and an email.

## Consequences
- Good: a database leak does not expose identity numbers.
- Bad: the number cannot be shown again or re-sent to the provider without asking the
  user; the HMAC key is a secret that must be managed.

## Hashing choice
The hash is HMAC-SHA256 with a secret key (`KYC_HASH_KEY`), not bcrypt. bcrypt adds a
random salt, so the same ID never produces the same hash, which breaks a unique index
and `WHERE id_hash = $1` lookups. HMAC is deterministic, fast and standard-library only.

Known weakness: a BVN or NIN has about 100 billion possible values. An attacker who
steals both the database and the key could brute-force them. The key therefore lives
only in environment variables, is at least 32 random bytes, and needs a rotation plan.
Upgrade path if required: argon2id with a fixed secret pepper, which is also
deterministic but makes each guess expensive.

## Amendment 2026-12-07: provider is Didit (Nigerian NIN/BVN)
The provider-independent `kyc.Verifier` interface is unchanged. The concrete
adapter is Didit's standalone Database Validation API
(`POST /v3/database-validation/`, header `x-api-key`, multipart/form-data):

- NIN → service `nga_national_id` (required `first_name`, `last_name`, `national_id`).
- BVN → service `nga_bank_verification_number` (required `bvn`, `selfie`).

The response is synchronous: `database_validation.match_type` maps to
`verified` (full_match), `rejected` (no_match), or `pending` review
(partial_match / In Review). The provider name and `request_id` are stored per
verification row so a future swap is a data change, not a schema change. The same
data-minimisation rules apply: only an HMAC hash and the last four digits are
stored, never the full number. **Sandbox keys return a fixed full match and are
never billed — these are simulated, not genuine registry checks.** Disbursement to
beneficiaries is blocked until `kyc_status = 'verified'`.
