# ADR-009: Fund pay-ins through a Paystack test payment, not a dedicated virtual account

- Status: Accepted (the replacement pay-in path is to be confirmed end to end)
- Date: 2026-12-06

## Context
The brief asks for a dedicated collection account (a virtual account via a payment
sandbox) that receives salary, with a pay-in triggering the split and money never
debited from the user's own bank account.

Paystack's dedicated virtual account API was tried first. Creating the customer worked,
but creating the account was refused:

    POST /dedicated_account  {"customer": "<valid customer code>", "preferred_bank": "test-bank"}
    {"status":false,"message":"Dedicated NUBAN is not available for your business",
     "code":"feature_unavailable"}

The same response came back with a placeholder and with a real customer code, so it is
an account-level restriction and not a request error. Paystack's documentation describes
the feature as available to registered Nigerian businesses that have completed go-live;
this account is an unactivated developer account with no registered business. A request
to enable the feature in test mode has been sent to Paystack support.

## Options considered
1. **Wait for Paystack to enable the feature.** Closest to the brief, but the timing is
   outside our control and the answer may be no.
2. **Another provider with virtual accounts (for example Flutterwave).** Might work, but
   means a second integration, a second webhook format and rewriting the design for
   uncertain benefit.
3. **A purely fake pay-in endpoint.** Always works, but it would not use a real provider,
   which the brief asks for.
4. **A real Paystack test payment as the pay-in (chosen).** The pay-in is a Paystack
   transaction created with `transaction/initialize`, paid with a Paystack test card, and
   reported by a genuine signed `charge.success` webhook.

## Decision
- Each user has a collection wallet in the ledger. Salary is credited to it when a
  verified `charge.success` webhook arrives for a payment tagged with that user.
- Webhook handling, signature verification, deduplication, the split, the ledger and
  payouts are identical to what a virtual account would use (ADR-003, ADR-004, ADR-005).
  Only the way the money arrives differs.
- A sandbox-only endpoint (`POST /v1/sandbox/pay-in`) can produce the same internal event
  for tests and demos. It is disabled when `PAYSPLIT_ENV=production`.
- If Paystack enables dedicated accounts, the virtual account can replace the payment
  link without changing the ledger or the engine.

## Consequences
- Good: a real provider and a real signed webhook, with no change to the money logic.
- Bad: users do not get a bank account number to give their employer. That is a visible
  gap against the brief, so it is stated in the README.
- Risk: the payment-link path has not yet been run end to end. If it fails, the
  sandbox-only endpoint remains and the README says so.
