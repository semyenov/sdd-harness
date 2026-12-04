-- name: ListTaskPins :many
SELECT current_v.blob_sha256 AS latest_sha, m.id, v.title, v.blob_sha256 AS sha, m.external_key AS source, v.source_version AS version, b.body_text AS body
FROM task_material_pins p
JOIN materials m ON m.id = p.material_id
JOIN material_versions v ON v.id = p.version_id
JOIN material_versions current_v ON current_v.id = m.current_version_id
JOIN blobs b ON b.sha256 = v.blob_sha256
WHERE p.task_id = $1
  AND m.exposure = 'active'
  AND m.zone IN ('confirmed', 'team')
ORDER BY m.id;

-- name: LockShareableMaterial :one
SELECT m.current_version_id, v.blob_sha256
FROM materials m
JOIN material_versions v ON v.id = m.current_version_id
WHERE m.id = $1
  AND m.exposure = 'active'
  AND m.zone IN ('confirmed', 'team')
FOR UPDATE OF m;

-- name: GetTaskPinSHA :one
SELECT v.blob_sha256
FROM task_material_pins p
JOIN material_versions v ON v.id = p.version_id
WHERE p.task_id = $1 AND p.material_id = $2;

-- name: DeleteTaskPin :exec
DELETE FROM task_material_pins
WHERE task_id = $1 AND material_id = $2;

-- name: UpsertTaskPin :exec
INSERT INTO task_material_pins (task_id, material_id, version_id)
VALUES ($1, $2, $3)
ON CONFLICT (task_id, material_id) DO UPDATE
SET version_id = EXCLUDED.version_id;
