-- name: CreateWebhookEvent :one
INSERT INTO webhook_events (id, provider, event_id, event_type, payload)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetWebhookEvent :one
SELECT * FROM webhook_events WHERE provider = $1 AND event_id = $2;

-- name: MarkWebhookProcessed :exec
UPDATE webhook_events SET processed_at = now()
WHERE provider = $1 AND event_id = $2;