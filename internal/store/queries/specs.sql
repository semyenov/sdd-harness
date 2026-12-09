-- name: GetSpecIdentity :one
SELECT id, current_sha256, spec_kind
FROM specs
WHERE repo_name = $1 AND slug = $2;

-- name: InsertSpec :exec
INSERT INTO specs (id, repo_name, spec_kind, slug, title, source_material_id, current_sha256, status, revision)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'draft', 1);

-- name: UpdateSpec :exec
UPDATE specs
SET title = $3,
    source_material_id = COALESCE($4, source_material_id),
    spec_kind = $6,
    status = CASE WHEN status = 'approved' AND COALESCE(approved_sha256, '') <> $5 THEN 'draft' ELSE status END,
    current_sha256 = $5,
    revision = revision + 1,
    updated_at = NOW()
WHERE repo_name = $1 AND slug = $2 AND (current_sha256 <> $5 OR title <> $3 OR spec_kind <> $6);

-- name: GetSpecBySlug :one
SELECT sp.id, sp.repo_name, sp.spec_kind, sp.slug, sp.title, sp.source_material_id, sp.current_sha256, sp.status,
       sp.approved_sha256, sp.approved_by, sp.approved_at, sp.revision, sp.updated_at,
       b.body_text
FROM specs sp
LEFT JOIN materials m ON m.id = sp.source_material_id
LEFT JOIN material_versions v ON v.id = m.current_version_id
LEFT JOIN blobs b ON b.sha256 = v.blob_sha256
WHERE sp.repo_name = $1 AND sp.slug = $2;

-- name: ListSpecs :many
SELECT id, repo_name, spec_kind, slug, title, source_material_id, current_sha256, status,
       approved_sha256, approved_by, approved_at, revision, updated_at
FROM specs
ORDER BY updated_at DESC;

-- name: ListSpecsByRepo :many
SELECT id, repo_name, spec_kind, slug, title, source_material_id, current_sha256, status,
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
