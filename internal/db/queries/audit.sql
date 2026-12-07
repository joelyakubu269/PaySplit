-- name: CreateAuditLog :exec
INSERT INTO audit_log (user_id, action, entity_type, entity_id, ip_address, request_id, metadata)
VALUES ($1, $2, $3, $4, $5, $6, $7);