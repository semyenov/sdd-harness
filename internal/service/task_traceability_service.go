package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	ScenarioTraceStatusPassing    = "passing"
	ScenarioTraceStatusFailing    = "failing"
	ScenarioTraceStatusPending    = "pending"
	ScenarioTraceStatusStale      = "stale"
	ScenarioTraceStatusUnverified = "unverified"
)

// ErrAmbiguousSpec indicates that a spec slug exists in multiple repositories and requires an explicit repo filter.
var ErrAmbiguousSpec = errors.New("ambiguous spec slug across repositories")

// TaskTraceabilityStore is the narrow persistence interface required by TaskTraceabilityService.
type TaskTraceabilityStore interface {
	GetTask(ctx context.Context, id string) (*contracts.Task, error)
	UpsertMaterial(ctx context.Context, in store.UpsertMaterialInput) (*store.MaterialRecord, bool, error)
	UpsertSpecForRepo(ctx context.Context, repoName, slug, title, materialID, sha256Hex, specKind string) (*store.SpecRecord, bool, error)
	GetSpecBySlug(ctx context.Context, slug string) (*store.SpecRecord, error)
	GetSpecByRepoSlug(ctx context.Context, repoName, slug string) (*store.SpecRecord, error)
	ListAllSpecs(ctx context.Context) ([]store.SpecRecord, error)
	ListAdmissionsBySpec(ctx context.Context, specID string, limit int) ([]contracts.Admission, error)
	store.TaskSpecLinkStore
}

// TaskTraceabilityService coordinates mandatory task-spec linking, idempotent draft specs,
// revision-pinned scenario evidence, legacy task gap reporting, and bidirectional traceability projections.
type TaskTraceabilityService struct {
	repo    TaskTraceabilityStore
	audit   AuditEventWriter
	scanner *security.Scanner
}

// NewTaskTraceabilityService constructs a TaskTraceabilityService with narrow store and security dependencies.
func NewTaskTraceabilityService(repo TaskTraceabilityStore, audit AuditEventWriter, scanner *security.Scanner) *TaskTraceabilityService {
	if audit == nil && repo != nil {
		if w, ok := repo.(AuditEventWriter); ok {
			audit = w
		}
	}
	return &TaskTraceabilityService{
		repo:    repo,
		audit:   audit,
		scanner: scanner,
	}
}

// EnsureTaskSpecInput carries parameters for resolving an existing spec or atomically creating an idempotent draft spec.
type EnsureTaskSpecInput struct {
	ActorID          string
	RepoName         string
	SpecID           string
	SpecSlug         string
	SourceProposalID string
	SourceMaterialID string
	IdempotencyKey   string
	ChangeSlug       string
	TicketKey        string
	Title            string
	Description      string
	Goal             string
	ExpectedOutcome  string
}

// UpsertTaskSpecLinkInput describes a manual or automated link between a task and a specification revision.
type UpsertTaskSpecLinkInput struct {
	TaskID          string
	SpecID          string
	SpecSlug        string
	RepoName        string
	SpecRevision    int
	SpecSHA256      string
	RequirementRefs []string
	ScenarioIDs     []string
	LinkRole        string
	AgentKind       string
	SessionID       string
}

// RecordScenarioEvidenceInput captures a verification result for a scenario against a specific spec revision/SHA.
type RecordScenarioEvidenceInput struct {
	TaskID         string
	SpecID         string
	ScenarioID     string
	RequirementRef string
	Status         string
	EvidenceHash   string
	SpecRevision   int
	SpecSHA256     string
	CommitSHA      string
	AdmissionID    string
	Note           string
	AgentKind      string
	SessionID      string
}

// SpecLinkSuggestion is a strictly read-only candidate spec matched by title/slug for legacy tasks.
type SpecLinkSuggestion struct {
	SpecID      string `json:"spec_id"`
	RepoName    string `json:"repo_name,omitempty"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	MatchReason string `json:"match_reason"`
	Score       int    `json:"score"`
}

// TaskSpecLinksView represents the task's spec links along with explicit legacy gap and read-only suggestions.
type TaskSpecLinksView struct {
	TaskID          string               `json:"task_id"`
	MissingSpecLink bool                 `json:"missing_spec_link"`
	Links           []store.TaskSpecLink `json:"links"`
	Suggestions     []SpecLinkSuggestion `json:"suggestions"`
}

// TraceabilitySpecSummary is a compact projection of a specification's current revision metadata.
type TraceabilitySpecSummary struct {
	ID              string               `json:"id"`
	RepoName        string               `json:"repo_name,omitempty"`
	Slug            string               `json:"slug"`
	Title           string               `json:"title"`
	Status          contracts.SpecStatus `json:"status"`
	CurrentRevision int64                `json:"current_revision"`
	CurrentSHA256   string               `json:"current_sha256"`
	ApprovedSHA256  string               `json:"approved_sha256,omitempty"`
}

// TraceabilityTaskSummary is a compact projection of a task in traceability responses.
type TraceabilityTaskSummary struct {
	ID               string               `json:"id"`
	TicketKey        string               `json:"ticket_key,omitempty"`
	Title            string               `json:"title"`
	Status           contracts.TaskStatus `json:"status"`
	Phase            contracts.SDDPhase   `json:"phase"`
	SpecID           string               `json:"spec_id,omitempty"`
	SourceProposalID string               `json:"source_proposal_id,omitempty"`
}

// ScenarioTraceStatus shows the verification state of one scenario on the current spec revision plus historical checks.
type ScenarioTraceStatus struct {
	ScenarioID                string                        `json:"scenario_id"`
	RequirementRef            string                        `json:"requirement_ref,omitempty"`
	CurrentStatus             string                        `json:"current_status"`
	VerifiedOnCurrentRevision bool                          `json:"verified_on_current_revision"`
	CurrentEvidence           *store.ScenarioEvidenceEntry  `json:"current_evidence,omitempty"`
	HistoricalEvidence        []store.ScenarioEvidenceEntry `json:"historical_evidence"`
}

// TaskSpecLinkProjection enriches a task_spec_link with current spec state, revision drift flag, and scenario statuses.
type TaskSpecLinkProjection struct {
	Link            store.TaskSpecLink      `json:"link"`
	Spec            TraceabilitySpecSummary `json:"spec"`
	RevisionDrifted bool                    `json:"revision_drifted"`
	LegacySpecID    bool                    `json:"legacy_spec_id,omitempty"`
	Scenarios       []ScenarioTraceStatus   `json:"scenarios"`
}

// TraceabilityAdmission wraps an admission record with an indicator of whether it is directly bound by task_id.
type TraceabilityAdmission struct {
	Admission      contracts.Admission `json:"admission"`
	DirectTaskLink bool                `json:"direct_task_link"`
}

// TaskTraceability is the forward traceability graph starting from a task.
type TaskTraceability struct {
	Task            TraceabilityTaskSummary  `json:"task"`
	MissingSpecLink bool                     `json:"missing_spec_link"`
	Suggestions     []SpecLinkSuggestion     `json:"suggestions"`
	SpecLinks       []TaskSpecLinkProjection `json:"spec_links"`
	Admissions      []TraceabilityAdmission  `json:"admissions"`
}

// SpecTaskTraceItem describes one linked task in the reverse spec traceability projection.
type SpecTaskTraceItem struct {
	Task            TraceabilityTaskSummary `json:"task"`
	Link            store.TaskSpecLink      `json:"link"`
	RevisionDrifted bool                    `json:"revision_drifted"`
	Admissions      []contracts.Admission   `json:"admissions"`
}

// RequirementTraceItem aggregates tasks and scenario IDs associated with a requirement reference.
type RequirementTraceItem struct {
	RequirementRef string   `json:"requirement_ref"`
	TaskIDs        []string `json:"task_ids"`
	ScenarioIDs    []string `json:"scenario_ids"`
}

// SpecScenarioTraceItem aggregates verification status across all tasks linked to a spec scenario.
type SpecScenarioTraceItem struct {
	ScenarioID                string                        `json:"scenario_id"`
	RequirementRef            string                        `json:"requirement_ref,omitempty"`
	CurrentStatus             string                        `json:"current_status"`
	VerifiedOnCurrentRevision bool                          `json:"verified_on_current_revision"`
	LinkedTaskIDs             []string                      `json:"linked_task_ids"`
	CurrentEvidence           *store.ScenarioEvidenceEntry  `json:"current_evidence,omitempty"`
	HistoricalEvidence        []store.ScenarioEvidenceEntry `json:"historical_evidence"`
	Commits                   []string                      `json:"commits"`
}

// SpecTraceability is the reverse traceability graph starting from a specification.
type SpecTraceability struct {
	Spec                TraceabilitySpecSummary `json:"spec"`
	Tasks               []SpecTaskTraceItem     `json:"tasks"`
	Requirements        []RequirementTraceItem  `json:"requirements"`
	Scenarios           []SpecScenarioTraceItem `json:"scenarios"`
	UnverifiedScenarios []string                `json:"unverified_scenarios"`
	Admissions          []contracts.Admission   `json:"admissions"`
}

var reNonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

// EnsureSpecForNewTask resolves an explicitly referenced spec or atomically and idempotently
// creates a meaningful draft specification with Goal and Expected Outcome sections.
func (s *TaskTraceabilityService) EnsureSpecForNewTask(ctx context.Context, in EnsureTaskSpecInput) (*store.SpecRecord, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("traceability store unavailable")
	}
	specID := strings.TrimSpace(in.SpecID)
	specSlug := strings.TrimSpace(in.SpecSlug)
	repoName := strings.TrimSpace(in.RepoName)

	if specID != "" {
		sp, err := s.findSpecByID(ctx, specID)
		if err != nil {
			return nil, err
		}
		return sp, nil
	}
	if specSlug != "" {
		return s.resolveSpecByRepoSlug(ctx, repoName, specSlug)
	}

	if s.scanner == nil {
		return nil, fmt.Errorf("%w: draft spec creation rejected fail-closed", ErrScannerUnavailable)
	}
	rawTitle := strings.TrimSpace(in.Title)
	if rawTitle == "" {
		return nil, fmt.Errorf("%w: title is required to create a draft specification", ErrInvalidInput)
	}
	cleanTitle, err := s.scanOrFailClosed(ctx, in.ActorID, "", "", "draft_spec.title", rawTitle)
	if err != nil {
		return nil, err
	}
	rawGoal := strings.TrimSpace(in.Goal)
	if rawGoal == "" {
		rawGoal = rawTitle
	}
	cleanGoal, err := s.scanOrFailClosed(ctx, in.ActorID, "", "", "draft_spec.goal", rawGoal)
	if err != nil {
		return nil, err
	}
	rawOutcome := strings.TrimSpace(in.ExpectedOutcome)
	if rawOutcome == "" {
		rawOutcome = strings.TrimSpace(in.Description)
	}
	if rawOutcome == "" {
		rawOutcome = "Deliver and verify the scope described by: " + cleanTitle
	}
	cleanOutcome, err := s.scanOrFailClosed(ctx, in.ActorID, "", "", "draft_spec.expected_outcome", rawOutcome)
	if err != nil {
		return nil, err
	}

	slug := deriveDeterministicDraftSpecSlug(in, cleanTitle, cleanGoal, cleanOutcome)
	body := fmt.Sprintf("# Draft Specification: %s\n\n## Goal\n\n%s\n\n## Expected Outcome\n\n%s\n", cleanTitle, cleanGoal, cleanOutcome)
	shaHex := store.HashBytes([]byte(body))

	materialID := strings.TrimSpace(in.SourceMaterialID)
	specSHA := shaHex
	if materialID == "" {
		vikingURI := "viking://resources/team/draft-specs/" + slug + ".md"
		if repoName != "" {
			vikingURI = "viking://resources/repos/" + strings.Trim(repoName, "/") + "/draft-specs/" + slug + ".md"
		}
		extKey := "draft:spec:" + repoName + ":" + slug
		prov := map[string]any{
			"kind": "draft_spec",
			"slug": slug,
		}
		if repoName != "" {
			prov["repo_name"] = repoName
			prov["repo_id"] = repoName
		}
		if pid := strings.TrimSpace(in.SourceProposalID); pid != "" {
			prov["source_proposal_id"] = pid
		}

		mat, _, err := s.repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
			ExternalKey:   extKey,
			Zone:          contracts.ZoneTeam,
			VikingURI:     vikingURI,
			Title:         cleanTitle,
			BodyText:      body,
			Provenance:    prov,
			SourceVersion: shaHex[:min(12, len(shaHex))],
			TOC:           security.ExtractMarkdownTOC(body),
		})
		if err != nil {
			return nil, err
		}
		materialID = mat.ID
		specSHA = mat.BlobSHA256
	}

	sp, _, err := s.repo.UpsertSpecForRepo(ctx, repoName, slug, cleanTitle, materialID, specSHA, "internal")
	if err != nil {
		return nil, err
	}
	return sp, nil
}

// BindTaskToSpecInternal records a task_spec_link directly after task creation using resolved spec metadata.
func (s *TaskTraceabilityService) BindTaskToSpecInternal(ctx context.Context, taskID string, spec *store.SpecRecord, reqRefs, scenarioIDs []string, linkRole string) (*store.TaskSpecLink, error) {
	if s == nil || s.repo == nil || spec == nil {
		return nil, fmt.Errorf("%w: spec is required", ErrInvalidInput)
	}
	role, ok := store.NormalizeTaskSpecLinkRole(linkRole)
	if !ok {
		return nil, fmt.Errorf("%w: unsupported link_role %q", ErrInvalidInput, linkRole)
	}
	cleanReqs := reqRefs
	cleanScens := scenarioIDs
	if len(reqRefs) > 0 || len(scenarioIDs) > 0 {
		if s.scanner == nil {
			return nil, fmt.Errorf("%w: spec link metadata rejected fail-closed", ErrScannerUnavailable)
		}
		var err error
		if cleanReqs, err = s.scanStringSlice(ctx, "", "", "", "task_spec_link.requirement_refs", reqRefs); err != nil {
			return nil, err
		}
		if cleanScens, err = s.scanStringSlice(ctx, "", "", "", "task_spec_link.scenario_ids", scenarioIDs); err != nil {
			return nil, err
		}
	}
	return s.repo.UpsertTaskSpecLink(ctx, store.TaskSpecLink{
		TaskID:          taskID,
		SpecID:          spec.ID,
		SpecRevision:    int(spec.Revision),
		SpecSHA256:      spec.CurrentSHA256,
		RequirementRefs: store.NormalizeStringSet(cleanReqs),
		ScenarioIDs:     store.NormalizeStringSet(cleanScens),
		LinkRole:        role,
	})
}

// UpsertTaskSpecLink validates RBAC, scans user-supplied refs fail-closed, resolves the spec,
// and creates or updates the task_spec_links entry (including manual linking of legacy tasks).
func (s *TaskTraceabilityService) UpsertTaskSpecLink(ctx context.Context, actor store.Actor, in UpsertTaskSpecLinkInput) (*store.TaskSpecLink, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("traceability store unavailable")
	}
	if err := requireWriteActor(actor); err != nil {
		return nil, err
	}
	if s.scanner == nil {
		return nil, fmt.Errorf("%w: spec link update rejected fail-closed", ErrScannerUnavailable)
	}
	if _, err := s.repo.GetTask(ctx, in.TaskID); err != nil {
		return nil, err
	}

	role, ok := store.NormalizeTaskSpecLinkRole(in.LinkRole)
	if !ok {
		return nil, fmt.Errorf("%w: unsupported link_role %q", ErrInvalidInput, in.LinkRole)
	}

	var sp *store.SpecRecord
	var err error
	switch {
	case strings.TrimSpace(in.SpecID) != "":
		sp, err = s.findSpecByID(ctx, in.SpecID)
	case strings.TrimSpace(in.SpecSlug) != "":
		sp, err = s.resolveSpecByRepoSlug(ctx, in.RepoName, in.SpecSlug)
	default:
		return nil, fmt.Errorf("%w: spec_id or spec_slug is required", ErrInvalidInput)
	}
	if err != nil {
		return nil, err
	}

	cleanReqs, err := s.scanStringSlice(ctx, actor.ID, in.AgentKind, in.SessionID, "task_spec_link.requirement_refs", in.RequirementRefs)
	if err != nil {
		return nil, err
	}
	cleanScens, err := s.scanStringSlice(ctx, actor.ID, in.AgentKind, in.SessionID, "task_spec_link.scenario_ids", in.ScenarioIDs)
	if err != nil {
		return nil, err
	}

	rev := in.SpecRevision
	if rev <= 0 {
		rev = int(sp.Revision)
	}
	sha := strings.TrimSpace(in.SpecSHA256)
	if sha == "" {
		sha = sp.CurrentSHA256
	}

	link, err := s.repo.UpsertTaskSpecLink(ctx, store.TaskSpecLink{
		TaskID:          in.TaskID,
		SpecID:          sp.ID,
		SpecRevision:    rev,
		SpecSHA256:      sha,
		RequirementRefs: store.NormalizeStringSet(cleanReqs),
		ScenarioIDs:     store.NormalizeStringSet(cleanScens),
		LinkRole:        role,
	})
	if err != nil {
		return nil, err
	}

	s.recordAudit(ctx, actor.ID, in.AgentKind, in.SessionID, "task_spec_link.upserted", "allow",
		fmt.Sprintf("task_id=%s spec_id=%s rev=%d", link.TaskID, link.SpecID, link.SpecRevision), link.SpecSHA256)
	return link, nil
}

// DeleteTaskSpecLink removes a task-spec link after verifying RBAC and task existence.
func (s *TaskTraceabilityService) DeleteTaskSpecLink(ctx context.Context, actor store.Actor, taskID, specID string) (bool, error) {
	if s == nil || s.repo == nil {
		return false, errors.New("traceability store unavailable")
	}
	if err := requireWriteActor(actor); err != nil {
		return false, err
	}
	if _, err := s.repo.GetTask(ctx, taskID); err != nil {
		return false, err
	}
	return s.repo.DeleteTaskSpecLink(ctx, taskID, specID)
}

// ListTaskSpecLinks returns verified spec links for a task; for legacy tasks without verified links,
// returns missing_spec_link=true and strictly read-only title-matched suggestions (never auto-bound).
func (s *TaskTraceabilityService) ListTaskSpecLinks(ctx context.Context, taskID string) (*TaskSpecLinksView, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("traceability store unavailable")
	}
	task, err := s.repo.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	links, err := s.repo.ListTaskSpecLinks(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	allSpecs, err := s.repo.ListAllSpecs(ctx)
	if err != nil {
		return nil, err
	}
	specsByID := indexSpecsByID(allSpecs)

	out := &TaskSpecLinksView{
		TaskID:      task.ID,
		Links:       links,
		Suggestions: []SpecLinkSuggestion{},
	}
	if len(links) == 0 {
		if sp, ok := specsByID[strings.TrimSpace(task.SpecID)]; ok {
			out.Links = []store.TaskSpecLink{{
				TaskID:          task.ID,
				SpecID:          sp.ID,
				SpecRevision:    int(sp.Revision),
				SpecSHA256:      sp.CurrentSHA256,
				RequirementRefs: []string{},
				ScenarioIDs:     []string{},
				LinkRole:        store.TaskSpecLinkRoleImplements,
				CreatedAt:       task.CreatedAt,
				UpdatedAt:       task.UpdatedAt,
			}}
		} else {
			out.MissingSpecLink = true
			out.Suggestions = buildTitleSuggestions(task, allSpecs)
		}
	}
	return out, nil
}

// RecordScenarioEvidence records a scenario verification result pinned to (spec_revision, spec_sha256)
// in task_assignments.coverage_json, preserving all historical checks from previous revisions.
func (s *TaskTraceabilityService) RecordScenarioEvidence(ctx context.Context, actor store.Actor, in RecordScenarioEvidenceInput) (*store.ScenarioEvidenceRecord, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("traceability store unavailable")
	}
	if err := requireWriteActor(actor); err != nil {
		return nil, err
	}
	if s.scanner == nil {
		return nil, fmt.Errorf("%w: scenario evidence rejected fail-closed", ErrScannerUnavailable)
	}
	scenarioID := strings.TrimSpace(in.ScenarioID)
	evidenceHash := strings.TrimSpace(in.EvidenceHash)
	if scenarioID == "" || evidenceHash == "" {
		return nil, fmt.Errorf("%w: scenario_id and evidence_hash are required", ErrInvalidInput)
	}
	status, ok := store.NormalizeScenarioEvidenceStatus(in.Status)
	if !ok {
		return nil, fmt.Errorf("%w: unsupported scenario evidence status %q", ErrInvalidInput, in.Status)
	}

	cleanScenario, err := s.scanOrFailClosed(ctx, actor.ID, in.AgentKind, in.SessionID, "scenario_evidence.scenario_id", scenarioID)
	if err != nil {
		return nil, err
	}
	cleanReqRef, err := s.scanOrFailClosed(ctx, actor.ID, in.AgentKind, in.SessionID, "scenario_evidence.requirement_ref", strings.TrimSpace(in.RequirementRef))
	if err != nil {
		return nil, err
	}
	cleanHash, err := s.scanOrFailClosed(ctx, actor.ID, in.AgentKind, in.SessionID, "scenario_evidence.evidence_hash", evidenceHash)
	if err != nil {
		return nil, err
	}
	cleanNote, err := s.scanOrFailClosed(ctx, actor.ID, in.AgentKind, in.SessionID, "scenario_evidence.note", strings.TrimSpace(in.Note))
	if err != nil {
		return nil, err
	}
	cleanCommit, err := s.scanOrFailClosed(ctx, actor.ID, in.AgentKind, in.SessionID, "scenario_evidence.commit_sha", strings.TrimSpace(in.CommitSHA))
	if err != nil {
		return nil, err
	}

	task, err := s.repo.GetTask(ctx, in.TaskID)
	if err != nil {
		return nil, err
	}
	links, err := s.repo.ListTaskSpecLinks(ctx, task.ID)
	if err != nil {
		return nil, err
	}

	specID := strings.TrimSpace(in.SpecID)
	var matchedLink *store.TaskSpecLink
	if specID == "" {
		if len(links) > 0 {
			specID = links[0].SpecID
			matchedLink = &links[0]
		} else if strings.TrimSpace(task.SpecID) != "" {
			specID = strings.TrimSpace(task.SpecID)
		} else {
			return nil, fmt.Errorf("%w: task has no linked specification", ErrInvalidInput)
		}
	} else {
		for i := range links {
			if links[i].SpecID == specID {
				matchedLink = &links[i]
				break
			}
		}
	}

	sp, err := s.findSpecByID(ctx, specID)
	if err != nil {
		return nil, err
	}

	specRev := in.SpecRevision
	specSHA := strings.TrimSpace(in.SpecSHA256)
	if specRev <= 0 && specSHA == "" {
		if matchedLink != nil {
			specRev = matchedLink.SpecRevision
			specSHA = matchedLink.SpecSHA256
		}
		if specRev <= 0 {
			specRev = int(sp.Revision)
		}
		if specSHA == "" {
			specSHA = sp.CurrentSHA256
		}
	}

	rec, err := s.repo.RecordTaskScenarioEvidence(ctx, task.ID, store.ScenarioEvidenceEntry{
		SpecID:         sp.ID,
		SpecRevision:   specRev,
		SpecSHA256:     specSHA,
		ScenarioID:     cleanScenario,
		RequirementRef: cleanReqRef,
		Status:         status,
		EvidenceHash:   cleanHash,
		CommitSHA:      cleanCommit,
		AdmissionID:    strings.TrimSpace(in.AdmissionID),
		ActorID:        actor.ID,
		Note:           cleanNote,
	})
	if err != nil {
		return nil, err
	}

	s.recordAudit(ctx, actor.ID, in.AgentKind, in.SessionID, "scenario_evidence.recorded", "allow",
		fmt.Sprintf("task_id=%s spec_id=%s scenario=%s status=%s rev=%d", task.ID, sp.ID, cleanScenario, status, specRev), cleanHash)
	return rec, nil
}

// GetTaskTraceability computes the forward traceability graph from a task to spec revisions,
// scenarios (current status vs historical evidence), admissions, and legacy gaps/suggestions.
func (s *TaskTraceabilityService) GetTaskTraceability(ctx context.Context, taskID string) (*TaskTraceability, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("traceability store unavailable")
	}
	task, err := s.repo.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	links, err := s.repo.ListTaskSpecLinks(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	allSpecs, err := s.repo.ListAllSpecs(ctx)
	if err != nil {
		return nil, err
	}
	specsByID := indexSpecsByID(allSpecs)

	evidenceRecs, err := s.repo.ListTaskScenarioEvidence(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	evBySpecScenario := make(map[string]store.ScenarioEvidenceRecord, len(evidenceRecs))
	evScenariosBySpec := make(map[string][]string)
	for _, rec := range evidenceRecs {
		evBySpecScenario[rec.SpecID+"\x00"+rec.ScenarioID] = rec
		evScenariosBySpec[rec.SpecID] = append(evScenariosBySpec[rec.SpecID], rec.ScenarioID)
	}

	out := &TaskTraceability{
		Task:        summarizeTask(*task),
		Suggestions: []SpecLinkSuggestion{},
		SpecLinks:   make([]TaskSpecLinkProjection, 0, len(links)),
		Admissions:  []TraceabilityAdmission{},
	}

	type effectiveLink struct {
		link   store.TaskSpecLink
		legacy bool
	}
	effective := make([]effectiveLink, 0, max(1, len(links)))
	for _, l := range links {
		effective = append(effective, effectiveLink{link: l})
	}
	if len(effective) == 0 {
		if sp, ok := specsByID[strings.TrimSpace(task.SpecID)]; ok {
			effective = append(effective, effectiveLink{
				link: store.TaskSpecLink{
					TaskID:          task.ID,
					SpecID:          sp.ID,
					SpecRevision:    int(sp.Revision),
					SpecSHA256:      sp.CurrentSHA256,
					RequirementRefs: []string{},
					ScenarioIDs:     []string{},
					LinkRole:        store.TaskSpecLinkRoleImplements,
					CreatedAt:       task.CreatedAt,
					UpdatedAt:       task.UpdatedAt,
				},
				legacy: true,
			})
		} else {
			out.MissingSpecLink = true
			out.Suggestions = buildTitleSuggestions(task, allSpecs)
		}
	}

	linkedSpecIDs := make([]string, 0, len(effective))
	for _, el := range effective {
		sp, ok := specsByID[el.link.SpecID]
		if !ok {
			continue
		}
		linkedSpecIDs = append(linkedSpecIDs, sp.ID)
		drifted := isLinkRevisionDrifted(el.link, sp)
		scenarioIDs := store.NormalizeStringSet(append(slices.Clone(el.link.ScenarioIDs), evScenariosBySpec[sp.ID]...))
		scenarios := make([]ScenarioTraceStatus, 0, len(scenarioIDs))
		for _, scID := range scenarioIDs {
			rec := evBySpecScenario[sp.ID+"\x00"+scID]
			scenarios = append(scenarios, evaluateScenarioStatus(scID, rec.RequirementRef, rec.History, sp))
		}
		out.SpecLinks = append(out.SpecLinks, TaskSpecLinkProjection{
			Link:            el.link,
			Spec:            summarizeSpec(sp),
			RevisionDrifted: drifted,
			LegacySpecID:    el.legacy,
			Scenarios:       scenarios,
		})
	}

	directAdms, err := s.repo.ListTaskAdmissions(ctx, task.ID, 50)
	if err != nil {
		return nil, err
	}
	seenAdm := make(map[string]struct{}, len(directAdms))
	for _, adm := range directAdms {
		seenAdm[adm.ID] = struct{}{}
		out.Admissions = append(out.Admissions, TraceabilityAdmission{
			Admission:      adm,
			DirectTaskLink: true,
		})
	}
	for _, spID := range linkedSpecIDs {
		specAdms, aErr := s.repo.ListAdmissionsBySpec(ctx, spID, 20)
		if aErr != nil {
			continue
		}
		for _, adm := range specAdms {
			if _, dup := seenAdm[adm.ID]; dup {
				continue
			}
			// Do not leak another task's explicit admission onto this task.
			if adm.TaskID != "" && adm.TaskID != task.ID {
				continue
			}
			seenAdm[adm.ID] = struct{}{}
			out.Admissions = append(out.Admissions, TraceabilityAdmission{
				Admission:      adm,
				DirectTaskLink: adm.TaskID == task.ID,
			})
		}
	}
	return out, nil
}

// GetSpecTraceability computes the reverse traceability graph from a specification (repo_name, slug)
// to all linked tasks, requirements, scenario statuses on the current revision, historical checks, and commits.
func (s *TaskTraceabilityService) GetSpecTraceability(ctx context.Context, repoName, slug string) (*SpecTraceability, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("traceability store unavailable")
	}
	sp, err := s.resolveSpecByRepoSlug(ctx, repoName, slug)
	if err != nil {
		return nil, err
	}

	links, err := s.repo.ListSpecTaskLinks(ctx, sp.ID)
	if err != nil {
		return nil, err
	}
	evidenceRecs, err := s.repo.ListSpecScenarioEvidence(ctx, sp.ID)
	if err != nil {
		return nil, err
	}
	specAdms, err := s.repo.ListAdmissionsBySpec(ctx, sp.ID, 100)
	if err != nil {
		return nil, err
	}

	reqTasks := make(map[string][]string)
	reqScenarios := make(map[string][]string)
	scenarioTasks := make(map[string][]string)
	scenarioReqRef := make(map[string]string)
	scenarioHistory := make(map[string][]store.ScenarioEvidenceEntry)
	scenarioCommits := make(map[string][]string)

	tasksOut := make([]SpecTaskTraceItem, 0, len(links))
	for _, l := range links {
		t, tErr := s.repo.GetTask(ctx, l.TaskID)
		if tErr != nil {
			continue
		}
		tAdms, aErr := s.repo.ListTaskAdmissions(ctx, t.ID, 20)
		if aErr != nil {
			tAdms = []contracts.Admission{}
		}
		tasksOut = append(tasksOut, SpecTaskTraceItem{
			Task:            summarizeTask(*t),
			Link:            l,
			RevisionDrifted: isLinkRevisionDrifted(l, *sp),
			Admissions:      tAdms,
		})
		for _, r := range l.RequirementRefs {
			reqTasks[r] = append(reqTasks[r], t.ID)
			reqScenarios[r] = append(reqScenarios[r], l.ScenarioIDs...)
		}
		for _, scID := range l.ScenarioIDs {
			scenarioTasks[scID] = append(scenarioTasks[scID], t.ID)
			for _, adm := range tAdms {
				if strings.TrimSpace(adm.CommitSHA) != "" {
					scenarioCommits[scID] = append(scenarioCommits[scID], adm.CommitSHA)
				}
			}
		}
	}

	for _, rec := range evidenceRecs {
		scID := rec.ScenarioID
		scenarioTasks[scID] = append(scenarioTasks[scID], rec.TaskID)
		if rec.RequirementRef != "" {
			if scenarioReqRef[scID] == "" {
				scenarioReqRef[scID] = rec.RequirementRef
			}
			reqTasks[rec.RequirementRef] = append(reqTasks[rec.RequirementRef], rec.TaskID)
			reqScenarios[rec.RequirementRef] = append(reqScenarios[rec.RequirementRef], scID)
		}
		scenarioHistory[scID] = append(scenarioHistory[scID], rec.History...)
		for _, h := range rec.History {
			if strings.TrimSpace(h.CommitSHA) != "" {
				scenarioCommits[scID] = append(scenarioCommits[scID], h.CommitSHA)
			}
		}
	}

	reqKeys := make([]string, 0, len(reqTasks))
	for k := range reqTasks {
		reqKeys = append(reqKeys, k)
	}
	slices.Sort(reqKeys)
	reqsOut := make([]RequirementTraceItem, 0, len(reqKeys))
	for _, r := range reqKeys {
		reqsOut = append(reqsOut, RequirementTraceItem{
			RequirementRef: r,
			TaskIDs:        store.NormalizeStringSet(reqTasks[r]),
			ScenarioIDs:    store.NormalizeStringSet(reqScenarios[r]),
		})
	}

	scenKeys := make([]string, 0, len(scenarioTasks))
	for k := range scenarioTasks {
		scenKeys = append(scenKeys, k)
	}
	slices.Sort(scenKeys)
	scenariosOut := make([]SpecScenarioTraceItem, 0, len(scenKeys))
	unverified := make([]string, 0)
	for _, scID := range scenKeys {
		hist := slices.Clone(scenarioHistory[scID])
		slices.SortFunc(hist, func(a, b store.ScenarioEvidenceEntry) int {
			return a.VerifiedAt.Compare(b.VerifiedAt)
		})
		st := evaluateScenarioStatus(scID, scenarioReqRef[scID], hist, *sp)
		item := SpecScenarioTraceItem{
			ScenarioID:                st.ScenarioID,
			RequirementRef:            st.RequirementRef,
			CurrentStatus:             st.CurrentStatus,
			VerifiedOnCurrentRevision: st.VerifiedOnCurrentRevision,
			LinkedTaskIDs:             store.NormalizeStringSet(scenarioTasks[scID]),
			CurrentEvidence:           st.CurrentEvidence,
			HistoricalEvidence:        st.HistoricalEvidence,
			Commits:                   store.NormalizeStringSet(scenarioCommits[scID]),
		}
		scenariosOut = append(scenariosOut, item)
		if st.CurrentStatus == ScenarioTraceStatusStale || st.CurrentStatus == ScenarioTraceStatusUnverified {
			unverified = append(unverified, scID)
		}
	}

	return &SpecTraceability{
		Spec:                summarizeSpec(*sp),
		Tasks:               tasksOut,
		Requirements:        reqsOut,
		Scenarios:           scenariosOut,
		UnverifiedScenarios: unverified,
		Admissions:          specAdms,
	}, nil
}

func evaluateScenarioStatus(scenarioID, reqRef string, history []store.ScenarioEvidenceEntry, sp store.SpecRecord) ScenarioTraceStatus {
	out := ScenarioTraceStatus{
		ScenarioID:         scenarioID,
		RequirementRef:     reqRef,
		CurrentStatus:      ScenarioTraceStatusUnverified,
		HistoricalEvidence: []store.ScenarioEvidenceEntry{},
	}
	if len(history) == 0 {
		return out
	}

	var currentMatches []store.ScenarioEvidenceEntry
	for _, entry := range history {
		if evidenceMatchesCurrentSpec(entry, sp.Revision, sp.CurrentSHA256) {
			currentMatches = append(currentMatches, entry)
		} else {
			out.HistoricalEvidence = append(out.HistoricalEvidence, entry)
		}
	}

	if len(currentMatches) > 0 {
		latest := currentMatches[len(currentMatches)-1]
		out.CurrentStatus = latest.Status
		out.VerifiedOnCurrentRevision = latest.Status == store.ScenarioEvidenceStatusPassing
		cp := latest
		out.CurrentEvidence = &cp
		if len(currentMatches) > 1 {
			out.HistoricalEvidence = append(out.HistoricalEvidence, currentMatches[:len(currentMatches)-1]...)
		}
		return out
	}

	// Evidence exists only for older spec revisions / changed SHA-256: never transfer to current revision.
	out.CurrentStatus = ScenarioTraceStatusStale
	out.VerifiedOnCurrentRevision = false
	return out
}

func evidenceMatchesCurrentSpec(entry store.ScenarioEvidenceEntry, curRev int64, curSHA string) bool {
	curSHA = strings.TrimSpace(curSHA)
	entrySHA := strings.TrimSpace(entry.SpecSHA256)
	if curSHA != "" {
		if entrySHA != curSHA {
			return false
		}
		if curRev > 0 && entry.SpecRevision > 0 && int64(entry.SpecRevision) != curRev {
			return false
		}
		return true
	}
	return curRev > 0 && int64(entry.SpecRevision) == curRev
}

func isLinkRevisionDrifted(link store.TaskSpecLink, sp store.SpecRecord) bool {
	if strings.TrimSpace(sp.CurrentSHA256) != "" && strings.TrimSpace(link.SpecSHA256) != strings.TrimSpace(sp.CurrentSHA256) {
		return true
	}
	if sp.Revision > 0 && link.SpecRevision > 0 && int64(link.SpecRevision) != sp.Revision {
		return true
	}
	return false
}

func (s *TaskTraceabilityService) findSpecByID(ctx context.Context, specID string) (*store.SpecRecord, error) {
	specID = strings.TrimSpace(specID)
	if specID == "" {
		return nil, store.ErrNotFound
	}
	all, err := s.repo.ListAllSpecs(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].ID == specID {
			cp := all[i]
			return &cp, nil
		}
	}
	return nil, store.ErrNotFound
}

func (s *TaskTraceabilityService) resolveSpecByRepoSlug(ctx context.Context, repoName, slug string) (*store.SpecRecord, error) {
	repoName = strings.TrimSpace(repoName)
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, store.ErrNotFound
	}
	if repoName != "" {
		return s.repo.GetSpecByRepoSlug(ctx, repoName, slug)
	}
	if sp, err := s.repo.GetSpecBySlug(ctx, slug); err == nil {
		return sp, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	all, err := s.repo.ListAllSpecs(ctx)
	if err != nil {
		return nil, err
	}
	matches := make([]store.SpecRecord, 0, 2)
	for _, sp := range all {
		if sp.Slug == slug {
			matches = append(matches, sp)
		}
	}
	switch len(matches) {
	case 0:
		return nil, store.ErrNotFound
	case 1:
		cp := matches[0]
		return &cp, nil
	default:
		return nil, fmt.Errorf("%w: slug %q exists in %d repositories; specify ?repo=<repo_name>", ErrAmbiguousSpec, slug, len(matches))
	}
}

func indexSpecsByID(specs []store.SpecRecord) map[string]store.SpecRecord {
	m := make(map[string]store.SpecRecord, len(specs))
	for _, sp := range specs {
		m[sp.ID] = sp
	}
	return m
}

func summarizeSpec(sp store.SpecRecord) TraceabilitySpecSummary {
	return TraceabilitySpecSummary{
		ID:              sp.ID,
		RepoName:        sp.RepoName,
		Slug:            sp.Slug,
		Title:           sp.Title,
		Status:          sp.Status,
		CurrentRevision: sp.Revision,
		CurrentSHA256:   sp.CurrentSHA256,
		ApprovedSHA256:  sp.ApprovedSHA256,
	}
}

func summarizeTask(t contracts.Task) TraceabilityTaskSummary {
	return TraceabilityTaskSummary{
		ID:               t.ID,
		TicketKey:        t.TicketKey,
		Title:            t.Title,
		Status:           t.Status,
		Phase:            t.Phase,
		SpecID:           t.SpecID,
		SourceProposalID: t.SourceProposalID,
	}
}

func buildTitleSuggestions(task *contracts.Task, specs []store.SpecRecord) []SpecLinkSuggestion {
	if task == nil || len(specs) == 0 {
		return []SpecLinkSuggestion{}
	}
	taskTokens := tokenizeForSuggestion(task.Title + " " + task.ChangeSlug)
	if len(taskTokens) == 0 {
		return []SpecLinkSuggestion{}
	}
	cands := make([]SpecLinkSuggestion, 0)
	for _, sp := range specs {
		specTokens := tokenizeForSuggestion(sp.Title + " " + sp.Slug)
		score := 0
		for tok := range taskTokens {
			if _, ok := specTokens[tok]; ok {
				score++
			}
		}
		if score > 0 {
			cands = append(cands, SpecLinkSuggestion{
				SpecID:      sp.ID,
				RepoName:    sp.RepoName,
				Slug:        sp.Slug,
				Title:       sp.Title,
				MatchReason: "title_suggestion",
				Score:       score,
			})
		}
	}
	slices.SortFunc(cands, func(a, b SpecLinkSuggestion) int {
		if a.Score != b.Score {
			if a.Score > b.Score {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.RepoName, b.RepoName); c != 0 {
			return c
		}
		return strings.Compare(a.Slug, b.Slug)
	})
	if len(cands) > 5 {
		cands = cands[:5]
	}
	return cands
}

func tokenizeForSuggestion(raw string) map[string]struct{} {
	clean := strings.ToLower(raw)
	clean = strings.NewReplacer("/", " ", "-", " ", "_", " ", ":", " ", ".", " ", ",", " ").Replace(clean)
	out := make(map[string]struct{})
	for tok := range strings.FieldsSeq(clean) {
		if len([]rune(tok)) < 3 {
			continue
		}
		out[tok] = struct{}{}
	}
	return out
}

func deriveDeterministicDraftSpecSlug(in EnsureTaskSpecInput, cleanTitle, cleanGoal, cleanOutcome string) string {
	repo := strings.TrimSpace(in.RepoName)
	if pid := strings.TrimSpace(in.SourceProposalID); pid != "" {
		return "draft-proposal-" + shortCleanSlugToken(pid)
	}
	if ik := strings.TrimSpace(in.IdempotencyKey); ik != "" {
		return "draft-task-" + shortDigest(repo+"\x00"+ik)
	}
	if cs := strings.TrimSpace(in.ChangeSlug); cs != "" {
		return boundSlug("draft-" + slugifyASCII(cs))
	}
	if tk := strings.TrimSpace(in.TicketKey); tk != "" {
		return boundSlug("draft-" + slugifyASCII(tk))
	}
	base := slugifyASCII(cleanTitle)
	if len(base) > 48 {
		base = strings.TrimRight(base[:48], "-")
	}
	digest := shortDigest(repo + "\x00" + cleanTitle + "\x00" + cleanGoal + "\x00" + cleanOutcome)
	return boundSlug("draft-" + base + "-" + digest)
}

func slugifyASCII(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = reNonSlugChars.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "spec"
	}
	return s
}

func shortCleanSlugToken(raw string) string {
	s := slugifyASCII(raw)
	if len(s) > 12 {
		s = strings.TrimRight(s[:12], "-")
	}
	if s == "" {
		return shortDigest(raw)
	}
	return s
}

func shortDigest(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])[:10]
}

func boundSlug(slug string) string {
	if len(slug) > 96 {
		slug = strings.TrimRight(slug[:96], "-")
	}
	return slug
}

func requireWriteActor(actor store.Actor) error {
	if strings.TrimSpace(actor.ID) == "" {
		return fmt.Errorf("%w: actor is required", ErrForbidden)
	}
	if actor.Role == contracts.RoleViewer {
		return fmt.Errorf("%w: viewer role cannot modify task traceability", ErrForbidden)
	}
	return nil
}

func (s *TaskTraceabilityService) scanOrFailClosed(ctx context.Context, actorID, agentKind, sessionID, field, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	sanitized, findings := s.scanner.SanitizeForIngestion(raw)
	if len(findings) > 0 {
		s.recordAudit(ctx, actorID, agentKind, sessionID, field+".blocked", "deny", "secret_rule="+findings[0].RuleID, "")
		return "", fmt.Errorf("%w: %s (%s)", ErrSecretDetected, field, findings[0].RuleID)
	}
	return sanitized, nil
}

func (s *TaskTraceabilityService) scanStringSlice(ctx context.Context, actorID, agentKind, sessionID, field string, items []string) ([]string, error) {
	out := make([]string, 0, len(items))
	for _, raw := range items {
		clean, err := s.scanOrFailClosed(ctx, actorID, agentKind, sessionID, field, strings.TrimSpace(raw))
		if err != nil {
			return nil, err
		}
		if clean != "" {
			out = append(out, clean)
		}
	}
	return out, nil
}

func (s *TaskTraceabilityService) recordAudit(ctx context.Context, actorID, agentKind, sessionID, hookEvent, decision, reason, sha string) {
	if s.audit == nil {
		return
	}
	_ = s.audit.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    strings.TrimSpace(actorID),
		AgentKind:  strings.TrimSpace(agentKind),
		SessionID:  strings.TrimSpace(sessionID),
		Phase:      contracts.PhaseSpec,
		HookEvent:  hookEvent,
		Decision:   decision,
		Audience:   store.AudienceTeam,
		Reason:     reason,
		FileSHA256: sha,
	}})
}
