-- name: AppendEvent :one
INSERT INTO events (kind, entity_id, spec_id, revision, summary, payload_json)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING seq, created_at;

-- name: ListEventsSince :many
SELECT seq, kind, entity_id, COALESCE(spec_id, '')::text AS spec_id, revision, summary, payload_json, created_at
FROM events
WHERE seq > $1
ORDER BY seq ASC
LIMIT $2;

-- name: ListEventsBefore :many
SELECT seq, kind, entity_id, COALESCE(spec_id, '')::text AS spec_id, revision, summary, payload_json, created_at
FROM events
WHERE ($1::bigint <= 0 OR seq < $1)
ORDER BY seq DESC
LIMIT $2;

-- name: ListenSDDEvents :exec
LISTEN sdd_events;
