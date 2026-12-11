-- name: GetSpecIdentity :one
SELECT id, project_id, repo_id, title, current_sha256, spec_kind
FROM specs
WHERE repo_name = $1 AND slug = $2;

-- name: InsertSpec :exec
INSERT INTO specs (id, project_id, repo_id, repo_name, spec_kind, slug, title, source_material_id, current_sha256, status, revision)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'draft', 1);

-- name: UpdateSpec :exec
UPDATE specs
SET project_id = $3,
    repo_id = $4,
    title = $5,
    source_material_id = COALESCE($6, source_material_id),
    spec_kind = $8,
    status = CASE WHEN status = 'approved' AND COALESCE(approved_sha256, '') <> $7 THEN 'draft' ELSE status END,
    current_sha256 = $7,
    revision = revision + 1,
    updated_at = NOW()
WHERE repo_name = $1 AND slug = $2 AND (current_sha256 <> $7 OR title <> $5 OR spec_kind <> $8 OR project_id <> $3 OR repo_id <> $4);

-- name: GetSpecBySlug :one
SELECT sp.id, sp.project_id, sp.repo_id, sp.repo_name, sp.spec_kind, sp.slug, sp.title, sp.source_material_id, sp.current_sha256, sp.status,
       sp.approved_sha256, sp.approved_by, sp.approved_at, sp.revision, sp.updated_at,
       m.current_version_id, b.body_text
FROM specs sp
LEFT JOIN materials m ON m.id = sp.source_material_id
LEFT JOIN material_versions v ON v.id = m.current_version_id
LEFT JOIN blobs b ON b.sha256 = v.blob_sha256
WHERE sp.repo_name = $1 AND sp.slug = $2;

-- name: ListSpecs :many
SELECT id, project_id, repo_id, repo_name, trust_level, spec_kind, slug, title, source_material_id, current_sha256, status,
       approved_sha256, approved_by, approved_at, revision, updated_at
FROM specs
ORDER BY updated_at DESC;

-- name: ListSpecsByRepo :many
SELECT id, project_id, repo_id, repo_name, trust_level, spec_kind, slug, title, source_material_id, current_sha256, status,
       approved_sha256, approved_by, approved_at, revision, updated_at
FROM specs
WHERE repo_name = $1
ORDER BY updated_at DESC;

-- name: ApproveSpec :execrows
UPDATE specs
SET status = 'approved',
    approved_sha256 = current_sha256,
    approved_by = $5,
    approved_at = NOW(),
    revision = revision + 1,
    updated_at = NOW()
WHERE repo_name = $1 AND slug = $2 AND current_sha256 = $3 AND revision = $4;

-- name: InsertSpecRevision :exec
INSERT INTO spec_revisions (
    id, spec_id, revision, status, content_sha256,
    material_version_id, body_markdown, approved_at, approved_by, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())
ON CONFLICT (spec_id, revision) DO NOTHING;

-- name: GetSpecRevision :one
SELECT id, spec_id, revision, status, content_sha256, material_version_id, body_markdown, approved_at, approved_by, created_at
FROM spec_revisions
WHERE spec_id = $1 AND revision = $2;

-- name: ListSpecRevisions :many
SELECT id, spec_id, revision, status, content_sha256, material_version_id, body_markdown, approved_at, approved_by, created_at
FROM spec_revisions
WHERE spec_id = $1
ORDER BY revision DESC;
