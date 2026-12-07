package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// ListAllActors возвращает всех акторов (активных и деактивированных) без token_hash.
func (s *PGStore) ListAllActors(ctx context.Context) ([]Actor, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, role, active, created_at
		FROM actors
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Actor, 0)
	for rows.Next() {
		var a Actor
		var role string
		if err := rows.Scan(&a.ID, &a.Name, &role, &a.Active, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.Role = contracts.Role(role)
		out = append(out, a)
	}
	return out, rows.Err()
}

// CreateActor создает нового активного актора с сохранением только SHA-256 хеша токена.
func (s *PGStore) CreateActor(ctx context.Context, rawID, rawName string, role contracts.Role, rawTokenHash string) (*Actor, error) {
	id, err := ValidateActorID(rawID)
	if err != nil {
		return nil, err
	}
	name, err := ValidateActorName(rawName)
	if err != nil {
		return nil, err
	}
	if !IsValidActorRole(role) {
		return nil, ErrInvalidActor
	}
	tokenHash, err := ValidateTokenHash(rawTokenHash)
	if err != nil {
		return nil, err
	}

	var a Actor
	var roleStr string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO actors (id, name, role, token_hash, active)
		VALUES ($1, $2, $3, $4, TRUE)
		RETURNING id, name, role, active, created_at
	`, id, name, string(role), tokenHash).Scan(&a.ID, &a.Name, &roleStr, &a.Active, &a.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrActorAlreadyExists
		}
		return nil, err
	}
	a.Role = contracts.Role(roleStr)
	return &a, nil
}

func lockAndCountActiveAdminsTx(ctx context.Context, tx pgx.Tx) (int, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, actorAdminAdvisoryLockKey); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id
		FROM actors
		WHERE role = 'admin' AND active = TRUE
		ORDER BY id ASC
		FOR UPDATE
	`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var adminID string
		if err := rows.Scan(&adminID); err != nil {
			return 0, err
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return count, nil
}

// UpdateActorRole изменяет роль актора в сериализованной транзакции с защитой последнего активного admin.
func (s *PGStore) UpdateActorRole(ctx context.Context, rawID string, role contracts.Role) (*Actor, error) {
	id := strings.TrimSpace(rawID)
	if id == "" || !IsValidActorRole(role) {
		return nil, ErrInvalidActor
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	activeAdmins, err := lockAndCountActiveAdminsTx(ctx, tx)
	if err != nil {
		return nil, err
	}

	var cur Actor
	var curRole string
	err = tx.QueryRow(ctx, `
		SELECT id, name, role, active, created_at
		FROM actors
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&cur.ID, &cur.Name, &curRole, &cur.Active, &cur.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	cur.Role = contracts.Role(curRole)

	if cur.Active && cur.Role == contracts.RoleAdmin && role != contracts.RoleAdmin && activeAdmins <= 1 {
		return nil, ErrLastActiveAdmin
	}

	var updated Actor
	var updatedRole string
	if err := tx.QueryRow(ctx, `
		UPDATE actors
		SET role = $2
		WHERE id = $1
		RETURNING id, name, role, active, created_at
	`, id, string(role)).Scan(&updated.ID, &updated.Name, &updatedRole, &updated.Active, &updated.CreatedAt); err != nil {
		return nil, err
	}
	updated.Role = contracts.Role(updatedRole)

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &updated, nil
}

// SetActorActive активирует или деактивирует актора; при деактивации сериализует проверку
// последнего активного admin и атомарно удаляет все web_sessions этого актора.
func (s *PGStore) SetActorActive(ctx context.Context, rawID string, active bool) (*Actor, int64, error) {
	id := strings.TrimSpace(rawID)
	if id == "" {
		return nil, 0, ErrInvalidActor
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var activeAdmins int
	if !active {
		activeAdmins, err = lockAndCountActiveAdminsTx(ctx, tx)
		if err != nil {
			return nil, 0, err
		}
	}

	var cur Actor
	var curRole string
	err = tx.QueryRow(ctx, `
		SELECT id, name, role, active, created_at
		FROM actors
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&cur.ID, &cur.Name, &curRole, &cur.Active, &cur.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	cur.Role = contracts.Role(curRole)

	if !active && cur.Active && cur.Role == contracts.RoleAdmin && activeAdmins <= 1 {
		return nil, 0, ErrLastActiveAdmin
	}

	var updated Actor
	var updatedRole string
	if err := tx.QueryRow(ctx, `
		UPDATE actors
		SET active = $2
		WHERE id = $1
		RETURNING id, name, role, active, created_at
	`, id, active).Scan(&updated.ID, &updated.Name, &updatedRole, &updated.Active, &updated.CreatedAt); err != nil {
		return nil, 0, err
	}
	updated.Role = contracts.Role(updatedRole)

	var sessionsRevoked int64
	if !active {
		tag, err := tx.Exec(ctx, `DELETE FROM web_sessions WHERE actor_id = $1`, id)
		if err != nil {
			return nil, 0, err
		}
		sessionsRevoked = tag.RowsAffected()
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, 0, err
	}
	return &updated, sessionsRevoked, nil
}

// RotateActorToken атомарно заменяет token_hash актора и удаляет все его web_sessions.
func (s *PGStore) RotateActorToken(ctx context.Context, rawID, rawTokenHash string) (*Actor, int64, error) {
	id := strings.TrimSpace(rawID)
	if id == "" {
		return nil, 0, ErrInvalidActor
	}
	tokenHash, err := ValidateTokenHash(rawTokenHash)
	if err != nil {
		return nil, 0, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists string
	err = tx.QueryRow(ctx, `SELECT id FROM actors WHERE id = $1 FOR UPDATE`, id).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}

	var updated Actor
	var updatedRole string
	err = tx.QueryRow(ctx, `
		UPDATE actors
		SET token_hash = $2
		WHERE id = $1
		RETURNING id, name, role, active, created_at
	`, id, tokenHash).Scan(&updated.ID, &updated.Name, &updatedRole, &updated.Active, &updated.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, 0, ErrConflict
		}
		return nil, 0, err
	}
	updated.Role = contracts.Role(updatedRole)

	tag, err := tx.Exec(ctx, `DELETE FROM web_sessions WHERE actor_id = $1`, id)
	if err != nil {
		return nil, 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, 0, err
	}
	return &updated, tag.RowsAffected(), nil
}
