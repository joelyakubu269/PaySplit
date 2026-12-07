-- 000004: pay-in tracking and webhook reliability.
--
-- Pay-ins are now tracked in a pending record created at payment initiation.
-- Webhook events gain processing state with a retry limit so failed business
-- logic can be retried up to maxWebhookAttempts times before exhaustion.

-- Pending pay-in records created when a payment link is initialized.
CREATE TABLE pay_ins (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reference     TEXT NOT NULL UNIQUE,
    amount_kobo   BIGINT NOT NULL CHECK (amount_kobo > 0),
    currency      TEXT NOT NULL DEFAULT 'NGN',
    status        TEXT NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending','completed','failed')),
    provider      TEXT NOT NULL DEFAULT 'paystack',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_pay_ins_user ON pay_ins(user_id, created_at DESC);
-- reference uniqueness is enforced by the UNIQUE constraint above;
-- no separate idx_pay_ins_reference index is needed.

-- Webhook event processing state for reliable retry.
ALTER TABLE webhook_events
    ADD COLUMN status TEXT NOT NULL DEFAULT 'received'
        CHECK (status IN ('received','processing','completed','failed','exhausted'));
ALTER TABLE webhook_events
    ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE webhook_events
    ADD COLUMN last_error TEXT;
CREATE INDEX idx_webhook_events_status ON webhook_events(status);
CREATE INDEX idx_webhook_events_provider_event ON webhook_events(provider, event_id);

-- Backfill historical events based on whether they were previously processed.
-- Events with processed_at set were acknowledged; others failed and stay retryable.
UPDATE webhook_events
SET status = 'completed', processed_at = COALESCE(processed_at, created_at)
WHERE processed_at IS NOT NULL;

UPDATE webhook_events
SET status = 'failed', last_error = 'pre-migration failure', processed_at = COALESCE(processed_at, created_at)
WHERE processed_at IS NULL;
