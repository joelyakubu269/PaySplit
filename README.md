# PaySplit API

Backend for PaySplit: salary lands in a dedicated collection account and is split
automatically across savings and beneficiaries according to user-defined rules.

> Status: in progress. See `docs/open-items.md` for what remains.

## Live API
- Base URL: _TODO_
- OpenAPI spec: `openapi.yaml`
- Postman collection: _TODO_

## How it works
_TODO: three-sentence overview of the flow (sign up, KYC, collection account, rules,
pay-in, split, payouts, history)._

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
| 008 | KYC data minimisation |
| 009 | Virtual account with a sandbox fallback |
| 010 | Technology choices |

## Endpoints
_TODO: table grouped by area (auth, KYC, wallets, beneficiaries, rules, splits,
transactions, webhooks). The OpenAPI file is the source of truth._

## Setup
```bash
cp .env.example .env      # fill in sandbox keys; never commit .env
# TODO: create database, run migrations, generate sqlc code, start the server
```

## Testing
```bash
go test ./...
```

## Known limitations
_TODO: free-tier hosting sleeps after inactivity; sandbox-only behaviours; anything cut._

## License
MIT
