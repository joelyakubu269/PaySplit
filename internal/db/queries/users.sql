-- name: CreateUser :one
INSERT INTO users (id, email, password_hash, full_name)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: SetExpectedSalary :one
UPDATE users
SET expected_salary_kobo = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetUserKYC :one
UPDATE users
SET kyc_status = $2, kyc_tier = $3, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetPasswordHash :exec
UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1;