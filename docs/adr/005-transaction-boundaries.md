# ADR-005: Keep provider calls outside database transactions

- Status: Accepted
- Date: 2026-12-06

## Context
A database transaction can roll back; a call to Paystack cannot. Splitting a salary
touches both: ledger rows must be consistent, and money must be sent exactly once.

## Options considered
1. **One transaction around everything, including the provider call.** Looks atomic,
   but if the commit fails after the provider accepted the transfer, money has moved
   and our records disagree. Also holds locks during a slow network call.
2. **Outbox pattern with a separate dispatcher.** Robust and a well-known pattern, but
   more moving parts than a three-day scope justifies.
3. **Two-phase flow using the transfers table as the outbox (chosen).** Commit pending
   rows, call the provider, finalise on the webhook.

## Decision
The service layer owns transactions through one `WithTx` helper: any returned error
rolls back, otherwise it commits. Order of operations for a payout:
1. Transaction 1: write ledger entries and `transfers` rows as `pending`, including
   the idempotency key, then commit.
2. Outside any transaction: call Paystack using that key as the reference.
3. Transaction 2 (webhook): mark success, or mark failed and post reversal entries.
Rows that must be protected are locked with `SELECT ... FOR UPDATE`.

## Consequences
- Good: a crash never leaves money moved without a record; retries are safe because
  the key is stable (ADR-003).
- Bad: a crash between steps 1 and 2 leaves pending transfers that a recovery pass
  must find and send again; there are more states to handle and test.
- Required tests: a forced mid-cycle failure leaves nothing partial; two concurrent
  runs of one cycle result in exactly one success.
