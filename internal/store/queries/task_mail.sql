-- name: InsertTaskMessage :exec
INSERT INTO task_messages (
    id, task_id, parent_id, idempotency_key,
    author_actor_id, author_kind, author_agent, author_session,
    from_address, to_address, recipient_kind,
    recipient_actor_id, recipient_session_id, recipient_worktree_key, audience, kind,
    requirement_ref, version_ref, capability, action_page_id,
    hop_count, delegation_root_id,
    decision_id, body_markdown, content_sha256, created_at
) VALUES (
    $1, $2, $3, $4,
    $5, $6, $7, $8,
    $9, $10, $11,
    $12, $13, $14, $15, $16,
    $17, $18, $19, $20,
    $21, $22,
    $23, $24, $25, $26
);

-- name: GetTaskMessageByID :one
SELECT *
FROM task_messages
WHERE id = $1;

-- name: GetTaskMessageByIdempotency :one
SELECT *
FROM task_messages
WHERE author_actor_id = $1 AND idempotency_key = $2;

-- name: GetTaskMessageParentInfo :one
SELECT task_id, audience
FROM task_messages
WHERE id = $1;

-- name: SetTaskMessageActionPage :execrows
UPDATE task_messages
SET action_page_id = $2
WHERE id = $1;

-- name: ListTaskMessageTurnAncestors :many
WITH RECURSIVE anc AS (
    SELECT tm.id, tm.parent_id, tm.author_kind, tm.kind, 1 AS depth
    FROM task_messages tm
    WHERE tm.id = $1
    UNION ALL
    SELECT m.id, m.parent_id, m.author_kind, m.kind, anc.depth + 1
    FROM task_messages m
    JOIN anc ON m.id = anc.parent_id
    WHERE anc.depth < 64
)
SELECT anc.author_kind, anc.kind
FROM anc
ORDER BY anc.depth ASC;

-- name: ListTaskMessageConsultAncestors :many
WITH RECURSIVE anc AS (
    SELECT tm.id, tm.parent_id, tm.kind, tm.hop_count, tm.delegation_root_id,
           tm.author_actor_id, COALESCE(tm.recipient_actor_id, '') AS recipient_actor_id, tm.author_session, tm.recipient_session_id, 1 AS depth
    FROM task_messages tm
    WHERE tm.id = $1
    UNION ALL
    SELECT m.id, m.parent_id, m.kind, m.hop_count, m.delegation_root_id,
           m.author_actor_id, COALESCE(m.recipient_actor_id, '') AS recipient_actor_id, m.author_session, m.recipient_session_id, anc.depth + 1
    FROM task_messages m
    JOIN anc ON m.id = anc.parent_id
    WHERE anc.depth < 64
)
SELECT anc.id, anc.kind, anc.hop_count, anc.delegation_root_id, anc.author_actor_id, anc.recipient_actor_id, anc.author_session, anc.recipient_session_id
FROM anc;

-- name: HasConsultChainCycleBySession :one
SELECT EXISTS (
    SELECT 1 FROM task_messages
    WHERE kind = 'consult'
      AND (id = $1 OR delegation_root_id = $1)
      AND (
        author_session = $2 OR recipient_session_id = $2
        OR ($3::text <> '' AND $3::text <> $4::text AND (
            (author_session = '' AND author_actor_id = $3::text)
            OR (recipient_session_id = '' AND recipient_actor_id = $3::text)
        ))
      )
);

-- name: HasConsultChainCycleByActor :one
SELECT EXISTS (
    SELECT 1 FROM task_messages
    WHERE kind = 'consult'
      AND (id = $1 OR delegation_root_id = $1)
      AND (author_actor_id = $2 OR recipient_actor_id = $2)
);

-- name: CountRecentAgentConsultMessages :one
SELECT COUNT(*)
FROM task_messages
WHERE author_kind = 'agent'
  AND kind = 'consult'
  AND author_actor_id = $1
  AND recipient_actor_id IS NOT DISTINCT FROM $2
  AND created_at >= $3;

-- name: CountRecentAgentMailMessages :one
SELECT COUNT(*)
FROM task_messages
WHERE author_kind = 'agent'
  AND kind <> 'status_note'
  AND author_actor_id = $1
  AND recipient_actor_id IS NOT DISTINCT FROM $2
  AND created_at >= $3;

-- name: UpsertCapabilityMaintainer :one
INSERT INTO capability_maintainers (repo_name, capability, reviewer_actor_id, updated_at)
VALUES ('', $1, $2, $3)
ON CONFLICT (repo_name, capability) DO UPDATE
SET reviewer_actor_id = EXCLUDED.reviewer_actor_id,
    updated_at = EXCLUDED.updated_at
RETURNING capability, reviewer_actor_id, updated_at;

-- name: DeleteCapabilityMaintainer :execrows
DELETE FROM capability_maintainers
WHERE repo_name = '' AND capability = $1;

-- name: GetCapabilityMaintainer :one
SELECT capability, reviewer_actor_id, updated_at
FROM capability_maintainers
WHERE repo_name = '' AND capability = $1;

-- name: ListCapabilityMaintainers :many
SELECT capability, reviewer_actor_id, updated_at
FROM capability_maintainers
WHERE repo_name = ''
ORDER BY capability ASC;
