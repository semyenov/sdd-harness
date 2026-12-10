-- name: UpsertTaskSubscription :one
INSERT INTO task_subscriptions (
    task_id,
    subscriber_address,
    subscriber_kind,
    actor_id,
    session_id,
    worktree_key,
    source
) VALUES (
    sqlc.arg(task_id)::uuid,
    sqlc.arg(subscriber_address),
    sqlc.arg(subscriber_kind),
    sqlc.arg(actor_id),
    sqlc.arg(session_id),
    sqlc.arg(worktree_key),
    sqlc.arg(source)
)
ON CONFLICT (task_id, subscriber_address) DO UPDATE SET
    session_id   = CASE WHEN EXCLUDED.session_id <> '' THEN EXCLUDED.session_id ELSE task_subscriptions.session_id END,
    worktree_key = CASE WHEN EXCLUDED.worktree_key <> '' THEN EXCLUDED.worktree_key ELSE task_subscriptions.worktree_key END,
    source       = CASE WHEN EXCLUDED.source = 'manual' THEN 'manual' ELSE task_subscriptions.source END
RETURNING task_id, subscriber_address, subscriber_kind, actor_id, session_id, worktree_key, source, created_at;

-- name: DeleteTaskSubscription :exec
DELETE FROM task_subscriptions
WHERE task_id = sqlc.arg(task_id)::uuid
  AND subscriber_address = sqlc.arg(subscriber_address);

-- name: ListTaskSubscriptions :many
SELECT task_id, subscriber_address, subscriber_kind, actor_id, session_id, worktree_key, source, created_at
FROM task_subscriptions
WHERE task_id = sqlc.arg(task_id)::uuid
ORDER BY created_at ASC, subscriber_address ASC;

-- name: ListSubscribedTaskIDs :many
SELECT task_id
FROM task_subscriptions
WHERE subscriber_address = sqlc.arg(subscriber_address)
ORDER BY created_at DESC;

-- name: LinkProposalTaskProposal :execrows
UPDATE proposals
SET task_uuid = sqlc.arg(task_id)::uuid
WHERE proposals.id = sqlc.arg(proposal_id)
  AND (proposals.task_uuid IS NULL OR proposals.task_uuid = sqlc.arg(task_id)::uuid)
  AND NOT EXISTS (
      SELECT 1 FROM proposals p2
      WHERE p2.task_uuid = sqlc.arg(task_id)::uuid
        AND p2.id <> sqlc.arg(proposal_id)
  );
