# ADR-001: Represent money as int64 kobo and percentages as basis points

- Status: Accepted
- Date: 2026-12-06

## Context
The brief requires that amounts always reconcile, nothing is lost or created, and
rounding is handled sensibly. Percentage rules (for example 10% of a salary)
produce fractions, so we must decide how to represent amounts and where rounding
happens.

## Options considered
1. **float64 naira.** Easy to write. Cannot represent most decimal values exactly,
   so sums drift and equality checks fail. Rejected: incompatible with "must reconcile".
2. **Exact decimal (Postgres NUMERIC plus a Go decimal library).** Exact, and handles
   fractional amounts. Costs an extra dependency, slower arithmetic, and conversion
   code at every boundary.
3. **int64 kobo, percentages as basis points (chosen).** Exact integer arithmetic,
   native in Go and `BIGINT`, trivial to compare and sum.

## Decision
Every amount is an `int64` count of kobo (1 naira = 100 kobo) in Go, Postgres
(`BIGINT`) and the API (field names end in `_kobo`). Percentages are basis points
(10000 = 100%). A percent amount is `income * basisPoints / 10000`: multiply first,
then integer-divide, which rounds down. Kobo lost to rounding stay in the
remainder, so allocations plus remainder always equal the income exactly.

## Consequences
- Good: no drift, no float comparison bugs, simple invariants that can be tested.
- Bad: naira formatting must happen at the display edge; a fractional kobo cannot
  exist; percentages are limited to 0.01% granularity.
- Risk: `income * basisPoints` can overflow int64 for absurdly large incomes, so the
  engine checks before multiplying.
