# ADR-007: Gate splitting on an expected salary stored on the user

- Status: Accepted
- Date: 2026-12-06

## Context
PaySplit should not split any money that happens to arrive, such as a refund or a small
transfer from a friend. Something must tell a salary apart from other deposits.

## Options considered
1. **Split every deposit.** Simplest, but a small unrelated deposit would trigger
   transfers to beneficiaries.
2. **Store the expected amount on each rule.** The value is one per user, so copies
   could disagree and an empty rule list would have no value to read.
3. **Store it once on the user and pass it to the engine (chosen).**
4. **Hardcode a number.** Rejected: it was only Tola's example salary.

## Decision
`expected_salary_kobo` is stored per user (added by a later migration) and passed to
`engine.Split` as its own parameter. An income below it returns `ErrBelowExpected`. A
value of 0 skips the check. A deposit that fails the check is still recorded: the
service credits it to the collection wallet, skips the split and notifies the user.

## Consequences
- Good: one source of truth per user; the engine stays free of per-user knowledge.
- Bad: users with irregular pay must be able to change the value; a genuine but late
  or partial salary will not split automatically.
- Rule: a rejected split must never cause received money to go unrecorded.
