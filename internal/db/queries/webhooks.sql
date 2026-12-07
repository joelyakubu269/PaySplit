-- name: CreateWebhookEvent :one
INSERT INTO webhook_events (id, provider, event_id, event_type, payload, status, attempts)
VALUES ($1, $2, $3, $4, $5, 'received', 0)
RETURNING *;

-- name: GetWebhookEvent :one
SELECT id, provider, event_id, event_type, payload, status, attempts, last_error, processed_at, created_at
FROM webhook_events WHERE provider = $1 AND event_id = $2;

-- name: ClaimWebhookEvent :one
UPDATE webhook_events
SET status = 'processing', attempts = attempts + 1
WHERE id = $1 AND status IN ('received', 'failed') AND attempts < $2
RETURNING *;

-- name: MarkWebhookCompleted :exec
UPDATE webhook_events
SET status = 'completed', processed_at = now()
WHERE id = $1 AND status = 'processing';

-- name: MarkWebhookFailed :exec
UPDATE webhook_events
SET status = 'failed', last_error = $2, processed_at = now()
WHERE id = $1 AND status = 'processing';

-- name: MarkWebhookExhausted :exec
UPDATE webhook_events
SET status = 'exhausted', last_error = $2, processed_at = now()
WHERE id = $1 AND status = 'processing';
