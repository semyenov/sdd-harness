-- name: InsertProposal :exec
INSERT INTO proposals (task_uuid, id, repo_name, spec_id, author_actor_id, author_kind, author_agent, kind, title, blob_sha256, status)
VALUES (NULLIF(sqlc.arg(task_uuid)::text, '')::uuid, sqlc.arg(id), sqlc.arg(repo_name), sqlc.arg(spec_id), sqlc.arg(author_actor_id), sqlc.arg(author_kind), sqlc.arg(author_agent), sqlc.arg(kind), sqlc.arg(title), sqlc.arg(blob_sha256), 'pending');

-- name: GetProposal :one
SELECT pr.rejection_reason, COALESCE(pr.task_uuid::text, '')::text AS task_uuid, pr.id, pr.repo_name, pr.spec_id, pr.author_actor_id, pr.author_kind, pr.author_agent, pr.kind, pr.title, pr.blob_sha256,
       b.body_text, pr.status, pr.reviewed_by, pr.reviewed_at, pr.published_material_id, pr.created_at
FROM proposals pr
JOIN blobs b ON b.sha256 = pr.blob_sha256
WHERE pr.id = $1;

-- name: ListProposals :many
SELECT pr.rejection_reason, COALESCE(pr.task_uuid::text, '')::text AS task_uuid, pr.id, pr.repo_name, pr.spec_id, pr.author_actor_id, pr.author_kind, pr.author_agent, pr.kind, pr.title, pr.blob_sha256,
       b.body_text, pr.status, pr.reviewed_by, pr.reviewed_at, pr.published_material_id, pr.created_at
FROM proposals pr
JOIN blobs b ON b.sha256 = pr.blob_sha256
WHERE (sqlc.arg(status)::text = '' OR pr.status = sqlc.arg(status)::text)
  AND (sqlc.arg(repo_name)::text = '' OR pr.repo_name = sqlc.arg(repo_name)::text)
ORDER BY pr.created_at DESC;

-- name: ApproveProposal :execrows
UPDATE proposals
SET status = 'approved',
    reviewed_by = $3,
    reviewed_at = NOW(),
    published_material_id = $4
WHERE id = $1 AND blob_sha256 = $2 AND status IN ('pending', 'publishing');

-- name: RejectProposal :execrows
UPDATE proposals
SET status = 'rejected',
    rejection_reason = $4,
    reviewed_by = $3,
    reviewed_at = NOW()
WHERE id = $1 AND blob_sha256 = $2 AND status = 'pending';

-- name: BeginPublication :execrows
UPDATE proposals
SET status = 'publishing', reviewed_by = COALESCE(reviewed_by, $3)
WHERE id = $1 AND blob_sha256 = $2 AND status IN ('pending', 'publishing');
