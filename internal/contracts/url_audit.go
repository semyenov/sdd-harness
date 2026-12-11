package contracts

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Collision audit finding codes.
const (
	URLAuditCodeReservedProjectSegment      = "reserved_project_segment"
	URLAuditCodeInvalidProjectSegment       = "invalid_project_segment"
	URLAuditCodeReservedRepoSlug            = "reserved_repo_slug"
	URLAuditCodeInvalidRepoSlug             = "invalid_repo_slug"
	URLAuditCodeDuplicateProjectRepoSlug    = "duplicate_project_repo_slug"
	URLAuditCodeDuplicateProjectTicketKeyCI = "duplicate_project_ticket_key_ci"
	URLAuditCodeInvalidSpecSlug             = "invalid_spec_slug"
	URLAuditCodeOrphanRepoReference         = "orphan_repo_reference"
	URLAuditCodeMissingTaskProjectKey       = "missing_task_project_key"
)

// URLAuditRepository contains structural identifiers of a repository for pre-migration collision audit.
type URLAuditRepository struct {
	RepoID    string
	ProjectID string
	RepoSlug  string
}

// URLAuditTask contains structural identifiers of a task for pre-migration collision audit.
type URLAuditTask struct {
	ID            string
	ProjectKey    string
	TicketKey     string
	PrimaryRepoID string
}

// URLAuditSpec contains structural identifiers of a specification for pre-migration collision audit.
type URLAuditSpec struct {
	ID        string
	ProjectID string
	RepoID    string
	RepoName  string
	Slug      string
}

// URLAuditADR contains structural identifiers of an ADR for pre-migration collision audit.
type URLAuditADR struct {
	ID        string
	ProjectID string
	Scope     ADRScope
	RepoName  string
}

// URLAuditInput aggregates structural identifiers from repositories, tasks, specs, and adrs.
type URLAuditInput struct {
	Repositories []URLAuditRepository
	Tasks        []URLAuditTask
	Specs        []URLAuditSpec
	ADRs         []URLAuditADR
}

// URLCollisionFinding describes one deterministic URL collision or invalid segment finding without PII.
type URLCollisionFinding struct {
	EntityKind      string `json:"entity_kind"`
	EntityID        string `json:"entity_id"`
	Field           string `json:"field"`
	Value           string `json:"value"`
	Code            string `json:"code"`
	Message         string `json:"message"`
	SuggestedAction string `json:"suggested_action"`
}

// URLAuditReport summarizes all pre-migration URL collision findings.
type URLAuditReport struct {
	HasBlocking bool                  `json:"has_blocking"`
	Counts      map[string]int        `json:"counts"`
	Findings    []URLCollisionFinding `json:"findings"`
}

// AuditURLCollisions inspects repositories, tasks, specs, and adrs for URL collisions and invalid segments.
func AuditURLCollisions(in URLAuditInput) URLAuditReport {
	report := URLAuditReport{
		Counts:   make(map[string]int),
		Findings: make([]URLCollisionFinding, 0),
	}
	add := func(f URLCollisionFinding) {
		report.Findings = append(report.Findings, f)
		report.Counts[f.Code]++
		report.HasBlocking = true
	}

	knownRepos := make(map[string]URLAuditRepository, len(in.Repositories))
	type projectSlugKey struct {
		projectID string
		repoSlug  string
	}
	slugOwners := make(map[projectSlugKey][]string)

	for _, r := range in.Repositories {
		repoID := strings.ToLower(strings.TrimSpace(r.RepoID))
		projID := strings.ToLower(strings.TrimSpace(r.ProjectID))
		slug := strings.ToLower(strings.TrimSpace(r.RepoSlug))
		if slug == "" {
			slug = DeriveRepoSlug(repoID)
		}
		if repoID != "" {
			knownRepos[repoID] = URLAuditRepository{
				RepoID:    repoID,
				ProjectID: projID,
				RepoSlug:  slug,
			}
		}

		if err := ValidateProjectSegment(projID); err != nil {
			code := URLAuditCodeInvalidProjectSegment
			action := "set a valid lowercase ASCII project_id (^[a-z0-9][a-z0-9._-]{0,63}$)"
			if errors.Is(err, ErrReservedProjectSegment) {
				code = URLAuditCodeReservedProjectSegment
				action = "rename project_id to a non-reserved Level-1 segment before enabling unified URLs"
			}
			add(URLCollisionFinding{
				EntityKind:      "repository",
				EntityID:        repoID,
				Field:           "project_id",
				Value:           projID,
				Code:            code,
				Message:         fmt.Sprintf("repository %q has invalid project_id %q: %v", repoID, projID, err),
				SuggestedAction: action,
			})
		}

		if err := ValidateRepoSlug(slug); err != nil {
			code := URLAuditCodeInvalidRepoSlug
			action := "assign an explicit valid lowercase ASCII repo_slug"
			if errors.Is(err, ErrReservedRepoSegment) {
				code = URLAuditCodeReservedRepoSlug
				action = "assign an explicit non-reserved repo_slug for this repository"
			}
			add(URLCollisionFinding{
				EntityKind:      "repository",
				EntityID:        repoID,
				Field:           "repo_slug",
				Value:           slug,
				Code:            code,
				Message:         fmt.Sprintf("repository %q has invalid repo_slug %q: %v", repoID, slug, err),
				SuggestedAction: action,
			})
		}

		if projID != "" && slug != "" {
			k := projectSlugKey{projectID: projID, repoSlug: slug}
			slugOwners[k] = append(slugOwners[k], repoID)
		}
	}

	for k, owners := range slugOwners {
		if len(owners) <= 1 {
			continue
		}
		sort.Strings(owners)
		for _, repoID := range owners {
			add(URLCollisionFinding{
				EntityKind:      "repository",
				EntityID:        repoID,
				Field:           "repo_slug",
				Value:           k.projectID + "/" + k.repoSlug,
				Code:            URLAuditCodeDuplicateProjectRepoSlug,
				Message:         fmt.Sprintf("duplicate (project_id, repo_slug) = (%q, %q) across repositories: %s", k.projectID, k.repoSlug, strings.Join(owners, ", ")),
				SuggestedAction: "assign distinct explicit repo_slug values within project " + k.projectID,
			})
		}
	}

	type projectTicketKey struct {
		projectKey string
		ticketLow  string
	}
	ticketOwners := make(map[projectTicketKey][]string)

	for _, t := range in.Tasks {
		taskID := strings.TrimSpace(t.ID)
		projKey := strings.ToLower(strings.TrimSpace(t.ProjectKey))
		ticketKey := strings.TrimSpace(t.TicketKey)
		primaryRepo := strings.ToLower(strings.TrimSpace(t.PrimaryRepoID))

		if projKey != "" {
			if err := ValidateProjectSegment(projKey); err != nil {
				code := URLAuditCodeInvalidProjectSegment
				action := "update tasks.project_key to a valid lowercase ASCII segment"
				if errors.Is(err, ErrReservedProjectSegment) {
					code = URLAuditCodeReservedProjectSegment
					action = "migrate tasks.project_key away from Level-1 reserved segment"
				}
				add(URLCollisionFinding{
					EntityKind:      "task",
					EntityID:        taskID,
					Field:           "project_key",
					Value:           projKey,
					Code:            code,
					Message:         fmt.Sprintf("task %q has invalid project_key %q: %v", taskID, projKey, err),
					SuggestedAction: action,
				})
			}
		} else if primaryRepo != "" {
			add(URLCollisionFinding{
				EntityKind:      "task",
				EntityID:        taskID,
				Field:           "project_key",
				Value:           primaryRepo,
				Code:            URLAuditCodeMissingTaskProjectKey,
				Message:         fmt.Sprintf("task %q is bound to primary repo %q but has empty project_key", taskID, primaryRepo),
				SuggestedAction: "backfill tasks.project_key from repositories.project_id",
			})
		}

		if ticketKey != "" {
			k := projectTicketKey{projectKey: projKey, ticketLow: strings.ToLower(ticketKey)}
			ticketOwners[k] = append(ticketOwners[k], taskID)
		}
	}

	for k, owners := range ticketOwners {
		if len(owners) <= 1 {
			continue
		}
		sort.Strings(owners)
		for _, taskID := range owners {
			add(URLCollisionFinding{
				EntityKind:      "task",
				EntityID:        taskID,
				Field:           "ticket_key",
				Value:           k.projectKey + "/" + k.ticketLow,
				Code:            URLAuditCodeDuplicateProjectTicketKeyCI,
				Message:         fmt.Sprintf("case-insensitive duplicate (project_key, ticket_key) = (%q, %q) across tasks: %s", k.projectKey, k.ticketLow, strings.Join(owners, ", ")),
				SuggestedAction: "resolve duplicate ticket_key casing or assign distinct ticket keys within project",
			})
		}
	}

	for _, sp := range in.Specs {
		specID := strings.TrimSpace(sp.ID)
		slug := strings.TrimSpace(sp.Slug)
		repoRef := strings.ToLower(strings.TrimSpace(sp.RepoID))
		if repoRef == "" {
			repoRef = strings.ToLower(strings.TrimSpace(sp.RepoName))
		}
		projID := strings.ToLower(strings.TrimSpace(sp.ProjectID))

		if _, err := ValidateURLLeafIdentifier(slug); err != nil {
			add(URLCollisionFinding{
				EntityKind:      "spec",
				EntityID:        specID,
				Field:           "slug",
				Value:           slug,
				Code:            URLAuditCodeInvalidSpecSlug,
				Message:         fmt.Sprintf("spec %q has invalid slug %q: %v", specID, slug, err),
				SuggestedAction: "rename spec slug to a safe single URL path segment",
			})
		}

		if repoRef != "" {
			if err := ValidateProjectSegment(projID); err != nil {
				code := URLAuditCodeInvalidProjectSegment
				if errors.Is(err, ErrReservedProjectSegment) {
					code = URLAuditCodeReservedProjectSegment
				}
				add(URLCollisionFinding{
					EntityKind:      "spec",
					EntityID:        specID,
					Field:           "project_id",
					Value:           projID,
					Code:            code,
					Message:         fmt.Sprintf("spec %q has invalid project_id %q: %v", specID, projID, err),
					SuggestedAction: "align specs.project_id with a valid non-reserved repository project_id",
				})
			}
			if _, ok := knownRepos[repoRef]; !ok {
				add(URLCollisionFinding{
					EntityKind:      "spec",
					EntityID:        specID,
					Field:           "repo_id",
					Value:           repoRef,
					Code:            URLAuditCodeOrphanRepoReference,
					Message:         fmt.Sprintf("spec %q references unregistered repository %q", specID, repoRef),
					SuggestedAction: "register repository " + repoRef + " or clear repo_id for global specs",
				})
			}
		}
	}

	for _, adr := range in.ADRs {
		adrID := strings.TrimSpace(adr.ID)
		projID := strings.ToLower(strings.TrimSpace(adr.ProjectID))
		repoRef := strings.ToLower(strings.TrimSpace(adr.RepoName))

		if err := ValidateProjectSegment(projID); err != nil {
			code := URLAuditCodeInvalidProjectSegment
			if errors.Is(err, ErrReservedProjectSegment) {
				code = URLAuditCodeReservedProjectSegment
			}
			add(URLCollisionFinding{
				EntityKind:      "adr",
				EntityID:        adrID,
				Field:           "project_id",
				Value:           projID,
				Code:            code,
				Message:         fmt.Sprintf("adr %q has invalid project_id %q: %v", adrID, projID, err),
				SuggestedAction: "update adrs.project_id to a valid non-reserved project segment",
			})
		}

		if adr.Scope == ADRScopeService {
			if repoRef == "" {
				add(URLCollisionFinding{
					EntityKind:      "adr",
					EntityID:        adrID,
					Field:           "repo_name",
					Value:           "",
					Code:            URLAuditCodeOrphanRepoReference,
					Message:         fmt.Sprintf("service ADR %q has empty repo_name", adrID),
					SuggestedAction: "bind service ADR to a registered repository or switch scope to platform",
				})
			} else if _, ok := knownRepos[repoRef]; !ok {
				add(URLCollisionFinding{
					EntityKind:      "adr",
					EntityID:        adrID,
					Field:           "repo_name",
					Value:           repoRef,
					Code:            URLAuditCodeOrphanRepoReference,
					Message:         fmt.Sprintf("service ADR %q references unregistered repository %q", adrID, repoRef),
					SuggestedAction: "register repository " + repoRef + " in repositories table",
				})
			}
		}
	}

	sort.Slice(report.Findings, func(i, j int) bool {
		a, b := report.Findings[i], report.Findings[j]
		if a.EntityKind != b.EntityKind {
			return a.EntityKind < b.EntityKind
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if a.EntityID != b.EntityID {
			return a.EntityID < b.EntityID
		}
		if a.Field != b.Field {
			return a.Field < b.Field
		}
		return a.Value < b.Value
	})

	return report
}
