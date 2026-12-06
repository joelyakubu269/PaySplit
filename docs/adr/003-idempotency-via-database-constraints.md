# ADR-003: Enforce idempotency with database constraints and deterministic keys

- Status: Accepted
- Date: 2026-12-06

## Context
Transfers must be safe to retry and must never pay a beneficiary twice, and a pay
cycle must never run twice for the same period. Duplicates can come from client
retries, repeated webhooks, a job picked up twice, or two server instances.

## Options considered
1. **Check-then-insert in application code.** Two concurrent requests can both see
   "not done yet" and both proceed. Rejected: there is a race window.
2. **Distributed lock (for example Redis).** Works, but adds infrastructure to host
   and a lock that can expire mid-operation.
3. **Unique constraints in Postgres plus deterministic keys (chosen).** The database
   serialises the race for us: the second insert fails.

## Decision
- `pay_cycle_jobs UNIQUE (user_id, cycle_period)`: one cycle per user per period.
- `transfers UNIQUE (job_id, rule_id)`: one transfer per rule per cycle.
- `transfers.idempotency_key UNIQUE`, built deterministically from the job and rule
  IDs and also sent to Paystack as the transfer reference.
- `ledger_transactions.reference UNIQUE` and `webhook_events UNIQUE (provider, event_id)`.
- A unique-violation error is treated as "already done" and skipped.

## Consequences
- Good: correctness holds even if several workers or instances run at once.
- Bad: keys must be deterministic (a random key per attempt would defeat the
  purpose); code must tell a duplicate-key error apart from other database errors.
- Note: relies on Paystack also honouring the reference as an idempotency key.
