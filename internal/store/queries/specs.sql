-- name: GetSpecIdentity :one
SELECT id, current_sha256
FROM specs
WHERE slug = $1;

-- name: InsertSpec :exec
INSERT INTO specs (id, slug, title, source_material_id, current_sha256, status, revision)
VALUES ($1, $2, $3, $4, $5, 'draft', 1);

-- name: UpdateSpec :exec
UPDATE specs
SET title = $2,
    source_material_id = COALESCE($3, source_material_id),
    status = CASE WHEN status = 'approved' AND COALESCE(approved_sha256, '') <> $4 THEN 'draft' ELSE status END,
    current_sha256 = $4,
    revision = revision + 1,
    updated_at = NOW()
WHERE slug = $1 AND (current_sha256 <> $4 OR title <> $2);

-- name: GetSpecBySlug :one
SELECT sp.id, sp.slug, sp.title, sp.source_material_id, sp.current_sha256, sp.status,
       sp.approved_sha256, sp.approved_by, sp.approved_at, sp.revision, sp.updated_at,
       b.body_text
FROM specs sp
LEFT JOIN materials m ON m.id = sp.source_material_id
LEFT JOIN material_versions v ON v.id = m.current_version_id
LEFT JOIN blobs b ON b.sha256 = v.blob_sha256
WHERE sp.slug = $1;

-- name: ListSpecs :many
SELECT id, slug, title, source_material_id, current_sha256, status,
       approved_sha256, approved_by, approved_at, revision, updated_at
FROM specs
ORDER BY updated_at DESC;

-- name: ApproveSpec :execrows
UPDATE specs
SET status = 'approved',
    approved_sha256 = current_sha256,
    approved_by = $4,
    approved_at = NOW(),
    revision = revision + 1,
    updated_at = NOW()
WHERE slug = $1 AND current_sha256 = $2 AND revision = $3;
