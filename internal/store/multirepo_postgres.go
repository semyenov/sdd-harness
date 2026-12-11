package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store/dbgen"
)

func (s *PGStore) UpsertSpecForRepo(ctx context.Context, repoName, slug, title, materialID, sha256Hex, specKind string) (*SpecRecord, bool, error) {
	repoName = strings.TrimSpace(repoName)
	slug = strings.TrimSpace(slug)
	specKind = normalizeSpecKind(specKind)
	repoID := repoName
	var matPtr *string
	if materialID != "" {
		matPtr = &materialID
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := s.q.WithTx(tx)

	registeredProjectID := ""
	if repoID != "" {
		if repoRow, rErr := qtx.GetRepository(ctx, strings.ToLower(repoID)); rErr == nil {
			registeredProjectID = repoRow.ProjectID
		} else if !errors.Is(rErr, pgx.ErrNoRows) {
			return nil, false, rErr
		}
	}
	projectID := deriveSpecProjectID(repoID, registeredProjectID)

	ident, err := qtx.GetSpecIdentity(ctx, dbgen.GetSpecIdentityParams{
		RepoName: repoName,
		Slug:     slug,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		specID := uuid.NewString()
		if err := qtx.InsertSpec(ctx, dbgen.InsertSpecParams{
			ID:               specID,
			ProjectID:        projectID,
			RepoID:           repoID,
			RepoName:         repoName,
			SpecKind:         specKind,
			Slug:             slug,
			Title:            title,
			SourceMaterialID: matPtr,
			CurrentSha256:    sha256Hex,
		}); err != nil {
			return nil, false, err
		}
		row, err := qtx.GetSpecBySlug(ctx, dbgen.GetSpecBySlugParams{
			RepoName: repoName,
			Slug:     slug,
		})
		if err != nil {
			return nil, false, missing(err)
		}
		if err := recordSpecRevisionTx(ctx, qtx, row); err != nil {
			return nil, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, false, err
		}
		rec := specRecordFromBySlugRow(row)
		return &rec, true, nil
	}
	if err != nil {
		return nil, false, err
	}

	changed := ident.CurrentSha256 != sha256Hex ||
		ident.SpecKind != specKind ||
		ident.Title != title ||
		ident.ProjectID != projectID ||
		ident.RepoID != repoID
	if changed {
		if err := qtx.UpdateSpec(ctx, dbgen.UpdateSpecParams{
			RepoName:         repoName,
			Slug:             slug,
			ProjectID:        projectID,
			RepoID:           repoID,
			Title:            title,
			SourceMaterialID: matPtr,
			CurrentSha256:    sha256Hex,
			SpecKind:         specKind,
		}); err != nil {
			return nil, false, err
		}
	}
	row, err := qtx.GetSpecBySlug(ctx, dbgen.GetSpecBySlugParams{
		RepoName: repoName,
		Slug:     slug,
	})
	if err != nil {
		return nil, false, missing(err)
	}
	if changed {
		if err := recordSpecRevisionTx(ctx, qtx, row); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	rec := specRecordFromBySlugRow(row)
	return &rec, changed, nil
}

func recordSpecRevisionTx(ctx context.Context, qtx *dbgen.Queries, row dbgen.GetSpecBySlugRow) error {
	body := ""
	if row.BodyText != nil {
		body = *row.BodyText
	}
	sha := row.CurrentSha256
	if row.Status == string(contracts.SpecApproved) && row.ApprovedSha256 != nil && *row.ApprovedSha256 != "" {
		sha = *row.ApprovedSha256
	}
	var approvedAt = row.ApprovedAt
	var approvedBy = row.ApprovedBy
	if row.Status != string(contracts.SpecApproved) {
		approvedAt = nil
		approvedBy = nil
	}
	return qtx.InsertSpecRevision(ctx, dbgen.InsertSpecRevisionParams{
		ID:                uuid.NewString(),
		SpecID:            row.ID,
		Revision:          row.Revision,
		Status:            row.Status,
		ContentSha256:     sha,
		MaterialVersionID: row.CurrentVersionID,
		BodyMarkdown:      body,
		ApprovedAt:        approvedAt,
		ApprovedBy:        approvedBy,
	})
}

func (s *PGStore) GetSpecByRepoSlug(ctx context.Context, repoName, slug string) (*SpecRecord, error) {
	repoName = strings.TrimSpace(repoName)
	slug = strings.TrimSpace(slug)
	row, err := s.q.GetSpecBySlug(ctx, dbgen.GetSpecBySlugParams{
		RepoName: repoName,
		Slug:     slug,
	})
	if err != nil {
		return nil, missing(err)
	}
	rec := specRecordFromBySlugRow(row)
	return &rec, nil
}

func (s *PGStore) ListAllSpecs(ctx context.Context) ([]SpecRecord, error) {
	rows, err := s.q.ListSpecs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SpecRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, specRecordFromDB(row))
	}
	return out, nil
}

func (s *PGStore) ListSpecsByRepo(ctx context.Context, repoName string) ([]SpecRecord, error) {
	rows, err := s.q.ListSpecsByRepo(ctx, strings.TrimSpace(repoName))
	if err != nil {
		return nil, err
	}
	out := make([]SpecRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, specRecordFromDB(row))
	}
	return out, nil
}

func (s *PGStore) ApproveSpecForRepo(ctx context.Context, repoName, slug, expectedSHA256 string, expectedRevision int64, approverID string) (*SpecRecord, error) {
	repoName = strings.TrimSpace(repoName)
	slug = strings.TrimSpace(slug)
	var approvedBy *string
	if approverID != "" {
		approvedBy = &approverID
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := s.q.WithTx(tx)

	affected, err := qtx.ApproveSpec(ctx, dbgen.ApproveSpecParams{
		RepoName:      repoName,
		Slug:          slug,
		CurrentSha256: expectedSHA256,
		Revision:      expectedRevision,
		ApprovedBy:    approvedBy,
	})
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		if _, err := qtx.GetSpecBySlug(ctx, dbgen.GetSpecBySlugParams{
			RepoName: repoName,
			Slug:     slug,
		}); errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, ErrConflict
	}
	row, err := qtx.GetSpecBySlug(ctx, dbgen.GetSpecBySlugParams{
		RepoName: repoName,
		Slug:     slug,
	})
	if err != nil {
		return nil, missing(err)
	}
	if err := recordSpecRevisionTx(ctx, qtx, row); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	rec := specRecordFromBySlugRow(row)
	return &rec, nil
}

func (s *PGStore) GetSpecRevision(ctx context.Context, specID string, revision int64) (*SpecRevisionRecord, error) {
	if revision < 1 {
		return nil, ErrNotFound
	}
	row, err := s.q.GetSpecRevision(ctx, dbgen.GetSpecRevisionParams{
		SpecID:   strings.TrimSpace(specID),
		Revision: revision,
	})
	if err != nil {
		return nil, missing(err)
	}
	rec := specRevisionFromDB(row)
	return &rec, nil
}

func (s *PGStore) ListSpecRevisions(ctx context.Context, specID string) ([]SpecRevisionRecord, error) {
	rows, err := s.q.ListSpecRevisions(ctx, strings.TrimSpace(specID))
	if err != nil {
		return nil, err
	}
	out := make([]SpecRevisionRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, specRevisionFromDB(row))
	}
	return out, nil
}

func (s *PGStore) UpsertRepository(ctx context.Context, rec RepositoryRecord) (*RepositoryRecord, error) {
	rec.RepoID = strings.ToLower(strings.TrimSpace(rec.RepoID))
	if rec.RepoID == "" {
		return nil, ErrConflict
	}
	projectID, repoSlug, err := resolveRepositoryProjectAndSlug(rec)
	if err != nil {
		return nil, err
	}
	rec.ProjectID = projectID
	rec.RepoSlug = repoSlug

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
	row, err := s.q.UpsertRepository(ctx, dbgen.UpsertRepositoryParams{
		RepoID:             rec.RepoID,
		ProjectID:          rec.ProjectID,
		RepoSlug:           rec.RepoSlug,
		DisplayName:        rec.DisplayName,
		DefaultBranch:      rec.DefaultBranch,
		Kind:               rec.Kind,
		Stack:              rec.Stack,
		RemoteUrls:         json.RawMessage(remotesJSON),
		ArchitectureJson:   archJSON,
		ArchitectureSha256: rec.ArchitectureSHA256,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	out := repositoryFromDB(row)
	return &out, nil
}

func (s *PGStore) GetRepository(ctx context.Context, repoID string) (*RepositoryRecord, error) {
	row, err := s.q.GetRepository(ctx, strings.ToLower(strings.TrimSpace(repoID)))
	if err != nil {
		return nil, missing(err)
	}
	out := repositoryFromDB(row)
	return &out, nil
}

func (s *PGStore) GetRepositoryByProjectSlug(ctx context.Context, projectID, repoSlug string) (*RepositoryRecord, error) {
	row, err := s.q.GetRepositoryByProjectSlug(ctx, dbgen.GetRepositoryByProjectSlugParams{
		ProjectID: strings.ToLower(strings.TrimSpace(projectID)),
		RepoSlug:  strings.ToLower(strings.TrimSpace(repoSlug)),
	})
	if err != nil {
		return nil, missing(err)
	}
	out := repositoryFromDB(row)
	return &out, nil
}

func (s *PGStore) ListRepositoriesByProject(ctx context.Context, projectID string) ([]RepositoryRecord, error) {
	rows, err := s.q.ListRepositoriesByProject(ctx, strings.ToLower(strings.TrimSpace(projectID)))
	if err != nil {
		return nil, err
	}
	out := make([]RepositoryRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, repositoryFromDB(row))
	}
	return out, nil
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
	row, err := s.q.ResolveRepositoryByRemote(ctx, json.RawMessage(needle))
	if err != nil {
		return nil, missing(err)
	}
	out := repositoryFromDB(row)
	return &out, nil
}

func (s *PGStore) ListRepositories(ctx context.Context) ([]RepositoryRecord, error) {
	rows, err := s.q.ListRepositories(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RepositoryRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, repositoryFromDB(row))
	}
	return out, nil
}

func (s *PGStore) ReplaceRepoDependencies(ctx context.Context, consumerRepoID string, deps []RepoDependency) error {
	consumerRepoID = strings.ToLower(strings.TrimSpace(consumerRepoID))
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := s.q.WithTx(tx)

	exists, err := qtx.RepositoryExists(ctx, consumerRepoID)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	if err := qtx.DeleteRepoDependenciesByConsumer(ctx, consumerRepoID); err != nil {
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
		err := qtx.InsertRepoDependency(ctx, dbgen.InsertRepoDependencyParams{
			ConsumerRepoID: consumerRepoID,
			ProviderRepoID: prov,
			ContractSlug:   slug,
			PinnedSha256:   strings.TrimSpace(d.PinnedSHA256),
			Drifted:        d.Drifted,
		})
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
	rows, err := s.q.ListRepoDependencies(ctx, strings.ToLower(strings.TrimSpace(consumerRepoID)))
	if err != nil {
		return nil, err
	}
	out := make([]RepoDependency, 0, len(rows))
	for _, row := range rows {
		out = append(out, repoDependencyFromDB(row))
	}
	return out, nil
}

func (s *PGStore) ListAllRepoDependencies(ctx context.Context) ([]RepoDependency, error) {
	rows, err := s.q.ListAllRepoDependencies(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RepoDependency, 0, len(rows))
	for _, row := range rows {
		out = append(out, repoDependencyFromDB(row))
	}
	return out, nil
}

func (s *PGStore) ListRepoDependents(ctx context.Context, providerRepoID string) ([]RepoDependency, error) {
	rows, err := s.q.ListRepoDependents(ctx, strings.ToLower(strings.TrimSpace(providerRepoID)))
	if err != nil {
		return nil, err
	}
	out := make([]RepoDependency, 0, len(rows))
	for _, row := range rows {
		out = append(out, repoDependencyFromDB(row))
	}
	return out, nil
}

func (s *PGStore) MarkContractDrift(ctx context.Context, providerRepoID, contractSlug, approvedSHA256 string) ([]RepoDependency, error) {
	rows, err := s.q.MarkContractDrift(ctx, dbgen.MarkContractDriftParams{
		ProviderRepoID: strings.ToLower(strings.TrimSpace(providerRepoID)),
		ContractSlug:   strings.TrimSpace(contractSlug),
		Column3:        strings.TrimSpace(approvedSHA256),
	})
	if err != nil {
		return nil, err
	}
	out := make([]RepoDependency, 0, len(rows))
	for _, row := range rows {
		out = append(out, repoDependencyFromDB(row))
	}
	return out, nil
}

func (s *PGStore) SetTaskRepositories(ctx context.Context, taskID string, links []TaskRepositoryLink) error {
	taskID = strings.TrimSpace(taskID)
	parsedTaskID, err := uuid.Parse(taskID)
	if err != nil {
		return ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := s.q.WithTx(tx)

	exists, err := qtx.TaskExists(ctx, parsedTaskID)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	seen := make(map[string]struct{}, len(links))
	primaryCount := 0
	primaryRepoID := ""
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
			primaryRepoID = repoID
		}
		deduped = append(deduped, TaskRepositoryLink{
			TaskID: taskID,
			RepoID: repoID,
			Role:   role,
		})
	}
	if err := qtx.DeleteTaskRepositories(ctx, parsedTaskID); err != nil {
		return err
	}
	for _, l := range deduped {
		err := qtx.InsertTaskRepository(ctx, dbgen.InsertTaskRepositoryParams{
			TaskID: parsedTaskID,
			RepoID: l.RepoID,
			Role:   l.Role,
		})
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
	if primaryRepoID != "" {
		repoRow, err := qtx.GetRepository(ctx, primaryRepoID)
		if err != nil {
			return missing(err)
		}
		if repoRow.ProjectID != "" {
			if err := qtx.BackfillTaskProjectKeyIfEmpty(ctx, dbgen.BackfillTaskProjectKeyIfEmptyParams{
				ID:         parsedTaskID,
				ProjectKey: repoRow.ProjectID,
			}); err != nil {
				if isUniqueViolation(err) {
					return ErrConflict
				}
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

func (s *PGStore) ListTaskRepositories(ctx context.Context, taskID string) ([]TaskRepositoryLink, error) {
	parsedTaskID, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return []TaskRepositoryLink{}, nil //nolint:nilerr // non-UUID task ID has no repository links
	}
	rows, err := s.q.ListTaskRepositories(ctx, parsedTaskID)
	if err != nil {
		return nil, err
	}
	out := make([]TaskRepositoryLink, 0, len(rows))
	for _, row := range rows {
		out = append(out, TaskRepositoryLink{
			TaskID:    row.TaskID.String(),
			RepoID:    row.RepoID,
			Role:      row.Role,
			CreatedAt: row.CreatedAt,
		})
	}
	return out, nil
}

func specRecordFromBySlugRow(row dbgen.GetSpecBySlugRow) SpecRecord {
	rec := SpecRecord{
		ID:            row.ID,
		ProjectID:     row.ProjectID,
		RepoID:        row.RepoID,
		RepoName:      row.RepoName,
		SpecKind:      row.SpecKind,
		Slug:          row.Slug,
		Title:         row.Title,
		CurrentSHA256: row.CurrentSha256,
		Status:        contracts.SpecStatus(row.Status),
		ApprovedAt:    row.ApprovedAt,
		Revision:      row.Revision,
		UpdatedAt:     row.UpdatedAt,
	}
	if row.SourceMaterialID != nil {
		rec.SourceMaterialID = *row.SourceMaterialID
	}
	if row.ApprovedSha256 != nil {
		rec.ApprovedSHA256 = *row.ApprovedSha256
	}
	if row.ApprovedBy != nil {
		rec.ApprovedBy = *row.ApprovedBy
	}
	if row.BodyText != nil {
		rec.BodyText = *row.BodyText
	}
	return rec
}

func specRecordFromDB(row dbgen.Spec) SpecRecord {
	rec := SpecRecord{
		ID:            row.ID,
		ProjectID:     row.ProjectID,
		RepoID:        row.RepoID,
		RepoName:      row.RepoName,
		SpecKind:      row.SpecKind,
		Slug:          row.Slug,
		Title:         row.Title,
		CurrentSHA256: row.CurrentSha256,
		Status:        contracts.SpecStatus(row.Status),
		ApprovedAt:    row.ApprovedAt,
		Revision:      row.Revision,
		UpdatedAt:     row.UpdatedAt,
	}
	if row.SourceMaterialID != nil {
		rec.SourceMaterialID = *row.SourceMaterialID
	}
	if row.ApprovedSha256 != nil {
		rec.ApprovedSHA256 = *row.ApprovedSha256
	}
	if row.ApprovedBy != nil {
		rec.ApprovedBy = *row.ApprovedBy
	}
	return rec
}

func specRevisionFromDB(row dbgen.SpecRevision) SpecRevisionRecord {
	rec := SpecRevisionRecord{
		ID:            row.ID,
		SpecID:        row.SpecID,
		Revision:      row.Revision,
		Status:        contracts.SpecStatus(row.Status),
		ContentSHA256: row.ContentSha256,
		BodyMarkdown:  row.BodyMarkdown,
		ApprovedAt:    row.ApprovedAt,
		CreatedAt:     row.CreatedAt,
	}
	if row.MaterialVersionID != nil {
		rec.MaterialVersionID = *row.MaterialVersionID
	}
	if row.ApprovedBy != nil {
		rec.ApprovedBy = *row.ApprovedBy
	}
	return rec
}

func repositoryFromDB(row dbgen.Repository) RepositoryRecord {
	out := RepositoryRecord{
		RepoID:             row.RepoID,
		ProjectID:          row.ProjectID,
		RepoSlug:           row.RepoSlug,
		DisplayName:        row.DisplayName,
		DefaultBranch:      row.DefaultBranch,
		Kind:               row.Kind,
		Stack:              row.Stack,
		ArchitectureJSON:   row.ArchitectureJson,
		ArchitectureSHA256: row.ArchitectureSha256,
		UpdatedAt:          row.UpdatedAt,
	}
	_ = json.Unmarshal(row.RemoteUrls, &out.RemoteURLs)
	return out
}

func repoDependencyFromDB(row dbgen.RepoDependency) RepoDependency {
	return RepoDependency{
		ConsumerRepoID: row.ConsumerRepoID,
		ProviderRepoID: row.ProviderRepoID,
		ContractSlug:   row.ContractSlug,
		PinnedSHA256:   row.PinnedSha256,
		Drifted:        row.Drifted,
		UpdatedAt:      row.UpdatedAt,
	}
}
