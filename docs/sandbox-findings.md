# Sandbox findings

Things learned while testing the provider sandboxes, and how the design responds.

## Paystack: dedicated virtual accounts unavailable (2026-12-06)
- Customer creation works in test mode.
- `POST /dedicated_account` with `preferred_bank: "test-bank"` is refused with
  `feature_unavailable` ("Dedicated NUBAN is not available for your business").
- Cause: account-level restriction on an unactivated developer account. Paystack's docs
  describe the feature as available to registered businesses that have gone live.
- Action: a request to enable it in test mode was sent to Paystack support.
- Design response: see ADR-009. Pay-ins use a Paystack test payment and a real signed
  `charge.success` webhook.

## Paystack: test transfers always succeed
Paystack's documentation says test transfers complete immediately and always succeed, so
a failed or reversed transfer cannot be produced naturally in the sandbox. The failure
and reversal paths are exercised with unit and integration tests, and in the demo with a
signed test webhook sent by us.

## Paystack: webhook signature
Events are signed with HMAC-SHA512 over the raw request body, sent in the
`x-paystack-signature` header.

## Paystack: webhook reliability
- Pay-ins create a pending `pay_ins` record before calling Paystack, so webhooks
  are validated against our own record, not webhook-supplied values.
- Webhook events follow `received → processing → completed/failed/exhausted` with
  atomic claiming and a max of `MaxWebhookAttempts` (3) retries before exhaustion.
- Test transfers always succeed in the sandbox; failed/reversed paths are covered
  by integration tests with signed test webhooks.

