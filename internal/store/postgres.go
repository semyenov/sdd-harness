package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// PGStore implements Repository backed by PostgreSQL 17 (pgx/v5 + LISTEN/NOTIFY).
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore wraps an initialized pgxpool.Pool.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

// Pool exposes the underlying pgxpool for River worker wiring.
func (s *PGStore) Pool() *pgxpool.Pool {
	return s.pool
}

func (s *PGStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *PGStore) UpsertActor(ctx context.Context, actor Actor) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO actors (id, name, role, token_hash, active)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (id) DO UPDATE
		SET name = EXCLUDED.name,
		    role = EXCLUDED.role,
		    token_hash = EXCLUDED.token_hash,
		    active = EXCLUDED.active
	`, actor.ID, actor.Name, string(actor.Role), actor.TokenHash, actor.Active)
	return err
}

func (s *PGStore) GetActorByTokenHash(ctx context.Context, tokenHash string) (*Actor, error) {
	var a Actor
	var role string
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, role, token_hash, active, created_at
		FROM actors
		WHERE token_hash = $1 AND active = TRUE
	`, tokenHash).Scan(&a.ID, &a.Name, &role, &a.TokenHash, &a.Active, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Role = contracts.Role(role)
	return &a, nil
}

func (s *PGStore) UpsertSource(ctx context.Context, src Source) error {
	if src.ID == "" {
		src.ID = uuid.NewString()
	}
	cfgBytes, err := json.Marshal(src.Config)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO sources (id, kind, name, config_json, enabled)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (name) DO UPDATE
		SET kind = EXCLUDED.kind,
		    config_json = EXCLUDED.config_json,
		    enabled = EXCLUDED.enabled,
		    updated_at = NOW()
	`, src.ID, src.Kind, src.Name, cfgBytes, src.Enabled)
	return err
}

func (s *PGStore) GetSourceByName(ctx context.Context, name string) (*Source, error) {
	var src Source
	var cfgBytes []byte
	var lastErr *string
	err := s.pool.QueryRow(ctx, `
		SELECT id, kind, name, config_json, last_synced_at, last_error, enabled
		FROM sources WHERE name = $1
	`, name).Scan(&src.ID, &src.Kind, &src.Name, &cfgBytes, &src.LastSyncedAt, &lastErr, &src.Enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if lastErr != nil {
		src.LastError = *lastErr
	}
	_ = json.Unmarshal(cfgBytes, &src.Config)
	return &src, nil
}

func (s *PGStore) ListSources(ctx context.Context) ([]Source, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, kind, name, config_json, last_synced_at, last_error, enabled
		FROM sources ORDER BY name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Source, 0)
	for rows.Next() {
		var src Source
		var cfgBytes []byte
		var lastErr *string
		if err := rows.Scan(&src.ID, &src.Kind, &src.Name, &cfgBytes, &src.LastSyncedAt, &lastErr, &src.Enabled); err != nil {
			return nil, err
		}
		if lastErr != nil {
			src.LastError = *lastErr
		}
		_ = json.Unmarshal(cfgBytes, &src.Config)
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *PGStore) RecordSourceSyncResult(ctx context.Context, sourceID string, syncErr string) error {
	if syncErr == "" {
		_, err := s.pool.Exec(ctx, `
			UPDATE sources SET last_synced_at = NOW(), last_error = NULL, updated_at = NOW()
			WHERE id = $1
		`, sourceID)
		return err
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE sources SET last_error = $2, updated_at = NOW()
		WHERE id = $1
	`, sourceID, syncErr)
	return err
}

func (s *PGStore) UpsertMaterial(ctx context.Context, in UpsertMaterialInput) (*MaterialRecord, bool, error) {
	sha := HashBytes([]byte(in.BodyText))
	contentType := in.ContentType
	if contentType == "" {
		contentType = "text/markdown"
	}
	provBytes, err := json.Marshal(in.Provenance)
	if err != nil {
		return nil, false, err
	}
	tocBytes, err := json.Marshal(in.TOC)
	if err != nil {
		return nil, false, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		INSERT INTO blobs (sha256, content_type, byte_size, body_text)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (sha256) DO NOTHING
	`, sha, contentType, len(in.BodyText), in.BodyText)
	if err != nil {
		return nil, false, err
	}

	var sourceIDPtr *string
	if in.SourceID != "" {
		sourceIDPtr = &in.SourceID
	}

	var existingID string
	var currentSHA string
	var currentRev int64
	if sourceIDPtr != nil {
		err = tx.QueryRow(ctx, `
			SELECT m.id, COALESCE(v.blob_sha256, ''), m.revision
			FROM materials m
			LEFT JOIN material_versions v ON v.id = m.current_version_id
			WHERE m.source_id = $1 AND m.external_key = $2
		`, *sourceIDPtr, in.ExternalKey).Scan(&existingID, &currentSHA, &currentRev)
	} else {
		err = tx.QueryRow(ctx, `
			SELECT m.id, COALESCE(v.blob_sha256, ''), m.revision
			FROM materials m
			LEFT JOIN material_versions v ON v.id = m.current_version_id
			WHERE m.source_id IS NULL AND m.external_key = $1
		`, in.ExternalKey).Scan(&existingID, &currentSHA, &currentRev)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, err
	}

	changed := errors.Is(err, pgx.ErrNoRows) || currentSHA != sha
	matID := existingID
	if matID == "" {
		matID = uuid.NewString()
		_, err = tx.Exec(ctx, `
			INSERT INTO materials (id, source_id, external_key, zone, exposure, viking_uri, revision)
			VALUES ($1, $2, $3, $4, 'active', $5, 1)
		`, matID, sourceIDPtr, in.ExternalKey, string(in.Zone), in.VikingURI)
		if err != nil {
			return nil, false, err
		}
		currentRev = 1
	}

	if changed {
		verID := uuid.NewString()
		_, err = tx.Exec(ctx, `
			INSERT INTO material_versions (id, material_id, blob_sha256, title, search_body, provenance_json, source_version, toc_json)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, verID, matID, sha, in.Title, in.BodyText, provBytes, in.SourceVersion, tocBytes)
		if err != nil {
			return nil, false, err
		}
		err = tx.QueryRow(ctx, `
			UPDATE materials
			SET current_version_id = $2,
			    viking_uri = $3,
			    zone = $4,
			    exposure = 'active',
			    revision = revision + 1,
			    updated_at = NOW()
			WHERE id = $1
			RETURNING revision
		`, matID, verID, in.VikingURI, string(in.Zone)).Scan(&currentRev)
		if err != nil {
			return nil, false, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	rec, err := s.GetMaterial(ctx, matID)
	return rec, changed, err
}

func (s *PGStore) GetMaterial(ctx context.Context, id string) (*MaterialRecord, error) {
	var rec MaterialRecord
	var sourceID *string
	var zone, exposure string
	var provBytes, tocBytes []byte
	err := s.pool.QueryRow(ctx, `
		SELECT m.id, m.source_id, m.external_key, m.zone, m.exposure, m.viking_uri,
		       COALESCE(m.current_version_id, ''), m.revision, m.updated_at,
		       v.blob_sha256, v.title, b.body_text, v.provenance_json, v.source_version, v.toc_json
		FROM materials m
		JOIN material_versions v ON v.id = m.current_version_id
		JOIN blobs b ON b.sha256 = v.blob_sha256
		WHERE m.id = $1
	`, id).Scan(
		&rec.ID, &sourceID, &rec.ExternalKey, &zone, &exposure, &rec.VikingURI,
		&rec.CurrentVersionID, &rec.Revision, &rec.UpdatedAt,
		&rec.BlobSHA256, &rec.Title, &rec.BodyText, &provBytes, &rec.SourceVersion, &tocBytes,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if sourceID != nil {
		rec.SourceID = *sourceID
	}
	rec.Zone = contracts.ContextZone(zone)
	rec.Exposure = contracts.ExposureState(exposure)
	_ = json.Unmarshal(provBytes, &rec.Provenance)
	_ = json.Unmarshal(tocBytes, &rec.TOC)
	return &rec, nil
}

func (s *PGStore) ListActiveMaterials(ctx context.Context, zones []contracts.ContextZone) ([]MaterialRecord, error) {
	zStrs := make([]string, 0, len(zones))
	for _, z := range zones {
		zStrs = append(zStrs, string(z))
	}
	if len(zStrs) == 0 {
		zStrs = []string{string(contracts.ZoneConfirmed), string(contracts.ZoneTeam)}
	}
	rows, err := s.pool.Query(ctx, `
		SELECT m.id, m.source_id, m.external_key, m.zone, m.exposure, m.viking_uri,
		       COALESCE(m.current_version_id, ''), m.revision, m.updated_at,
		       v.blob_sha256, v.title, b.body_text, v.provenance_json, v.source_version, v.toc_json
		FROM materials m
		JOIN material_versions v ON v.id = m.current_version_id
		JOIN blobs b ON b.sha256 = v.blob_sha256
		WHERE m.exposure = 'active' AND m.zone = ANY($1)
		ORDER BY m.updated_at DESC
	`, zStrs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MaterialRecord, 0)
	for rows.Next() {
		var rec MaterialRecord
		var sourceID *string
		var zone, exposure string
		var provBytes, tocBytes []byte
		if err := rows.Scan(
			&rec.ID, &sourceID, &rec.ExternalKey, &zone, &exposure, &rec.VikingURI,
			&rec.CurrentVersionID, &rec.Revision, &rec.UpdatedAt,
			&rec.BlobSHA256, &rec.Title, &rec.BodyText, &provBytes, &rec.SourceVersion, &tocBytes,
		); err != nil {
			return nil, err
		}
		if sourceID != nil {
			rec.SourceID = *sourceID
		}
		rec.Zone = contracts.ContextZone(zone)
		rec.Exposure = contracts.ExposureState(exposure)
		_ = json.Unmarshal(provBytes, &rec.Provenance)
		_ = json.Unmarshal(tocBytes, &rec.TOC)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *PGStore) RevokeMaterial(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE materials SET exposure = 'revoked', revision = revision + 1, updated_at = NOW()
		WHERE id = $1
	`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PGStore) SearchMaterials(ctx context.Context, q SearchQuery) ([]SearchHit, error) {
	limit := q.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	query := strings.TrimSpace(q.Query)
	if query == "" {
		return []SearchHit{}, nil
	}
	likePattern := "%" + query + "%"

	rows, err := s.pool.Query(ctx, `
		SELECT m.id, m.external_key, m.zone, m.viking_uri, v.title,
		       LEFT(b.body_text, 400) AS snippet,
		       v.blob_sha256, v.source_version,
		       (
		         CASE WHEN m.external_key ILIKE $2 OR v.title ILIKE $2 THEN 10.0 ELSE 0.0 END
		         + COALESCE(ts_rank_cd(v.search_vec, plainto_tsquery('russian', $1)), 0.0) * 5.0
		         + GREATEST(similarity(v.title, $1), similarity(m.external_key, $1)) * 3.0
		       ) AS score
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
		LIMIT $5
	`, query, likePattern, string(q.Zone), q.SourceKind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hits := make([]SearchHit, 0)
	for rows.Next() {
		var h SearchHit
		var zone string
		if err := rows.Scan(
			&h.MaterialID, &h.ExternalKey, &zone, &h.VikingURI, &h.Title,
			&h.Snippet, &h.BlobSHA256, &h.SourceVersion, &h.Score,
		); err != nil {
			return nil, err
		}
		h.Zone = contracts.ContextZone(zone)
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

func (s *PGStore) UpsertSpec(ctx context.Context, slug, title, materialID, sha256Hex string) (*SpecRecord, bool, error) {
	var matPtr *string
	if materialID != "" {
		matPtr = &materialID
	}
	var existingID, existingSHA string
	err := s.pool.QueryRow(ctx, `SELECT id, current_sha256 FROM specs WHERE slug = $1`, slug).Scan(&existingID, &existingSHA)
	if errors.Is(err, pgx.ErrNoRows) {
		id := uuid.NewString()
		_, err = s.pool.Exec(ctx, `
			INSERT INTO specs (id, slug, title, source_material_id, current_sha256, status, revision)
			VALUES ($1, $2, $3, $4, $5, 'draft', 1)
		`, id, slug, title, matPtr, sha256Hex)
		if err != nil {
			return nil, false, err
		}
		rec, err := s.GetSpecBySlug(ctx, slug)
		return rec, true, err
	}
	if err != nil {
		return nil, false, err
	}

	changed := existingSHA != sha256Hex
	if changed {
		_, err = s.pool.Exec(ctx, `
			UPDATE specs
			SET title = $2,
			    source_material_id = COALESCE($3, source_material_id),
			    current_sha256 = $4,
			    revision = revision + 1,
			    updated_at = NOW()
			WHERE slug = $1
		`, slug, title, matPtr, sha256Hex)
		if err != nil {
			return nil, false, err
		}
	}
	rec, err := s.GetSpecBySlug(ctx, slug)
	return rec, changed, err
}

func (s *PGStore) GetSpecBySlug(ctx context.Context, slug string) (*SpecRecord, error) {
	var rec SpecRecord
	var matID, appSHA, appBy *string
	var status string
	var body *string
	err := s.pool.QueryRow(ctx, `
		SELECT sp.id, sp.slug, sp.title, sp.source_material_id, sp.current_sha256, sp.status,
		       sp.approved_sha256, sp.approved_by, sp.approved_at, sp.revision, sp.updated_at,
		       b.body_text
		FROM specs sp
		LEFT JOIN materials m ON m.id = sp.source_material_id
		LEFT JOIN material_versions v ON v.id = m.current_version_id
		LEFT JOIN blobs b ON b.sha256 = v.blob_sha256
		WHERE sp.slug = $1
	`, slug).Scan(
		&rec.ID, &rec.Slug, &rec.Title, &matID, &rec.CurrentSHA256, &status,
		&appSHA, &appBy, &rec.ApprovedAt, &rec.Revision, &rec.UpdatedAt, &body,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if matID != nil {
		rec.SourceMaterialID = *matID
	}
	if appSHA != nil {
		rec.ApprovedSHA256 = *appSHA
	}
	if appBy != nil {
		rec.ApprovedBy = *appBy
	}
	if body != nil {
		rec.BodyText = *body
	}
	rec.Status = contracts.SpecStatus(status)
	return &rec, nil
}

func (s *PGStore) ListSpecs(ctx context.Context) ([]SpecRecord, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, slug, title, source_material_id, current_sha256, status,
		       approved_sha256, approved_by, approved_at, revision, updated_at
		FROM specs ORDER BY updated_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SpecRecord, 0)
	for rows.Next() {
		var rec SpecRecord
		var matID, appSHA, appBy *string
		var status string
		if err := rows.Scan(
			&rec.ID, &rec.Slug, &rec.Title, &matID, &rec.CurrentSHA256, &status,
			&appSHA, &appBy, &rec.ApprovedAt, &rec.Revision, &rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if matID != nil {
			rec.SourceMaterialID = *matID
		}
		if appSHA != nil {
			rec.ApprovedSHA256 = *appSHA
		}
		if appBy != nil {
			rec.ApprovedBy = *appBy
		}
		rec.Status = contracts.SpecStatus(status)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *PGStore) ApproveSpec(ctx context.Context, slug, expectedSHA256 string, expectedRevision int64, approverID string) (*SpecRecord, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE specs
		SET status = 'approved',
		    approved_sha256 = current_sha256,
		    approved_by = $4,
		    approved_at = NOW(),
		    revision = revision + 1,
		    updated_at = NOW()
		WHERE slug = $1 AND current_sha256 = $2 AND revision = $3
	`, slug, expectedSHA256, expectedRevision, approverID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.GetSpecBySlug(ctx, slug); errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, ErrConflict
	}
	return s.GetSpecBySlug(ctx, slug)
}

func (s *PGStore) CreateProposal(ctx context.Context, specID, authorID string, kind contracts.ProposalKind, title, body string) (*ProposalRecord, error) {
	sha := HashBytes([]byte(body))
	id := uuid.NewString()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		INSERT INTO blobs (sha256, content_type, byte_size, body_text)
		VALUES ($1, 'text/markdown', $2, $3)
		ON CONFLICT (sha256) DO NOTHING
	`, sha, len(body), body)
	if err != nil {
		return nil, err
	}

	var specPtr *string
	if specID != "" {
		specPtr = &specID
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO proposals (id, spec_id, author_actor_id, kind, title, blob_sha256, status)
		VALUES ($1, $2, $3, $4, $5, $6, 'pending')
	`, id, specPtr, authorID, string(kind), title, sha)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetProposal(ctx, id)
}

func (s *PGStore) GetProposal(ctx context.Context, id string) (*ProposalRecord, error) {
	var p ProposalRecord
	var specID, revBy, pubMatID *string
	var kind, status string
	err := s.pool.QueryRow(ctx, `
		SELECT pr.id, pr.spec_id, pr.author_actor_id, pr.kind, pr.title, pr.blob_sha256,
		       b.body_text, pr.status, pr.reviewed_by, pr.reviewed_at, pr.published_material_id, pr.created_at
		FROM proposals pr
		JOIN blobs b ON b.sha256 = pr.blob_sha256
		WHERE pr.id = $1
	`, id).Scan(
		&p.ID, &specID, &p.AuthorActorID, &kind, &p.Title, &p.BlobSHA256,
		&p.BodyText, &status, &revBy, &p.ReviewedAt, &pubMatID, &p.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if specID != nil {
		p.SpecID = *specID
	}
	if revBy != nil {
		p.ReviewedBy = *revBy
	}
	if pubMatID != nil {
		p.PublishedMaterialID = *pubMatID
	}
	p.Kind = contracts.ProposalKind(kind)
	p.Status = contracts.ProposalStatus(status)
	return &p, nil
}

func (s *PGStore) ListProposals(ctx context.Context, status contracts.ProposalStatus) ([]ProposalRecord, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT pr.id, pr.spec_id, pr.author_actor_id, pr.kind, pr.title, pr.blob_sha256,
		       b.body_text, pr.status, pr.reviewed_by, pr.reviewed_at, pr.published_material_id, pr.created_at
		FROM proposals pr
		JOIN blobs b ON b.sha256 = pr.blob_sha256
		WHERE ($1 = '' OR pr.status = $1)
		ORDER BY pr.created_at DESC
	`, string(status))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ProposalRecord, 0)
	for rows.Next() {
		var p ProposalRecord
		var specID, revBy, pubMatID *string
		var kind, st string
		if err := rows.Scan(
			&p.ID, &specID, &p.AuthorActorID, &kind, &p.Title, &p.BlobSHA256,
			&p.BodyText, &st, &revBy, &p.ReviewedAt, &pubMatID, &p.CreatedAt,
		); err != nil {
			return nil, err
		}
		if specID != nil {
			p.SpecID = *specID
		}
		if revBy != nil {
			p.ReviewedBy = *revBy
		}
		if pubMatID != nil {
			p.PublishedMaterialID = *pubMatID
		}
		p.Kind = contracts.ProposalKind(kind)
		p.Status = contracts.ProposalStatus(st)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PGStore) ApproveProposal(ctx context.Context, id, expectedSHA256, reviewerID, publishedMaterialID string) (*ProposalRecord, error) {
	var pubPtr *string
	if publishedMaterialID != "" {
		pubPtr = &publishedMaterialID
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE proposals
		SET status = 'approved',
		    reviewed_by = $3,
		    reviewed_at = NOW(),
		    published_material_id = $4
		WHERE id = $1 AND blob_sha256 = $2 AND status = 'pending'
	`, id, expectedSHA256, reviewerID, pubPtr)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.GetProposal(ctx, id); errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, ErrConflict
	}
	return s.GetProposal(ctx, id)
}

func (s *PGStore) RejectProposal(ctx context.Context, id, expectedSHA256, reviewerID string) (*ProposalRecord, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE proposals
		SET status = 'rejected',
		    reviewed_by = $3,
		    reviewed_at = NOW()
		WHERE id = $1 AND blob_sha256 = $2 AND status = 'pending'
	`, id, expectedSHA256, reviewerID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.GetProposal(ctx, id); errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, ErrConflict
	}
	return s.GetProposal(ctx, id)
}

func (s *PGStore) RecordAdmission(ctx context.Context, adm contracts.Admission) (*contracts.Admission, error) {
	if adm.ID == "" {
		adm.ID = uuid.NewString()
	}
	if adm.CreatedAt.IsZero() {
		adm.CreatedAt = time.Now().UTC()
	}
	checksBytes, err := json.Marshal(adm.Checks)
	if err != nil {
		return nil, err
	}
	var specPtr *string
	if adm.SpecID != "" {
		specPtr = &adm.SpecID
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO admissions (id, session_id, actor_id, repo_name, branch_name, commit_sha, spec_id, spec_sha256, checks_passed, checks_summary_json, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`, adm.ID, adm.SessionID, adm.ActorID, adm.RepoName, adm.BranchName, adm.CommitSHA, specPtr, adm.SpecSHA256, adm.ChecksPassed, checksBytes, adm.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &adm, nil
}

func (s *PGStore) ListAdmissions(ctx context.Context, specID string, limit int) ([]contracts.Admission, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, session_id, actor_id, repo_name, branch_name, commit_sha, COALESCE(spec_id, ''),
		       spec_sha256, checks_passed, checks_summary_json, created_at
		FROM admissions
		WHERE ($1 = '' OR spec_id = $1)
		ORDER BY created_at DESC
		LIMIT $2
	`, specID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]contracts.Admission, 0)
	for rows.Next() {
		var adm contracts.Admission
		var checksBytes []byte
		if err := rows.Scan(
			&adm.ID, &adm.SessionID, &adm.ActorID, &adm.RepoName, &adm.BranchName,
			&adm.CommitSHA, &adm.SpecID, &adm.SpecSHA256, &adm.ChecksPassed, &checksBytes, &adm.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(checksBytes, &adm.Checks)
		out = append(out, adm)
	}
	return out, rows.Err()
}

func (s *PGStore) ListAdmissionsBySpec(ctx context.Context, specID string, limit int) ([]contracts.Admission, error) {
	return s.ListAdmissions(ctx, specID, limit)
}

func (s *PGStore) AppendEvent(ctx context.Context, ev contracts.Event) (contracts.Event, error) {
	payloadBytes, err := json.Marshal(ev.Payload)
	if err != nil {
		return ev, err
	}
	var specPtr *string
	if ev.SpecID != "" {
		specPtr = &ev.SpecID
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO events (kind, entity_id, spec_id, revision, summary, payload_json)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING seq, created_at
	`, string(ev.Kind), ev.EntityID, specPtr, ev.Revision, ev.Summary, payloadBytes).Scan(&ev.Seq, &ev.CreatedAt)
	return ev, err
}

func (s *PGStore) ListEventsSince(ctx context.Context, sinceSeq int64, limit int) ([]contracts.Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT seq, kind, entity_id, COALESCE(spec_id, ''), revision, summary, payload_json, created_at
		FROM events
		WHERE seq > $1
		ORDER BY seq ASC
		LIMIT $2
	`, sinceSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]contracts.Event, 0)
	for rows.Next() {
		var ev contracts.Event
		var kind string
		var payloadBytes []byte
		if err := rows.Scan(&ev.Seq, &kind, &ev.EntityID, &ev.SpecID, &ev.Revision, &ev.Summary, &payloadBytes, &ev.CreatedAt); err != nil {
			return nil, err
		}
		ev.Kind = contracts.EventKind(kind)
		_ = json.Unmarshal(payloadBytes, &ev.Payload)
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *PGStore) SubscribeEvents(ctx context.Context) (<-chan int64, func(), error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, nil, err
	}
	if _, err := conn.Exec(ctx, "LISTEN sdd_events"); err != nil {
		conn.Release()
		return nil, nil, fmt.Errorf("listen sdd_events: %w", err)
	}

	ch := make(chan int64, 64)
	subCtx, cancel := context.WithCancel(ctx)
	go func() {
		defer close(ch)
		defer conn.Release()
		for {
			notif, err := conn.Conn().WaitForNotification(subCtx)
			if err != nil {
				return
			}
			seq, parseErr := strconv.ParseInt(notif.Payload, 10, 64)
			if parseErr != nil {
				continue
			}
			select {
			case ch <- seq:
			case <-subCtx.Done():
				return
			}
		}
	}()
	return ch, cancel, nil
}

func (s *PGStore) InsertAuditEvents(ctx context.Context, events []contracts.AuditEvent) error {
	if len(events) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, ev := range events {
		at := ev.OccurredAt
		if at.IsZero() {
			at = time.Now().UTC()
		}
		batch.Queue(`
			INSERT INTO audit_events (
				occurred_at, actor_id, agent_kind, session_id, phase, hook_event,
				tool_name, decision, reason, file_path, file_sha256, command_sha256, duration_ms
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		`, at, ev.ActorID, ev.AgentKind, ev.SessionID, string(ev.Phase), ev.HookEvent,
			ev.ToolName, ev.Decision, ev.Reason, ev.FilePath, ev.FileSHA256, ev.CommandSHA256, ev.DurationMS)
	}
	br := s.pool.SendBatch(ctx, batch)
	defer func() { _ = br.Close() }()
	for range events {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

func (s *PGStore) ListAuditEvents(ctx context.Context, filter AuditFilter) ([]contracts.AuditEvent, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.pool.Query(ctx, `
		SELECT occurred_at, actor_id, agent_kind, session_id, phase, hook_event,
		       COALESCE(tool_name, ''), decision, COALESCE(reason, ''),
		       COALESCE(file_path, ''), COALESCE(file_sha256, ''), COALESCE(command_sha256, ''), duration_ms
		FROM audit_events
		WHERE ($1 = '' OR session_id = $1)
		  AND ($2 = '' OR LOWER(decision) = LOWER($2))
		ORDER BY occurred_at DESC, id DESC
		LIMIT $3
	`, filter.SessionID, filter.Decision, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]contracts.AuditEvent, 0)
	for rows.Next() {
		var ev contracts.AuditEvent
		var phase string
		if err := rows.Scan(
			&ev.OccurredAt, &ev.ActorID, &ev.AgentKind, &ev.SessionID, &phase, &ev.HookEvent,
			&ev.ToolName, &ev.Decision, &ev.Reason, &ev.FilePath, &ev.FileSHA256, &ev.CommandSHA256, &ev.DurationMS,
		); err != nil {
			return nil, err
		}
		ev.Phase = contracts.SDDPhase(phase)
		out = append(out, ev)
	}
	return out, rows.Err()
}
