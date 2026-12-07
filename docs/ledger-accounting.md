# Ledger Accounting Decisions

## Transaction ownership
- `ledger.PostTx(ctx, q, tx, entries)` posts inside a caller-owned transaction (q is tx-bound).
- `ledger.Post(ctx, pool, tx, entries)` begins and commits its own transaction for standalone, single-operation postings.
- Financial operations that span ledger + job/transfer state (HandlePayIn, HandleTransfer) use `PostTx` with the same `WithTx` transaction so a later failure rolls back the ledger posting too. Ledger never commits independently mid-operation.

## Wallet/account types
- collection: user salary collection account; must maintain non-negative balance.
- savings: user savings account; must maintain non-negative balance.
- clearing: in-flight funds to beneficiaries; must maintain non-negative balance.
- external: system settlement/liability account (money owed to/from external providers); exempt from non-negative constraint.

Overdraft protection applies only to collection, savings, clearing. External is exempt because it represents liabilities/settlement.

## Pay-in tracking (pay_ins table)
- A pending `pay_ins` record is created **before** calling Paystack's `transaction/initialize`, at payment initiation time.
- The record stores the expected `amount_kobo`, `currency`, `reference`, `user_id`, and `provider`, with `status = 'pending'`.
- On webhook `charge.success`, `HandlePayIn` looks up the `pay_ins` record by reference and verifies the outcome with Paystack's `transaction/verify` endpoint **before** crediting any wallet.
- The webhook-supplied amount/currency/reference are validated against the `pay_ins` record, never trusted alone. Mismatches reject the pay-in and leave it pending.
- Once verified and posted, the `pay_ins` record is marked `completed` inside the same transaction as the ledger posting.
- On definitive Paystack initialization failure (4xx), the record is marked `failed`. On ambiguous failure (network, timeout, 5xx, 429), the record stays `pending` for recovery — verify the reference with Paystack before retrying.

## Webhook lifecycle (webhook_events table)
- Events are created with `status = 'received'`, `attempts = 0`.
- Lifecycle: `received` → `processing` → `completed` (success) or `failed` (retryable) or `exhausted` (terminal).
- Concurrency-safe claiming: `ClaimWebhookEvent` atomically transitions `received`/`failed` → `processing`, incrementing `attempts`, only while `attempts < MaxWebhookAttempts` (3). Only one delivery can claim an event.
- Duplicate deliveries of the same `(provider, event_id)` hit the unique constraint and are deduplicated: the first delivery wins, others get HTTP 200 without reprocessing.
- On business-processing failure: `MarkWebhookFailed` sets `status = 'failed'`, records `last_error`, returns HTTP 500 so Paystack retries. The event can be reclaimed while `attempts < MaxWebhookAttempts`.
- When `attempts >= MaxWebhookAttempts` after a failure: `MarkWebhookExhausted` sets `status = 'exhausted'` (terminal). The event is preserved with `attempts` and `last_error` for investigation. It is never reprocessed automatically.
- Terminal states (`completed`, `exhausted`) are never reprocessed; duplicate deliveries return HTTP 200.

## Exhausted events: investigation and replay
- An exhausted event has `status = 'exhausted'`, with `attempts` and `last_error` preserved for investigation.
- To replay after the underlying problem is fixed: an operator manually resets the event to `received` (e.g. `UPDATE webhook_events SET status = 'received', attempts = 0, last_error = NULL WHERE id = ...`), then resends the webhook or triggers recovery via `RunRecovery`.
- The local `pay_ins` record is never deleted; it remains as the source of truth for the pay-in amount and reference.

## Transfer status handling
- `HandleTransfer` verifies the transfer with Paystack's `transfer/verify` endpoint **before** recording success or failure. The webhook's `status` field is never trusted alone.
- Verified `success` → settlement: debit clearing, credit external.
- Verified `failed` or `reversed` → reversal: debit clearing, credit collection.
- Verified `pending` or unknown → transfer left unchanged; no ledger entry posted.

## PayStack reference idempotency limitation
- Each `InitializePayIn` call generates a unique reference (`payin:<userID>:<uuid>`). References are never reused locally.
- PayStack-side idempotency on reference reuse is **not guaranteed**. A network retry that resubmits the same reference may create a duplicate PayStack transaction.
- Idempotency is enforced locally: the `pay_ins.reference` UNIQUE constraint prevents duplicate local records, and webhook deduplication on `(provider, event_id)` prevents duplicate webhook processing.
- On ambiguous initialization failure (network/timeout/5xx/429), the pending `pay_ins` record is preserved. Recovery must call `VerifyPayIn` against the reference before retrying, to avoid double-charging.
