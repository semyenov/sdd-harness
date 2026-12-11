package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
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
			own, ownErr := s.getURIOwnershipTx(ctx, tx, intent.VikingURI)
			if ownErr != nil {
				return nil, ownErr
			}
			var ev *contracts.Event
			var evRec contracts.Event
			var specID *string
			var payloadRaw []byte
			evErr := tx.QueryRow(ctx, `
				SELECT seq, kind, entity_id, spec_id, revision, summary, payload_json, created_at
				FROM events WHERE transition_key = $1
			`, in.TransitionKey).Scan(&evRec.Seq, &evRec.Kind, &evRec.EntityID, &specID, &evRec.Revision, &evRec.Summary, &payloadRaw, &evRec.CreatedAt)
			if evErr == nil {
				if specID != nil {
					evRec.SpecID = *specID
				}
				if len(payloadRaw) > 0 {
					if uErr := json.Unmarshal(payloadRaw, &evRec.Payload); uErr != nil {
						return nil, uErr
					}
				}
				ev = &evRec
			} else if !errors.Is(evErr, pgx.ErrNoRows) {
				return nil, evErr
			}
			if cErr := tx.Commit(ctx); cErr != nil {
				return nil, cErr
			}
			mat, mErr := s.GetMaterial(ctx, intent.MaterialID)
			if mErr != nil {
				return nil, mErr
			}
			var sp *SpecRecord
			if specSlug := strings.TrimSpace(in.SpecSlug); specSlug != "" {
				var sErr error
				sp, sErr = s.GetSpecByRepoSlug(ctx, strings.TrimSpace(in.SpecRepoName), specSlug)
				if sErr != nil {
					return nil, sErr
				}
			}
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
	l0, l1 := resolveMaterialTiers(in.Material)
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
			INSERT INTO material_versions (id, material_id, blob_sha256, title, search_body, provenance_json, source_version, toc_json, abstract_l0, overview_l1)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		`, curVerID, matID, sha, in.Material.Title, in.Material.BodyText, provBytes, in.Material.SourceVersion, tocBytes, l0, l1); err != nil {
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
			INSERT INTO material_versions (id, material_id, blob_sha256, title, search_body, provenance_json, source_version, toc_json, abstract_l0, overview_l1)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		`, curVerID, matID, sha, in.Material.Title, in.Material.BodyText, provBytes, in.Material.SourceVersion, tocBytes, l0, l1); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE materials SET viking_uri = $1, exposure = 'active', current_version_id = $2, revision = $3, updated_at = NOW()
			WHERE id = $4
		`, uri, curVerID, matRev, matID); err != nil {
			return nil, err
		}
	} else {
		if _, err := tx.Exec(ctx, `
			UPDATE materials SET exposure = 'active', viking_uri = $1, updated_at = NOW()
			WHERE id = $2
		`, uri, matID); err != nil {
			return nil, err
		}
	}

	// Опциональное обновление ревизии спецификации в той же транзакции.
	var specPtr *SpecRecord
	specRepoName := strings.TrimSpace(in.SpecRepoName)
	if strings.TrimSpace(in.SpecSlug) != "" {
		registeredProjectID := ""
		if specRepoName != "" {
			var p string
			if rErr := tx.QueryRow(ctx, `SELECT project_id FROM repositories WHERE repo_id = $1`, strings.ToLower(specRepoName)).Scan(&p); rErr == nil {
				registeredProjectID = p
			} else if !errors.Is(rErr, pgx.ErrNoRows) {
				return nil, rErr
			}
		}
		specProjectID := deriveSpecProjectID(specRepoName, registeredProjectID)

		var sp SpecRecord
		var approvedSHA, approvedBy *string
		var approvedAt *time.Time
		spErr := tx.QueryRow(ctx, `
			SELECT id, slug, title, current_sha256, status, approved_sha256, approved_by, approved_at, revision, updated_at
			FROM specs WHERE repo_name = $1 AND slug = $2 FOR UPDATE
		`, specRepoName, in.SpecSlug).Scan(&sp.ID, &sp.Slug, &sp.Title, &sp.CurrentSHA256, &sp.Status, &approvedSHA, &approvedBy, &approvedAt, &sp.Revision, &sp.UpdatedAt)
		recordRevision := false
		if errors.Is(spErr, pgx.ErrNoRows) {
			sp = SpecRecord{
				ID:               uuid.NewString(),
				ProjectID:        specProjectID,
				RepoID:           specRepoName,
				RepoName:         specRepoName,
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
				INSERT INTO specs (id, project_id, repo_id, repo_name, slug, title, source_material_id, current_sha256, status, revision)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'draft', 1)
			`, sp.ID, sp.ProjectID, sp.RepoID, sp.RepoName, sp.Slug, sp.Title, matID, sha); err != nil {
				return nil, err
			}
			recordRevision = true
		} else if spErr != nil {
			return nil, spErr
		} else {
			sp.ProjectID = specProjectID
			sp.RepoID = specRepoName
			sp.RepoName = specRepoName
			sp.Title = in.SpecTitle
			sp.SourceMaterialID = matID
			sp.BodyText = in.Material.BodyText
			if sp.CurrentSHA256 != sha {
				sp.CurrentSHA256 = sha
				sp.Revision++
				if sp.Status == contracts.SpecApproved && (approvedSHA == nil || *approvedSHA != sha) {
					sp.Status = contracts.SpecDraft
				}
				recordRevision = true
			}
			if _, err := tx.Exec(ctx, `
				UPDATE specs SET project_id = $1, repo_id = $2, title = $3, source_material_id = $4, current_sha256 = $5, status = $6, revision = $7, updated_at = NOW()
				WHERE id = $8
			`, sp.ProjectID, sp.RepoID, sp.Title, matID, sp.CurrentSHA256, string(sp.Status), sp.Revision, sp.ID); err != nil {
				return nil, err
			}
		}
		if recordRevision {
			if _, err := tx.Exec(ctx, `
				INSERT INTO spec_revisions (id, spec_id, revision, status, content_sha256, material_version_id, body_markdown, created_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
				ON CONFLICT (spec_id, revision) DO NOTHING
			`, uuid.NewString(), sp.ID, sp.Revision, string(sp.Status), sp.CurrentSHA256, nullableText(curVerID), in.Material.BodyText); err != nil {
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
		WHERE viking_uri = $1 AND status IN ('pending', 'degraded', 'pending_delete')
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
	maps.Copy(evPayload, in.EventPayload)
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
		AbstractL0:       l0,
		OverviewL1:       l1,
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
