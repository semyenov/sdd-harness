-- name: InsertAuditEvent :batchexec
INSERT INTO audit_events (
    occurred_at, actor_id, agent_kind, session_id, phase, hook_event,
    tool_name, decision, reason, file_path, file_sha256, command_sha256, duration_ms
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: ListAuditEvents :many
SELECT occurred_at, actor_id, agent_kind, session_id, phase, hook_event,
       COALESCE(tool_name, '')::text AS tool_name, decision, COALESCE(reason, '')::text AS reason,
       COALESCE(file_path, '')::text AS file_path, COALESCE(file_sha256, '')::text AS file_sha256,
       COALESCE(command_sha256, '')::text AS command_sha256, duration_ms
FROM audit_events
WHERE ($1 = '' OR session_id = $1)
  AND ($2 = '' OR LOWER(decision) = LOWER($2))
ORDER BY occurred_at DESC, id DESC
LIMIT $3;
