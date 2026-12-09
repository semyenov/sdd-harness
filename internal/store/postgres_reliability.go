package store

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// SetClock переопределяет часы, используемые PGStore для проверок истечения аренды (для тестов).
func (s *PGStore) SetClock(fn func() time.Time) {
	s.nowFn = fn
}

// SetBeforeCommitHook устанавливает тестовый хук, вызываемый внутри записывающих транзакций прямо перед коммитом
// (используется для паузы транзакций или инъекции сбоев коммита в интеграционных тестах PostgreSQL).
func (s *PGStore) SetBeforeCommitHook(fn func(ctx context.Context) error) {
	s.beforeCommitFn = fn
}

func (s *PGStore) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn().UTC()
	}
	return time.Now().UTC()
}

// lockStreamStateTx захватывает блокировку упорядочивания уровня транзакции на строке stream_state (id=1).
func (s *PGStore) lockStreamStateTx(ctx context.Context, tx pgx.Tx) (StreamState, error) {
	var st StreamState
	err := tx.QueryRow(ctx, `
		SELECT epoch, retention_boundary, high_watermark, updated_at
		FROM stream_state
		WHERE id = 1
		FOR UPDATE
	`).Scan(&st.Epoch, &st.RetentionBoundary, &st.HighWatermark, &st.UpdatedAt)
	return st, err
}

func (s *PGStore) appendEventTx(ctx context.Context, tx pgx.Tx, ev contracts.Event, transitionKey string) (contracts.Event, error) {
	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return ev, err
	}
	nextSeq := st.HighWatermark + 1
	if _, err := tx.Exec(ctx, `
		UPDATE stream_state
		SET high_watermark = $1, updated_at = NOW()
		WHERE id = 1
	`, nextSeq); err != nil {
		return ev, err
	}
	payloadBytes, err := json.Marshal(ev.Payload)
	if err != nil {
		return ev, err
	}
	var specPtr *string
	if ev.SpecID != "" {
		specPtr = &ev.SpecID
	}
	var tKeyPtr *string
	if transitionKey != "" {
		tKeyPtr = &transitionKey
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO events (seq, kind, entity_id, spec_id, revision, summary, payload_json, transition_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING seq, created_at
	`, nextSeq, string(ev.Kind), ev.EntityID, specPtr, ev.Revision, ev.Summary, payloadBytes, tKeyPtr).Scan(&ev.Seq, &ev.CreatedAt)
	return ev, err
}

func (s *PGStore) CommitSourceVersion(ctx context.Context, in AtomicIngestInput) (*AtomicIngestResult, error) {
	uri := strings.TrimSpace(in.Material.VikingURI)
	if uri == "" {
		return nil, errors.New("viking_uri is required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Идемпотентная дедупликация по transition_key.
	if in.TransitionKey != "" {
		var intent PublicationIntent
		err := tx.QueryRow(ctx, `
			SELECT id, transition_key, viking_uri, material_id, COALESCE(material_version_id, ''), COALESCE(blob_sha256, ''), generation, status, attempts, last_error, created_at, updated_at
			FROM publication_intents
			WHERE transition_key = $1
		`, in.TransitionKey).Scan(
			&intent.ID, &intent.TransitionKey, &intent.VikingURI, &intent.MaterialID,
			&intent.MaterialVersionID, &intent.BlobSHA256, &intent.Generation,
			&intent.Status, &intent.Attempts, &intent.LastError, &intent.CreatedAt, &intent.UpdatedAt,
		)
		if err == nil {
			own, _ := s.getURIOwnershipTx(ctx, tx, intent.VikingURI)
			mat, _ := s.GetMaterial(ctx, intent.MaterialID)
			var sp *SpecRecord
			if in.SpecSlug != "" {
				sp, _ = s.GetSpecBySlug(ctx, in.SpecSlug)
			}
			var ev *contracts.Event
			var evRec contracts.Event
			var specID *string
			var payloadRaw []byte
			if err := tx.QueryRow(ctx, `
				SELECT seq, kind, entity_id, spec_id, revision, summary, payload_json, created_at
				FROM events WHERE transition_key = $1
			`, in.TransitionKey).Scan(&evRec.Seq, &evRec.Kind, &evRec.EntityID, &specID, &evRec.Revision, &evRec.Summary, &payloadRaw, &evRec.CreatedAt); err == nil {
				if specID != nil {
					evRec.SpecID = *specID
				}
				_ = json.Unmarshal(payloadRaw, &evRec.Payload)
				ev = &evRec
			}
			_ = tx.Commit(ctx)
			return &AtomicIngestResult{
				Material:     mat,
				Spec:         sp,
				Event:        ev,
				Intent:       &intent,
				Ownership:    own,
				Deduplicated: true,
			}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}

	// Детерминированно заблокировать или проверить владение URI.
	var own URIOwnership
	ownErr := tx.QueryRow(ctx, `
		SELECT viking_uri, source_id, external_key, material_id, desired_generation, confirmed_generation,
		       confirmed_version_id, confirmed_sha256, publication_status, last_error, updated_at
		FROM uri_ownership
		WHERE viking_uri = $1
		FOR UPDATE
	`, uri).Scan(
		&own.VikingURI, &own.SourceID, &own.ExternalKey, &own.MaterialID,
		&own.DesiredGeneration, &own.ConfirmedGeneration, &own.ConfirmedVersionID,
		&own.ConfirmedSHA256, &own.PublicationStatus, &own.LastError, &own.UpdatedAt,
	)
	hasOwn := ownErr == nil
	if ownErr != nil && !errors.Is(ownErr, pgx.ErrNoRows) {
		return nil, ownErr
	}
	if hasOwn && (own.SourceID != in.Material.SourceID || own.ExternalKey != in.Material.ExternalKey) {
		// Записать очищенный конфликт вне откатываемой транзакции загрузки.
		_ = tx.Rollback(ctx)
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO uri_ownership_conflicts (viking_uri, owner_source_id, owner_external_key, claimant_source_id, claimant_external_key, reason)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, uri, own.SourceID, own.ExternalKey, in.Material.SourceID, in.Material.ExternalKey, "canonical URI already owned by another source/document")
		return nil, ErrOwnershipConflict
	}

	// Выполнить upsert для blob, material и material_version внутри транзакции.
	sha := HashBytes([]byte(in.Material.BodyText))
	contentType := in.Material.ContentType
	if contentType == "" {
		contentType = "text/markdown"
	}
	provBytes, err := json.Marshal(in.Material.Provenance)
	if err != nil {
		return nil, err
	}
	tocBytes, err := json.Marshal(in.Material.TOC)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO blobs (sha256, content_type, byte_size, body_text)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (sha256) DO NOTHING
	`, sha, contentType, int64(len(in.Material.BodyText)), in.Material.BodyText); err != nil {
		return nil, err
	}

	var srcPtr *string
	if in.Material.SourceID != "" {
		srcPtr = &in.Material.SourceID
	}
	var matID, curVerID, curSHA string
	var matRev int64
	matErr := tx.QueryRow(ctx, `
		SELECT m.id, COALESCE(m.current_version_id, ''), COALESCE(mv.blob_sha256, ''), m.revision
		FROM materials m
		LEFT JOIN material_versions mv ON mv.id = m.current_version_id
		WHERE m.source_id IS NOT DISTINCT FROM $1 AND m.external_key = $2
		FOR UPDATE OF m
	`, srcPtr, in.Material.ExternalKey).Scan(&matID, &curVerID, &curSHA, &matRev)
	if errors.Is(matErr, pgx.ErrNoRows) {
		matID = uuid.NewString()
		curVerID = uuid.NewString()
		matRev = 1
		if _, err := tx.Exec(ctx, `
			INSERT INTO materials (id, source_id, external_key, zone, exposure, viking_uri, current_version_id, revision)
			VALUES ($1, $2, $3, $4, 'active', $5, NULL, 1)
		`, matID, srcPtr, in.Material.ExternalKey, string(in.Material.Zone), uri); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO material_versions (id, material_id, blob_sha256, title, search_body, provenance_json, source_version, toc_json)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, curVerID, matID, sha, in.Material.Title, in.Material.BodyText, provBytes, in.Material.SourceVersion, tocBytes); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE materials SET current_version_id = $1, updated_at = NOW() WHERE id = $2`, curVerID, matID); err != nil {
			return nil, err
		}
	} else if matErr != nil {
		return nil, matErr
	} else if curSHA != sha {
		curVerID = uuid.NewString()
		matRev++
		if _, err := tx.Exec(ctx, `
			INSERT INTO material_versions (id, material_id, blob_sha256, title, search_body, provenance_json, source_version, toc_json)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, curVerID, matID, sha, in.Material.Title, in.Material.BodyText, provBytes, in.Material.SourceVersion, tocBytes); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE materials SET viking_uri = $1, exposure = 'active', current_version_id = $2, revision = $3, updated_at = NOW()
			WHERE id = $4
		`, uri, curVerID, matRev, matID); err != nil {
			return nil, err
		}
	}

	// Опциональное обновление ревизии спецификации в той же транзакции.
	var specPtr *SpecRecord
	if strings.TrimSpace(in.SpecSlug) != "" {
		var sp SpecRecord
		var approvedSHA, approvedBy *string
		var approvedAt *time.Time
		spErr := tx.QueryRow(ctx, `
			SELECT id, slug, title, current_sha256, status, approved_sha256, approved_by, approved_at, revision, updated_at
			FROM specs WHERE slug = $1 FOR UPDATE
		`, in.SpecSlug).Scan(&sp.ID, &sp.Slug, &sp.Title, &sp.CurrentSHA256, &sp.Status, &approvedSHA, &approvedBy, &approvedAt, &sp.Revision, &sp.UpdatedAt)
		if errors.Is(spErr, pgx.ErrNoRows) {
			sp = SpecRecord{
				ID:               uuid.NewString(),
				Slug:             in.SpecSlug,
				Title:            in.SpecTitle,
				SourceMaterialID: matID,
				CurrentSHA256:    sha,
				Status:           contracts.SpecDraft,
				Revision:         1,
				UpdatedAt:        s.now(),
				BodyText:         in.Material.BodyText,
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO specs (id, slug, title, source_material_id, current_sha256, status, revision)
				VALUES ($1, $2, $3, $4, $5, 'draft', 1)
			`, sp.ID, sp.Slug, sp.Title, matID, sha); err != nil {
				return nil, err
			}
		} else if spErr != nil {
			return nil, spErr
		} else {
			sp.Title = in.SpecTitle
			sp.SourceMaterialID = matID
			sp.BodyText = in.Material.BodyText
			if sp.CurrentSHA256 != sha {
				sp.CurrentSHA256 = sha
				sp.Revision++
				if sp.Status == contracts.SpecApproved && (approvedSHA == nil || *approvedSHA != sha) {
					sp.Status = contracts.SpecDraft
				}
			}
			if _, err := tx.Exec(ctx, `
				UPDATE specs SET title = $1, source_material_id = $2, current_sha256 = $3, status = $4, revision = $5, updated_at = NOW()
				WHERE id = $6
			`, sp.Title, matID, sp.CurrentSHA256, string(sp.Status), sp.Revision, sp.ID); err != nil {
				return nil, err
			}
		}
		specPtr = &sp
	}

	// Выполнить upsert владения URI и поставить в очередь намерение публикации.
	gen := int64(1)
	if hasOwn {
		gen = own.DesiredGeneration + 1
		if _, err := tx.Exec(ctx, `
			UPDATE uri_ownership
			SET material_id = $1, desired_generation = $2, publication_status = 'pending', last_error = '', updated_at = NOW()
			WHERE viking_uri = $3
		`, matID, gen, uri); err != nil {
			return nil, err
		}
		own.MaterialID = matID
		own.DesiredGeneration = gen
		own.PublicationStatus = PublicationPending
		own.LastError = ""
	} else {
		own = URIOwnership{
			VikingURI:         uri,
			SourceID:          in.Material.SourceID,
			ExternalKey:       in.Material.ExternalKey,
			MaterialID:        matID,
			DesiredGeneration: 1,
			PublicationStatus: PublicationPending,
			UpdatedAt:         s.now(),
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO uri_ownership (viking_uri, source_id, external_key, material_id, desired_generation, publication_status)
			VALUES ($1, $2, $3, $4, 1, 'pending')
		`, uri, in.Material.SourceID, in.Material.ExternalKey, matID); err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE publication_intents
		SET status = 'superseded', updated_at = NOW()
		WHERE viking_uri = $1 AND status IN ('pending', 'degraded')
	`, uri); err != nil {
		return nil, err
	}

	tKey := in.TransitionKey
	if tKey == "" {
		tKey = fmt.Sprintf("ingest:%s:%s:%s:%d", in.Material.SourceID, in.Material.ExternalKey, sha, gen)
	}
	intent := PublicationIntent{
		ID:                uuid.NewString(),
		TransitionKey:     tKey,
		VikingURI:         uri,
		MaterialID:        matID,
		MaterialVersionID: curVerID,
		BlobSHA256:        sha,
		Generation:        gen,
		Status:            PublicationPending,
		CreatedAt:         s.now(),
		UpdatedAt:         s.now(),
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO publication_intents (id, transition_key, viking_uri, material_id, material_version_id, blob_sha256, generation, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending')
	`, intent.ID, intent.TransitionKey, intent.VikingURI, intent.MaterialID, intent.MaterialVersionID, intent.BlobSHA256, intent.Generation); err != nil {
		return nil, err
	}

	// Создать ровно одно логическое событие под блокировкой stream_state (pg_notify срабатывает только после коммита).
	evKind := in.EventKind
	if evKind == "" {
		if specPtr != nil {
			evKind = contracts.EventSpecUpdated
		} else {
			evKind = contracts.EventContextUpdated
		}
	}
	evPayload := make(map[string]any, len(in.EventPayload)+1)
	for k, v := range in.EventPayload {
		evPayload[k] = v
	}
	if _, exists := evPayload["material_id"]; !exists {
		evPayload["material_id"] = matID
	}
	evInput := contracts.Event{
		Kind:     evKind,
		EntityID: matID,
		SpecID:   in.EventSpecID,
		Revision: matRev,
		Summary:  in.EventSummary,
		Payload:  evPayload,
	}
	if specPtr != nil {
		evInput.SpecID = specPtr.ID
		evInput.Revision = specPtr.Revision
	}
	ev, err := s.appendEventTx(ctx, tx, evInput, tKey)
	if err != nil {
		return nil, err
	}

	if s.beforeCommitFn != nil {
		if err := s.beforeCommitFn(ctx); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	matRec := &MaterialRecord{
		ID:               matID,
		SourceID:         in.Material.SourceID,
		ExternalKey:      in.Material.ExternalKey,
		Zone:             in.Material.Zone,
		Exposure:         contracts.ExposureActive,
		VikingURI:        uri,
		CurrentVersionID: curVerID,
		Revision:         matRev,
		BlobSHA256:       sha,
		Title:            in.Material.Title,
		BodyText:         in.Material.BodyText,
		Provenance:       in.Material.Provenance,
		SourceVersion:    in.Material.SourceVersion,
		TOC:              in.Material.TOC,
		UpdatedAt:        s.now(),
	}
	return &AtomicIngestResult{
		Material:  matRec,
		Spec:      specPtr,
		Event:     &ev,
		Intent:    &intent,
		Ownership: &own,
	}, nil
}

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
		WHERE viking_uri = $1 AND status IN ('pending', 'degraded')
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

// Срез 2: audit.v1

func (s *PGStore) ProvisionAuditProducer(ctx context.Context, producerID, actorID string, active bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var role string
	var actorActive bool
	if err := tx.QueryRow(ctx, `SELECT role, active FROM actors WHERE id = $1`, actorID).Scan(&role, &actorActive); err != nil {
		return ErrProducerForbidden
	}
	if !actorActive || role == string(contracts.RoleViewer) {
		return ErrProducerForbidden
	}

	var existingActor string
	err = tx.QueryRow(ctx, `SELECT actor_id FROM audit_producers WHERE producer_id = $1 FOR UPDATE`, producerID).Scan(&existingActor)
	if err == nil {
		if existingActor != actorID {
			return ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE audit_producers SET active = $1, updated_at = NOW() WHERE producer_id = $2`, active, producerID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_producers (producer_id, actor_id, active)
		VALUES ($1, $2, $3)
	`, producerID, actorID, active); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PGStore) GetAuditProducer(ctx context.Context, producerID string) (*AuditProducerBinding, error) {
	var b AuditProducerBinding
	err := s.pool.QueryRow(ctx, `
		SELECT producer_id, actor_id, active, created_at, updated_at
		FROM audit_producers WHERE producer_id = $1
	`, producerID).Scan(&b.ProducerID, &b.ActorID, &b.Active, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		return nil, missing(err)
	}
	return &b, nil
}

func (s *PGStore) InsertAuditV1Batch(ctx context.Context, producerID, actorID string, items []AuditV1EventItem) ([]AuditV1AckItem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var role string
	var actorActive bool
	if err := tx.QueryRow(ctx, `SELECT role, active FROM actors WHERE id = $1`, actorID).Scan(&role, &actorActive); err != nil {
		return nil, ErrProducerForbidden
	}
	if !actorActive || role == string(contracts.RoleViewer) {
		return nil, ErrProducerForbidden
	}
	var boundActor string
	var prodActive bool
	if err := tx.QueryRow(ctx, `SELECT actor_id, active FROM audit_producers WHERE producer_id = $1`, producerID).Scan(&boundActor, &prodActive); err != nil {
		return nil, ErrProducerForbidden
	}
	if !prodActive || boundActor != actorID {
		return nil, ErrProducerForbidden
	}

	acks := make([]AuditV1AckItem, 0, len(items))
	for _, it := range items {
		ev := it.Event
		tag, err := tx.Exec(ctx, `
			INSERT INTO audit_events (
				occurred_at, actor_id, agent_kind, session_id, phase, hook_event,
				tool_name, decision, audience, reason, file_path, file_sha256, command_sha256, duration_ms,
				producer_id, event_id, payload_hash
			)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
			ON CONFLICT (producer_id, event_id) WHERE producer_id <> '' AND event_id <> '' DO NOTHING
		`, ev.OccurredAt, ev.ActorID, ev.AgentKind, ev.SessionID, string(ev.Phase), ev.HookEvent,
			ev.ToolName, ev.Decision, AudienceTeam, ev.Reason, ev.FilePath, ev.FileSHA256, ev.CommandSHA256, ev.DurationMS,
			producerID, it.EventID, it.PayloadHash)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			var existingHash string
			if err := tx.QueryRow(ctx, `
				SELECT payload_hash FROM audit_events WHERE producer_id = $1 AND event_id = $2
			`, producerID, it.EventID).Scan(&existingHash); err != nil {
				return nil, err
			}
			if existingHash != it.PayloadHash {
				return nil, ErrAuditCollision
			}
		}
		acks = append(acks, AuditV1AckItem{EventID: it.EventID, PayloadHash: it.PayloadHash})
	}

	if s.beforeCommitFn != nil {
		if err := s.beforeCommitFn(ctx); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return acks, nil
}

// Срез 3: состояние потока, обрезка по сроку хранения и recovery.v1

func (s *PGStore) GetStreamState(ctx context.Context) (StreamState, error) {
	var st StreamState
	err := s.pool.QueryRow(ctx, `
		SELECT epoch, retention_boundary, high_watermark, updated_at
		FROM stream_state WHERE id = 1
	`).Scan(&st.Epoch, &st.RetentionBoundary, &st.HighWatermark, &st.UpdatedAt)
	return st, err
}

func (s *PGStore) ValidateStreamCursor(ctx context.Context, epoch string, cursor int64) (StreamState, error) {
	st, err := s.GetStreamState(ctx)
	if err != nil {
		return st, err
	}
	if epoch != st.Epoch {
		return st, ErrStreamReset
	}
	if cursor < 0 || cursor > st.HighWatermark {
		return st, ErrInvalidCursor
	}
	if cursor < st.RetentionBoundary {
		return st, ErrReplayGap
	}
	return st, nil
}

func (s *PGStore) PruneEvents(ctx context.Context, upToCursor int64) (StreamState, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return StreamState{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return st, err
	}
	target := upToCursor
	if target > st.HighWatermark {
		target = st.HighWatermark
	}

	now := s.now()
	var minLeaseCursor *int64
	if err := tx.QueryRow(ctx, `
		SELECT MIN(cursor) FROM recovery_leases
		WHERE epoch = $1 AND ((NOT released AND expires_at > $2) OR (handoff_pinned AND max_expires_at > $2))
	`, st.Epoch, now).Scan(&minLeaseCursor); err != nil {
		return st, err
	}
	if minLeaseCursor != nil && target > *minLeaseCursor {
		target = *minLeaseCursor
	}

	s.pinMu.Lock()
	for _, cur := range s.activePins {
		if target > cur {
			target = cur
		}
	}
	s.pinMu.Unlock()

	if target > st.RetentionBoundary {
		st.RetentionBoundary = target
		if _, err := tx.Exec(ctx, `DELETE FROM events WHERE seq <= $1`, st.RetentionBoundary); err != nil {
			return st, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE stream_state SET retention_boundary = $1, updated_at = NOW() WHERE id = 1
		`, st.RetentionBoundary); err != nil {
			return st, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return st, err
	}
	st.UpdatedAt = now
	return st, nil
}

func (s *PGStore) ResetStreamEpoch(ctx context.Context, newEpoch string) (StreamState, error) {
	if strings.TrimSpace(newEpoch) == "" {
		return StreamState{}, errors.New("newEpoch is required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return StreamState{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return st, err
	}
	st.Epoch = strings.TrimSpace(newEpoch)
	st.RetentionBoundary = st.HighWatermark
	if _, err := tx.Exec(ctx, `
		UPDATE stream_state SET epoch = $1, retention_boundary = $2, updated_at = NOW() WHERE id = 1
	`, st.Epoch, st.RetentionBoundary); err != nil {
		return st, err
	}
	if err := tx.Commit(ctx); err != nil {
		return st, err
	}
	return st, nil
}

func (s *PGStore) CreateRecoverySnapshot(ctx context.Context, actorID, scope string, pageSize int, leaseTTL, maxLeaseTTL time.Duration) (*RecoverySnapshotMeta, error) {
	if scope != "all" {
		return nil, ErrInvalidRecovery
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var actorActive bool
	if err := tx.QueryRow(ctx, `SELECT active FROM actors WHERE id = $1`, actorID).Scan(&actorActive); err != nil || !actorActive {
		return nil, ErrForbiddenScope
	}

	// Захватить блокировку упорядочивания stream_state, чтобы состояние снимка и курсор соответствовали одному и тому же видимому после коммита префиксу.
	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return nil, err
	}

	now := s.now()
	if leaseTTL <= 0 {
		leaseTTL = 5 * time.Minute
	}
	if maxLeaseTTL < leaseTTL {
		maxLeaseTTL = 30 * time.Minute
	}
	snapID := "s-" + uuid.NewString()
	leaseToken := randomSecretHex(24)
	pageSecretHash := HashToken(randomSecretHex(24))
	expAt := now.Add(leaseTTL)
	maxExpAt := now.Add(maxLeaseTTL)

	if _, err := tx.Exec(ctx, `
		INSERT INTO recovery_snapshots (snapshot_id, actor_id, scope, epoch, cursor, boundary)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, snapID, actorID, scope, st.Epoch, st.HighWatermark, st.RetentionBoundary); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO recovery_leases (snapshot_id, actor_id, scope, lease_token_hash, page_secret_hash, cursor, epoch, expires_at, max_expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, snapID, actorID, scope, HashToken(leaseToken), pageSecretHash, st.HighWatermark, st.Epoch, expAt, maxExpAt); err != nil {
		return nil, err
	}

	// Зафиксировать неизменяемые элементы снимка внутри той же заблокированной транзакции.
	var items []RecoveryItem
	mRows, err := tx.Query(ctx, `
		SELECT m.id, m.viking_uri, m.zone, m.exposure, m.revision,
		       COALESCE(mv.blob_sha256, ''), COALESCE(mv.title, ''), COALESCE(mv.source_version, ''), COALESCE(b.body_text, '')
		FROM materials m
		LEFT JOIN material_versions mv ON mv.id = m.current_version_id
		LEFT JOIN blobs b ON b.sha256 = mv.blob_sha256
		WHERE m.zone <> 'private'
		ORDER BY m.viking_uri ASC, m.id ASC
	`)
	if err != nil {
		return nil, err
	}
	seenURI := make(map[string]bool)
	for mRows.Next() {
		var id, uri, zone, exposure, sha, title, srcVer, body string
		var rev int64
		if err := mRows.Scan(&id, &uri, &zone, &exposure, &rev, &sha, &title, &srcVer, &body); err != nil {
			mRows.Close()
			return nil, err
		}
		if seenURI[uri] {
			continue
		}
		seenURI[uri] = true
		if exposure == string(contracts.ExposureRevoked) {
			items = append(items, RecoveryItem{Kind: "context", URI: uri, State: "deleted"})
		} else {
			items = append(items, RecoveryItem{
				Kind: "context", URI: uri, State: "present",
				Value: map[string]any{
					"material_id": id, "title": title, "zone": zone,
					"revision": rev, "blob_sha256": sha, "source_version": srcVer, "body_text": body,
				},
			})
		}
	}
	mRows.Close()

	sRows, err := tx.Query(ctx, `
		SELECT id, slug, title, status, revision, current_sha256, COALESCE(approved_sha256, '')
		FROM specs ORDER BY slug ASC
	`)
	if err != nil {
		return nil, err
	}
	for sRows.Next() {
		var id, slug, title, status, curSHA, appSHA string
		var rev int64
		if err := sRows.Scan(&id, &slug, &title, &status, &rev, &curSHA, &appSHA); err != nil {
			sRows.Close()
			return nil, err
		}
		items = append(items, RecoveryItem{
			Kind: "spec", URI: "spec://" + slug, State: "present",
			Value: map[string]any{
				"id": id, "slug": slug, "title": title, "status": status,
				"revision": rev, "current_sha256": curSHA, "approved_sha256": appSHA,
			},
		})
	}
	sRows.Close()

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].URI < items[j].URI
	})

	for idx, it := range items {
		var valBytes []byte
		if it.State == "present" {
			valBytes, _ = json.Marshal(it.Value)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO recovery_snapshot_items (snapshot_id, seq, kind, uri, state, value_json)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, snapID, idx, it.Kind, it.URI, it.State, valBytes); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &RecoverySnapshotMeta{
		SnapshotID:   snapID,
		LeaseToken:   leaseToken,
		Epoch:        st.Epoch,
		Cursor:       st.HighWatermark,
		Boundary:     st.RetentionBoundary,
		ExpiresAt:    expAt,
		MaxExpiresAt: maxExpAt,
		PageToken:    makePageToken(snapID, leaseToken, pageSecretHash, 0),
	}, nil
}

type pgLeaseRow struct {
	ActorID        string
	Scope          string
	TokenHash      string
	PageSecretHash string
	Cursor         int64
	Epoch          string
	ExpiresAt      time.Time
	MaxExpiresAt   time.Time
	Released       bool
}

func (s *PGStore) loadValidLease(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, actorID, snapshotID, leaseToken, currentEpoch string, now time.Time) (*pgLeaseRow, error) {
	var actorActive bool
	if err := q.QueryRow(ctx, `SELECT active FROM actors WHERE id = $1`, actorID).Scan(&actorActive); err != nil || !actorActive {
		return nil, ErrForbiddenScope
	}
	var row pgLeaseRow
	err := q.QueryRow(ctx, `
		SELECT actor_id, scope, lease_token_hash, page_secret_hash, cursor, epoch, expires_at, max_expires_at, released
		FROM recovery_leases WHERE snapshot_id = $1
	`, snapshotID).Scan(&row.ActorID, &row.Scope, &row.TokenHash, &row.PageSecretHash, &row.Cursor, &row.Epoch, &row.ExpiresAt, &row.MaxExpiresAt, &row.Released)
	if err != nil || row.ActorID != actorID || subtle.ConstantTimeCompare([]byte(row.TokenHash), []byte(HashToken(leaseToken))) != 1 {
		return nil, ErrInvalidRecovery
	}
	if row.Epoch != currentEpoch {
		return nil, ErrStreamReset
	}
	if row.Released || !now.Before(row.ExpiresAt) {
		return nil, ErrRecoveryExpired
	}
	return &row, nil
}

func (s *PGStore) GetRecoveryPage(ctx context.Context, actorID, snapshotID, leaseToken, pageToken string, pageSize int) (*RecoveryPage, error) {
	st, err := s.GetStreamState(ctx)
	if err != nil {
		return nil, err
	}
	lease, err := s.loadValidLease(ctx, s.pool, actorID, snapshotID, leaseToken, st.Epoch, s.now())
	if err != nil {
		return nil, err
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	offset, ok := parsePageToken(snapshotID, leaseToken, lease.PageSecretHash, pageToken)
	if !ok {
		return nil, ErrInvalidRecovery
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM recovery_snapshot_items WHERE snapshot_id = $1`, snapshotID).Scan(&total); err != nil {
		return nil, err
	}
	if offset > 0 && offset >= total {
		return nil, ErrInvalidRecovery
	}

	rows, err := s.pool.Query(ctx, `
		SELECT kind, uri, state, value_json
		FROM recovery_snapshot_items
		WHERE snapshot_id = $1 AND seq >= $2
		ORDER BY seq ASC
		LIMIT $3
	`, snapshotID, offset, pageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]RecoveryItem, 0)
	for rows.Next() {
		var it RecoveryItem
		var rawVal []byte
		if err := rows.Scan(&it.Kind, &it.URI, &it.State, &rawVal); err != nil {
			return nil, err
		}
		if len(rawVal) > 0 && it.State == "present" {
			_ = json.Unmarshal(rawVal, &it.Value)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var nextTok *string
	if offset+len(items) < total {
		tok := makePageToken(snapshotID, leaseToken, lease.PageSecretHash, offset+len(items))
		nextTok = &tok
	}
	return &RecoveryPage{
		SnapshotID:    snapshotID,
		Epoch:         lease.Epoch,
		Cursor:        lease.Cursor,
		Items:         items,
		NextPageToken: nextTok,
	}, nil
}

func (s *PGStore) RenewRecoveryLease(ctx context.Context, actorID, snapshotID, leaseToken string, extendTTL time.Duration) (*RecoveryLeaseInfo, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	lease, err := s.loadValidLease(ctx, tx, actorID, snapshotID, leaseToken, st.Epoch, now)
	if err != nil {
		return nil, err
	}
	if extendTTL <= 0 {
		extendTTL = 5 * time.Minute
	}
	nextExp := now.Add(extendTTL)
	if nextExp.After(lease.MaxExpiresAt) {
		nextExp = lease.MaxExpiresAt
	}
	if nextExp.After(lease.ExpiresAt) {
		lease.ExpiresAt = nextExp
		if _, err := tx.Exec(ctx, `UPDATE recovery_leases SET expires_at = $1 WHERE snapshot_id = $2`, lease.ExpiresAt, snapshotID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &RecoveryLeaseInfo{
		SnapshotID:   snapshotID,
		Epoch:        lease.Epoch,
		Cursor:       lease.Cursor,
		ExpiresAt:    lease.ExpiresAt,
		MaxExpiresAt: lease.MaxExpiresAt,
	}, nil
}

func (s *PGStore) ReleaseRecoveryLease(ctx context.Context, actorID, snapshotID, leaseToken string) error {
	var actorActive bool
	if err := s.pool.QueryRow(ctx, `SELECT active FROM actors WHERE id = $1`, actorID).Scan(&actorActive); err != nil || !actorActive {
		return ErrForbiddenScope
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE recovery_leases SET released = TRUE
		WHERE snapshot_id = $1 AND actor_id = $2 AND lease_token_hash = $3
	`, snapshotID, actorID, HashToken(leaseToken))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidRecovery
	}
	return nil
}

func (s *PGStore) ValidateRecoveryHandoff(ctx context.Context, actorID, snapshotID, leaseToken, epoch string, cursor int64) (StreamState, func(), error) {
	s.handoffMu.Lock()
	defer s.handoffMu.Unlock()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return StreamState{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Заблокировать stream_state, чтобы параллельная обрезка не пересекла курсор до установки закрепления воспроизведения.
	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return st, nil, err
	}
	lease, err := s.loadValidLease(ctx, tx, actorID, snapshotID, leaseToken, st.Epoch, s.now())
	if err != nil {
		return st, nil, err
	}
	if epoch != lease.Epoch || cursor != lease.Cursor {
		return st, nil, ErrInvalidRecovery
	}
	if cursor < st.RetentionBoundary {
		return st, nil, ErrReplayGap
	}

	if _, err := tx.Exec(ctx, `UPDATE recovery_leases SET handoff_pinned = TRUE WHERE snapshot_id = $1`, snapshotID); err != nil {
		return st, nil, err
	}

	s.pinMu.Lock()
	s.nextPinID++
	pinID := fmt.Sprintf("pin-%d", s.nextPinID)
	s.activePins[pinID] = cursor
	if s.pinRefCount == nil {
		s.pinRefCount = make(map[string]int)
	}
	s.pinRefCount[snapshotID]++
	s.pinMu.Unlock()

	if err := tx.Commit(ctx); err != nil {
		s.pinMu.Lock()
		delete(s.activePins, pinID)
		if s.pinRefCount[snapshotID] > 1 {
			s.pinRefCount[snapshotID]--
		} else {
			delete(s.pinRefCount, snapshotID)
		}
		s.pinMu.Unlock()
		return st, nil, err
	}

	var releaseOnce sync.Once
	releasePin := func() {
		releaseOnce.Do(func() {
			s.handoffMu.Lock()
			defer s.handoffMu.Unlock()
			s.pinMu.Lock()
			delete(s.activePins, pinID)
			clearDB := false
			if s.pinRefCount[snapshotID] > 1 {
				s.pinRefCount[snapshotID]--
			} else {
				delete(s.pinRefCount, snapshotID)
				clearDB = true
			}
			s.pinMu.Unlock()
			if clearDB {
				unpinCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_, _ = s.pool.Exec(unpinCtx, `UPDATE recovery_leases SET handoff_pinned = FALSE WHERE snapshot_id = $1`, snapshotID)
			}
		})
	}
	return st, releasePin, nil
}
