-- name: UpsertRepository :one
INSERT INTO repositories (
    repo_id, project_id, repo_slug, display_name, default_branch, kind, stack,
    remote_urls, architecture_json, architecture_sha256, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW())
ON CONFLICT (repo_id) DO UPDATE
SET project_id = EXCLUDED.project_id,
    repo_slug = EXCLUDED.repo_slug,
    display_name = EXCLUDED.display_name,
    default_branch = EXCLUDED.default_branch,
    kind = EXCLUDED.kind,
    stack = EXCLUDED.stack,
    remote_urls = EXCLUDED.remote_urls,
    architecture_json = EXCLUDED.architecture_json,
    architecture_sha256 = EXCLUDED.architecture_sha256,
    updated_at = NOW()
RETURNING repo_id, project_id, repo_slug, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at;

-- name: GetRepository :one
SELECT repo_id, project_id, repo_slug, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at
FROM repositories
WHERE repo_id = $1;

-- name: GetRepositoryByProjectSlug :one
SELECT repo_id, project_id, repo_slug, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at
FROM repositories
WHERE project_id = $1 AND repo_slug = $2;

-- name: ListRepositoriesByProject :many
SELECT repo_id, project_id, repo_slug, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at
FROM repositories
WHERE project_id = $1
ORDER BY repo_slug ASC, repo_id ASC;

-- name: ResolveRepositoryByRemote :one
SELECT repo_id, project_id, repo_slug, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at
FROM repositories
WHERE remote_urls @> $1::jsonb
ORDER BY repo_id ASC
LIMIT 1;

-- name: ListRepositories :many
SELECT repo_id, project_id, repo_slug, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at
FROM repositories
ORDER BY repo_id ASC;

-- name: RepositoryExists :one
SELECT EXISTS(SELECT 1 FROM repositories WHERE repo_id = $1);

-- name: DeleteRepoDependenciesByConsumer :exec
DELETE FROM repo_dependencies
WHERE consumer_repo_id = $1;

-- name: InsertRepoDependency :exec
INSERT INTO repo_dependencies (
    consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at
) VALUES ($1, $2, $3, $4, $5, NOW());

-- name: ListRepoDependencies :many
SELECT consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at
FROM repo_dependencies
WHERE consumer_repo_id = $1
ORDER BY provider_repo_id ASC, contract_slug ASC;

-- name: ListAllRepoDependencies :many
SELECT consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at
FROM repo_dependencies
ORDER BY consumer_repo_id ASC, provider_repo_id ASC, contract_slug ASC;

-- name: ListRepoDependents :many
SELECT consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at
FROM repo_dependencies
WHERE provider_repo_id = $1
ORDER BY consumer_repo_id ASC, contract_slug ASC;

-- name: MarkContractDrift :many
UPDATE repo_dependencies
SET drifted = (pinned_sha256 <> '' AND $3::text <> '' AND pinned_sha256 <> $3::text),
    updated_at = NOW()
WHERE provider_repo_id = $1 AND contract_slug = $2
RETURNING consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at;

-- name: TaskExists :one
SELECT EXISTS(SELECT 1 FROM tasks WHERE id = $1);

-- name: BackfillTaskProjectKeyIfEmpty :exec
UPDATE tasks
SET project_key = $2
WHERE id = $1 AND project_key = '';

-- name: DeleteTaskRepositories :exec
DELETE FROM task_repositories
WHERE task_id = $1;

-- name: InsertTaskRepository :exec
INSERT INTO task_repositories (task_id, repo_id, role, created_at)
VALUES ($1, $2, $3, NOW());

-- name: ListTaskRepositories :many
SELECT task_id, repo_id, role, created_at
FROM task_repositories
WHERE task_id = $1
ORDER BY repo_id ASC;
