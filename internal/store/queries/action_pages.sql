-- name: InsertActionPage :exec
INSERT INTO action_pages (
    id, repo_name, idempotency_key, kind, gate_level, target_id, target_sha256, target_revision, task_id, created_by,
    created_by_kind, created_by_agent, created_by_session,
    recipient_actor_id, audience, requirement_ref, version_ref, capability, parent_message_id,
    title, subtitle, body_markdown,
    mode, options_json, sources_json, allow_comment, content_sha256, status, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
    $11, $12, $13,
    $14, $15, $16, $17, $18, $19,
    $20, $21, $22,
    $23, $24, $25, $26, $27, $28, $29
);

-- name: GetActionPageByID :one
SELECT *
FROM action_pages
WHERE id = $1;

-- name: GetActionPageByIDForUpdate :one
SELECT *
FROM action_pages
WHERE id = $1
FOR UPDATE;

-- name: GetActionPageByIdempotency :one
SELECT *
FROM action_pages
WHERE created_by = $1 AND idempotency_key = $2;

-- name: FindOpenActionPageByTarget :one
SELECT *
FROM action_pages
WHERE status = 'open'
  AND kind = $1
  AND target_id = $2
LIMIT 1;

-- name: FindOpenActionPageByDedup :one
SELECT *
FROM action_pages
WHERE status = 'open'
  AND kind <> 'signoff'
  AND created_by = $1
  AND task_id = $2
  AND recipient_actor_id = $3
  AND version_ref = $4
  AND requirement_ref = $5
  AND mode = $6
LIMIT 1;

-- name: AnswerActionPage :execrows
UPDATE action_pages
SET status = $3,
    response_json = $4,
    annotations_json = $5,
    responded_at = $6
WHERE id = $1 AND status = 'open' AND content_sha256 = $2;

-- name: CloseActionPage :one
UPDATE action_pages
SET status = $2,
    closed_by = $3,
    close_reason = $4,
    closed_at = $5
WHERE id = $1 AND status = 'open'
RETURNING *;
