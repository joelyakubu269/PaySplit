-- name: CreateBeneficiary :one
INSERT INTO beneficiaries (id, user_id, name, bank_code, account_number, account_name)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetBeneficiariesByUser :many
SELECT * FROM beneficiaries
WHERE user_id = $1 AND deleted_at IS NULL
ORDER BY created_at;

-- name: GetBeneficiaryByID :one
SELECT * FROM beneficiaries WHERE id = $1 AND deleted_at IS NULL;

-- name: SetBeneficiaryRecipientCode :exec
UPDATE beneficiaries SET recipient_code = $2 WHERE id = $1;

-- name: SoftDeleteBeneficiary :exec
UPDATE beneficiaries SET deleted_at = now() WHERE id = $1;