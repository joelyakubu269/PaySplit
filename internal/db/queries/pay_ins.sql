-- name: CreatePayIn :one
INSERT INTO pay_ins (
    id, user_id, reference, amount_kobo, currency, status, provider
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetPayInByReference :one
SELECT id, user_id, reference, amount_kobo, currency, status, provider, created_at, updated_at
FROM pay_ins
WHERE reference = $1;

-- name: MarkPayInCompleted :exec
UPDATE pay_ins
SET status = 'completed', updated_at = now()
WHERE reference = $1 AND status = 'pending';

-- name: MarkPayInFailed :exec
UPDATE pay_ins
SET status = 'failed', updated_at = now()
WHERE reference = $1 AND status = 'pending';
