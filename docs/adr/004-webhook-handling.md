# ADR-004: Treat provider webhooks as untrusted, repeatable and authoritative

- Status: Accepted
- Date: 2026-12-06

## Context
Paystack reports pay-ins and transfer outcomes by calling our API. Those requests can
be forged, delivered more than once, arrive late or out of order, or never arrive.

## Options considered
1. **Mark a transfer successful when the API call returns.** Simple, but a provider
   can accept a request and later fail it. Our ledger would be wrong.
2. **Poll the provider for status.** Needs no public endpoint, but is slow, wasteful
   and still needs a schedule.
3. **Webhooks, verified, deduplicated, and used to confirm outcomes (chosen).**
   Accurate and timely; needs a public URL and careful handling.

## Decision
- Webhook routes have no JWT. They verify the `x-paystack-signature` HMAC over the
  raw request body before parsing anything.
- Each event is inserted into `webhook_events` keyed by `(provider, event_id)`. A
  duplicate hits the unique constraint and is acknowledged with 200 without being
  processed again.
- A transfer stays `pending` until the callback confirms it. Failed or reversed
  transfers post reversal entries to the ledger.
- The handler returns 200 quickly and does its work in one database transaction.

## Consequences
- Good: our records never run ahead of the provider's confirmation; forged and
  duplicate calls are harmless.
- Bad: users see `pending` for a while; raw body bytes must be preserved for the
  signature check; handlers must tolerate events in any order.
- Risk: if a webhook never arrives, a transfer stays pending forever. Mitigation:
  a reconciliation job that checks old pending transfers with the provider.
