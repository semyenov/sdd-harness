-- name: InsertBlob :exec
INSERT INTO blobs (sha256, content_type, byte_size, body_text)
VALUES ($1, $2, $3, $4)
ON CONFLICT (sha256) DO NOTHING;

-- name: LockMaterialKey :exec
SELECT pg_advisory_xact_lock(hashtextextended($1, 0));

-- name: GetMaterialBySourceAndKey :one
SELECT m.id, COALESCE(v.blob_sha256, '')::text AS blob_sha256, m.revision
FROM materials m
LEFT JOIN material_versions v ON v.id = m.current_version_id
WHERE m.source_id = $1 AND m.external_key = $2;

-- name: GetMaterialByExternalKey :one
SELECT m.id, COALESCE(v.blob_sha256, '')::text AS blob_sha256, m.revision
FROM materials m
LEFT JOIN material_versions v ON v.id = m.current_version_id
WHERE m.source_id IS NULL AND m.external_key = $1;

-- name: InsertMaterial :exec
INSERT INTO materials (id, source_id, external_key, zone, exposure, viking_uri, revision)
VALUES ($1, $2, $3, $4, 'active', $5, 1);

-- name: InsertMaterialVersion :exec
INSERT INTO material_versions (id, material_id, blob_sha256, title, search_body, provenance_json, source_version, toc_json)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: UpdateMaterialCurrentVersion :one
UPDATE materials
SET current_version_id = $2,
    viking_uri = $3,
    zone = $4,
    exposure = 'active',
    revision = revision + 1,
    updated_at = NOW()
WHERE id = $1
RETURNING revision;

-- name: GetMaterial :one
SELECT m.id, m.source_id, m.external_key, m.zone, m.exposure, m.viking_uri,
       COALESCE(m.current_version_id, '')::text AS current_version_id, m.revision, m.updated_at,
       v.blob_sha256, v.title, b.body_text, v.provenance_json, v.source_version, v.toc_json
FROM materials m
JOIN material_versions v ON v.id = m.current_version_id
JOIN blobs b ON b.sha256 = v.blob_sha256
WHERE m.id = $1;

-- name: ListActiveMaterials :many
SELECT m.id, m.source_id, m.external_key, m.zone, m.exposure, m.viking_uri,
       COALESCE(m.current_version_id, '')::text AS current_version_id, m.revision, m.updated_at,
       v.blob_sha256, v.title, b.body_text, v.provenance_json, v.source_version, v.toc_json
FROM materials m
JOIN material_versions v ON v.id = m.current_version_id
JOIN blobs b ON b.sha256 = v.blob_sha256
WHERE m.exposure = 'active' AND m.zone = ANY($1::text[])
ORDER BY m.updated_at DESC;

-- name: RevokeMaterial :execrows
UPDATE materials
SET exposure = 'revoked', revision = revision + 1, updated_at = NOW()
WHERE id = $1;

-- name: SearchMaterials :many
SELECT m.id AS material_id, m.external_key, m.zone, m.viking_uri, v.title,
       LEFT(b.body_text, 400) AS snippet,
       v.blob_sha256, v.source_version,
       (
         CASE WHEN m.external_key ILIKE $2 OR v.title ILIKE $2 THEN 10.0 ELSE 0.0 END
         + COALESCE(ts_rank_cd(v.search_vec, plainto_tsquery('russian', $1)), 0.0) * 5.0
         + GREATEST(similarity(v.title, $1), similarity(m.external_key, $1)) * 3.0
       )::float8 AS score
FROM materials m
JOIN material_versions v ON v.id = m.current_version_id
JOIN blobs b ON b.sha256 = v.blob_sha256
LEFT JOIN sources src ON src.id = m.source_id
WHERE m.exposure = 'active'
  AND m.zone IN ('confirmed', 'team')
  AND ($3 = '' OR m.zone = $3)
  AND ($4 = '' OR COALESCE(src.kind, '') = $4)
  AND (
      v.search_vec @@ plainto_tsquery('russian', $1)
      OR m.external_key ILIKE $2
      OR v.title ILIKE $2
      OR b.body_text ILIKE $2
      OR similarity(v.title, $1) > 0.2
  )
ORDER BY score DESC, m.updated_at DESC
LIMIT $5;
