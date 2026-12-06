# ADR-006: Define how split rules are calculated and ordered

- Status: Accepted
- Date: 2026-12-06

## Context
Users define fixed and percentage rules. The brief asks for sensible rounding and
amounts that always reconcile, so behaviour in awkward cases must be decided and
documented rather than left to chance.

## Options considered
**Base for percentages**
- A. Percent of the full income (chosen): predictable, each rule is independent of
  the others.
- B. Percent of what is left after earlier rules: order changes the amounts, which
  is harder to explain and test.

**When the rules ask for more than the income**
- A. Fail the whole split (chosen): never silently underpays one destination.
- B. Fund rules in priority order until money runs out: more useful to the user, but
  creates partly funded rules and many edge cases.

**Where rounding leftovers go**
- A. The remainder, left in the collection wallet (chosen): nothing is created or lost.
- B. Added to a chosen rule: hides the rounding and favours one destination.

## Decision
- Each rule produces exactly one allocation.
- Percent rules are calculated on the full income and must total at most 10000 basis
  points.
- Rules are applied by priority, lowest number first; ties are broken by ID so order
  is identical on every run. The caller's slice is never reordered.
- Integer division rounds down. Rounded-off kobo and any money no rule claims form the
  remainder.
- Over-allocation fails the whole split. Zero rules is valid: the whole income is
  the remainder.
- `Split` validates every rule itself and re-checks that allocations plus remainder
  equal the income, returning an error otherwise.

## Consequences
- Good: simple to explain and test; the invariant is enforced in code.
- Bad: a salary lower than the rules expect pays nobody until the user adjusts them.
  Partial funding by priority is a possible future improvement.
- Note: under these choices priority affects output and transfer order and tie-breaking,
  not the amounts.
