-- name: InsertAdmission :exec
INSERT INTO admissions (
    id, session_id, actor_id, repo_name, branch_name, commit_sha,
    spec_id, spec_sha256, checks_passed, checks_summary_json, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: ListAdmissions :many
SELECT id, session_id, actor_id, repo_name, branch_name, commit_sha, COALESCE(spec_id, '')::text AS spec_id,
       spec_sha256, checks_passed, checks_summary_json, created_at
FROM admissions
WHERE ($1 = '' OR spec_id = $1)
ORDER BY created_at DESC
LIMIT $2;
