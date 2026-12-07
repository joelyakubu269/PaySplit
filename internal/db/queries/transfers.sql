-- name: CreateTransfer :one
INSERT INTO transfers (id, user_id, job_id, rule_id, beneficiary_id, amount_kobo, idempotency_key)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetTransferByID :one
SELECT * FROM transfers WHERE id = $1;

-- name: GetTransferByIdempotencyKey :one
SELECT * FROM transfers WHERE idempotency_key = $1;

-- name: GetTransfersByJob :many
SELECT * FROM transfers WHERE job_id = $1 ORDER BY created_at;

-- name: GetTransfersByUser :many
SELECT * FROM transfers WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2;

-- name: ListPendingTransfers :many
SELECT * FROM transfers WHERE status = 'pending' ORDER BY created_at LIMIT $1;

-- name: MarkTransferSuccess :one
UPDATE transfers
SET status = 'success', provider_code = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: MarkTransferFailed :one
UPDATE transfers
SET status = 'failed', failure_reason = $2, updated_at = now()
WHERE id = $1
RETURNING *;