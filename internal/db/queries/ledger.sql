-- name: CreateLedgerTransaction :one
INSERT INTO ledger_transactions (id, user_id, type, reference, note)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetLedgerTransactionByReference :one
SELECT * FROM ledger_transactions WHERE reference = $1;

-- name: CreateLedgerEntry :one
INSERT INTO ledger_entries (transaction_id, wallet_id, direction, amount_kobo)
VALUES ($1, $2, $3, $4)
RETURNING id;

-- name: GetLedgerEntriesByTransaction :many
SELECT * FROM ledger_entries
WHERE transaction_id = $1
ORDER BY id;

-- name: GetLedgerEntriesByWallet :many
SELECT * FROM ledger_entries
WHERE wallet_id = $1
ORDER BY id DESC
LIMIT $2;

-- name: GetWalletBalance :one
SELECT COALESCE(SUM(CASE WHEN direction = 'credit' THEN amount_kobo ELSE -amount_kobo END), 0)::BIGINT
FROM ledger_entries
WHERE wallet_id = $1;

-- name: GetLedgerTransactionsByUser :many
SELECT * FROM ledger_transactions
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2;