# Setup guide

This walks through the accounts and keys PaySplit needs and how to run the API
locally. All keys are server-side secrets: put them in `.env` (gitignored), never
in source or the OpenAPI file.

## 1. Database (PostgreSQL / Neon)
1. Create a database (Neon free tier is fine).
2. Copy its connection string into `DATABASE_URL` (it includes a password — keep it private).
3. Apply migrations with golang-migrate:
   ```bash
   migrate -path migrations -database "$DATABASE_URL" up
   ```

## 2. Auth
- Set `JWT_SECRET` to a long random string (e.g. `openssl rand -hex 32`).
- Set `KYC_HASH_KEY` to at least 32 random bytes; it HMAC-hashes BVN/NIN.

## 3. KYC — Didit (Nigerian NIN + BVN)
1. Create a Didit account at didit.me and a **sandbox** application.
2. Copy the API key into `DIDIT_API_KEY` (header `x-api-key`; server-side secret).
3. Keep `DIDIT_ENV=sandbox` for development.
   - **Sandbox is simulated:** Didit returns a fixed `full_match` and never bills.
     These are not genuine Nigerian registry checks. Switch to a live application
     only when you intend to run real, paid checks.
4. The backend calls `POST /v3/database-validation/` with:
   - NIN → service `nga_national_id` (fields `first_name`, `last_name`, `national_id`).
   - BVN → service `nga_bank_verification_number` (fields `bvn`, `selfie`).
   `match_type` maps to `verified` (full_match), `rejected` (no_match), or
   `pending` review (partial_match / In Review).
5. Optional: set `DIDIT_WEBHOOK_SECRET` and `DIDIT_CALLBACK_URL` to receive signed
   `status.updated` webhooks at `POST /v1/kyc/callback` (verified via `X-Signature-V2`).
6. **No key yet? Use the offline mock:** set `KYC_PROVIDER=mock`. The built-in
   `MockVerifier` returns a simulated result (always flagged `sandbox:true`) and
   never calls the network, so you can develop and test without Didit credentials.
   If a Didit feature is unavailable in the sandbox, this mock is the fallback.

## 4. Payments — Paystack (sandbox)
1. Create a Paystack account; use the **test** secret key (`sk_test_...`) in `PAYSTACK_SECRET_KEY`.
2. Keep `PAYSTACK_BASE_URL=https://api.paystack.co`.
3. Pay-ins use `transaction/initialize` + a real signed `charge.success` webhook.
   Payouts use `transferrecipient` + `transfer`, confirmed by transfer webhooks.

## 5. Email — Resend (optional)
1. Verify a sending domain in Resend.
2. Put the key in `RESEND_API_KEY` and the sender in `RESEND_FROM_EMAIL`.
   Without a key, password-reset email is a no-op (logged).

## 6. Run
```bash
cp .env.example .env     # fill in the values above
set -a; source .env; set +a
go run ./cmd/api
curl localhost:8080/health
```

## Which values are secret
Private (never commit): `DATABASE_URL`, `JWT_SECRET`, `KYC_HASH_KEY`, `DIDIT_API_KEY`,
`DIDIT_WEBHOOK_SECRET`, `PAYSTACK_SECRET_KEY`, `RESEND_API_KEY`.
Public: `PORT`, `PAYSPLIT_ENV`, `PUBLIC_BASE_URL`, `*_CALLBACK_URL`, `DIDIT_BASE_URL`,
`DIDIT_ENV`, `PAYSTACK_BASE_URL`, `RESEND_FROM_EMAIL`.

> Do not initiate paid production verification or top up any wallet during
> development. The sandbox is free and simulated.