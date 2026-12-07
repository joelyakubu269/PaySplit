# PaySplit API

Backend for PaySplit: salary lands in a dedicated collection account and is split
automatically across savings and beneficiaries according to user-defined rules.

> Status: **Deployed and functional** on Render. See `docs/open-items.md` for remaining work.

## Problem PaySplit Solves

PaySplit automates salary allocation for Nigerian earners. When salary arrives via Paystack,
it is automatically distributed across:
- Personal savings wallets (fixed amounts or percentages)
- Beneficiaries (family, dependents, bills) via bank transfer
- A collection wallet for funds that don't match any rule

No manual transfers needed. Rules are set once and apply to every incoming payment.

## Main Features

| Feature | Status | Description |
|---------|--------|-------------|
| **User authentication** | ✅ Implemented | Register, login, JWT access/refresh tokens, logout, password reset |
| **KYC verification** | ✅ Implemented | BVN/NIN via Didit sandbox; `mock` provider for offline development |
| **Wallet management** | ✅ Implemented | Collection, savings (multiple), clearing wallets with real-time balances |
| **Split rules** | ✅ Implemented | Fixed-amount and percentage (basis points) rules with priority ordering |
| **Automatic allocation** | ✅ Implemented | On `charge.success` webhook: credit collection → run split engine → allocate |
| **Beneficiary payouts** | ✅ Implemented | Paystack transfers queued, dispatched, settled/reversed via webhook |
| **Double-entry ledger** | ✅ Implemented | Append-only, balanced transactions, non-negative wallet constraints |
| **Webhook reliability** | ✅ Implemented | HMAC verification, deduplication, retry with exhaustion (max 3 attempts) |
| **Recovery scheduler** | ✅ Implemented | Periodic re-send of pending transfers (every 2 minutes) |
| **Expected salary gate** | ✅ Implemented | Rejects pay-ins below configured threshold; funds held in collection |
| **Transaction history** | ✅ Implemented | Ledger transactions with entries, wallet balances |
| **Notifications** | ✅ Implemented | In-app notifications with read status |

## Architecture Overview

```
┌─────────────┐     ┌──────────────┐     ┌─────────────┐
│   Client    │────▶│  PaySplit    │────▶│  Paystack   │
│  (Mobile/   │     │   API        │     │  (Payments) │
│   Web)      │     │  (Render)    │     │             │
└─────────────┘     └──────┬───────┘     └──────┬──────┘
                           │                    │
                    ┌──────▼───────┐     ┌──────▼──────┐
                    │   Neon       │     │   Didit     │
                    │  PostgreSQL  │     │   (KYC)     │
                    └──────────────┘     └─────────────┘
```

**Key architectural decisions** (see `docs/adr/`):
- **ADR-001**: Money as `int64` kobo; percentages as basis points (no floats)
- **ADR-002**: Append-only ledger with derived balances; deferred DB triggers enforce integrity
- **ADR-003**: Idempotency via database unique constraints (pay-in reference, ledger reference, transfer key)
- **ADR-004**: Webhooks verified, deduplicated, retried, exhausted
- **ADR-005**: Provider calls outside DB transactions; two-phase commit pattern
- **ADR-006**: Split rule semantics (fixed/percent, priority, exactly one destination)
- **ADR-007**: Expected salary gate on user; below-threshold pay-ins held in collection
- **ADR-008**: KYC data minimisation — HMAC of BVN/NIN, never stored in plaintext
- **ADR-009**: Paystack test payments via `transaction/initialize` (no dedicated virtual accounts on sandbox)
- **ADR-014**: UUIDs in Go, BIGINT identities internally

## Technologies & Tools

| Layer | Technology |
|-------|------------|
| Language | Go 1.26 |
| Database | PostgreSQL (Neon) |
| ORM/Query | sqlc (type-safe SQL) |
| Migrations | golang-migrate |
| Auth | JWT (HS256), bcrypt, refresh token rotation |
| Payments | Paystack (sandbox/test) |
| KYC | Didit (sandbox) / Mock provider |
| Email | Resend (optional) |
| Deployment | Render (Docker) |
| Testing | Go test, testify, httptest |

## Prerequisites

- Go 1.26+
- PostgreSQL database (Neon recommended)
- Paystack account (test keys for sandbox)
- Didit account (sandbox for KYC) — or use `KYC_PROVIDER=mock`
- Resend account (optional, for password reset emails)
- golang-migrate CLI (`brew install golang-migrate` or download binary)

## Local Setup Instructions

```bash
# 1. Clone repository
git clone https://github.com/joelyakubu269/paysplit
cd paysplit

# 2. Copy environment template and fill in values
cp .env.example .env
# Edit .env with your keys (see Environment Variables below)

# 3. Create PostgreSQL database and run migrations
#    (Neon connection string recommended)
migrate -path migrations -database "$DATABASE_URL" up

# 4. Generate sqlc code (optional, if modifying queries)
# sqlc generate

# 5. Run the server
set -a; source .env; set +a
go run ./cmd/api

# 6. Verify health endpoint
curl http://localhost:8080/health
# {"status":"ok"}
```

## Environment Variable Configuration

Create `.env` from `.env.example` and fill in **only the values you have**. The server starts with just `DATABASE_URL` and `JWT_SECRET`; provider keys are optional.

```bash
# --- Core (REQUIRED) ---
PORT=8080
PAYSPLIT_ENV=development
DATABASE_URL=postgres://user:pass@host/dbname?sslmode=require
JWT_SECRET=your-32-char-min-random-string-here
PUBLIC_BASE_URL=http://localhost:8080

# --- KYC (Didit) ---
KYC_PROVIDER=didit              # didit | mock | disabled
KYC_HASH_KEY=your-32-byte-hmac-key
DIDIT_API_KEY=your-didit-sandbox-key
DIDIT_BASE_URL=https://verification.didit.me
DIDIT_ENV=sandbox                # sandbox | live
DIDIT_WEBHOOK_SECRET=            # optional, for X-Signature-V2
DIDIT_CALLBACK_URL=              # optional, overrides generated URL

# --- Payments (Paystack) ---
PAYSTACK_SECRET_KEY=sk_test_xxx
PAYSTACK_BASE_URL=https://api.paystack.co
PAYSTACK_CALLBACK_URL=           # optional, overrides generated URL

# --- Email (Resend) ---
RESEND_API_KEY=re_xxx            # optional
RESEND_FROM_EMAIL=PaySplit <no-reply@paysplit.app>
```

**Required to start**: `DATABASE_URL`, `JWT_SECRET` (min 32 chars, not a default value).
**Optional**: All provider keys — missing keys disable that provider at call time (server still serves `/health`).

### Secret vs Public Variables

| Private (never commit) | Public (safe in repo) |
|------------------------|----------------------|
| `DATABASE_URL` | `PORT` |
| `JWT_SECRET` | `PAYSPLIT_ENV` |
| `KYC_HASH_KEY` | `PUBLIC_BASE_URL` |
| `DIDIT_API_KEY` | `*_CALLBACK_URL` |
| `DIDIT_WEBHOOK_SECRET` | `DIDIT_BASE_URL` |
| `PAYSTACK_SECRET_KEY` | `DIDIT_ENV` |
| `RESEND_API_KEY` | `PAYSTACK_BASE_URL` |
| | `RESEND_FROM_EMAIL` |

## Database Setup & Migrations

```bash
# Apply all migrations
migrate -path migrations -database "$DATABASE_URL" up

# Check current migration version
migrate -path migrations -database "$DATABASE_URL" version

# Rollback one migration (if needed)
migrate -path migrations -database "$DATABASE_URL" down 1

# Migration files (in order):
# 000001_init.up.sql              — Core schema (users, wallets, ledger, transfers, webhooks, KYC, etc.)
# 000002_reconcile_adrs.up.sql    — ADR-002/007/008: expected_salary, nullable user_id, external wallet, settlement type
# 000003_ledger_triggers.up.sql   — Deferred triggers: balanced transactions, non-negative wallet balances
# 000004_webhook_reliability.up.sql — pay_ins table, webhook_events status/attempts/last_error columns
```

## Running the Application

```bash
# Development
set -a; source .env; set +a
go run ./cmd/api

# Or with Docker
docker build -t paysplit .
docker run --env-file .env -p 8080:8080 paysplit

# Server listens on PORT (default 8080)
# Health check: GET /health
```

## Running Tests

```bash
# Unit tests (no database required)
go test ./internal/...

# Integration tests (requires Neon database)
export LEDGER_TEST_DATABASE_URL="postgresql://..."
go test ./internal/splits/ -run Integration -v
go test ./internal/ledger/ -run Integration -v

# All tests
go test ./...
```

## API Endpoint Overview

Base URL: `https://paysplit-fslv.onrender.com` (production) or `http://localhost:8080` (local)

Full specification: `openapi.yaml` or `docs/openapi.yaml`

**Demo video**: [3–5 minute end-to-end walkthrough](https://drive.google.com/file/d/1wlTYMDmqfl5sZo-pZKf7GAiDaQhJ35Ts/view?usp=sharing)

| Group | Endpoints |
|-------|-----------|
| **Health** | `GET /health` |
| **Auth** | `POST /v1/auth/register`, `POST /v1/auth/login`, `POST /v1/auth/refresh`, `POST /v1/auth/logout`, `POST /v1/auth/forgot-password`, `POST /v1/auth/reset-password`, `GET /v1/auth/me` |
| **KYC** | `POST /v1/kyc/submit`, `GET /v1/kyc`, `POST /v1/kyc/callback` (webhook) |
| **Wallets** | `GET /v1/wallets`, `POST /v1/wallets`, `PUT /v1/wallets/expected-salary` |
| **Beneficiaries** | `GET /v1/beneficiaries`, `POST /v1/beneficiaries`, `DELETE /v1/beneficiaries/{id}` |
| **Rules** | `GET /v1/rules`, `POST /v1/rules`, `DELETE /v1/rules/{id}`, `PATCH /v1/rules/{id}/active` |
| **Payments** | `POST /v1/payments/pay-in`, `POST /v1/sandbox/pay-in` (dev only) |
| **Transactions** | `GET /v1/transactions` |
| **Notifications** | `GET /v1/notifications`, `POST /v1/notifications/{id}/read` |
| **Webhooks** | `POST /v1/webhooks/paystack` (Paystack), `POST /v1/kyc/callback` (Didit) |

**Authentication**: Bearer token (JWT) in `Authorization` header for all `/v1/*` except `/v1/auth/*`, `/v1/webhooks/*`, `/v1/kyc/callback`.

## Deployment Information

- **Platform**: Render (Web Service)
- **Repository**: https://github.com/joelyakubu269/paysplit
- **Branch**: `main`
- **Build**: Docker (multi-stage: `golang:1.26` → `gcr.io/distroless/static-debian12:nonroot`)
- **Port**: 8080 (configured via `PORT` env var)
- **Health Check**: `GET /health` (Render pings this)
- **Database**: Neon PostgreSQL (connection string in `DATABASE_URL`)
- **Environment Variables**: Set in Render dashboard (see Environment Variable Configuration)
- **Public API URL**: https://paysplit-fslv.onrender.com

### Deploy Steps (Render)

1. Connect GitHub repo to Render
2. Select "Web Service" → Docker
3. Set environment variables in Render dashboard
4. Deploy — Render runs `docker build` and starts container
5. Verify `/health` returns 200

## Sandbox Payment & KYC Information

### Paystack (Payments)
- **Mode**: Sandbox/test only (`sk_test_...` keys)
- **Pay-in flow**: `POST /v1/payments/pay-in` → creates Paystack payment link (`transaction/initialize`) → user pays with test card → `charge.success` webhook triggers split
- **Payout flow**: Beneficiary added → Paystack `transferrecipient` created → `transfer` initiated on split → `transfer.success/failed/reversed` webhook finalizes
- **Limitation**: Dedicated virtual accounts unavailable on unactivated Paystack account (ADR-009); test payment link used instead
- **Sandbox endpoint**: `POST /v1/sandbox/pay-in` simulates a pay-in without Paystack (disabled in production)

### Didit (KYC)
- **Mode**: Sandbox (`DIDIT_ENV=sandbox`)
- **Sandbox behavior**: Returns fixed `full_match` (simulated, not real registry check), never bills
- **Supported**: NIN (`nga_national_id`), BVN (`nga_bank_verification_number`)
- **Offline mock**: Set `KYC_PROVIDER=mock` — returns `verified` immediately, flagged `sandbox:true`
- **Webhook**: Optional `status.updated` callback at `POST /v1/kyc/callback` (verified via `X-Signature-V2`)

## Important Limitations & Unfinished Features

| Limitation | Details | Reference |
|------------|---------|-----------|
| **No salary detection** | Every `charge.success` webhook triggers a split; no metadata/payer/amount filtering to distinguish salary from refunds/gifts | — |
| **Single pay-in per month** | Unique constraint on `(user_id, cycle_period)` — second pay-in in same calendar month is no-op (funds stay in collection) | `pay_cycle_jobs` unique index |
| **Paystack DVA unavailable** | Paystack dedicated virtual accounts require activated account; using test payment links instead | ADR-009, `docs/sandbox-findings.md` |
| **Didit sandbox simulated** | Sandbox returns fixed `full_match` — not genuine NIN/BVN validation | `docs/setup.md` |
| **Email optional** | Password reset logs instead of sending if `RESEND_API_KEY` not set | `internal/email/resend.go` |
| **No scheduled rules** | Rules apply to next pay-in; no date-based activation | — |
| **No allocation caps** | Cannot set "max 50% to savings" etc. | — |
| **Mermaid diagrams pending** | Architecture/flow/ERD diagrams marked TODO in this README | `docs/open-items.md` |
| **Integration tests not in CI** | Require live Neon DB (`LEDGER_TEST_DATABASE_URL`) | `docs/open-items.md` |

## License

MIT