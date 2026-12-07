# PaySplit API

Backend for PaySplit: salary lands in a dedicated collection account and is split
automatically across savings and beneficiaries according to user-defined rules.

> Status: in progress. See `docs/open-items.md` for what remains.

## Live API
- Base URL: _TODO (set `PUBLIC_BASE_URL` and deploy to Render)_
- OpenAPI spec: `openapi.yaml`
- Postman collection: _TODO_

## How it works
A user registers and completes KYC (BVN/NIN via Didit's Nigerian Database
Validation API). Each user gets a collection wallet; a Paystack test payment (or
the sandbox endpoint) pays the salary in. When the signed `charge.success` webhook arrives, PaySplit credits the
collection wallet and runs the split engine over the user's active rules. Fixed
and percentage allocations move to savings wallets or to a clearing wallet, and
pending transfers are sent to beneficiaries; the provider's transfer webhook
confirms each payout and the ledger is finalised. Balances, transactions and
notifications are available over the API.

### Architecture
_TODO: Mermaid architecture diagram._

### Core flow
_TODO: Mermaid sequence diagram (pay-in webhook to payout confirmation)._

### Data model
_TODO: Mermaid ERD._

## Key design decisions
Short summaries live in `docs/adr/`. Working conventions are in `docs/conventions.md`.

| ADR | Decision |
|---|---|
| 001 | Money is int64 kobo; percentages are basis points |
| 002 | Append-only ledger with derived balances |
| 003 | Idempotency via database constraints |
| 004 | Webhooks are verified, deduplicated and confirm outcomes |
| 005 | Provider calls stay outside database transactions |
| 006 | Split rule semantics |
| 007 | Expected salary lives on the user |
| 008 | KYC data minimisation (provider: Didit, NIN/BVN database validation) |
| 009 | Collection account via Paystack test payment (sandbox fallback) |
| 014 | Identifiers (UUIDs in Go, identity BIGINTs internally) |

## Endpoints
The OpenAPI file (`openapi.yaml`) is the source of truth. Groups:

- **Auth** (`/v1/auth/*`): register, login, refresh, logout, forgot/reset password, me.
- **KYC** (`/v1/kyc/*`): submit (BVN/NIN), history, provider callback.
- **Wallets** (`/v1/wallets*`): list with balances, add savings, set expected salary.
- **Beneficiaries** (`/v1/beneficiaries*`): list, add, delete.
- **Rules** (`/v1/rules*`): list, create, delete, enable/disable.
- **Payments** (`/v1/payments/pay-in`, `/v1/sandbox/pay-in`): start a test payment.
- **Transactions** (`/v1/transactions`): ledger history with double entries.
- **Notifications** (`/v1/notifications*`): list, mark read.
- **Webhooks** (`/v1/webhooks/paystack`, `/v1/kyc/callback`): provider callbacks, no JWT.

## Setup
```bash
cp .env.example .env      # fill in sandbox keys; never commit .env
# 1. create a Postgres database (Neon in production)
# 2. run migrations (golang-migrate):
#    migrate -path migrations -database "$DATABASE_URL" up
# 3. generate sqlc code (if the toolchain is installed):
#    sqlc generate
# 4. run the server:
set -a; source .env; set +a
go run ./cmd/api
```

## Testing
```bash
go test ./...
```

## Known limitations
- Free-tier hosting sleeps after inactivity; sandbox-only behaviours apply.
- Paystack dedicated virtual accounts are unavailable on an unactivated account
  (ADR-009), so pay-ins use a Paystack test payment and a real signed webhook.
  See `docs/sandbox-findings.md`.
- The payment-link path and the Didit integration have not been run end to end
  without live sandbox keys; the adapters target the documented v3 APIs. Sandbox
  responses are simulated (a fixed full match) and are clearly marked as such.

## Setup guide
See `docs/setup.md` for creating the Didit / Paystack / Resend accounts and
running the server locally.

## License
MIT