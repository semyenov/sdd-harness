package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store/dbgen"
)

// PGStore реализует Repository поверх PostgreSQL 17 (pgx/v5 + LISTEN/NOTIFY).
type PGStore struct {
	pool           *pgxpool.Pool
	q              *dbgen.Queries
	fanout         *pgEventFanout
	nowFn          func() time.Time
	pinMu          sync.Mutex
	handoffMu      sync.Mutex
	activePins     map[string]int64
	pinRefCount    map[string]int
	nextPinID      int64
	beforeCommitFn func(ctx context.Context) error // тестовый хук для паузы и инъекции сбоев
}

// NewPGStore оборачивает инициализированный pgxpool.Pool.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{
		pool:        pool,
		q:           dbgen.New(pool),
		fanout:      newPGEventFanout(pool),
		activePins:  make(map[string]int64),
		pinRefCount: make(map[string]int),
	}
}

// Close останавливает фоновый fan-out брокер событий.
func (s *PGStore) Close() {
	if s != nil && s.fanout != nil {
		s.fanout.Close()
	}
}

// Pool предоставляет базовый pgxpool для подключения воркеров River.
func (s *PGStore) Pool() *pgxpool.Pool {
	return s.pool
}

func (s *PGStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *PGStore) UpsertActor(ctx context.Context, actor Actor) error {
	return s.q.UpsertActor(ctx, dbgen.UpsertActorParams{
		ID:        actor.ID,
		Name:      actor.Name,
		Role:      string(actor.Role),
		TokenHash: actor.TokenHash,
		Active:    actor.Active,
	})
}

func (s *PGStore) GetActorByTokenHash(ctx context.Context, tokenHash string) (*Actor, error) {
	row, err := s.q.GetActorByTokenHash(ctx, tokenHash)
	if err != nil {
		return nil, missing(err)
	}
	return &Actor{
		ID:        row.ID,
		Name:      row.Name,
		Role:      contracts.Role(row.Role),
		TokenHash: row.TokenHash,
		Active:    row.Active,
		CreatedAt: row.CreatedAt,
	}, nil
}

func (s *PGStore) UpsertSource(ctx context.Context, src Source) error {
	if src.ID == "" {
		src.ID = uuid.NewString()
	}
	cfgBytes, err := json.Marshal(src.Config)
	if err != nil {
		return err
	}
	return s.q.UpsertSource(ctx, dbgen.UpsertSourceParams{
		ID:         src.ID,
		Kind:       src.Kind,
		Name:       src.Name,
		ConfigJson: cfgBytes,
		Enabled:    src.Enabled,
	})
}

func (s *PGStore) GetSourceByName(ctx context.Context, name string) (*Source, error) {
	row, err := s.q.GetSourceByName(ctx, name)
	if err != nil {
		return nil, missing(err)
	}
	return sourceFromRow(row.ID, row.Kind, row.Name, row.ConfigJson, row.LastSyncedAt, row.LastError, row.Enabled), nil
}

func (s *PGStore) ListSources(ctx context.Context) ([]Source, error) {
	rows, err := s.q.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(rows))
	for _, row := range rows {
		out = append(out, *sourceFromRow(row.ID, row.Kind, row.Name, row.ConfigJson, row.LastSyncedAt, row.LastError, row.Enabled))
	}
	return out, nil
}

func (s *PGStore) RecordSourceSyncResult(ctx context.Context, sourceID string, syncErr string) error {
	if syncErr == "" {
		return s.q.RecordSourceSyncSuccess(ctx, sourceID)
	}
	return s.q.RecordSourceSyncError(ctx, dbgen.RecordSourceSyncErrorParams{
		ID:        sourceID,
		LastError: &syncErr,
	})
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
	q := s.q.WithTx(tx)

	if err := q.InsertBlob(ctx, dbgen.InsertBlobParams{
		Sha256:      sha,
		ContentType: contentType,
		ByteSize:    int64(len(in.BodyText)),
		BodyText:    in.BodyText,
	}); err != nil {
		return nil, false, err
	}

	var sourceIDPtr *string
	if in.SourceID != "" {
		sourceIDPtr = &in.SourceID
	}
	if err := q.LockMaterialKey(ctx, in.ExternalKey); err != nil {
		return nil, false, err
	}

	var existingID, currentSHA string
	var currentRev int64
	if sourceIDPtr != nil {
		row, err := q.GetMaterialBySourceAndKey(ctx, dbgen.GetMaterialBySourceAndKeyParams{
			SourceID:    sourceIDPtr,
			ExternalKey: in.ExternalKey,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, false, err
		}
		if err == nil {
			existingID, currentSHA, currentRev = row.ID, row.BlobSha256, row.Revision
		} else {
			err = pgx.ErrNoRows
		}
		changed, matID, _, err := s.writeMaterial(ctx, tx, q, err, existingID, currentSHA, currentRev, sha, sourceIDPtr, in, provBytes, tocBytes)
		if err != nil {
			return nil, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, false, err
		}
		rec, err := s.GetMaterial(ctx, matID)
		return rec, changed, err
	}

	row, err := q.GetMaterialByExternalKey(ctx, in.ExternalKey)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, err
	}
	if err == nil {
		existingID, currentSHA, currentRev = row.ID, row.BlobSha256, row.Revision
	} else {
		err = pgx.ErrNoRows
	}
	changed, matID, _, err := s.writeMaterial(ctx, tx, q, err, existingID, currentSHA, currentRev, sha, nil, in, provBytes, tocBytes)
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	rec, err := s.GetMaterial(ctx, matID)
	return rec, changed, err
}

func resolveMaterialTiers(in UpsertMaterialInput) (string, string) {
	l0, l1 := strings.TrimSpace(in.AbstractL0), strings.TrimSpace(in.OverviewL1)
	if l0 == "" || l1 == "" {
		detL0, detL1 := ExtractDeterministicTiers(in.Title, in.BodyText, in.TOC)
		if l0 == "" {
			l0 = detL0
		}
		if l1 == "" {
			l1 = detL1
		}
	}
	return l0, l1
}

func (s *PGStore) writeMaterial(ctx context.Context, tx pgx.Tx, q *dbgen.Queries, lookupErr error, existingID, currentSHA string, currentRev int64, sha string, sourceID *string, in UpsertMaterialInput, provBytes, tocBytes []byte) (bool, string, int64, error) {
	changed := errors.Is(lookupErr, pgx.ErrNoRows) || currentSHA != sha
	matID := existingID
	if matID == "" {
		matID = uuid.NewString()
		if err := q.InsertMaterial(ctx, dbgen.InsertMaterialParams{
			ID:          matID,
			SourceID:    sourceID,
			ExternalKey: in.ExternalKey,
			Zone:        string(in.Zone),
			VikingUri:   in.VikingURI,
		}); err != nil {
			return false, "", 0, err
		}
		currentRev = 1
	}
	if changed {
		verID := uuid.NewString()
		if err := q.InsertMaterialVersion(ctx, dbgen.InsertMaterialVersionParams{
			ID:             verID,
			MaterialID:     matID,
			BlobSha256:     sha,
			Title:          in.Title,
			SearchBody:     in.BodyText,
			ProvenanceJson: provBytes,
			SourceVersion:  in.SourceVersion,
			TocJson:        tocBytes,
		}); err != nil {
			return false, "", 0, err
		}
		l0, l1 := resolveMaterialTiers(in)
		if _, err := tx.Exec(ctx, `UPDATE material_versions SET abstract_l0 = $1, overview_l1 = $2 WHERE id = $3`, l0, l1, verID); err != nil {
			return false, "", 0, err
		}
		rev, err := q.UpdateMaterialCurrentVersion(ctx, dbgen.UpdateMaterialCurrentVersionParams{
			ID:               matID,
			CurrentVersionID: &verID,
			VikingUri:        in.VikingURI,
			Zone:             string(in.Zone),
		})
		if err != nil {
			return false, "", 0, err
		}
		currentRev = rev
	}
	return changed, matID, currentRev, nil
}

func (s *PGStore) GetMaterial(ctx context.Context, id string) (*MaterialRecord, error) {
	row, err := s.q.GetMaterial(ctx, id)
	if err != nil {
		return nil, missing(err)
	}
	return materialRecord(row.ID, row.SourceID, row.ExternalKey, row.Zone, row.Exposure, row.VikingUri, row.CurrentVersionID, row.Revision, row.UpdatedAt, row.BlobSha256, row.Title, row.BodyText, row.SourceVersion, row.ProvenanceJson, row.TocJson), nil
}

func (s *PGStore) ListActiveMaterials(ctx context.Context, zones []contracts.ContextZone) ([]MaterialRecord, error) {
	zStrs := make([]string, 0, len(zones))
	for _, z := range zones {
		zStrs = append(zStrs, string(z))
	}
	if len(zStrs) == 0 {
		zStrs = []string{string(contracts.ZoneConfirmed), string(contracts.ZoneTeam)}
	}
	rows, err := s.q.ListActiveMaterials(ctx, zStrs)
	if err != nil {
		return nil, err
	}
	out := make([]MaterialRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, *materialRecord(row.ID, row.SourceID, row.ExternalKey, row.Zone, row.Exposure, row.VikingUri, row.CurrentVersionID, row.Revision, row.UpdatedAt, row.BlobSha256, row.Title, row.BodyText, row.SourceVersion, row.ProvenanceJson, row.TocJson))
	}
	return out, nil
}

func (s *PGStore) RevokeMaterial(ctx context.Context, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var currentVerID string
	if err := tx.QueryRow(ctx, `
		UPDATE materials
		SET exposure = 'revoked', revision = revision + 1, updated_at = NOW()
		WHERE id = $1
		RETURNING COALESCE(current_version_id, '')
	`, id).Scan(&currentVerID); err != nil {
		return missing(err)
	}

	var blobSHA string
	if currentVerID != "" {
		_ = tx.QueryRow(ctx, `SELECT COALESCE(blob_sha256, '') FROM material_versions WHERE id = $1`, currentVerID).Scan(&blobSHA)
	}

	rows, err := tx.Query(ctx, `
		UPDATE uri_ownership
		SET desired_generation = desired_generation + 1,
		    publication_status = 'pending_delete',
		    last_error = '',
		    updated_at = NOW()
		WHERE material_id = $1
		RETURNING viking_uri, desired_generation
	`, id)
	if err != nil {
		return err
	}
	type ownedRevoke struct {
		uri string
		gen int64
	}
	var owned []ownedRevoke
	for rows.Next() {
		var r ownedRevoke
		if err := rows.Scan(&r.uri, &r.gen); err != nil {
			rows.Close()
			return err
		}
		owned = append(owned, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, o := range owned {
		if _, err := tx.Exec(ctx, `
			UPDATE publication_intents
			SET status = 'superseded', updated_at = NOW()
			WHERE viking_uri = $1 AND status IN ('pending', 'degraded', 'pending_delete')
		`, o.uri); err != nil {
			return err
		}
		intentID := uuid.NewString()
		tKey := fmt.Sprintf("revoke:%s:%d", id, o.gen)
		if _, err := tx.Exec(ctx, `
			INSERT INTO publication_intents (id, transition_key, viking_uri, material_id, material_version_id, blob_sha256, generation, status, attempts, last_error, created_at, updated_at)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7, 'pending_delete', 0, '', NOW(), NOW())
			ON CONFLICT (transition_key) DO NOTHING
		`, intentID, tKey, o.uri, id, currentVerID, blobSHA, o.gen); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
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
	rows, err := s.q.SearchMaterials(ctx, dbgen.SearchMaterialsParams{
		PlaintoTsquery: query,
		ExternalKey:    "%" + query + "%",
		Column3:        string(q.Zone),
		Column4:        q.SourceKind,
		Limit:          int32(limit),
	})
	if err != nil {
		return nil, err
	}
	hits := make([]SearchHit, 0, len(rows))
	for _, row := range rows {
		hits = append(hits, SearchHit{
			MaterialID:    row.MaterialID,
			ExternalKey:   row.ExternalKey,
			Zone:          contracts.ContextZone(row.Zone),
			VikingURI:     row.VikingUri,
			Title:         row.Title,
			Snippet:       row.Snippet,
			BlobSHA256:    row.BlobSha256,
			SourceVersion: row.SourceVersion,
			Score:         row.Score,
		})
	}
	return hits, nil
}

func (s *PGStore) UpsertSpec(ctx context.Context, slug, title, materialID, sha256Hex string) (*SpecRecord, bool, error) {
	return s.UpsertSpecForRepo(ctx, "", slug, title, materialID, sha256Hex, "internal")
}

func (s *PGStore) GetSpecBySlug(ctx context.Context, slug string) (*SpecRecord, error) {
	return s.GetSpecByRepoSlug(ctx, "", slug)
}

func (s *PGStore) ListSpecs(ctx context.Context) ([]SpecRecord, error) {
	return s.ListSpecsByRepo(ctx, "")
}

func (s *PGStore) ApproveSpec(ctx context.Context, slug, expectedSHA256 string, expectedRevision int64, approverID string) (*SpecRecord, error) {
	return s.ApproveSpecForRepo(ctx, "", slug, expectedSHA256, expectedRevision, approverID)
}

func (s *PGStore) CreateProposal(ctx context.Context, specID, authorID string, kind contracts.ProposalKind, title, body string, taskUUID ...string) (*ProposalRecord, error) {
	return s.CreateProposalForRepo(ctx, "", specID, authorID, kind, title, body, taskUUID...)
}

func (s *PGStore) CreateProposalForRepo(ctx context.Context, repoName, specID, authorID string, kind contracts.ProposalKind, title, body string, taskUUID ...string) (*ProposalRecord, error) {
	sha := HashBytes([]byte(body))
	id := uuid.NewString()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	if err := q.InsertBlob(ctx, dbgen.InsertBlobParams{
		Sha256:      sha,
		ContentType: "text/markdown",
		ByteSize:    int64(len(body)),
		BodyText:    body,
	}); err != nil {
		return nil, err
	}
	origin := ""
	if len(taskUUID) > 0 {
		origin = taskUUID[0]
	}
	var specPtr *string
	if specID != "" {
		specPtr = &specID
	}
	authorKind, authorAgent := ProposalExecutorFromContext(ctx)
	if err := q.InsertProposal(ctx, dbgen.InsertProposalParams{
		TaskUuid:      origin,
		ID:            id,
		RepoName:      strings.TrimSpace(repoName),
		SpecID:        specPtr,
		AuthorActorID: authorID,
		AuthorKind:    authorKind,
		AuthorAgent:   authorAgent,
		Kind:          string(kind),
		Title:         title,
		BlobSha256:    sha,
	}); err != nil {
		if isForeignKeyViolation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetProposal(ctx, id)
}

func (s *PGStore) GetProposal(ctx context.Context, id string) (*ProposalRecord, error) {
	row, err := s.q.GetProposal(ctx, id)
	if err != nil {
		return nil, missing(err)
	}
	return proposalRecord(row.RejectionReason, row.TaskUuid, row.ID, row.RepoName, row.SpecID, row.AuthorActorID, row.AuthorKind, row.AuthorAgent, row.Kind, row.Title, row.BlobSha256, row.BodyText, row.Status, row.ReviewedBy, row.ReviewedAt, row.PublishedMaterialID, row.CreatedAt), nil
}

func (s *PGStore) ListProposals(ctx context.Context, status contracts.ProposalStatus) ([]ProposalRecord, error) {
	return s.ListProposalsFiltered(ctx, ProposalFilter{Status: status})
}

func (s *PGStore) ListProposalsFiltered(ctx context.Context, filter ProposalFilter) ([]ProposalRecord, error) {
	rows, err := s.q.ListProposals(ctx, dbgen.ListProposalsParams{
		Status:   string(filter.Status),
		RepoName: strings.TrimSpace(filter.RepoName),
	})
	if err != nil {
		return nil, err
	}
	out := make([]ProposalRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, *proposalRecord(row.RejectionReason, row.TaskUuid, row.ID, row.RepoName, row.SpecID, row.AuthorActorID, row.AuthorKind, row.AuthorAgent, row.Kind, row.Title, row.BlobSha256, row.BodyText, row.Status, row.ReviewedBy, row.ReviewedAt, row.PublishedMaterialID, row.CreatedAt))
	}
	return out, nil
}

func (s *PGStore) ApproveProposal(ctx context.Context, id, expectedSHA256, reviewerID, publishedMaterialID string) (*ProposalRecord, error) {
	var pubPtr *string
	if publishedMaterialID != "" {
		pubPtr = &publishedMaterialID
	}
	n, err := s.q.ApproveProposal(ctx, dbgen.ApproveProposalParams{
		ID:                  id,
		BlobSha256:          expectedSHA256,
		ReviewedBy:          &reviewerID,
		PublishedMaterialID: pubPtr,
	})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if _, err := s.GetProposal(ctx, id); errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, ErrConflict
	}
	return s.GetProposal(ctx, id)
}

func (s *PGStore) RejectProposal(ctx context.Context, id, expectedSHA256, reviewerID string, reason ...string) (*ProposalRecord, error) {
	why := ""
	if len(reason) > 0 {
		why = reason[0]
	}
	n, err := s.q.RejectProposal(ctx, dbgen.RejectProposalParams{
		ID:              id,
		BlobSha256:      expectedSHA256,
		ReviewedBy:      &reviewerID,
		RejectionReason: why,
	})
	if err != nil {
		return nil, err
	}
	if n == 0 {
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
	var taskPtr *uuid.UUID
	if tid := strings.TrimSpace(adm.TaskID); tid != "" {
		parsed, pErr := uuid.Parse(tid)
		if pErr != nil {
			return nil, fmt.Errorf("invalid admission task_id: %w", ErrNotFound)
		}
		adm.TaskID = parsed.String()
		taskPtr = &parsed
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO admissions (
			id, session_id, actor_id, repo_name, branch_name, commit_sha,
			spec_id, spec_sha256, checks_passed, checks_summary_json, task_id, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, adm.ID, adm.SessionID, adm.ActorID, adm.RepoName, adm.BranchName, adm.CommitSHA,
		specPtr, adm.SpecSHA256, adm.ChecksPassed, checksBytes, taskPtr, adm.CreatedAt,
	)
	if err != nil {
		if isForeignKeyViolation(err) {
			return nil, fmt.Errorf("referenced actor, spec, or task: %w", ErrNotFound)
		}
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
		SELECT id, COALESCE(task_id::text, ''), session_id, actor_id, repo_name, branch_name, commit_sha,
		       COALESCE(spec_id, ''), spec_sha256, checks_passed, checks_summary_json, created_at
		FROM admissions
		WHERE ($1 = '' OR spec_id = $1)
		ORDER BY created_at DESC, id DESC
		LIMIT $2
	`, specID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]contracts.Admission, 0)
	for rows.Next() {
		var adm contracts.Admission
		var checksRaw []byte
		if err := rows.Scan(
			&adm.ID, &adm.TaskID, &adm.SessionID, &adm.ActorID, &adm.RepoName,
			&adm.BranchName, &adm.CommitSHA, &adm.SpecID, &adm.SpecSHA256,
			&adm.ChecksPassed, &checksRaw, &adm.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(checksRaw, &adm.Checks)
		out = append(out, adm)
	}
	return out, rows.Err()
}

func (s *PGStore) ListAdmissionsBySpec(ctx context.Context, specID string, limit int) ([]contracts.Admission, error) {
	return s.ListAdmissions(ctx, specID, limit)
}

func (s *PGStore) AppendEvent(ctx context.Context, ev contracts.Event) (contracts.Event, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ev, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	inserted, err := s.appendEventTx(ctx, tx, ev, "")
	if err != nil {
		return ev, err
	}
	if s.beforeCommitFn != nil {
		if err := s.beforeCommitFn(ctx); err != nil {
			return ev, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return ev, err
	}
	return inserted, nil
}

func (s *PGStore) ListEventsSince(ctx context.Context, sinceSeq int64, limit int) ([]contracts.Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.q.ListEventsSince(ctx, dbgen.ListEventsSinceParams{Seq: sinceSeq, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]contracts.Event, 0, len(rows))
	for _, row := range rows {
		ev := contracts.Event{
			Seq:       row.Seq,
			Kind:      contracts.EventKind(row.Kind),
			EntityID:  row.EntityID,
			SpecID:    row.SpecID,
			Revision:  row.Revision,
			Summary:   row.Summary,
			CreatedAt: row.CreatedAt,
		}
		_ = json.Unmarshal(row.PayloadJson, &ev.Payload)
		out = append(out, ev)
	}
	return out, nil
}

func (s *PGStore) ListEventsBefore(ctx context.Context, beforeSeq int64, limit int) ([]contracts.Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.q.ListEventsBefore(ctx, dbgen.ListEventsBeforeParams{Column1: beforeSeq, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]contracts.Event, 0, len(rows))
	for _, row := range rows {
		ev := contracts.Event{
			Seq:       row.Seq,
			Kind:      contracts.EventKind(row.Kind),
			EntityID:  row.EntityID,
			SpecID:    row.SpecID,
			Revision:  row.Revision,
			Summary:   row.Summary,
			CreatedAt: row.CreatedAt,
		}
		_ = json.Unmarshal(row.PayloadJson, &ev.Payload)
		out = append(out, ev)
	}
	return out, nil
}

func (s *PGStore) SubscribeEvents(ctx context.Context) (<-chan int64, func(), error) {
	if s == nil || s.fanout == nil {
		return nil, nil, errors.New("event fanout unavailable")
	}
	return s.fanout.Subscribe(ctx)
}

func normalizeAuditAudience(aud string) string {
	if strings.EqualFold(strings.TrimSpace(aud), AudienceRestricted) {
		return AudienceRestricted
	}
	return AudienceTeam
}

func (s *PGStore) InsertAuditEvents(ctx context.Context, events []contracts.AuditEvent) error {
	if len(events) == 0 {
		return nil
	}
	params := make([]dbgen.InsertAuditEventParams, 0, len(events))
	for _, ev := range events {
		at := ev.OccurredAt
		if at.IsZero() {
			at = time.Now().UTC()
		}
		params = append(params, dbgen.InsertAuditEventParams{
			OccurredAt:    at,
			ActorID:       ev.ActorID,
			AgentKind:     ev.AgentKind,
			SessionID:     ev.SessionID,
			Phase:         string(ev.Phase),
			HookEvent:     ev.HookEvent,
			ToolName:      ev.ToolName,
			Decision:      ev.Decision,
			Audience:      normalizeAuditAudience(ev.Audience),
			Reason:        ev.Reason,
			FilePath:      ev.FilePath,
			FileSha256:    ev.FileSHA256,
			CommandSha256: ev.CommandSHA256,
			DurationMs:    ev.DurationMS,
		})
	}
	var first error
	s.q.InsertAuditEvent(ctx, params).Exec(func(_ int, err error) {
		if err != nil && first == nil {
			first = err
		}
	})
	return first
}

func (s *PGStore) ListAuditEvents(ctx context.Context, filter AuditFilter) ([]contracts.AuditEvent, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	viewerID := strings.TrimSpace(filter.ViewerActorID)
	enforceACL := filter.EnforceACL || viewerID != ""
	rows, err := s.q.ListAuditEvents(ctx, dbgen.ListAuditEventsParams{
		SessionID:     filter.SessionID,
		Decision:      filter.Decision,
		EnforceAcl:    enforceACL,
		ViewerIsAdmin: filter.ViewerIsAdmin,
		ViewerActorID: viewerID,
		LimitRows:     int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]contracts.AuditEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, contracts.AuditEvent{
			OccurredAt:    row.OccurredAt,
			ActorID:       row.ActorID,
			AgentKind:     row.AgentKind,
			SessionID:     row.SessionID,
			Phase:         contracts.SDDPhase(row.Phase),
			HookEvent:     row.HookEvent,
			ToolName:      row.ToolName,
			Decision:      row.Decision,
			Audience:      normalizeAuditAudience(row.Audience),
			Reason:        row.Reason,
			FilePath:      row.FilePath,
			FileSHA256:    row.FileSha256,
			CommandSHA256: row.CommandSha256,
			DurationMS:    row.DurationMs,
		})
	}
	return out, nil
}

func (s *PGStore) ListAuditEventsPage(ctx context.Context, filter AuditExportFilter) ([]AuditEventPageItem, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	params := dbgen.ListAuditEventsPageParams{
		SessionID: filter.SessionID,
		Decision:  filter.Decision,
		LimitRows: int32(limit),
	}
	if filter.From != nil {
		params.HasFrom = true
		params.FromTs = filter.From.UTC()
	}
	if filter.To != nil {
		params.HasTo = true
		params.ToTs = filter.To.UTC()
	}
	if filter.CursorOccurredAt != nil {
		params.HasCursor = true
		params.CursorOccurredAt = filter.CursorOccurredAt.UTC()
		params.CursorID = filter.CursorID
	}
	rows, err := s.q.ListAuditEventsPage(ctx, params)
	if err != nil {
		return nil, err
	}
	out := make([]AuditEventPageItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, AuditEventPageItem{
			ID: row.ID,
			Event: contracts.AuditEvent{
				OccurredAt:    row.OccurredAt,
				ActorID:       row.ActorID,
				AgentKind:     row.AgentKind,
				SessionID:     row.SessionID,
				Phase:         contracts.SDDPhase(row.Phase),
				HookEvent:     row.HookEvent,
				ToolName:      row.ToolName,
				Decision:      row.Decision,
				Audience:      normalizeAuditAudience(row.Audience),
				Reason:        row.Reason,
				FilePath:      row.FilePath,
				FileSHA256:    row.FileSha256,
				CommandSHA256: row.CommandSha256,
				DurationMS:    row.DurationMs,
			},
			ProducerID:  row.ProducerID,
			EventID:     row.EventID,
			PayloadHash: row.PayloadHash,
		})
	}
	return out, nil
}

func (s *PGStore) BeginPublication(ctx context.Context, id, sha, reviewer string) (*ProposalRecord, error) {
	n, err := s.q.BeginPublication(ctx, dbgen.BeginPublicationParams{
		ID:         id,
		BlobSha256: sha,
		ReviewedBy: &reviewer,
	})
	if err != nil {
		return nil, err
	}
	p, err := s.GetProposal(ctx, id)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrConflict
	}
	return p, nil
}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func sourceFromRow(id, kind, name string, cfg []byte, synced *time.Time, lastErr *string, enabled bool) *Source {
	src := &Source{ID: id, Kind: kind, Name: name, LastSyncedAt: synced, Enabled: enabled}
	if lastErr != nil {
		src.LastError = *lastErr
	}
	_ = json.Unmarshal(cfg, &src.Config)
	return src
}

func materialRecord(id string, sourceID *string, externalKey, zone, exposure, vikingURI, currentVersionID string, revision int64, updated time.Time, blob, title, body, sourceVersion string, prov, toc []byte) *MaterialRecord {
	rec := &MaterialRecord{
		ID:               id,
		ExternalKey:      externalKey,
		Zone:             contracts.ContextZone(zone),
		Exposure:         contracts.ExposureState(exposure),
		VikingURI:        vikingURI,
		CurrentVersionID: currentVersionID,
		Revision:         revision,
		UpdatedAt:        updated,
		BlobSHA256:       blob,
		Title:            title,
		BodyText:         body,
		SourceVersion:    sourceVersion,
	}
	if sourceID != nil {
		rec.SourceID = *sourceID
	}
	_ = json.Unmarshal(prov, &rec.Provenance)
	_ = json.Unmarshal(toc, &rec.TOC)
	rec.AbstractL0, rec.OverviewL1 = ExtractDeterministicTiers(title, body, rec.TOC)
	return rec
}

func proposalRecord(reason, taskUUID, id, repoName string, specID *string, author, authorKind, authorAgent, kind, title, sha, body, status string, reviewedBy *string, reviewedAt *time.Time, publishedID *string, created time.Time) *ProposalRecord {
	p := &ProposalRecord{
		Reason:        reason,
		TaskUUID:      taskUUID,
		ID:            id,
		RepoName:      repoName,
		AuthorActorID: author,
		AuthorKind:    contracts.NormalizeExecutorKind(authorKind),
		AuthorAgent:   authorAgent,
		Kind:          contracts.ProposalKind(kind),
		Title:         title,
		BlobSHA256:    sha,
		BodyText:      body,
		Status:        contracts.ProposalStatus(status),
		ReviewedAt:    reviewedAt,
		CreatedAt:     created,
	}
	if specID != nil {
		p.SpecID = *specID
	}
	if reviewedBy != nil {
		p.ReviewedBy = *reviewedBy
	}
	if publishedID != nil {
		p.PublishedMaterialID = *publishedID
	}
	return p
}
