-- name: CreatePayCycleJob :one
INSERT INTO pay_cycle_jobs (id, user_id, cycle_period, income_kobo, trigger, source_ref)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetPayCycleJobByID :one
SELECT * FROM pay_cycle_jobs WHERE id = $1;

-- name: GetPayCycleJobByUserPeriod :one
SELECT * FROM pay_cycle_jobs WHERE user_id = $1 AND cycle_period = $2;

-- name: ListPendingJobs :many
SELECT * FROM pay_cycle_jobs
WHERE status IN ('pending','running')
ORDER BY created_at
LIMIT $1;

-- name: StartPayCycleJob :one
UPDATE pay_cycle_jobs
SET status = 'running', attempts = attempts + 1, started_at = now()
WHERE id = $1
RETURNING *;

-- name: FinishPayCycleJob :one
UPDATE pay_cycle_jobs
SET status = $2, last_error = $3, completed_at = now()
WHERE id = $1
RETURNING *;