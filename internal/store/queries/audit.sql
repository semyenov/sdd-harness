-- name: InsertAuditEvent :batchexec
INSERT INTO audit_events (
    occurred_at, actor_id, agent_kind, session_id, phase, hook_event,
    tool_name, decision, audience, reason, file_path, file_sha256, command_sha256, duration_ms
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: ListAuditEvents :many
SELECT occurred_at, actor_id, agent_kind, session_id, phase, hook_event,
       COALESCE(tool_name, '')::text AS tool_name, decision, COALESCE(audience, 'team')::text AS audience,
       COALESCE(reason, '')::text AS reason,
       COALESCE(file_path, '')::text AS file_path, COALESCE(file_sha256, '')::text AS file_sha256,
       COALESCE(command_sha256, '')::text AS command_sha256, duration_ms
FROM audit_events
WHERE (sqlc.arg(session_id)::text = '' OR session_id = sqlc.arg(session_id)::text)
  AND (sqlc.arg(decision)::text = '' OR LOWER(decision) = LOWER(sqlc.arg(decision)::text))
  AND (
      NOT sqlc.arg(enforce_acl)::boolean
      OR sqlc.arg(viewer_is_admin)::boolean
      OR audience <> 'restricted'
      OR (sqlc.arg(viewer_actor_id)::text <> '' AND actor_id = sqlc.arg(viewer_actor_id)::text)
  )
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(limit_rows)::int4;

-- name: ListAuditEventsPage :many
SELECT id, occurred_at, actor_id, agent_kind, session_id, phase, hook_event,
       COALESCE(tool_name, '')::text AS tool_name, decision, COALESCE(audience, 'team')::text AS audience,
       COALESCE(reason, '')::text AS reason,
       COALESCE(file_path, '')::text AS file_path, COALESCE(file_sha256, '')::text AS file_sha256,
       COALESCE(command_sha256, '')::text AS command_sha256, duration_ms,
       COALESCE(producer_id, '')::text AS producer_id,
       COALESCE(event_id, '')::text AS event_id,
       COALESCE(payload_hash, '')::text AS payload_hash
FROM audit_events
WHERE (sqlc.arg(session_id)::text = '' OR session_id = sqlc.arg(session_id)::text)
  AND (sqlc.arg(decision)::text = '' OR LOWER(decision) = LOWER(sqlc.arg(decision)::text))
  AND (NOT sqlc.arg(has_from)::boolean OR occurred_at >= sqlc.arg(from_ts)::timestamptz)
  AND (NOT sqlc.arg(has_to)::boolean OR occurred_at <= sqlc.arg(to_ts)::timestamptz)
  AND (
      NOT sqlc.arg(has_cursor)::boolean
      OR (occurred_at, id) < (sqlc.arg(cursor_occurred_at)::timestamptz, sqlc.arg(cursor_id)::bigint)
  )
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(limit_rows)::int4;
