-- name: CreateVirtualAccount :one
INSERT INTO virtual_accounts (id, user_id, wallet_id, account_number, bank_name, provider, provider_ref)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetVirtualAccountByUser :one
SELECT * FROM virtual_accounts WHERE user_id = $1 LIMIT 1;

-- name: GetVirtualAccountByAccountNumber :one
SELECT * FROM virtual_accounts WHERE account_number = $1;