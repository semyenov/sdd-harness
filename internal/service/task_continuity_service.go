package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// Continuity state constants for TaskContinuitySummary.State.
const (
	ContinuityStateActiveDecision  = "active_decision"
	ContinuityStateReviewRequired  = "review_required"
	ContinuityStateHandoffPending  = "handoff_pending"
	ContinuityStateCompleted       = "completed"
	ContinuityStateMissingEvidence = "missing_evidence"
)

// Completion fact status constants (decision 0e838558).
const (
	FactStatusConfirmed     = "confirmed"
	FactStatusQueued        = "queued"
	FactStatusPending       = "pending"
	FactStatusFailed        = "failed"
	FactStatusMissing       = "missing"
	FactStatusNotApplicable = "not_applicable"
)

// TaskContinuityStore is the narrow subset of store.Repository used by TaskContinuityService.
// All methods already exist on store.Repository (no store interface or schema changes required).
type TaskContinuityStore interface {
	GetTask(ctx context.Context, id string) (*contracts.Task, error)
	ListTaskMessages(ctx context.Context, filter store.TaskMessageFilter) ([]store.TaskMessage, error)
	ListActionPages(ctx context.Context, filter store.ActionPageFilter) ([]store.ActionPage, error)
	ListActors(ctx context.Context) ([]store.Actor, error)
	ReadWorkflow(ctx context.Context, taskID string) (store.Workflow, error)
	ListTaskRepositories(ctx context.Context, taskID string) ([]store.TaskRepositoryLink, error)
	ListRepositories(ctx context.Context) ([]store.RepositoryRecord, error)
	ListSources(ctx context.Context) ([]store.Source, error)
	GetSpecBySlug(ctx context.Context, slug string) (*store.SpecRecord, error)
	GetSpecByRepoSlug(ctx context.Context, repoName, slug string) (*store.SpecRecord, error)
	ListAllSpecs(ctx context.Context) ([]store.SpecRecord, error)
	ListSpecRevisions(ctx context.Context, specID string) ([]store.SpecRevisionRecord, error)
	GetMaterial(ctx context.Context, id string) (*store.MaterialRecord, error)
	ListAdmissions(ctx context.Context, specID string, limit int) ([]contracts.Admission, error)
	ListAdmissionsBySpec(ctx context.Context, specID string, limit int) ([]contracts.Admission, error)
	GetCapabilityMaintainer(ctx context.Context, capability string) (store.CapabilityMaintainer, error)
	ListTaskHandoffs(ctx context.Context, filter store.TaskHandoffFilter) ([]store.TaskHandoff, error)
	ListAgentLeases(ctx context.Context, filter store.AgentLeaseFilter) ([]store.AgentLease, error)
	GetURIOwnership(ctx context.Context, vikingURI string) (*store.URIOwnership, error)
	ListPendingPublicationIntents(ctx context.Context, limit int) ([]store.PublicationIntent, error)
}

// ContinuitySnapshot identifies a concrete reviewable snapshot or spec version.
type ContinuitySnapshot struct {
	SnapshotRef string     `json:"snapshot_ref"`
	ShortRef    string     `json:"short_ref"`
	Revision    int64      `json:"revision,omitempty"`
	Source      string     `json:"source"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// ContinuityDecision describes an active or historical review decision tied to a snapshot.
type ContinuityDecision struct {
	Status      string     `json:"status"`  // active | historical
	Verdict     string     `json:"verdict"` // approved | changes_requested | answered
	SnapshotRef string     `json:"snapshot_ref,omitempty"`
	ShortRef    string     `json:"short_ref,omitempty"`
	ActorID     string     `json:"actor_id,omitempty"`
	ActorName   string     `json:"actor_name,omitempty"`
	PageID      string     `json:"page_id,omitempty"`
	Title       string     `json:"title,omitempty"`
	URLPath     string     `json:"url_path,omitempty"`
	DecidedAt   *time.Time `json:"decided_at,omitempty"`
}

// ContinuityCheckResult summarizes the latest deterministic verification result.
type ContinuityCheckResult struct {
	SnapshotRef  string     `json:"snapshot_ref,omitempty"`
	ShortRef     string     `json:"short_ref,omitempty"`
	CommitSHA    string     `json:"commit_sha,omitempty"`
	ChecksPassed bool       `json:"checks_passed"`
	PassedCount  int        `json:"passed_count"`
	TotalCount   int        `json:"total_count"`
	Source       string     `json:"source"`
	RecordedAt   *time.Time `json:"recorded_at,omitempty"`
}

// ContinuityNextStep describes the single allowed next step for continuing the task.
type ContinuityNextStep struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	ActionLabel string `json:"action_label,omitempty"`
	ActionURL   string `json:"action_url,omitempty"`
	PageID      string `json:"page_id,omitempty"`
}

// ContinuityActor identifies a team member who is eligible to perform the next step.
type ContinuityActor struct {
	ActorID     string `json:"actor_id"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// ContinuityCommitRef links a completed task to its final verified commit.
type ContinuityCommitRef struct {
	RepoID      string     `json:"repo_id,omitempty"`
	Branch      string     `json:"branch,omitempty"`
	CommitSHA   string     `json:"commit_sha"`
	ShortSHA    string     `json:"short_sha"`
	Source      string     `json:"source"`
	URLPath     string     `json:"url_path,omitempty"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
}

// MissingConfirmation names a specific confirmation absent on a task (especially legacy tasks).
type MissingConfirmation struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// GitCommitFact represents completion fact 1: final commit in the target branch.
type GitCommitFact struct {
	Status      string     `json:"status"` // confirmed | missing
	RepoID      string     `json:"repo_id,omitempty"`
	Branch      string     `json:"branch,omitempty"`
	CommitSHA   string     `json:"commit_sha,omitempty"`
	ShortSHA    string     `json:"short_sha,omitempty"`
	Source      string     `json:"source,omitempty"`
	MessageID   string     `json:"message_id,omitempty"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
}

// HubSpecPublicationFact represents completion fact 2: specific spec revision published in CTX Hub.
type HubSpecPublicationFact struct {
	Status            string     `json:"status"` // confirmed | pending | failed | missing
	RepoID            string     `json:"repo_id,omitempty"`
	SpecID            string     `json:"spec_id,omitempty"`
	SpecSlug          string     `json:"spec_slug,omitempty"`
	Revision          int64      `json:"revision,omitempty"`
	SHA256            string     `json:"sha256,omitempty"`
	ShortSHA          string     `json:"short_sha,omitempty"`
	ApprovedSHA256    string     `json:"approved_sha256,omitempty"`
	MaterialID        string     `json:"material_id,omitempty"`
	MaterialVersionID string     `json:"material_version_id,omitempty"`
	VikingURI         string     `json:"viking_uri,omitempty"`
	Source            string     `json:"source,omitempty"`
	ConfirmedAt       *time.Time `json:"confirmed_at,omitempty"`
	LastError         string     `json:"last_error,omitempty"`
}

// SearchIndexFact represents completion fact 3: confirmation that the exact spec version is indexed in OpenViking.
type SearchIndexFact struct {
	Status        string     `json:"status"` // confirmed | queued | pending | failed | not_applicable
	RepoID        string     `json:"repo_id,omitempty"`
	VikingURI     string     `json:"viking_uri,omitempty"`
	TargetSHA256  string     `json:"target_sha256,omitempty"`
	IndexedSHA256 string     `json:"indexed_sha256,omitempty"`
	Source        string     `json:"source,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	ConfirmedAt   *time.Time `json:"confirmed_at,omitempty"`
}

// TaskCompletionFacts separates work acceptance from search readiness and exposes the 3 verifiable facts.
type TaskCompletionFacts struct {
	AcceptanceStatus   string                 `json:"acceptance_status"`   // accepted | in_review | in_progress | unknown
	SearchAvailability string                 `json:"search_availability"` // ready | queued | pending | failed | not_applicable
	Retryable          bool                   `json:"retryable"`
	RetrySourceName    string                 `json:"retry_source_name,omitempty"`
	GitCommit          GitCommitFact          `json:"git_commit"`
	HubSpecPublication HubSpecPublicationFact `json:"hub_spec_publication"`
	SearchIndex        SearchIndexFact        `json:"search_index"`
}

// TaskContinuitySummary is the single read-time continuity and completion-facts DTO shared by Web UI, API, and CLI.
type TaskContinuitySummary struct {
	TaskID               string                 `json:"task_id"`
	TicketKey            string                 `json:"ticket_key,omitempty"`
	TaskStatus           contracts.TaskStatus   `json:"task_status"`
	State                string                 `json:"state"`
	CurrentSnapshot      *ContinuitySnapshot    `json:"current_snapshot,omitempty"`
	ActiveDecision       *ContinuityDecision    `json:"active_decision,omitempty"`
	HistoricalDecision   *ContinuityDecision    `json:"historical_decision,omitempty"`
	Verification         *ContinuityCheckResult `json:"verification,omitempty"`
	NextStep             ContinuityNextStep     `json:"next_step"`
	EligibleActors       []ContinuityActor      `json:"eligible_actors,omitempty"`
	FinalCommit          *ContinuityCommitRef   `json:"final_commit,omitempty"`
	MissingConfirmations []MissingConfirmation  `json:"missing_confirmations,omitempty"`
	CompletionFacts      TaskCompletionFacts    `json:"completion_facts"`
}

// TaskContinuityService computes read-time task continuity summaries and completion facts.
type TaskContinuityService struct {
	store TaskContinuityStore
}

// NewTaskContinuityService constructs a TaskContinuityService backed by an existing store.Repository.
func NewTaskContinuityService(repo TaskContinuityStore) *TaskContinuityService {
	return &TaskContinuityService{store: repo}
}

var (
	reExecutionReportCommit = regexp.MustCompile("(?m)^-\\s*\\*\\*Commit:\\*\\*\\s*`([0-9a-zA-Z._/-]{4,64})`")
	reGenericCommitSHA      = regexp.MustCompile(`(?i)\bcommit(?:_sha)?[=:\s]+([0-9a-f]{7,40})\b`)
	reTokenLike             = regexp.MustCompile(`(?i)(bearer\s+[A-Za-z0-9._-]+|token=[A-Za-z0-9._-]+|password=[^\s&;]+|secret=[^\s&;]+)`)
)

// BuildSummary computes the TaskContinuitySummary and TaskCompletionFacts for taskID
// with viewer ACL enforcement on action pages and messages.
func (s *TaskContinuityService) BuildSummary(ctx context.Context, taskID, viewerID string, viewerAdmin bool) (*TaskContinuitySummary, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("task continuity store unavailable")
	}
	task, err := s.store.GetTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return nil, err
	}

	msgs, err := s.store.ListTaskMessages(ctx, store.TaskMessageFilter{
		TaskID:        task.ID,
		ViewerActorID: viewerID,
		ViewerIsAdmin: viewerAdmin,
		EnforceACL:    true,
		Limit:         500,
	})
	if err != nil {
		return nil, err
	}
	pages, err := s.store.ListActionPages(ctx, store.ActionPageFilter{
		TaskID:        task.ID,
		ViewerActorID: viewerID,
		ViewerIsAdmin: viewerAdmin,
		EnforceACL:    true,
		Limit:         100,
	})
	if err != nil {
		return nil, err
	}
	actors, _ := s.store.ListActors(ctx)
	wf, _ := s.store.ReadWorkflow(ctx, task.ID)
	repoLinks, _ := s.store.ListTaskRepositories(ctx, task.ID)
	sources, _ := s.store.ListSources(ctx)
	handoffs, _ := s.store.ListTaskHandoffs(ctx, store.TaskHandoffFilter{TaskID: task.ID, Limit: 50})
	leases, _ := s.store.ListAgentLeases(ctx, store.AgentLeaseFilter{TaskID: task.ID, ActiveOnly: true, Limit: 20})

	actorByID := make(map[string]store.Actor, len(actors))
	for _, a := range actors {
		actorByID[a.ID] = a
	}

	primaryRepo := resolvePrimaryRepoID(repoLinks)
	spec, specMaterial, specRevs := s.resolveTaskSpec(ctx, task, primaryRepo)
	if primaryRepo == "" && spec != nil {
		primaryRepo = strings.TrimSpace(spec.RepoName)
	}

	var admissions []contracts.Admission
	if spec != nil && strings.TrimSpace(spec.ID) != "" {
		admissions, _ = s.store.ListAdmissionsBySpec(ctx, spec.ID, 50)
	} else if strings.TrimSpace(task.SpecID) != "" {
		admissions, _ = s.store.ListAdmissionsBySpec(ctx, task.SpecID, 50)
	}
	admissions = filterAdmissionsForRepo(admissions, primaryRepo)

	// 1. Completion facts (0e838558).
	gitFact := buildGitCommitFact(primaryRepo, msgs, admissions)
	hubFact := buildHubSpecFact(primaryRepo, task, spec, specMaterial, specRevs)
	matchedSource := findGitSourceForRepo(sources, firstNonEmptyString(hubFact.RepoID, primaryRepo))
	searchFact := s.buildSearchIndexFact(ctx, hubFact, specMaterial, matchedSource)

	// 2. Continuity summary (adea3ba4).
	reviewPages := filterReviewPages(pages)
	currentSnap := determineCurrentSnapshot(wf, reviewPages, admissions, spec)
	activeDec, histDec := classifyDecisions(wf, reviewPages, currentSnap, actorByID)
	openPageForCurrent := findOpenReviewPageForSnapshot(reviewPages, currentSnap)
	verification := buildVerificationResult(admissions, msgs)

	summary := &TaskContinuitySummary{
		TaskID:             task.ID,
		TicketKey:          strings.TrimSpace(task.TicketKey),
		TaskStatus:         task.Status,
		CurrentSnapshot:    currentSnap,
		ActiveDecision:     activeDec,
		HistoricalDecision: histDec,
		Verification:       verification,
	}

	// Build acceptance status separately from search availability.
	acceptanceStatus := computeAcceptanceStatus(task.Status, activeDec, gitFact)
	searchAvailability := computeSearchAvailability(searchFact.Status)
	retrySourceName := ""
	if matchedSource != nil {
		retrySourceName = matchedSource.Name
	}
	retryable := hubFact.Status == FactStatusConfirmed &&
		(searchFact.Status == FactStatusPending || searchFact.Status == FactStatusQueued || searchFact.Status == FactStatusFailed)

	summary.CompletionFacts = TaskCompletionFacts{
		AcceptanceStatus:   acceptanceStatus,
		SearchAvailability: searchAvailability,
		Retryable:          retryable,
		RetrySourceName:    retrySourceName,
		GitCommit:          gitFact,
		HubSpecPublication: hubFact,
		SearchIndex:        searchFact,
	}

	s.populateContinuityStateAndActors(ctx, summary, task, wf, reviewPages, openPageForCurrent, handoffs, leases, actorByID)
	return summary, nil
}

func (s *TaskContinuityService) resolveTaskSpec(ctx context.Context, task *contracts.Task, primaryRepo string) (*store.SpecRecord, *store.MaterialRecord, []store.SpecRevisionRecord) {
	if task == nil {
		return nil, nil, nil
	}
	var spec *store.SpecRecord
	slug := strings.TrimSpace(task.SpecSlug)
	specID := strings.TrimSpace(task.SpecID)
	if slug != "" && primaryRepo != "" {
		if rec, err := s.store.GetSpecByRepoSlug(ctx, primaryRepo, slug); err == nil && rec != nil {
			spec = rec
		}
	}
	if spec == nil && slug != "" {
		if rec, err := s.store.GetSpecBySlug(ctx, slug); err == nil && rec != nil {
			spec = rec
		}
	}
	if spec == nil && specID != "" {
		if all, err := s.store.ListAllSpecs(ctx); err == nil {
			for i := range all {
				if all[i].ID == specID {
					cp := all[i]
					spec = &cp
					break
				}
			}
		}
	}
	if spec == nil {
		return nil, nil, nil
	}
	var mat *store.MaterialRecord
	if strings.TrimSpace(spec.SourceMaterialID) != "" {
		if m, err := s.store.GetMaterial(ctx, spec.SourceMaterialID); err == nil && m != nil {
			mat = m
		}
	}
	revs, _ := s.store.ListSpecRevisions(ctx, spec.ID)
	return spec, mat, revs
}

func resolvePrimaryRepoID(links []store.TaskRepositoryLink) string {
	for _, l := range links {
		if strings.EqualFold(strings.TrimSpace(l.Role), "primary") && strings.TrimSpace(l.RepoID) != "" {
			return strings.TrimSpace(l.RepoID)
		}
	}
	for _, l := range links {
		if strings.TrimSpace(l.RepoID) != "" {
			return strings.TrimSpace(l.RepoID)
		}
	}
	return ""
}

func filterAdmissionsForRepo(admissions []contracts.Admission, repoID string) []contracts.Admission {
	if len(admissions) == 0 {
		return nil
	}
	want := strings.TrimSpace(repoID)
	out := make([]contracts.Admission, 0, len(admissions))
	for _, a := range admissions {
		if want != "" && strings.TrimSpace(a.RepoName) != "" && !repoNamesEquivalent(a.RepoName, want) {
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out
}

func buildGitCommitFact(primaryRepo string, msgs []store.TaskMessage, admissions []contracts.Admission) GitCommitFact {
	sortedMsgs := append([]store.TaskMessage(nil), msgs...)
	sort.Slice(sortedMsgs, func(i, j int) bool {
		if !sortedMsgs[i].CreatedAt.Equal(sortedMsgs[j].CreatedAt) {
			return sortedMsgs[i].CreatedAt.After(sortedMsgs[j].CreatedAt)
		}
		return sortedMsgs[i].ID > sortedMsgs[j].ID
	})

	// 1. Prefer structured ExecutionReport message.
	for _, m := range sortedMsgs {
		if strings.Contains(m.BodyMarkdown, "### Execution Report") {
			if match := reExecutionReportCommit.FindStringSubmatch(m.BodyMarkdown); len(match) == 2 {
				sha := strings.TrimSpace(match[1])
				t := m.CreatedAt.UTC()
				branch := ""
				for _, adm := range admissions {
					if strings.EqualFold(strings.TrimSpace(adm.CommitSHA), sha) && strings.TrimSpace(adm.BranchName) != "" {
						branch = strings.TrimSpace(adm.BranchName)
						break
					}
				}
				return GitCommitFact{
					Status:      FactStatusConfirmed,
					RepoID:      primaryRepo,
					Branch:      branch,
					CommitSHA:   sha,
					ShortSHA:    shortRef(sha),
					Source:      "execution_report",
					MessageID:   m.ID,
					ConfirmedAt: &t,
				}
			}
		}
	}

	// 2. Fallback to latest admission with CommitSHA.
	for _, adm := range admissions {
		if sha := strings.TrimSpace(adm.CommitSHA); sha != "" {
			t := adm.CreatedAt.UTC()
			repo := primaryRepo
			if repo == "" {
				repo = strings.TrimSpace(adm.RepoName)
			}
			return GitCommitFact{
				Status:      FactStatusConfirmed,
				RepoID:      repo,
				Branch:      strings.TrimSpace(adm.BranchName),
				CommitSHA:   sha,
				ShortSHA:    shortRef(sha),
				Source:      "admission",
				ConfirmedAt: &t,
			}
		}
	}

	// 3. Fallback to explicit commit mention in decision_note / status_note.
	for _, m := range sortedMsgs {
		if match := reGenericCommitSHA.FindStringSubmatch(m.BodyMarkdown); len(match) == 2 {
			sha := strings.TrimSpace(match[1])
			t := m.CreatedAt.UTC()
			return GitCommitFact{
				Status:      FactStatusConfirmed,
				RepoID:      primaryRepo,
				CommitSHA:   sha,
				ShortSHA:    shortRef(sha),
				Source:      "task_message",
				MessageID:   m.ID,
				ConfirmedAt: &t,
			}
		}
	}

	return GitCommitFact{
		Status: FactStatusMissing,
		RepoID: primaryRepo,
	}
}

func buildHubSpecFact(primaryRepo string, task *contracts.Task, spec *store.SpecRecord, mat *store.MaterialRecord, revs []store.SpecRevisionRecord) HubSpecPublicationFact {
	if spec == nil {
		if task != nil && (strings.TrimSpace(task.SpecSlug) != "" || strings.TrimSpace(task.SpecID) != "") {
			return HubSpecPublicationFact{
				Status:   FactStatusPending,
				RepoID:   primaryRepo,
				SpecID:   strings.TrimSpace(task.SpecID),
				SpecSlug: strings.TrimSpace(task.SpecSlug),
				Source:   "hub_specs_store",
			}
		}
		return HubSpecPublicationFact{
			Status: FactStatusMissing,
			RepoID: primaryRepo,
		}
	}

	repoID := firstNonEmptyString(strings.TrimSpace(spec.RepoName), strings.TrimSpace(spec.RepoID), primaryRepo)
	sha := strings.TrimSpace(spec.CurrentSHA256)
	vikingURI := ""
	matVerID := ""
	if mat != nil {
		vikingURI = strings.TrimSpace(mat.VikingURI)
		matVerID = strings.TrimSpace(mat.CurrentVersionID)
		if sha == "" {
			sha = strings.TrimSpace(mat.BlobSHA256)
		}
	}
	if vikingURI == "" && strings.TrimSpace(spec.Slug) != "" {
		if repoID != "" {
			vikingURI = "viking://resources/git/" + repoID + "/openspec/specs/" + strings.TrimSpace(spec.Slug) + "/spec.md"
		} else {
			vikingURI = "viking://resources/specs/" + strings.TrimSpace(spec.Slug) + "/spec.md"
		}
	}

	source := "hub_specs_store"
	for _, r := range revs {
		if r.Revision == spec.Revision && (sha == "" || strings.EqualFold(strings.TrimSpace(r.ContentSHA256), sha)) {
			source = "spec_revisions"
			if matVerID == "" {
				matVerID = strings.TrimSpace(r.MaterialVersionID)
			}
			break
		}
	}

	fact := HubSpecPublicationFact{
		RepoID:            repoID,
		SpecID:            spec.ID,
		SpecSlug:          spec.Slug,
		Revision:          spec.Revision,
		SHA256:            sha,
		ShortSHA:          shortRef(sha),
		ApprovedSHA256:    strings.TrimSpace(spec.ApprovedSHA256),
		MaterialID:        strings.TrimSpace(spec.SourceMaterialID),
		MaterialVersionID: matVerID,
		VikingURI:         vikingURI,
		Source:            source,
	}

	if strings.TrimSpace(spec.SourceMaterialID) != "" && mat != nil && mat.Exposure != contracts.ExposureActive {
		fact.Status = FactStatusFailed
		fact.LastError = "material is not active in Hub"
		return fact
	}
	if sha == "" {
		fact.Status = FactStatusPending
		return fact
	}
	t := spec.UpdatedAt.UTC()
	fact.Status = FactStatusConfirmed
	fact.ConfirmedAt = &t
	return fact
}

func (s *TaskContinuityService) buildSearchIndexFact(ctx context.Context, hubFact HubSpecPublicationFact, mat *store.MaterialRecord, matchedSource *store.Source) SearchIndexFact {
	if hubFact.Status == FactStatusMissing {
		return SearchIndexFact{
			Status: FactStatusNotApplicable,
			RepoID: hubFact.RepoID,
		}
	}

	targetURI := strings.TrimSpace(hubFact.VikingURI)
	targetSHA := strings.TrimSpace(hubFact.SHA256)
	targetMatID := strings.TrimSpace(hubFact.MaterialID)
	targetRepo := strings.TrimSpace(hubFact.RepoID)

	fact := SearchIndexFact{
		Status:       FactStatusPending,
		RepoID:       targetRepo,
		VikingURI:    targetURI,
		TargetSHA256: targetSHA,
		Source:       "uri_ownership",
	}

	var ownership *store.URIOwnership
	if targetURI != "" {
		if own, err := s.store.GetURIOwnership(ctx, targetURI); err == nil && own != nil {
			if ownershipMatchesTarget(own, targetMatID, targetRepo, mat) {
				ownership = own
			}
		}
	}

	// Inspect pending publication intents strictly for this exact URI and target SHA.
	var matchingIntent *store.PublicationIntent
	if targetURI != "" {
		if intents, err := s.store.ListPendingPublicationIntents(ctx, 200); err == nil {
			for i := range intents {
				it := intents[i]
				if strings.TrimSpace(it.VikingURI) != targetURI {
					continue
				}
				if targetMatID != "" && strings.TrimSpace(it.MaterialID) != "" && it.MaterialID != targetMatID {
					continue
				}
				if targetSHA != "" && strings.TrimSpace(it.BlobSHA256) != "" && !strings.EqualFold(it.BlobSHA256, targetSHA) {
					continue
				}
				cp := it
				matchingIntent = &cp
				break
			}
		}
	}

	if ownership != nil {
		fact.IndexedSHA256 = strings.TrimSpace(ownership.ConfirmedSHA256)
		// Only mark confirmed when OpenViking explicitly confirmed THIS exact version SHA on THIS URI/repo
		// and there is no newer pending intent for this version.
		if ownership.PublicationStatus == store.PublicationConfirmed &&
			targetSHA != "" &&
			strings.EqualFold(strings.TrimSpace(ownership.ConfirmedSHA256), targetSHA) &&
			(ownership.DesiredGeneration == 0 || ownership.ConfirmedGeneration >= ownership.DesiredGeneration) &&
			matchingIntent == nil {
			t := ownership.UpdatedAt.UTC()
			fact.Status = FactStatusConfirmed
			fact.ConfirmedAt = &t
			return fact
		}
		if ownership.PublicationStatus == store.PublicationDegraded {
			fact.Status = FactStatusFailed
			fact.LastError = sanitizeFactError(ownership.LastError)
			if fact.LastError == "" {
				fact.LastError = "openviking publication degraded"
			}
			return fact
		}
		if ownership.PublicationStatus == store.PublicationPending {
			fact.Status = FactStatusQueued
			fact.Source = "publication_intent"
			if strings.TrimSpace(ownership.LastError) != "" {
				fact.LastError = sanitizeFactError(ownership.LastError)
			}
			return fact
		}
	}

	if matchingIntent != nil {
		fact.Source = "publication_intent"
		if matchingIntent.Status == store.PublicationDegraded {
			fact.Status = FactStatusFailed
			fact.LastError = sanitizeFactError(matchingIntent.LastError)
			return fact
		}
		fact.Status = FactStatusQueued
		if strings.TrimSpace(matchingIntent.LastError) != "" {
			fact.LastError = sanitizeFactError(matchingIntent.LastError)
		}
		return fact
	}

	if matchedSource != nil && strings.TrimSpace(matchedSource.LastError) != "" {
		fact.Status = FactStatusFailed
		fact.Source = "source_sync:" + matchedSource.Name
		fact.LastError = sanitizeFactError(matchedSource.LastError)
		return fact
	}

	return fact
}

func ownershipMatchesTarget(own *store.URIOwnership, targetMatID, targetRepo string, mat *store.MaterialRecord) bool {
	if own == nil {
		return false
	}
	if targetMatID != "" && strings.TrimSpace(own.MaterialID) != "" && own.MaterialID != targetMatID {
		return false
	}
	if mat != nil && strings.TrimSpace(mat.ExternalKey) != "" && strings.TrimSpace(own.ExternalKey) != "" {
		if !strings.EqualFold(strings.TrimSpace(mat.ExternalKey), strings.TrimSpace(own.ExternalKey)) {
			return false
		}
	} else if targetRepo != "" && strings.TrimSpace(own.ExternalKey) != "" {
		ext := strings.ToLower(strings.TrimSpace(own.ExternalKey))
		if rest, ok := strings.CutPrefix(ext, "git:"); ok {
			if repoPart, _, ok := strings.Cut(rest, ":"); ok && repoPart != "" {
				if !repoNamesEquivalent(repoPart, targetRepo) {
					return false
				}
			}
		}
	}
	return true
}

func findGitSourceForRepo(sources []store.Source, repoID string) *store.Source {
	want := strings.TrimSpace(repoID)
	if want == "" {
		return nil
	}
	for i := range sources {
		src := sources[i]
		if !src.Enabled || !strings.EqualFold(strings.TrimSpace(src.Kind), "git") {
			continue
		}
		if src.Config != nil {
			for _, key := range []string{"repo_name", "repo_id", "repo"} {
				if v, ok := src.Config[key].(string); ok && repoNamesEquivalent(v, want) {
					cp := src
					return &cp
				}
			}
		}
		if repoNamesEquivalent(src.Name, want) {
			cp := src
			return &cp
		}
	}
	return nil
}

func repoNamesEquivalent(a, b string) bool {
	na := strings.ToLower(strings.TrimSpace(a))
	nb := strings.ToLower(strings.TrimSpace(b))
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	shortA := na
	if idx := strings.LastIndex(na, "/"); idx >= 0 {
		shortA = na[idx+1:]
	}
	shortB := nb
	if idx := strings.LastIndex(nb, "/"); idx >= 0 {
		shortB = nb[idx+1:]
	}
	// Only match short name when at least one side has no owner prefix.
	if (!strings.Contains(na, "/") || !strings.Contains(nb, "/")) && shortA == shortB {
		return true
	}
	return false
}

func filterReviewPages(pages []store.ActionPage) []store.ActionPage {
	var out []store.ActionPage
	for _, p := range pages {
		switch strings.ToLower(strings.TrimSpace(p.Kind)) {
		case store.ActionPageKindCheckpoint, store.ActionPageKindSpecApprove, store.ActionPageKindSignoff, "":
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out
}

func pageSnapshotRef(p store.ActionPage) string {
	if s := strings.TrimSpace(p.TargetSHA256); s != "" {
		return s
	}
	return strings.TrimSpace(p.VersionRef)
}

func determineCurrentSnapshot(wf store.Workflow, reviewPages []store.ActionPage, admissions []contracts.Admission, spec *store.SpecRecord) *ContinuitySnapshot {
	type snapCandidate struct {
		ref      string
		rev      int64
		source   string
		ts       time.Time
		priority int
	}
	var cands []snapCandidate

	// Open review page with explicit snapshot is highest-signal for active review snapshot B.
	for _, p := range reviewPages {
		ref := pageSnapshotRef(p)
		if ref == "" {
			continue
		}
		prio := 2
		if p.Status == store.ActionPageStatusOpen {
			prio = 4
		}
		cands = append(cands, snapCandidate{
			ref:      ref,
			rev:      p.TargetRevision,
			source:   "action_page",
			ts:       p.CreatedAt,
			priority: prio,
		})
	}

	if wf.Pending != nil && strings.TrimSpace(wf.Pending.Version) != "" {
		cands = append(cands, snapCandidate{
			ref:      strings.TrimSpace(wf.Pending.Version),
			rev:      wf.Revision,
			source:   "workflow_pending",
			priority: 4,
		})
	} else if strings.TrimSpace(wf.Draft) != "" {
		prio := 2
		if wf.Draft != wf.Approved {
			prio = 3
		}
		cands = append(cands, snapCandidate{
			ref:      strings.TrimSpace(wf.Draft),
			rev:      wf.Revision,
			source:   "workflow_draft",
			priority: prio,
		})
	} else if strings.TrimSpace(wf.Approved) != "" {
		cands = append(cands, snapCandidate{
			ref:      strings.TrimSpace(wf.Approved),
			rev:      wf.Revision,
			source:   "workflow_approved",
			priority: 1,
		})
	}

	if len(admissions) > 0 {
		latest := admissions[0]
		ref := firstNonEmptyString(strings.TrimSpace(latest.SpecSHA256), strings.TrimSpace(latest.CommitSHA))
		if ref != "" {
			cands = append(cands, snapCandidate{
				ref:      ref,
				source:   "admission",
				ts:       latest.CreatedAt,
				priority: 2,
			})
		}
	}

	if spec != nil && strings.TrimSpace(spec.CurrentSHA256) != "" {
		prio := 1
		if strings.TrimSpace(spec.ApprovedSHA256) != "" && !strings.EqualFold(spec.CurrentSHA256, spec.ApprovedSHA256) {
			prio = 3
		}
		cands = append(cands, snapCandidate{
			ref:      strings.TrimSpace(spec.CurrentSHA256),
			rev:      spec.Revision,
			source:   "spec",
			ts:       spec.UpdatedAt,
			priority: prio,
		})
	}

	if len(cands) == 0 {
		return nil
	}

	sort.SliceStable(cands, func(i, j int) bool {
		// Higher priority wins if one is an active pending/open review or unapproved draft,
		// except when both have timestamps and the lower-priority one is strictly newer than an answered page.
		if !cands[i].ts.IsZero() && !cands[j].ts.IsZero() && !cands[i].ts.Equal(cands[j].ts) {
			if cands[i].priority >= 4 && cands[j].priority < 4 {
				return true
			}
			if cands[j].priority >= 4 && cands[i].priority < 4 {
				return false
			}
			return cands[i].ts.After(cands[j].ts)
		}
		if cands[i].priority != cands[j].priority {
			return cands[i].priority > cands[j].priority
		}
		return cands[i].ts.After(cands[j].ts)
	})

	best := cands[0]
	var tsPtr *time.Time
	if !best.ts.IsZero() {
		t := best.ts.UTC()
		tsPtr = &t
	}
	return &ContinuitySnapshot{
		SnapshotRef: best.ref,
		ShortRef:    shortRef(best.ref),
		Revision:    best.rev,
		Source:      best.source,
		UpdatedAt:   tsPtr,
	}
}

func classifyDecisions(wf store.Workflow, reviewPages []store.ActionPage, currentSnap *ContinuitySnapshot, actors map[string]store.Actor) (*ContinuityDecision, *ContinuityDecision) {
	var answered []ContinuityDecision

	for _, p := range reviewPages {
		if p.Status != store.ActionPageStatusAnswered || p.Response == nil {
			continue
		}
		snap := pageSnapshotRef(p)
		decTime := p.Response.RespondedAt
		if decTime.IsZero() && p.RespondedAt != nil {
			decTime = *p.RespondedAt
		}
		if decTime.IsZero() {
			decTime = p.CreatedAt
		}
		t := decTime.UTC()
		actorID := strings.TrimSpace(p.Response.ActorID)
		actorName := strings.TrimSpace(p.Response.ActorName)
		if actorName == "" {
			actorName = actorDisplayName(actors, actorID)
		}
		answered = append(answered, ContinuityDecision{
			Verdict:     classifyPageVerdict(p),
			SnapshotRef: snap,
			ShortRef:    shortRef(snap),
			ActorID:     actorID,
			ActorName:   actorName,
			PageID:      p.ID,
			Title:       strings.TrimSpace(p.Title),
			URLPath:     "/pages/" + p.ID,
			DecidedAt:   &t,
		})
	}

	sort.Slice(answered, func(i, j int) bool {
		if answered[i].DecidedAt != nil && answered[j].DecidedAt != nil && !answered[i].DecidedAt.Equal(*answered[j].DecidedAt) {
			return answered[i].DecidedAt.After(*answered[j].DecidedAt)
		}
		return answered[i].PageID > answered[j].PageID
	})

	// Also consider workflow approve/accept/return events when no answered pages cover them.
	for _, ev := range slices.Backward(wf.Events) {
		verdict := ""
		switch ev.Operation {
		case "approve", "accept":
			verdict = "approved"
		case "return":
			verdict = "changes_requested"
		default:
			continue
		}
		snap := strings.TrimSpace(ev.Version)
		alreadyCovered := false
		for _, a := range answered {
			if snap != "" && strings.EqualFold(a.SnapshotRef, snap) {
				alreadyCovered = true
				break
			}
		}
		if alreadyCovered {
			continue
		}
		answered = append(answered, ContinuityDecision{
			Verdict:     verdict,
			SnapshotRef: snap,
			ShortRef:    shortRef(snap),
			ActorID:     strings.TrimSpace(ev.Actor),
			ActorName:   actorDisplayName(actors, ev.Actor),
			Title:       "Workflow " + ev.Operation,
		})
	}

	if len(answered) == 0 {
		return nil, nil
	}

	curRef := ""
	if currentSnap != nil {
		curRef = strings.TrimSpace(currentSnap.SnapshotRef)
	}

	var active, historical *ContinuityDecision
	for i := range answered {
		dec := answered[i]
		if curRef != "" && dec.SnapshotRef != "" && strings.EqualFold(dec.SnapshotRef, curRef) {
			if active == nil {
				dec.Status = "active"
				cp := dec
				active = &cp
			}
		} else {
			if historical == nil {
				dec.Status = "historical"
				cp := dec
				historical = &cp
			}
		}
	}
	return active, historical
}

func classifyPageVerdict(p store.ActionPage) string {
	if p.Response == nil {
		return "answered"
	}
	optByID := make(map[string]store.ActionPageOption, len(p.Options))
	for _, o := range p.Options {
		optByID[strings.ToLower(strings.TrimSpace(o.ID))] = o
	}
	for _, rawID := range p.Response.SelectedIDs {
		id := strings.ToLower(strings.TrimSpace(rawID))
		if opt, ok := optByID[id]; ok {
			lbl := strings.ToLower(strings.TrimSpace(opt.Label))
			if strings.Contains(lbl, "доработ") || strings.Contains(lbl, "отклон") || strings.Contains(lbl, "вернуть") || strings.Contains(lbl, "reject") || strings.Contains(lbl, "return") || strings.EqualFold(opt.Style, "danger") {
				return "changes_requested"
			}
			if strings.Contains(lbl, "утверд") || strings.Contains(lbl, "принять") || strings.Contains(lbl, "одобр") || strings.Contains(lbl, "approve") || strings.Contains(lbl, "accept") || strings.EqualFold(opt.Style, "primary") {
				return "approved"
			}
		}
		switch id {
		case "a", "approve", "approved", "accept", "accepted", "yes", "confirm", "signoff", "ok":
			return "approved"
		case "b", "reject", "rejected", "decline", "declined", "return", "returned", "changes_requested", "no":
			return "changes_requested"
		}
	}
	return "answered"
}

func findOpenReviewPageForSnapshot(reviewPages []store.ActionPage, currentSnap *ContinuitySnapshot) *store.ActionPage {
	curRef := ""
	if currentSnap != nil {
		curRef = strings.TrimSpace(currentSnap.SnapshotRef)
	}
	// Exact snapshot match first.
	if curRef != "" {
		for i := range reviewPages {
			if reviewPages[i].Status == store.ActionPageStatusOpen && strings.EqualFold(pageSnapshotRef(reviewPages[i]), curRef) {
				cp := reviewPages[i]
				return &cp
			}
		}
	}
	// Fallback to newest open review page.
	for i := range reviewPages {
		if reviewPages[i].Status == store.ActionPageStatusOpen {
			cp := reviewPages[i]
			return &cp
		}
	}
	return nil
}

func buildVerificationResult(admissions []contracts.Admission, msgs []store.TaskMessage) *ContinuityCheckResult {
	if len(admissions) > 0 {
		adm := admissions[0]
		passed := 0
		for _, c := range adm.Checks {
			if c.Passed {
				passed++
			}
		}
		t := adm.CreatedAt.UTC()
		snap := firstNonEmptyString(strings.TrimSpace(adm.SpecSHA256), strings.TrimSpace(adm.CommitSHA))
		return &ContinuityCheckResult{
			SnapshotRef:  snap,
			ShortRef:     shortRef(snap),
			CommitSHA:    strings.TrimSpace(adm.CommitSHA),
			ChecksPassed: adm.ChecksPassed,
			PassedCount:  passed,
			TotalCount:   len(adm.Checks),
			Source:       "admission",
			RecordedAt:   &t,
		}
	}

	// Fallback: parse checks list from structured ExecutionReport.
	for _, m := range slices.Backward(msgs) {
		if !strings.Contains(m.BodyMarkdown, "### Execution Report") {
			continue
		}
		idx := strings.Index(m.BodyMarkdown, "**Checks Passed:**")
		if idx < 0 {
			continue
		}
		count := 0
		for line := range strings.SplitSeq(m.BodyMarkdown[idx:], "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "- ") {
				count++
			}
		}
		if count > 0 {
			t := m.CreatedAt.UTC()
			commit := ""
			if match := reExecutionReportCommit.FindStringSubmatch(m.BodyMarkdown); len(match) == 2 {
				commit = strings.TrimSpace(match[1])
			}
			return &ContinuityCheckResult{
				CommitSHA:    commit,
				ShortRef:     shortRef(commit),
				ChecksPassed: true,
				PassedCount:  count,
				TotalCount:   count,
				Source:       "execution_report",
				RecordedAt:   &t,
			}
		}
	}
	return nil
}

func computeAcceptanceStatus(taskStatus contracts.TaskStatus, activeDec *ContinuityDecision, gitFact GitCommitFact) string {
	switch taskStatus {
	case contracts.TaskStatusDone, contracts.TaskStatusArchived:
		return "accepted"
	case contracts.TaskStatusInReview:
		if activeDec != nil && activeDec.Verdict == "approved" && gitFact.Status == FactStatusConfirmed {
			return "accepted"
		}
		return "in_review"
	case contracts.TaskStatusInProgress, contracts.TaskStatusTodo:
		return "in_progress"
	default:
		return "unknown"
	}
}

func computeSearchAvailability(searchStatus string) string {
	switch searchStatus {
	case FactStatusConfirmed:
		return "ready"
	case FactStatusQueued:
		return "queued"
	case FactStatusFailed:
		return "failed"
	case FactStatusNotApplicable:
		return "not_applicable"
	default:
		return "pending"
	}
}

func (s *TaskContinuityService) populateContinuityStateAndActors(
	ctx context.Context,
	summary *TaskContinuitySummary,
	task *contracts.Task,
	wf store.Workflow,
	reviewPages []store.ActionPage,
	openPage *store.ActionPage,
	handoffs []store.TaskHandoff,
	leases []store.AgentLease,
	actors map[string]store.Actor,
) {
	// Record honest missing confirmations for legacy or incomplete tasks.
	addMissing := func(code, msg string) {
		for _, existing := range summary.MissingConfirmations {
			if existing.Code == code {
				return
			}
		}
		summary.MissingConfirmations = append(summary.MissingConfirmations, MissingConfirmation{Code: code, Message: msg})
	}

	// Case 1: Completed task (done / archived).
	if task.Status == contracts.TaskStatusDone || task.Status == contracts.TaskStatusArchived {
		summary.State = ContinuityStateCompleted
		if summary.CompletionFacts.GitCommit.Status == FactStatusConfirmed {
			summary.FinalCommit = &ContinuityCommitRef{
				RepoID:      summary.CompletionFacts.GitCommit.RepoID,
				Branch:      summary.CompletionFacts.GitCommit.Branch,
				CommitSHA:   summary.CompletionFacts.GitCommit.CommitSHA,
				ShortSHA:    summary.CompletionFacts.GitCommit.ShortSHA,
				Source:      summary.CompletionFacts.GitCommit.Source,
				URLPath:     "/tasks/" + task.ID + "#completion-facts",
				ConfirmedAt: summary.CompletionFacts.GitCommit.ConfirmedAt,
			}
			desc := fmt.Sprintf("Задача завершена; итоговый коммит %s зафиксирован.", summary.FinalCommit.ShortSHA)
			if summary.CompletionFacts.SearchAvailability != "ready" && summary.CompletionFacts.SearchAvailability != "not_applicable" {
				desc += " Индексация в поиске выполняется отдельно и может быть безопасно повторена."
			}
			summary.NextStep = ContinuityNextStep{
				Code:        "completed",
				Label:       "Задача завершена (коммит " + summary.FinalCommit.ShortSHA + ")",
				Description: desc,
				ActionLabel: "Коммит " + summary.FinalCommit.ShortSHA,
				ActionURL:   summary.FinalCommit.URLPath,
			}
		} else {
			addMissing("git_commit", "Отсутствует подтверждение итогового коммита (ExecutionReport или admission).")
			summary.NextStep = ContinuityNextStep{
				Code:        "completed_missing_commit",
				Label:       "Задача завершена, но коммит не привязан",
				Description: "Для этой задачи отсутствует запись об итоговом коммите.",
			}
		}
		return
	}

	// Check missing snapshot/confirmation signals on open tasks.
	if summary.CurrentSnapshot == nil {
		addMissing("snapshot_ref", "Отсутствуют данные о текущем снимке ревью или привязанной ревизии спецификации.")
	}
	if summary.ActiveDecision == nil && summary.HistoricalDecision == nil && (task.Status == contracts.TaskStatusInReview || len(reviewPages) > 0) {
		addMissing("review_decision", "Отсутствует зафиксированное решение по чекпоинту или ревью.")
	}
	if summary.Verification == nil && task.Status == contracts.TaskStatusInReview {
		addMissing("verification_admission", "Отсутствует запись о результатах автоматических проверок (admission).")
	}
	if summary.HistoricalDecision != nil && summary.HistoricalDecision.SnapshotRef == "" {
		addMissing("decision_snapshot", "Историческое решение не привязано к конкретному SHA-256 снимка.")
	}

	// Case 2: Open handoff waiting for acceptance.
	for _, h := range handoffs {
		if h.Status == store.TaskHandoffStatusOpen {
			summary.State = ContinuityStateHandoffPending
			summary.NextStep = ContinuityNextStep{
				Code:        "accept_handoff",
				Label:       "Принять передачу задачи (handoff)",
				Description: "Ожидается принятие передачи задачи новым исполнителем.",
				ActionLabel: "Открыть передачу",
				ActionURL:   "/tasks/" + task.ID + "#task-handoffs",
			}
			summary.EligibleActors = buildEligibleActorList(actors, []actorCandidate{
				{id: h.ToActorID, reason: "Получатель handoff"},
			}, true)
			return
		}
	}

	// Case 3: Review required -- either open review page for current snapshot B, or snapshot B superseded approved A, or changes requested.
	if openPage != nil || wf.Pending != nil || (summary.ActiveDecision == nil && summary.HistoricalDecision != nil && summary.CurrentSnapshot != nil) || (summary.ActiveDecision != nil && summary.ActiveDecision.Verdict == "changes_requested") {
		if summary.ActiveDecision != nil && summary.ActiveDecision.Verdict == "changes_requested" {
			summary.State = ContinuityStateActiveDecision
			summary.NextStep = ContinuityNextStep{
				Code:        "address_review_feedback",
				Label:       "Внести правки по замечаниям ревью",
				Description: "Текущий снимок возвращён на доработку; требуется новый снимок и повторное ревью.",
				ActionLabel: "Открыть решение",
				ActionURL:   summary.ActiveDecision.URLPath,
				PageID:      summary.ActiveDecision.PageID,
			}
			summary.EligibleActors = buildImplementerActors(task, leases, actors)
			return
		}

		summary.State = ContinuityStateReviewRequired
		reviewURL := ""
		pageID := ""
		actionLabel := "Открыть ревью"
		if openPage != nil {
			reviewURL = "/pages/" + openPage.ID
			pageID = openPage.ID
			actionLabel = "Перейти к странице ревью"
		} else if wf.Pending != nil {
			reviewURL = "/reviews/" + task.ID
		}
		desc := "Для текущего снимка требуется ревью."
		if summary.CurrentSnapshot != nil && summary.HistoricalDecision != nil {
			desc = fmt.Sprintf("После решения по снимку %s появился новый снимок %s; для %s требуется ревью.",
				firstNonEmptyString(summary.HistoricalDecision.ShortRef, "A"),
				summary.CurrentSnapshot.ShortRef,
				summary.CurrentSnapshot.ShortRef,
			)
		}
		summary.NextStep = ContinuityNextStep{
			Code:        "review_current_snapshot",
			Label:       "Требуется ревью текущего снимка",
			Description: desc,
			ActionLabel: actionLabel,
			ActionURL:   reviewURL,
			PageID:      pageID,
		}
		summary.EligibleActors = s.buildReviewerActors(ctx, task, wf, openPage, actors)
		return
	}

	// Case 4: Active approved decision matches current snapshot.
	if summary.ActiveDecision != nil && summary.ActiveDecision.Verdict == "approved" {
		summary.State = ContinuityStateActiveDecision
		if task.Status == contracts.TaskStatusInReview || task.Phase == contracts.PhaseReview {
			summary.NextStep = ContinuityNextStep{
				Code:        "complete_task",
				Label:       "Завершить задачу и зафиксировать коммит",
				Description: fmt.Sprintf("Снимок %s одобрен; можно выполнить финализацию и закрытие задачи.", summary.ActiveDecision.ShortRef),
				ActionLabel: "Открыть решение",
				ActionURL:   summary.ActiveDecision.URLPath,
				PageID:      summary.ActiveDecision.PageID,
			}
		} else {
			summary.NextStep = ContinuityNextStep{
				Code:        "implement_approved_spec",
				Label:       "Продолжить реализацию по утверждённому решению",
				Description: fmt.Sprintf("Действует одобрение снимка %s.", summary.ActiveDecision.ShortRef),
				ActionLabel: "Открыть решение",
				ActionURL:   summary.ActiveDecision.URLPath,
				PageID:      summary.ActiveDecision.PageID,
			}
		}
		summary.EligibleActors = buildImplementerActors(task, leases, actors)
		return
	}

	// Case 5: Missing evidence / legacy task without snapshot or decision data.
	if len(summary.MissingConfirmations) > 0 {
		summary.State = ContinuityStateMissingEvidence
		summary.NextStep = ContinuityNextStep{
			Code:        "confirm_missing_evidence",
			Label:       "Недостаточно данных о снимке или решении",
			Description: summary.MissingConfirmations[0].Message,
		}
		summary.EligibleActors = buildImplementerActors(task, leases, actors)
		return
	}

	summary.State = ContinuityStateActiveDecision
	summary.NextStep = ContinuityNextStep{
		Code:        "continue_work",
		Label:       "Продолжить работу по задаче",
		Description: "Задача в работе; активных блокирующих чекпоинтов нет.",
	}
	summary.EligibleActors = buildImplementerActors(task, leases, actors)
}

type actorCandidate struct {
	id     string
	reason string
}

func (s *TaskContinuityService) buildReviewerActors(ctx context.Context, task *contracts.Task, wf store.Workflow, openPage *store.ActionPage, actors map[string]store.Actor) []ContinuityActor {
	var cands []actorCandidate
	if openPage != nil && strings.TrimSpace(openPage.RecipientActorID) != "" {
		cands = append(cands, actorCandidate{id: openPage.RecipientActorID, reason: "Назначенный ревьюер страницы"})
	}
	if wf.Pending != nil && strings.TrimSpace(wf.Pending.Reviewer) != "" {
		cands = append(cands, actorCandidate{id: wf.Pending.Reviewer, reason: "Ревьюер workflow"})
	}
	capName := ""
	if openPage != nil && strings.TrimSpace(openPage.Capability) != "" {
		capName = strings.TrimSpace(openPage.Capability)
	} else if task != nil && strings.TrimSpace(task.SpecSlug) != "" {
		capName = strings.TrimSpace(task.SpecSlug)
	}
	if capName != "" {
		if m, err := s.store.GetCapabilityMaintainer(ctx, capName); err == nil && strings.TrimSpace(m.ReviewerActorID) != "" {
			cands = append(cands, actorCandidate{id: m.ReviewerActorID, reason: "Мейнтейнер capability " + capName})
		}
	}
	if len(cands) > 0 {
		return buildEligibleActorList(actors, cands, false)
	}
	return buildEligibleActorList(actors, nil, true)
}

func buildImplementerActors(task *contracts.Task, leases []store.AgentLease, actors map[string]store.Actor) []ContinuityActor {
	var cands []actorCandidate
	if task != nil && strings.TrimSpace(task.AssigneeActorID) != "" {
		cands = append(cands, actorCandidate{id: task.AssigneeActorID, reason: "Исполнитель задачи"})
	}
	for _, l := range leases {
		if strings.TrimSpace(l.ActorID) != "" {
			cands = append(cands, actorCandidate{id: l.ActorID, reason: "Активный lease (" + l.WorktreeKey + ")"})
		}
	}
	if len(cands) == 0 && task != nil && strings.TrimSpace(task.CreatedBy) != "" {
		cands = append(cands, actorCandidate{id: task.CreatedBy, reason: "Автор задачи"})
	}
	return buildEligibleActorList(actors, cands, len(cands) == 0)
}

func buildEligibleActorList(actors map[string]store.Actor, cands []actorCandidate, includeAdmins bool) []ContinuityActor {
	seen := make(map[string]struct{}, len(cands)+4)
	out := make([]ContinuityActor, 0, len(cands)+2)
	add := func(id, reason string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		role := ""
		if a, ok := actors[id]; ok {
			role = string(a.Role)
		}
		out = append(out, ContinuityActor{
			ActorID:     id,
			DisplayName: actorDisplayName(actors, id),
			Role:        role,
			Reason:      reason,
		})
	}
	for _, c := range cands {
		add(c.id, c.reason)
	}
	if includeAdmins {
		var adminIDs []string
		for id, a := range actors {
			if a.Active && a.Role == contracts.RoleAdmin {
				adminIDs = append(adminIDs, id)
			}
		}
		sort.Strings(adminIDs)
		for _, id := range adminIDs {
			add(id, "Администратор команды")
		}
	}
	return out
}

func actorDisplayName(actors map[string]store.Actor, id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if a, ok := actors[id]; ok && strings.TrimSpace(a.Name) != "" {
		return strings.TrimSpace(a.Name)
	}
	return id
}

func shortRef(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 12 {
		return s
	}
	return s[:12]
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func sanitizeFactError(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = reTokenLike.ReplaceAllString(s, "[REDACTED]")
	// Strip URL userinfo if an embedded URL appears in the error message.
	fields := strings.Fields(s)
	for i, f := range fields {
		if strings.Contains(f, "://") {
			if u, err := url.Parse(strings.Trim(f, ".,;:\"'()[]")); err == nil && u.User != nil {
				u.User = nil
				fields[i] = u.String()
			}
		}
	}
	s = strings.Join(fields, " ")
	if len(s) > 240 {
		s = s[:240]
	}
	return s
}
