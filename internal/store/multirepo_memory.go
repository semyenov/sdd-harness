package store

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func (m *MemoryStore) UpsertSpecForRepo(_ context.Context, repoName, slug, title, materialID, sha256Hex, specKind string) (*SpecRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	repoName = strings.TrimSpace(repoName)
	slug = strings.TrimSpace(slug)
	specKind = normalizeSpecKind(specKind)
	key := specKey(repoName, slug)
	now := time.Now().UTC()

	existing, ok := m.specs[key]
	if !ok {
		rec := SpecRecord{
			ID:               uuid.NewString(),
			RepoName:         repoName,
			SpecKind:         specKind,
			Slug:             slug,
			Title:            title,
			SourceMaterialID: materialID,
			CurrentSHA256:    sha256Hex,
			Status:           contracts.SpecDraft,
			Revision:         1,
			UpdatedAt:        now,
		}
		if mat, ok := m.materials[materialID]; ok {
			rec.BodyText = mat.BodyText
		}
		m.specs[key] = rec
		return &rec, true, nil
	}
	changed := existing.CurrentSHA256 != sha256Hex || existing.SpecKind != specKind
	if changed {
		existing.Title = title
		existing.SpecKind = specKind
		if materialID != "" {
			existing.SourceMaterialID = materialID
		}
		existing.CurrentSHA256 = sha256Hex
		if existing.Status == contracts.SpecApproved && existing.ApprovedSHA256 != sha256Hex {
			existing.Status = contracts.SpecDraft
		}
		existing.Revision++
		existing.UpdatedAt = now
		if mat, ok := m.materials[existing.SourceMaterialID]; ok {
			existing.BodyText = mat.BodyText
		}
		m.specs[key] = existing
	}
	cp := existing
	return &cp, changed, nil
}

func (m *MemoryStore) GetSpecByRepoSlug(_ context.Context, repoName, slug string) (*SpecRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.specs[specKey(repoName, slug)]
	if !ok {
		return nil, ErrNotFound
	}
	if mat, ok := m.materials[rec.SourceMaterialID]; ok {
		rec.BodyText = mat.BodyText
	}
	cp := rec
	return &cp, nil
}

func (m *MemoryStore) ListAllSpecs(_ context.Context) ([]SpecRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]SpecRecord, 0, len(m.specs))
	for _, rec := range m.specs {
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		if out[i].RepoName != out[j].RepoName {
			return out[i].RepoName < out[j].RepoName
		}
		return out[i].Slug < out[j].Slug
	})
	return out, nil
}

func (m *MemoryStore) ListSpecsByRepo(_ context.Context, repoName string) ([]SpecRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	repoName = strings.TrimSpace(repoName)
	out := make([]SpecRecord, 0, len(m.specs))
	for _, rec := range m.specs {
		if rec.RepoName != repoName {
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (m *MemoryStore) ApproveSpecForRepo(_ context.Context, repoName, slug, expectedSHA256 string, expectedRevision int64, approverID string) (*SpecRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := specKey(repoName, slug)
	rec, ok := m.specs[key]
	if !ok {
		return nil, ErrNotFound
	}
	if rec.CurrentSHA256 != expectedSHA256 || rec.Revision != expectedRevision {
		return nil, ErrConflict
	}
	now := time.Now().UTC()
	rec.Status = contracts.SpecApproved
	rec.ApprovedSHA256 = rec.CurrentSHA256
	rec.ApprovedBy = approverID
	rec.ApprovedAt = &now
	rec.Revision++
	rec.UpdatedAt = now
	m.specs[key] = rec
	cp := rec
	return &cp, nil
}

func (m *MemoryStore) UpsertRepository(_ context.Context, rec RepositoryRecord) (*RepositoryRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.repositories == nil {
		m.repositories = make(map[string]RepositoryRecord)
	}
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
	if len(rec.ArchitectureJSON) == 0 {
		rec.ArchitectureJSON = json.RawMessage(`{}`)
	}
	rec.UpdatedAt = time.Now().UTC()
	m.repositories[rec.RepoID] = rec
	cp := cloneRepositoryRecord(rec)
	return &cp, nil
}

func (m *MemoryStore) GetRepository(_ context.Context, repoID string) (*RepositoryRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.repositories[strings.ToLower(strings.TrimSpace(repoID))]
	if !ok {
		return nil, ErrNotFound
	}
	cp := cloneRepositoryRecord(rec)
	return &cp, nil
}

func (m *MemoryStore) ResolveRepositoryByRemote(_ context.Context, remoteURL string) (*RepositoryRecord, error) {
	norm := NormalizeRepoRemote(remoteURL)
	if norm == "" {
		return nil, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if rec, ok := m.repositories[norm]; ok {
		cp := cloneRepositoryRecord(rec)
		return &cp, nil
	}
	for _, rec := range m.repositories {
		for _, u := range rec.RemoteURLs {
			if NormalizeRepoRemote(u) == norm {
				cp := cloneRepositoryRecord(rec)
				return &cp, nil
			}
		}
	}
	return nil, ErrNotFound
}

func (m *MemoryStore) ListRepositories(_ context.Context) ([]RepositoryRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]RepositoryRecord, 0, len(m.repositories))
	for _, rec := range m.repositories {
		out = append(out, cloneRepositoryRecord(rec))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RepoID < out[j].RepoID })
	return out, nil
}

func (m *MemoryStore) ReplaceRepoDependencies(_ context.Context, consumerRepoID string, deps []RepoDependency) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	consumerRepoID = strings.ToLower(strings.TrimSpace(consumerRepoID))
	if _, ok := m.repositories[consumerRepoID]; !ok {
		return ErrNotFound
	}
	if m.repoDeps == nil {
		m.repoDeps = make(map[string][]RepoDependency)
	}
	now := time.Now().UTC()
	next := make([]RepoDependency, 0, len(deps))
	seen := make(map[string]struct{}, len(deps))
	for _, d := range deps {
		prov := strings.ToLower(strings.TrimSpace(d.ProviderRepoID))
		slug := strings.TrimSpace(d.ContractSlug)
		if prov == "" || slug == "" {
			continue
		}
		if _, ok := m.repositories[prov]; !ok {
			return ErrNotFound
		}
		k := prov + "\x00" + slug
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		d.ConsumerRepoID = consumerRepoID
		d.ProviderRepoID = prov
		d.ContractSlug = slug
		d.PinnedSHA256 = strings.TrimSpace(d.PinnedSHA256)
		d.UpdatedAt = now
		next = append(next, d)
	}
	sort.Slice(next, func(i, j int) bool {
		if next[i].ProviderRepoID != next[j].ProviderRepoID {
			return next[i].ProviderRepoID < next[j].ProviderRepoID
		}
		return next[i].ContractSlug < next[j].ContractSlug
	})
	m.repoDeps[consumerRepoID] = next
	return nil
}

func (m *MemoryStore) ListRepoDependencies(_ context.Context, consumerRepoID string) ([]RepoDependency, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := m.repoDeps[strings.ToLower(strings.TrimSpace(consumerRepoID))]
	out := make([]RepoDependency, len(list))
	copy(out, list)
	return out, nil
}

func (m *MemoryStore) ListAllRepoDependencies(_ context.Context) ([]RepoDependency, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []RepoDependency
	for _, list := range m.repoDeps {
		out = append(out, list...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ConsumerRepoID != out[j].ConsumerRepoID {
			return out[i].ConsumerRepoID < out[j].ConsumerRepoID
		}
		if out[i].ProviderRepoID != out[j].ProviderRepoID {
			return out[i].ProviderRepoID < out[j].ProviderRepoID
		}
		return out[i].ContractSlug < out[j].ContractSlug
	})
	return out, nil
}

func (m *MemoryStore) ListRepoDependents(_ context.Context, providerRepoID string) ([]RepoDependency, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	prov := strings.ToLower(strings.TrimSpace(providerRepoID))
	var out []RepoDependency
	for _, list := range m.repoDeps {
		for _, d := range list {
			if d.ProviderRepoID == prov {
				out = append(out, d)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ConsumerRepoID != out[j].ConsumerRepoID {
			return out[i].ConsumerRepoID < out[j].ConsumerRepoID
		}
		return out[i].ContractSlug < out[j].ContractSlug
	})
	return out, nil
}

func (m *MemoryStore) MarkContractDrift(_ context.Context, providerRepoID, contractSlug, approvedSHA256 string) ([]RepoDependency, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prov := strings.ToLower(strings.TrimSpace(providerRepoID))
	slug := strings.TrimSpace(contractSlug)
	approvedSHA256 = strings.TrimSpace(approvedSHA256)
	now := time.Now().UTC()

	var affected []RepoDependency
	for consumerID, list := range m.repoDeps {
		changed := false
		for i := range list {
			if list[i].ProviderRepoID != prov || list[i].ContractSlug != slug {
				continue
			}
			drifted := list[i].PinnedSHA256 != "" && approvedSHA256 != "" && list[i].PinnedSHA256 != approvedSHA256
			list[i].Drifted = drifted
			list[i].UpdatedAt = now
			changed = true
			affected = append(affected, list[i])
		}
		if changed {
			m.repoDeps[consumerID] = list
		}
	}
	sort.Slice(affected, func(i, j int) bool {
		return affected[i].ConsumerRepoID < affected[j].ConsumerRepoID
	})
	return affected, nil
}

func (m *MemoryStore) SetTaskRepositories(_ context.Context, taskID string, links []TaskRepositoryLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	taskID = strings.TrimSpace(taskID)
	if _, ok := m.tasks[taskID]; !ok {
		return ErrNotFound
	}
	if m.taskRepos == nil {
		m.taskRepos = make(map[string][]TaskRepositoryLink)
	}
	now := time.Now().UTC()
	next := make([]TaskRepositoryLink, 0, len(links))
	seen := make(map[string]struct{}, len(links))
	primaryCount := 0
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
		next = append(next, TaskRepositoryLink{
			TaskID:    taskID,
			RepoID:    repoID,
			Role:      role,
			CreatedAt: now,
		})
	}
	for _, l := range next {
		if _, ok := m.repositories[l.RepoID]; !ok {
			return ErrNotFound
		}
	}
	sort.Slice(next, func(i, j int) bool { return next[i].RepoID < next[j].RepoID })
	m.taskRepos[taskID] = next
	return nil
}

func (m *MemoryStore) ListTaskRepositories(_ context.Context, taskID string) ([]TaskRepositoryLink, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := m.taskRepos[strings.TrimSpace(taskID)]
	out := make([]TaskRepositoryLink, len(list))
	copy(out, list)
	return out, nil
}

func cloneRepositoryRecord(rec RepositoryRecord) RepositoryRecord {
	cp := rec
	if rec.RemoteURLs != nil {
		cp.RemoteURLs = append([]string(nil), rec.RemoteURLs...)
	}
	if rec.ArchitectureJSON != nil {
		cp.ArchitectureJSON = append(json.RawMessage(nil), rec.ArchitectureJSON...)
	}
	return cp
}
