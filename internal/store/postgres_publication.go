package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *PGStore) getURIOwnershipTx(ctx context.Context, tx pgx.Tx, vikingURI string) (*URIOwnership, error) {
	var own URIOwnership
	err := tx.QueryRow(ctx, `
		SELECT viking_uri, source_id, external_key, material_id, desired_generation, confirmed_generation,
		       confirmed_version_id, confirmed_sha256, publication_status, last_error, updated_at
		FROM uri_ownership WHERE viking_uri = $1
	`, vikingURI).Scan(
		&own.VikingURI, &own.SourceID, &own.ExternalKey, &own.MaterialID,
		&own.DesiredGeneration, &own.ConfirmedGeneration, &own.ConfirmedVersionID,
		&own.ConfirmedSHA256, &own.PublicationStatus, &own.LastError, &own.UpdatedAt,
	)
	if err != nil {
		return nil, missing(err)
	}
	return &own, nil
}

func (s *PGStore) TransferURIOwnership(ctx context.Context, in OwnershipTransferInput) (*URIOwnership, *PublicationIntent, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var verID, sha string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(m.current_version_id, ''), COALESCE(mv.blob_sha256, '')
		FROM materials m
		LEFT JOIN material_versions mv ON mv.id = m.current_version_id
		WHERE m.id = $1
	`, in.NewMaterialID).Scan(&verID, &sha); err != nil {
		return nil, nil, missing(err)
	}

	var curGen int64
	err = tx.QueryRow(ctx, `SELECT desired_generation FROM uri_ownership WHERE viking_uri = $1 FOR UPDATE`, in.VikingURI).Scan(&curGen)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}
	nextGen := curGen + 1
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := tx.Exec(ctx, `
			INSERT INTO uri_ownership (viking_uri, source_id, external_key, material_id, desired_generation, publication_status)
			VALUES ($1, $2, $3, $4, $5, 'pending')
		`, in.VikingURI, in.NewSourceID, in.NewExternalKey, in.NewMaterialID, nextGen); err != nil {
			return nil, nil, err
		}
	} else {
		if _, err := tx.Exec(ctx, `
			UPDATE uri_ownership
			SET source_id = $1, external_key = $2, material_id = $3, desired_generation = $4,
			    publication_status = 'pending', last_error = '', updated_at = NOW()
			WHERE viking_uri = $5
		`, in.NewSourceID, in.NewExternalKey, in.NewMaterialID, nextGen, in.VikingURI); err != nil {
			return nil, nil, err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE publication_intents
		SET status = 'superseded', updated_at = NOW()
		WHERE viking_uri = $1 AND status IN ('pending', 'degraded', 'pending_delete')
	`, in.VikingURI); err != nil {
		return nil, nil, err
	}

	tKey := in.TransitionKey
	if tKey == "" {
		tKey = fmt.Sprintf("transfer:%s:%s:%d", in.VikingURI, verID, nextGen)
	}
	intent := PublicationIntent{
		ID:                uuid.NewString(),
		TransitionKey:     tKey,
		VikingURI:         in.VikingURI,
		MaterialID:        in.NewMaterialID,
		MaterialVersionID: verID,
		BlobSHA256:        sha,
		Generation:        nextGen,
		Status:            PublicationPending,
		CreatedAt:         s.now(),
		UpdatedAt:         s.now(),
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO publication_intents (id, transition_key, viking_uri, material_id, material_version_id, blob_sha256, generation, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending')
	`, intent.ID, intent.TransitionKey, intent.VikingURI, intent.MaterialID, intent.MaterialVersionID, intent.BlobSHA256, intent.Generation); err != nil {
		return nil, nil, err
	}

	own, err := s.getURIOwnershipTx(ctx, tx, in.VikingURI)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return own, &intent, nil
}

func (s *PGStore) GetURIOwnership(ctx context.Context, vikingURI string) (*URIOwnership, error) {
	var own URIOwnership
	err := s.pool.QueryRow(ctx, `
		SELECT viking_uri, source_id, external_key, material_id, desired_generation, confirmed_generation,
		       confirmed_version_id, confirmed_sha256, publication_status, last_error, updated_at
		FROM uri_ownership WHERE viking_uri = $1
	`, vikingURI).Scan(
		&own.VikingURI, &own.SourceID, &own.ExternalKey, &own.MaterialID,
		&own.DesiredGeneration, &own.ConfirmedGeneration, &own.ConfirmedVersionID,
		&own.ConfirmedSHA256, &own.PublicationStatus, &own.LastError, &own.UpdatedAt,
	)
	if err != nil {
		return nil, missing(err)
	}
	return &own, nil
}

func (s *PGStore) ListURIOwnership(ctx context.Context) ([]URIOwnership, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT viking_uri, source_id, external_key, material_id, desired_generation, confirmed_generation,
		       confirmed_version_id, confirmed_sha256, publication_status, last_error, updated_at
		FROM uri_ownership ORDER BY viking_uri ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []URIOwnership
	for rows.Next() {
		var own URIOwnership
		if err := rows.Scan(
			&own.VikingURI, &own.SourceID, &own.ExternalKey, &own.MaterialID,
			&own.DesiredGeneration, &own.ConfirmedGeneration, &own.ConfirmedVersionID,
			&own.ConfirmedSHA256, &own.PublicationStatus, &own.LastError, &own.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, own)
	}
	return out, rows.Err()
}

func (s *PGStore) ListURIOwnershipConflicts(ctx context.Context, vikingURI string, limit int) ([]URIOwnershipConflict, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, viking_uri, owner_source_id, owner_external_key, claimant_source_id, claimant_external_key, reason, created_at
		FROM uri_ownership_conflicts
		WHERE ($1 = '' OR viking_uri = $1)
		ORDER BY id DESC
		LIMIT $2
	`, vikingURI, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []URIOwnershipConflict
	for rows.Next() {
		var c URIOwnershipConflict
		if err := rows.Scan(&c.ID, &c.VikingURI, &c.OwnerSourceID, &c.OwnerExternalKey, &c.ClaimantSourceID, &c.ClaimantExternalKey, &c.Reason, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *PGStore) ListPendingPublicationIntents(ctx context.Context, limit int) ([]PublicationIntent, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, transition_key, viking_uri, material_id, COALESCE(material_version_id, ''), COALESCE(blob_sha256, ''), generation, status, attempts, last_error, created_at, updated_at
		FROM publication_intents
		WHERE status IN ('pending', 'degraded', 'pending_delete')
		ORDER BY updated_at ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublicationIntent
	for rows.Next() {
		var it PublicationIntent
		if err := rows.Scan(
			&it.ID, &it.TransitionKey, &it.VikingURI, &it.MaterialID,
			&it.MaterialVersionID, &it.BlobSHA256, &it.Generation,
			&it.Status, &it.Attempts, &it.LastError, &it.CreatedAt, &it.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *PGStore) MarkPublicationIntentResult(ctx context.Context, intentID string, status PublicationStatus, sanitizedErr string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var uri, verID, sha string
	var gen int64
	if err := tx.QueryRow(ctx, `
		UPDATE publication_intents
		SET status = $1, attempts = attempts + 1, last_error = $2, updated_at = NOW()
		WHERE id = $3
		RETURNING viking_uri, COALESCE(material_version_id, ''), COALESCE(blob_sha256, ''), generation
	`, string(status), sanitizedErr, intentID).Scan(&uri, &verID, &sha, &gen); err != nil {
		return missing(err)
	}

	switch status {
	case PublicationConfirmed:
		if _, err := tx.Exec(ctx, `
			UPDATE uri_ownership
			SET confirmed_generation = $1, confirmed_version_id = $2, confirmed_sha256 = $3,
			    publication_status = 'confirmed', last_error = '', updated_at = NOW()
			WHERE viking_uri = $4 AND desired_generation <= $1
		`, gen, verID, sha, uri); err != nil {
			return err
		}
	case PublicationDeleted:
		if _, err := tx.Exec(ctx, `
			UPDATE uri_ownership
			SET confirmed_generation = $1,
			    publication_status = 'deleted', last_error = '', updated_at = NOW()
			WHERE viking_uri = $2 AND desired_generation <= $1
		`, gen, uri); err != nil {
			return err
		}
	case PublicationDegraded, PublicationPending, PublicationPendingDelete:
		if _, err := tx.Exec(ctx, `
			UPDATE uri_ownership
			SET publication_status = $1, last_error = $2, updated_at = NOW()
			WHERE viking_uri = $3 AND desired_generation <= $4
		`, string(status), sanitizedErr, uri, gen); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
