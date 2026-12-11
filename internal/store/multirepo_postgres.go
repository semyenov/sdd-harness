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
	var matPtr *string
	if materialID != "" {
		matPtr = &materialID
	}

	ident, err := s.q.GetSpecIdentity(ctx, dbgen.GetSpecIdentityParams{
		RepoName: repoName,
		Slug:     slug,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.q.InsertSpec(ctx, dbgen.InsertSpecParams{
			ID:               uuid.NewString(),
			RepoName:         repoName,
			SpecKind:         specKind,
			Slug:             slug,
			Title:            title,
			SourceMaterialID: matPtr,
			CurrentSha256:    sha256Hex,
		})
		if err != nil {
			return nil, false, err
		}
		rec, err := s.GetSpecByRepoSlug(ctx, repoName, slug)
		return rec, true, err
	}
	if err != nil {
		return nil, false, err
	}

	changed := ident.CurrentSha256 != sha256Hex || ident.SpecKind != specKind
	if changed {
		err = s.q.UpdateSpec(ctx, dbgen.UpdateSpecParams{
			RepoName:         repoName,
			Slug:             slug,
			Title:            title,
			SourceMaterialID: matPtr,
			CurrentSha256:    sha256Hex,
			SpecKind:         specKind,
		})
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
	affected, err := s.q.ApproveSpec(ctx, dbgen.ApproveSpecParams{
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
	row, err := s.q.UpsertRepository(ctx, dbgen.UpsertRepositoryParams{
		RepoID:             rec.RepoID,
		DisplayName:        rec.DisplayName,
		DefaultBranch:      rec.DefaultBranch,
		Kind:               rec.Kind,
		Stack:              rec.Stack,
		RemoteUrls:         json.RawMessage(remotesJSON),
		ArchitectureJson:   archJSON,
		ArchitectureSha256: rec.ArchitectureSHA256,
	})
	if err != nil {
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

func repositoryFromDB(row dbgen.Repository) RepositoryRecord {
	out := RepositoryRecord{
		RepoID:             row.RepoID,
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
