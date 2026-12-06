# ADR-002: Record money as an append-only ledger with derived balances

- Status: Proposed (two schema questions below must be settled before building)
- Date: 2026-12-06

## Context
The brief requires an auditable record of every movement and of each account's
balance, and that transfers can fail or be reversed after the fact.

## Options considered
1. **Mutable balance column per wallet.** Simple and fast to read. History is lost
   unless logged separately, concurrent updates can race, and the balance can drift
   from the true history with no way to detect it.
2. **Append-only entries with balances derived from them (chosen).** Every movement
   is a permanent row; a balance is credits minus debits. Auditable and
   self-reconciling. Reads need aggregation.
3. **Append-only entries plus a cached balance column updated in the same
   transaction.** Fast reads, still auditable, but two sources of truth to keep in
   sync. Reasonable later if performance demands it.

## Decision
Movements are stored in `ledger_transactions` (a group) and `ledger_entries` (one
debit or credit per wallet). Rows are only inserted. Database triggers reject UPDATE
and DELETE, so immutability does not depend on application code. Corrections are new
`reversal` transactions. Money in flight to a beneficiary sits in a per-user
`clearing` wallet. `ledger_transactions.reference` is unique so the same movement
cannot be posted twice.

## Consequences
- Good: complete history, balances can be recomputed and checked at any time.
- Bad: balance queries aggregate; mistakes cannot be edited, only reversed; the
  triggers also block legitimate manual data fixes.

## Open questions
1. A pay-in has only a credit side because money enters from outside. Recommended:
   add a system-owned `external` wallet and debit it, so every transaction balances.
   This needs `wallets.user_id` to allow null for system wallets.
2. When a transfer succeeds, the amount must leave `clearing`. Recommended: add a
   `settlement` transaction type that debits clearing and credits `external`.
