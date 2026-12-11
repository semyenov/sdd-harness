package store

import (
	"context"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// AuditURLCollisions collects structural identifiers from repositories, tasks, specs, and adrs
// in PostgreSQL 17 and runs the pure pre-migration collision audit without reading PII or bodies.
func (s *PGStore) AuditURLCollisions(ctx context.Context) (contracts.URLAuditReport, error) {
	var in contracts.URLAuditInput

	repoRows, err := s.pool.Query(ctx, `SELECT repo_id, project_id, repo_slug FROM repositories ORDER BY repo_id ASC`)
	if err != nil {
		return contracts.URLAuditReport{}, err
	}
	for repoRows.Next() {
		var r contracts.URLAuditRepository
		if err := repoRows.Scan(&r.RepoID, &r.ProjectID, &r.RepoSlug); err != nil {
			repoRows.Close()
			return contracts.URLAuditReport{}, err
		}
		in.Repositories = append(in.Repositories, r)
	}
	repoRows.Close()
	if err := repoRows.Err(); err != nil {
		return contracts.URLAuditReport{}, err
	}

	taskRows, err := s.pool.Query(ctx, `
		SELECT t.id::text, t.project_key, t.ticket_key, COALESCE(tr.repo_id, '')
		FROM tasks t
		LEFT JOIN task_repositories tr ON tr.task_id = t.id AND tr.role = 'primary'
		ORDER BY t.id ASC
	`)
	if err != nil {
		return contracts.URLAuditReport{}, err
	}
	for taskRows.Next() {
		var t contracts.URLAuditTask
		if err := taskRows.Scan(&t.ID, &t.ProjectKey, &t.TicketKey, &t.PrimaryRepoID); err != nil {
			taskRows.Close()
			return contracts.URLAuditReport{}, err
		}
		in.Tasks = append(in.Tasks, t)
	}
	taskRows.Close()
	if err := taskRows.Err(); err != nil {
		return contracts.URLAuditReport{}, err
	}

	specRows, err := s.pool.Query(ctx, `SELECT id, project_id, repo_id, repo_name, slug FROM specs ORDER BY id ASC`)
	if err != nil {
		return contracts.URLAuditReport{}, err
	}
	for specRows.Next() {
		var sp contracts.URLAuditSpec
		if err := specRows.Scan(&sp.ID, &sp.ProjectID, &sp.RepoID, &sp.RepoName, &sp.Slug); err != nil {
			specRows.Close()
			return contracts.URLAuditReport{}, err
		}
		in.Specs = append(in.Specs, sp)
	}
	specRows.Close()
	if err := specRows.Err(); err != nil {
		return contracts.URLAuditReport{}, err
	}

	adrRows, err := s.pool.Query(ctx, `SELECT id::text, project_id, scope, repo_name FROM adrs ORDER BY id ASC`)
	if err != nil {
		return contracts.URLAuditReport{}, err
	}
	for adrRows.Next() {
		var a contracts.URLAuditADR
		var scope string
		if err := adrRows.Scan(&a.ID, &a.ProjectID, &scope, &a.RepoName); err != nil {
			adrRows.Close()
			return contracts.URLAuditReport{}, err
		}
		a.Scope = contracts.ADRScope(scope)
		in.ADRs = append(in.ADRs, a)
	}
	adrRows.Close()
	if err := adrRows.Err(); err != nil {
		return contracts.URLAuditReport{}, err
	}

	return contracts.AuditURLCollisions(in), nil
}

// AuditURLCollisions runs the pure pre-migration collision audit over MemoryStore state.
func (m *MemoryStore) AuditURLCollisions(_ context.Context) (contracts.URLAuditReport, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	in := contracts.URLAuditInput{
		Repositories: make([]contracts.URLAuditRepository, 0, len(m.repositories)),
		Tasks:        make([]contracts.URLAuditTask, 0, len(m.tasks)),
		Specs:        make([]contracts.URLAuditSpec, 0, len(m.specs)),
		ADRs:         make([]contracts.URLAuditADR, 0, len(m.adrs)),
	}
	for _, r := range m.repositories {
		in.Repositories = append(in.Repositories, contracts.URLAuditRepository{
			RepoID:    r.RepoID,
			ProjectID: r.ProjectID,
			RepoSlug:  r.RepoSlug,
		})
	}
	for _, t := range m.tasks {
		primaryRepo := ""
		for _, link := range m.taskRepos[t.ID] {
			if link.Role == "primary" {
				primaryRepo = link.RepoID
				break
			}
		}
		in.Tasks = append(in.Tasks, contracts.URLAuditTask{
			ID:            t.ID,
			ProjectKey:    t.ProjectKey,
			TicketKey:     t.TicketKey,
			PrimaryRepoID: primaryRepo,
		})
	}
	for _, sp := range m.specs {
		in.Specs = append(in.Specs, contracts.URLAuditSpec{
			ID:        sp.ID,
			ProjectID: sp.ProjectID,
			RepoID:    sp.RepoID,
			RepoName:  sp.RepoName,
			Slug:      sp.Slug,
		})
	}
	for _, a := range m.adrs {
		in.ADRs = append(in.ADRs, contracts.URLAuditADR{
			ID:        a.ID,
			ProjectID: a.ProjectID,
			Scope:     a.Scope,
			RepoName:  a.RepoName,
		})
	}

	return contracts.AuditURLCollisions(in), nil
}
