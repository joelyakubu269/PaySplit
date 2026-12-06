# ADR-009: Use Paystack virtual accounts for pay-ins, with a documented fallback

- Status: Accepted (the fallback applies only if needed)
- Date: 2026-12-06

## Context
Each user needs a dedicated account that receives salary; a pay-in triggers the split,
and money is never debited from the user's own bank account. Dedicated virtual account
support in a payment sandbox can be limited or require approval.

## Options considered
1. **Paystack dedicated virtual accounts.** Closest to production behaviour. Risk: may
   not work in test mode.
2. **A purely simulated pay-in endpoint.** Always works, but the brief asks for real
   provider integrations, so this alone would score poorly.
3. **Option 1 first, with option 2 as a contingency (chosen).**

## Decision
Use Paystack virtual accounts, with pay-ins arriving as webhooks. Verify early whether
they work in test mode. If not, expose `POST /v1/sandbox/pay-in`, which produces the
same internal event and goes through the same webhook handler and ledger code. It is
disabled when `PAYSPLIT_ENV=production`. The README states which path the demo uses.

## Consequences
- Good: the split, ledger and idempotency code are identical on both paths.
- Bad: the fallback is less convincing to a reviewer and must never be reachable in
  production.
