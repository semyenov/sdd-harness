-- name: UpsertActor :exec
INSERT INTO actors (id, name, role, token_hash, active)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (id) DO UPDATE
SET name = EXCLUDED.name,
    role = EXCLUDED.role,
    token_hash = EXCLUDED.token_hash,
    active = EXCLUDED.active;

-- name: GetActorByTokenHash :one
SELECT id, name, role, token_hash, active, created_at
FROM actors
WHERE token_hash = $1 AND active = TRUE;
