-- name: UpsertSource :exec
INSERT INTO sources (id, kind, name, config_json, enabled)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (name) DO UPDATE
SET kind = EXCLUDED.kind,
    config_json = EXCLUDED.config_json,
    enabled = EXCLUDED.enabled,
    updated_at = NOW();

-- name: GetSourceByName :one
SELECT id, kind, name, config_json, last_synced_at, last_error, enabled
FROM sources
WHERE name = $1;

-- name: ListSources :many
SELECT id, kind, name, config_json, last_synced_at, last_error, enabled
FROM sources
ORDER BY name;

-- name: RecordSourceSyncSuccess :exec
UPDATE sources
SET last_synced_at = NOW(), last_error = NULL, updated_at = NOW()
WHERE id = $1;

-- name: RecordSourceSyncError :exec
UPDATE sources
SET last_error = $2, updated_at = NOW()
WHERE id = $1;
