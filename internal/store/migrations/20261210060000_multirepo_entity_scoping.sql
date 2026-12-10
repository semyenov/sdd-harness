-- +goose Up
-- Backfill proposals.repo_name from specs.repo_name (priority 1).
UPDATE proposals pr
SET repo_name = s.repo_name
FROM specs s
WHERE pr.repo_name = ''
  AND pr.spec_id IS NOT NULL
  AND pr.spec_id = s.id
  AND s.repo_name <> '';

-- Backfill proposals.repo_name from task_repositories (priority 2: primary first, else lexicographically first repo_id).
UPDATE proposals pr
SET repo_name = tr.repo_id
FROM (
    SELECT DISTINCT ON (task_id) task_id, repo_id
    FROM task_repositories
    ORDER BY task_id, (role = 'primary') DESC, repo_id ASC
) tr
WHERE pr.repo_name = ''
  AND pr.task_uuid IS NOT NULL
  AND pr.task_uuid = tr.task_id
  AND tr.repo_id <> '';

-- Backfill action_pages.repo_name from task_repositories (primary first, else lexicographically first repo_id).
UPDATE action_pages ap
SET repo_name = tr.repo_id
FROM (
    SELECT DISTINCT ON (task_id) task_id, repo_id
    FROM task_repositories
    ORDER BY task_id, (role = 'primary') DESC, repo_id ASC
) tr
WHERE ap.repo_name = ''
  AND ap.task_id IS NOT NULL
  AND ap.task_id = tr.task_id
  AND tr.repo_id <> '';

CREATE INDEX IF NOT EXISTS idx_proposals_repo_status_created
    ON proposals (repo_name, status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_action_pages_repo_status_created
    ON action_pages (repo_name, status, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_action_pages_repo_status_created;
DROP INDEX IF EXISTS idx_proposals_repo_status_created;
