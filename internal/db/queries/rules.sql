-- name: CreateSplitRule :one
INSERT INTO split_rules (
    id, user_id, label, rule_type, amount_kobo, basis_points, priority,
    destination_wallet_id, beneficiary_id, active
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: GetSplitRulesByUser :many
SELECT * FROM split_rules
WHERE user_id = $1 AND active = TRUE AND deleted_at IS NULL
ORDER BY priority, id;

-- name: GetSplitRuleByID :one
SELECT * FROM split_rules WHERE id = $1 AND deleted_at IS NULL;

-- name: SetSplitRuleActive :exec
UPDATE split_rules SET active = $2, updated_at = now() WHERE id = $1;

-- name: SoftDeleteSplitRule :exec
UPDATE split_rules SET deleted_at = now() WHERE id = $1;