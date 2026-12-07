-- name: CreateWallet :one
INSERT INTO wallets (id, user_id, name, kind)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetWalletByID :one
SELECT * FROM wallets WHERE id = $1 AND deleted_at IS NULL;

-- name: GetWalletsByUser :many
SELECT * FROM wallets
WHERE user_id = $1 AND deleted_at IS NULL
ORDER BY created_at;

-- name: GetWalletByUserAndKind :one
SELECT * FROM wallets
WHERE user_id = $1 AND kind = $2 AND deleted_at IS NULL
LIMIT 1;

-- name: GetExternalWallet :one
SELECT * FROM wallets WHERE kind = 'external' LIMIT 1;

-- name: SoftDeleteWallet :exec
UPDATE wallets SET deleted_at = now() WHERE id = $1;