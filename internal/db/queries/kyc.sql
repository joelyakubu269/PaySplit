-- name: CreateKYCVerification :one
INSERT INTO kyc_verifications (
    id, user_id, id_type, id_hash, id_last4, provider, provider_ref, liveness_passed, status
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetKYCVerificationsByUser :many
SELECT * FROM kyc_verifications
WHERE user_id = $1
ORDER BY created_at DESC;

-- name: GetVerifiedKYCByHash :one
SELECT * FROM kyc_verifications
WHERE id_hash = $1 AND status = 'verified'
LIMIT 1;

-- name: GetKYCVerificationByProviderRef :one
SELECT * FROM kyc_verifications
WHERE provider_ref = $1
LIMIT 1;

-- name: UpdateKYCStatus :one
UPDATE kyc_verifications
SET status = $2, provider_ref = $3, liveness_passed = $4, updated_at = now()
WHERE id = $1
RETURNING *;