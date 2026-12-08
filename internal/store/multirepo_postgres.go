package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func (s *PGStore) UpsertSpecForRepo(ctx context.Context, repoName, slug, title, materialID, sha256Hex, specKind string) (*SpecRecord, bool, error) {
	repoName = strings.TrimSpace(repoName)
	slug = strings.TrimSpace(slug)
	specKind = normalizeSpecKind(specKind)
	var matPtr *string
	if materialID != "" {
		matPtr = &materialID
	}

	var existingSHA, existingKind string
	err := s.pool.QueryRow(ctx, `
		SELECT current_sha256, spec_kind
		FROM specs
		WHERE repo_name = $1 AND slug = $2
	`, repoName, slug).Scan(&existingSHA, &existingKind)
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = s.pool.Exec(ctx, `
			INSERT INTO specs (id, repo_name, spec_kind, slug, title, source_material_id, current_sha256, status, revision, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'draft', 1, NOW())
		`, uuid.NewString(), repoName, specKind, slug, title, matPtr, sha256Hex)
		if err != nil {
			return nil, false, err
		}
		rec, err := s.GetSpecByRepoSlug(ctx, repoName, slug)
		return rec, true, err
	}
	if err != nil {
		return nil, false, err
	}

	changed := existingSHA != sha256Hex || existingKind != specKind
	if changed {
		_, err = s.pool.Exec(ctx, `
			UPDATE specs
			SET title = $3,
			    source_material_id = COALESCE($4, source_material_id),
			    current_sha256 = $5,
			    spec_kind = $6,
			    status = CASE WHEN status = 'approved' AND COALESCE(approved_sha256, '') <> $5 THEN 'draft' ELSE status END,
			    revision = revision + 1,
			    updated_at = NOW()
			WHERE repo_name = $1 AND slug = $2
		`, repoName, slug, title, matPtr, sha256Hex, specKind)
		if err != nil {
			return nil, false, err
		}
	}
	rec, err := s.GetSpecByRepoSlug(ctx, repoName, slug)
	return rec, changed, err
}

func (s *PGStore) GetSpecByRepoSlug(ctx context.Context, repoName, slug string) (*SpecRecord, error) {
	repoName = strings.TrimSpace(repoName)
	slug = strings.TrimSpace(slug)
	var (
		rec         SpecRecord
		status      string
		sourceMatID *string
		approvedSHA *string
		approvedBy  *string
		approvedAt  *time.Time
		bodyText    *string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT sp.id, sp.repo_name, sp.spec_kind, sp.slug, sp.title, sp.source_material_id,
		       sp.current_sha256, sp.status, sp.approved_sha256, sp.approved_by, sp.approved_at,
		       sp.revision, sp.updated_at, b.body_text
		FROM specs sp
		LEFT JOIN materials m ON m.id = sp.source_material_id
		LEFT JOIN material_versions mv ON mv.id = m.current_version_id
		LEFT JOIN blobs b ON b.sha256 = mv.blob_sha256
		WHERE sp.repo_name = $1 AND sp.slug = $2
	`, repoName, slug).Scan(
		&rec.ID, &rec.RepoName, &rec.SpecKind, &rec.Slug, &rec.Title, &sourceMatID,
		&rec.CurrentSHA256, &status, &approvedSHA, &approvedBy, &approvedAt,
		&rec.Revision, &rec.UpdatedAt, &bodyText,
	)
	if err != nil {
		return nil, missing(err)
	}
	rec.Status = contracts.SpecStatus(status)
	if sourceMatID != nil {
		rec.SourceMaterialID = *sourceMatID
	}
	if approvedSHA != nil {
		rec.ApprovedSHA256 = *approvedSHA
	}
	if approvedBy != nil {
		rec.ApprovedBy = *approvedBy
	}
	rec.ApprovedAt = approvedAt
	if bodyText != nil {
		rec.BodyText = *bodyText
	}
	return &rec, nil
}

func (s *PGStore) ListSpecsByRepo(ctx context.Context, repoName string) ([]SpecRecord, error) {
	repoName = strings.TrimSpace(repoName)
	rows, err := s.pool.Query(ctx, `
		SELECT id, repo_name, spec_kind, slug, title, source_material_id,
		       current_sha256, status, approved_sha256, approved_by, approved_at,
		       revision, updated_at
		FROM specs
		WHERE repo_name = $1
		ORDER BY updated_at DESC
	`, repoName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SpecRecord, 0)
	for rows.Next() {
		var (
			rec         SpecRecord
			status      string
			sourceMatID *string
			approvedSHA *string
			approvedBy  *string
			approvedAt  *time.Time
		)
		if err := rows.Scan(
			&rec.ID, &rec.RepoName, &rec.SpecKind, &rec.Slug, &rec.Title, &sourceMatID,
			&rec.CurrentSHA256, &status, &approvedSHA, &approvedBy, &approvedAt,
			&rec.Revision, &rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		rec.Status = contracts.SpecStatus(status)
		if sourceMatID != nil {
			rec.SourceMaterialID = *sourceMatID
		}
		if approvedSHA != nil {
			rec.ApprovedSHA256 = *approvedSHA
		}
		if approvedBy != nil {
			rec.ApprovedBy = *approvedBy
		}
		rec.ApprovedAt = approvedAt
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *PGStore) ApproveSpecForRepo(ctx context.Context, repoName, slug, expectedSHA256 string, expectedRevision int64, approverID string) (*SpecRecord, error) {
	repoName = strings.TrimSpace(repoName)
	slug = strings.TrimSpace(slug)
	tag, err := s.pool.Exec(ctx, `
		UPDATE specs
		SET status = 'approved',
		    approved_sha256 = current_sha256,
		    approved_by = $5,
		    approved_at = NOW(),
		    revision = revision + 1,
		    updated_at = NOW()
		WHERE repo_name = $1 AND slug = $2 AND current_sha256 = $3 AND revision = $4
	`, repoName, slug, expectedSHA256, expectedRevision, approverID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.GetSpecByRepoSlug(ctx, repoName, slug); errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, ErrConflict
	}
	return s.GetSpecByRepoSlug(ctx, repoName, slug)
}

func (s *PGStore) UpsertRepository(ctx context.Context, rec RepositoryRecord) (*RepositoryRecord, error) {
	rec.RepoID = strings.ToLower(strings.TrimSpace(rec.RepoID))
	if rec.RepoID == "" {
		return nil, ErrConflict
	}
	if strings.TrimSpace(rec.DefaultBranch) == "" {
		rec.DefaultBranch = "main"
	}
	if strings.TrimSpace(rec.Kind) == "" {
		rec.Kind = "service"
	}
	if strings.TrimSpace(rec.Stack) == "" {
		rec.Stack = "go"
	}
	rec.RemoteURLs = normalizeRemoteURLs(rec.RepoID, rec.RemoteURLs)
	remotesJSON, err := json.Marshal(rec.RemoteURLs)
	if err != nil {
		return nil, err
	}
	archJSON := rec.ArchitectureJSON
	if len(archJSON) == 0 {
		archJSON = json.RawMessage(`{}`)
	}
	var (
		out         RepositoryRecord
		rawRemotes  []byte
		rawArchJSON []byte
	)
	err = s.pool.QueryRow(ctx, `
		INSERT INTO repositories (repo_id, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, NOW())
		ON CONFLICT (repo_id) DO UPDATE
		SET display_name = EXCLUDED.display_name,
		    default_branch = EXCLUDED.default_branch,
		    kind = EXCLUDED.kind,
		    stack = EXCLUDED.stack,
		    remote_urls = EXCLUDED.remote_urls,
		    architecture_json = EXCLUDED.architecture_json,
		    architecture_sha256 = EXCLUDED.architecture_sha256,
		    updated_at = NOW()
		RETURNING repo_id, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at
	`, rec.RepoID, rec.DisplayName, rec.DefaultBranch, rec.Kind, rec.Stack, string(remotesJSON), string(archJSON), rec.ArchitectureSHA256).Scan(
		&out.RepoID, &out.DisplayName, &out.DefaultBranch, &out.Kind, &out.Stack,
		&rawRemotes, &rawArchJSON, &out.ArchitectureSHA256, &out.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(rawRemotes, &out.RemoteURLs)
	out.ArchitectureJSON = json.RawMessage(rawArchJSON)
	return &out, nil
}

func (s *PGStore) GetRepository(ctx context.Context, repoID string) (*RepositoryRecord, error) {
	repoID = strings.ToLower(strings.TrimSpace(repoID))
	var (
		out         RepositoryRecord
		rawRemotes  []byte
		rawArchJSON []byte
	)
	err := s.pool.QueryRow(ctx, `
		SELECT repo_id, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at
		FROM repositories
		WHERE repo_id = $1
	`, repoID).Scan(
		&out.RepoID, &out.DisplayName, &out.DefaultBranch, &out.Kind, &out.Stack,
		&rawRemotes, &rawArchJSON, &out.ArchitectureSHA256, &out.UpdatedAt,
	)
	if err != nil {
		return nil, missing(err)
	}
	_ = json.Unmarshal(rawRemotes, &out.RemoteURLs)
	out.ArchitectureJSON = json.RawMessage(rawArchJSON)
	return &out, nil
}

func (s *PGStore) ResolveRepositoryByRemote(ctx context.Context, remoteURL string) (*RepositoryRecord, error) {
	norm := NormalizeRepoRemote(remoteURL)
	if norm == "" {
		return nil, ErrNotFound
	}
	if rec, err := s.GetRepository(ctx, norm); err == nil {
		return rec, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	needle, err := json.Marshal([]string{norm})
	if err != nil {
		return nil, err
	}
	var (
		out         RepositoryRecord
		rawRemotes  []byte
		rawArchJSON []byte
	)
	err = s.pool.QueryRow(ctx, `
		SELECT repo_id, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at
		FROM repositories
		WHERE remote_urls @> $1::jsonb
		ORDER BY repo_id ASC
		LIMIT 1
	`, string(needle)).Scan(
		&out.RepoID, &out.DisplayName, &out.DefaultBranch, &out.Kind, &out.Stack,
		&rawRemotes, &rawArchJSON, &out.ArchitectureSHA256, &out.UpdatedAt,
	)
	if err != nil {
		return nil, missing(err)
	}
	_ = json.Unmarshal(rawRemotes, &out.RemoteURLs)
	out.ArchitectureJSON = json.RawMessage(rawArchJSON)
	return &out, nil
}

func (s *PGStore) ListRepositories(ctx context.Context) ([]RepositoryRecord, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT repo_id, display_name, default_branch, kind, stack, remote_urls, architecture_json, architecture_sha256, updated_at
		FROM repositories
		ORDER BY repo_id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RepositoryRecord, 0)
	for rows.Next() {
		var (
			rec         RepositoryRecord
			rawRemotes  []byte
			rawArchJSON []byte
		)
		if err := rows.Scan(
			&rec.RepoID, &rec.DisplayName, &rec.DefaultBranch, &rec.Kind, &rec.Stack,
			&rawRemotes, &rawArchJSON, &rec.ArchitectureSHA256, &rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(rawRemotes, &rec.RemoteURLs)
		rec.ArchitectureJSON = json.RawMessage(rawArchJSON)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *PGStore) ReplaceRepoDependencies(ctx context.Context, consumerRepoID string, deps []RepoDependency) error {
	consumerRepoID = strings.ToLower(strings.TrimSpace(consumerRepoID))
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM repositories WHERE repo_id = $1)`, consumerRepoID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM repo_dependencies WHERE consumer_repo_id = $1`, consumerRepoID); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(deps))
	for _, d := range deps {
		prov := strings.ToLower(strings.TrimSpace(d.ProviderRepoID))
		slug := strings.TrimSpace(d.ContractSlug)
		if prov == "" || slug == "" {
			continue
		}
		k := prov + "\x00" + slug
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		_, err := tx.Exec(ctx, `
			INSERT INTO repo_dependencies (consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at)
			VALUES ($1, $2, $3, $4, $5, NOW())
		`, consumerRepoID, prov, slug, strings.TrimSpace(d.PinnedSHA256), d.Drifted)
		if err != nil {
			if isForeignKeyViolation(err) {
				return ErrNotFound
			}
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PGStore) ListRepoDependencies(ctx context.Context, consumerRepoID string) ([]RepoDependency, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at
		FROM repo_dependencies
		WHERE consumer_repo_id = $1
		ORDER BY provider_repo_id ASC, contract_slug ASC
	`, strings.ToLower(strings.TrimSpace(consumerRepoID)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RepoDependency, 0)
	for rows.Next() {
		var d RepoDependency
		if err := rows.Scan(&d.ConsumerRepoID, &d.ProviderRepoID, &d.ContractSlug, &d.PinnedSHA256, &d.Drifted, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PGStore) ListRepoDependents(ctx context.Context, providerRepoID string) ([]RepoDependency, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at
		FROM repo_dependencies
		WHERE provider_repo_id = $1
		ORDER BY consumer_repo_id ASC, contract_slug ASC
	`, strings.ToLower(strings.TrimSpace(providerRepoID)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RepoDependency, 0)
	for rows.Next() {
		var d RepoDependency
		if err := rows.Scan(&d.ConsumerRepoID, &d.ProviderRepoID, &d.ContractSlug, &d.PinnedSHA256, &d.Drifted, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PGStore) MarkContractDrift(ctx context.Context, providerRepoID, contractSlug, approvedSHA256 string) ([]RepoDependency, error) {
	prov := strings.ToLower(strings.TrimSpace(providerRepoID))
	slug := strings.TrimSpace(contractSlug)
	approvedSHA256 = strings.TrimSpace(approvedSHA256)
	rows, err := s.pool.Query(ctx, `
		UPDATE repo_dependencies
		SET drifted = (pinned_sha256 <> '' AND $3 <> '' AND pinned_sha256 <> $3),
		    updated_at = NOW()
		WHERE provider_repo_id = $1 AND contract_slug = $2
		RETURNING consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at
	`, prov, slug, approvedSHA256)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RepoDependency, 0)
	for rows.Next() {
		var d RepoDependency
		if err := rows.Scan(&d.ConsumerRepoID, &d.ProviderRepoID, &d.ContractSlug, &d.PinnedSHA256, &d.Drifted, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PGStore) SetTaskRepositories(ctx context.Context, taskID string, links []TaskRepositoryLink) error {
	taskID = strings.TrimSpace(taskID)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE id = $1::uuid)`, taskID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	seen := make(map[string]struct{}, len(links))
	primaryCount := 0
	deduped := make([]TaskRepositoryLink, 0, len(links))
	for _, l := range links {
		repoID := strings.ToLower(strings.TrimSpace(l.RepoID))
		if repoID == "" {
			continue
		}
		if _, dup := seen[repoID]; dup {
			continue
		}
		seen[repoID] = struct{}{}
		role := normalizeTaskRepoRole(l.Role)
		if role == "primary" {
			primaryCount++
			if primaryCount > 1 {
				return ErrConflict
			}
		}
		deduped = append(deduped, TaskRepositoryLink{
			TaskID: taskID,
			RepoID: repoID,
			Role:   role,
		})
	}
	if _, err := tx.Exec(ctx, `DELETE FROM task_repositories WHERE task_id = $1::uuid`, taskID); err != nil {
		return err
	}
	for _, l := range deduped {
		_, err := tx.Exec(ctx, `
			INSERT INTO task_repositories (task_id, repo_id, role, created_at)
			VALUES ($1::uuid, $2, $3, NOW())
		`, taskID, l.RepoID, l.Role)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			if isForeignKeyViolation(err) {
				return ErrNotFound
			}
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PGStore) ListTaskRepositories(ctx context.Context, taskID string) ([]TaskRepositoryLink, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT task_id::text, repo_id, role, created_at
		FROM task_repositories
		WHERE task_id = $1::uuid
		ORDER BY repo_id ASC
	`, strings.TrimSpace(taskID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TaskRepositoryLink, 0)
	for rows.Next() {
		var l TaskRepositoryLink
		if err := rows.Scan(&l.TaskID, &l.RepoID, &l.Role, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
