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
