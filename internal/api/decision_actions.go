package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/service"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func sanitizePublishErrForLog(scanner *security.Scanner, err error) string {
	reason := "publish_failed"
	switch {
	case errors.Is(err, openviking.ErrPathBusy):
		reason = "path_busy"
	case errors.Is(err, openviking.ErrUnavailable):
		reason = "unavailable"
	}
	if err == nil {
		return reason
	}
	msg := err.Error()
	if scanner != nil {
		sanitized, findings := scanner.SanitizeForIngestion(msg)
		if len(findings) > 0 {
			return reason
		}
		msg = sanitized
	}
	if len(msg) > 256 {
		msg = msg[:256]
	}
	return msg
}

func approveSpecCore(ctx context.Context, deps Dependencies, actor *store.Actor, slug, expectedSHA string, expectedRevision int64) (*store.SpecRecord, int, string) {
	if actor == nil || actor.Role != contracts.RoleAdmin {
		return nil, http.StatusForbidden, "admin role required to approve specs"
	}
	sp, err := deps.Repo.ApproveSpec(ctx, slug, expectedSHA, expectedRevision, actor.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, http.StatusNotFound, "spec not found"
	}
	if errors.Is(err, store.ErrConflict) {
		if cur, gErr := deps.Repo.GetSpecBySlug(ctx, slug); gErr == nil && cur != nil &&
			cur.Status == contracts.SpecApproved && cur.ApprovedSHA256 == expectedSHA {
			return cur, http.StatusOK, ""
		}
		return nil, http.StatusConflict, "spec revision or sha256 mismatch"
	}
	if err != nil {
		return nil, http.StatusInternalServerError, "approve spec failed"
	}
	_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventSpecUpdated,
		EntityID: sp.ID,
		SpecID:   sp.ID,
		Revision: sp.Revision,
		Summary:  fmt.Sprintf("Spec %q approved by %s", sp.Slug, actor.Name),
		Payload:  map[string]any{"slug": sp.Slug, "approved_sha256": sp.ApprovedSHA256},
	})
	auditAgent, auditSession := auditAgentAndSession(ctx)
	_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    actor.ID,
		AgentKind:  auditAgent,
		SessionID:  auditSession,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "spec.approved",
		Decision:   "allow",
		Audience:   store.AudienceTeam,
		Reason:     "slug=" + sp.Slug,
		FileSHA256: sp.ApprovedSHA256,
	}})
	return sp, http.StatusOK, ""
}

func approveProposalCore(ctx context.Context, deps Dependencies, actor *store.Actor, proposalID, expectedSHA string) (*store.ProposalRecord, int, string) {
	if actor == nil || actor.Role != contracts.RoleAdmin {
		return nil, http.StatusForbidden, "admin role required to approve proposals"
	}
	if deps.Scanner == nil {
		return nil, http.StatusServiceUnavailable, "secret scanner unavailable; approve rejected fail-closed"
	}
	// Предварительная проверка секретов ДО BeginPublication, чтобы 422 (секрет) не переводил proposal в publishing.
	// При этом отсутствие OpenViking (deps.OV == nil) проверяется ПОСЛЕ BeginPublication, чтобы зафиксированное
	// решение об утверждении нельзя было отклонить при временной недоступности издателя (recoverable publish).
	pre, preErr := deps.Repo.GetProposal(ctx, proposalID)
	if errors.Is(preErr, store.ErrNotFound) {
		return nil, http.StatusNotFound, "proposal not found"
	}
	if preErr != nil {
		return nil, http.StatusInternalServerError, "get proposal failed"
	}
	if pre.Status == contracts.ProposalApproved && pre.BlobSHA256 == expectedSHA {
		return pre, http.StatusOK, ""
	}
	if pre.BlobSHA256 != expectedSHA {
		return nil, http.StatusConflict, "proposal status or sha256 mismatch"
	}
	if _, tf := deps.Scanner.SanitizeForIngestion(pre.Title); len(tf) > 0 {
		return nil, http.StatusUnprocessableEntity, "approve blocked: secret detected in proposal title"
	}
	if _, bf := deps.Scanner.SanitizeForIngestion(pre.BodyText); len(bf) > 0 {
		return nil, http.StatusUnprocessableEntity, "approve blocked: secret detected in proposal body"
	}

	pr, err := deps.Repo.BeginPublication(ctx, proposalID, expectedSHA, actor.ID)
	if errors.Is(err, store.ErrConflict) {
		if done, e := deps.Repo.GetProposal(ctx, proposalID); e == nil && done.Status == contracts.ProposalApproved && done.BlobSHA256 == expectedSHA {
			return done, http.StatusOK, ""
		}
		return nil, http.StatusConflict, "proposal status or sha256 mismatch"
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, http.StatusNotFound, "proposal not found"
	}
	if err != nil {
		return nil, http.StatusInternalServerError, "get proposal failed"
	}
	if pr.Status != contracts.ProposalPublishing || pr.BlobSHA256 != expectedSHA {
		return nil, http.StatusConflict, "proposal status or sha256 mismatch"
	}
	if deps.OV == nil {
		return nil, http.StatusServiceUnavailable, "publisher unavailable; retry the reviewed revision"
	}

	sanitizedTitle, titleFindings := deps.Scanner.SanitizeForIngestion(pr.Title)
	if len(titleFindings) > 0 {
		return nil, http.StatusUnprocessableEntity, "approve blocked: secret detected in proposal title"
	}
	sanitizedBody, bodyFindings := deps.Scanner.SanitizeForIngestion(pr.BodyText)
	if len(bodyFindings) > 0 {
		return nil, http.StatusUnprocessableEntity, "approve blocked: secret detected in proposal body"
	}
	shortID := pr.ID[:min(8, len(pr.ID))]
	repoName := strings.TrimSpace(pr.RepoName)
	projectID := strings.TrimSpace(pr.ProjectID)
	if projectID == "" && repoName != "" {
		if repoRec, rErr := deps.Repo.GetRepository(ctx, repoName); rErr == nil && repoRec != nil {
			projectID = strings.TrimSpace(repoRec.ProjectID)
		}
	}
	decisionFile := fmt.Sprintf("%s-%s.md", openviking.Slugify(sanitizedTitle), shortID)
	var rawVikingURI string
	switch {
	case projectID != "" && repoName != "":
		rawVikingURI = openviking.ProjectPrefixURI(projectID) + "repos/" + strings.Trim(repoName, "/") + "/decisions/" + decisionFile
	case projectID != "":
		rawVikingURI = openviking.ProjectPlatformURI(projectID, "decisions/"+decisionFile)
	case repoName != "":
		rawVikingURI = fmt.Sprintf("viking://resources/repos/%s/decisions/%s", strings.Trim(repoName, "/"), decisionFile)
	default:
		rawVikingURI = "viking://resources/team/decisions/" + decisionFile
	}
	vikingURI, uriErr := openviking.ValidateResourceURI(rawVikingURI)
	if uriErr != nil {
		return nil, http.StatusUnprocessableEntity, "invalid proposal target URI"
	}
	prov := map[string]any{
		"kind":        "team_proposal",
		"proposal_id": pr.ID,
		"author":      pr.AuthorActorID,
		"approved_by": pr.ReviewedBy,
	}
	if repoName != "" {
		prov["repo_name"] = repoName
		prov["repo_id"] = repoName
	}
	if projectID != "" {
		prov["project_id"] = projectID
	}
	// Публикуем в OpenViking ДО записи активного материала, чтобы ошибка 503/502
	// никогда не привела к попаданию неутвержденного предложения в поиск Postgres.
	if err := deps.OV.PutResource(ctx, vikingURI, sanitizedTitle, sanitizedBody, prov); err != nil {
		slog.WarnContext(ctx, "approve proposal: openviking publish failed",
			"proposal_id", pr.ID,
			"viking_uri", vikingURI,
			"err", sanitizePublishErrForLog(deps.Scanner, err),
		)
		if errors.Is(err, openviking.ErrPathBusy) {
			return nil, http.StatusServiceUnavailable, "openviking resource busy; retry the reviewed revision"
		}
		if errors.Is(err, openviking.ErrUnavailable) {
			return nil, http.StatusServiceUnavailable, "openviking unavailable; retry the reviewed revision"
		}
		return nil, http.StatusBadGateway, "publish to openviking failed"
	}
	matIn := store.UpsertMaterialInput{
		ExternalKey:   "team:proposal:" + pr.ID,
		Zone:          contracts.ZoneTeam,
		VikingURI:     vikingURI,
		Title:         sanitizedTitle,
		BodyText:      sanitizedBody,
		Provenance:    prov,
		SourceVersion: pr.BlobSHA256[:min(12, len(pr.BlobSHA256))],
		TOC:           security.ExtractMarkdownTOC(sanitizedBody),
	}
	commitEventPayload := map[string]any{"proposal_id": pr.ID, "viking_uri": vikingURI, "sha256": pr.BlobSHA256}
	if repoName != "" {
		commitEventPayload["repo_name"] = repoName
		commitEventPayload["repo_id"] = repoName
	}
	if projectID != "" {
		commitEventPayload["project_id"] = projectID
	}
	res, cErr := deps.Repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "team:proposal:" + pr.ID + ":" + pr.BlobSHA256,
		Material:      matIn,
		EventSpecID:   pr.SpecID,
		EventSummary:  fmt.Sprintf("Approved team %s: %s", pr.Kind, sanitizedTitle),
		EventPayload:  commitEventPayload,
	})
	if cErr != nil {
		if errors.Is(cErr, store.ErrOwnershipConflict) {
			return nil, http.StatusConflict, "canonical URI ownership conflict"
		}
		return nil, http.StatusInternalServerError, "publish team material failed"
	}
	if res.Intent != nil {
		_ = deps.Repo.MarkPublicationIntentResult(ctx, res.Intent.ID, store.PublicationConfirmed, "")
	}
	mat := res.Material

	approved, err := deps.Repo.ApproveProposal(ctx, pr.ID, expectedSHA, pr.ReviewedBy, mat.ID)
	if errors.Is(err, store.ErrConflict) {
		return nil, http.StatusConflict, "proposal concurrently modified"
	}
	if err != nil {
		return nil, http.StatusInternalServerError, "approve proposal failed"
	}

	linkedTicketKey := ""
	var subscriberAddresses []string
	if approved.Kind == contracts.ProposalSpecDelta || approved.Kind == contracts.ProposalDecision {
		taskID := strings.TrimSpace(approved.TaskUUID)
		traceSvc := newTaskTraceabilityService(deps)
		creatorID := strings.TrimSpace(approved.AuthorActorID)
		if creatorID == "" {
			creatorID = actor.ID
		}
		desc := sanitizedBody
		if runes := []rune(desc); len(runes) > 8000 {
			desc = string(runes[:8000]) + "\n..."
		}
		var resolvedSpec *store.SpecRecord
		if sp, spErr := traceSvc.EnsureSpecForNewTask(ctx, service.EnsureTaskSpecInput{
			ActorID:          creatorID,
			RepoName:         repoName,
			SpecID:           approved.SpecID,
			SourceProposalID: approved.ID,
			SourceMaterialID: mat.ID,
			Title:            sanitizedTitle,
			Description:      desc,
		}); spErr == nil && sp != nil {
			resolvedSpec = sp
		} else if spErr != nil {
			slog.WarnContext(ctx, "approve proposal: ensure draft spec failed", "proposal_id", approved.ID, "err", spErr)
		}

		if taskID == "" {
			specID := strings.TrimSpace(approved.SpecID)
			if resolvedSpec != nil {
				specID = resolvedSpec.ID
			}
			createdTask, tErr := deps.Repo.CreateTask(ctx, store.CreateTaskInput{
				Title:            sanitizedTitle,
				Description:      desc,
				SpecID:           specID,
				Status:           contracts.TaskStatusTodo,
				Phase:            contracts.PhaseSpec,
				CreatedBy:        creatorID,
				SourceProposalID: approved.ID,
			})
			if tErr == nil && createdTask != nil {
				taskID = createdTask.ID
				linkedTicketKey = createdTask.TicketKey
				if resolvedSpec != nil {
					if _, lErr := traceSvc.BindTaskToSpecInternal(ctx, createdTask.ID, resolvedSpec, nil, nil, store.TaskSpecLinkRoleImplements); lErr != nil {
						slog.WarnContext(ctx, "approve proposal: bind task spec link failed", "proposal_id", approved.ID, "task_id", createdTask.ID, "err", lErr)
					}
				}
				if repoName != "" {
					if _, gErr := deps.Repo.GetRepository(ctx, repoName); errors.Is(gErr, store.ErrNotFound) {
						_, _ = deps.Repo.UpsertRepository(ctx, store.RepositoryRecord{
							RepoID:    repoName,
							ProjectID: projectID,
						})
					}
					if bindErr := deps.Repo.SetTaskRepositories(ctx, createdTask.ID, []store.TaskRepositoryLink{{
						TaskID: createdTask.ID,
						RepoID: repoName,
						Role:   "primary",
					}}); bindErr != nil {
						slog.WarnContext(ctx, "approve proposal: bind auto-created task repository failed", "proposal_id", approved.ID, "task_id", createdTask.ID, "err", bindErr)
					}
				}
				if lErr := deps.Repo.LinkProposalTask(ctx, approved.ID, createdTask.ID); lErr == nil {
					approved.TaskUUID = createdTask.ID
				}
			} else if tErr != nil {
				slog.WarnContext(ctx, "approve proposal: auto-create task failed", "proposal_id", approved.ID, "err", tErr)
			}
		} else if existingTask, gErr := deps.Repo.GetTask(ctx, taskID); gErr == nil && existingTask != nil {
			linkedTicketKey = existingTask.TicketKey
			if resolvedSpec != nil {
				if existingLinks, lErr := deps.Repo.ListTaskSpecLinks(ctx, existingTask.ID); lErr == nil && len(existingLinks) == 0 {
					_, _ = traceSvc.BindTaskToSpecInternal(ctx, existingTask.ID, resolvedSpec, nil, nil, store.TaskSpecLinkRoleImplements)
				}
			}
		}

		if taskID != "" {
			autoSubscribeProposalParticipants(ctx, deps.Repo, taskID, approved, actor.ID)
			if subs, sErr := deps.Repo.ListTaskSubscriptions(ctx, taskID); sErr == nil {
				subscriberAddresses = make([]string, 0, len(subs))
				for _, sub := range subs {
					subscriberAddresses = append(subscriberAddresses, sub.SubscriberAddress)
				}
			}
		}
	}

	eventSummary := fmt.Sprintf("Proposal %s approved", approved.ID)
	if linkedTicketKey != "" {
		eventSummary = fmt.Sprintf("Proposal %s approved -> task %s", approved.ID, linkedTicketKey)
	}
	approvedPayload := map[string]any{
		"proposal_id":          approved.ID,
		"proposal_kind":        string(approved.Kind),
		"task_id":              approved.TaskUUID,
		"ticket_key":           linkedTicketKey,
		"author_actor_id":      approved.AuthorActorID,
		"reviewed_by":          approved.ReviewedBy,
		"viking_uri":           vikingURI,
		"subscriber_addresses": subscriberAddresses,
	}
	if repoName != "" {
		approvedPayload["repo_name"] = repoName
		approvedPayload["repo_id"] = repoName
	}
	if projectID != "" {
		approvedPayload["project_id"] = projectID
	}
	_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventProposalApproved,
		EntityID: approved.ID,
		SpecID:   approved.SpecID,
		Summary:  eventSummary,
		Payload:  approvedPayload,
	})

	if deps.OV != nil {
		if teamMats, lErr := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneTeam}); lErr == nil && len(teamMats) > 0 {
			entries := make([]openviking.DirectoryEntry, 0, len(teamMats))
			for _, m := range teamMats {
				entries = append(entries, openviking.DirectoryEntry{
					URI: m.VikingURI, Title: m.Title, Zone: string(m.Zone), SourceVersion: m.SourceVersion,
				})
			}
			ov := deps.OV
			go func() {
				bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				_ = openviking.PublishDirectoryOverviews(bgCtx, ov, entries)
			}()
		}
	}
	auditAgent, auditSession := auditAgentAndSession(ctx)
	_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    actor.ID,
		AgentKind:  auditAgent,
		SessionID:  auditSession,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "proposal.approved",
		Decision:   "allow",
		Audience:   store.AudienceTeam,
		Reason:     "proposal_id=" + approved.ID,
		FileSHA256: approved.BlobSHA256,
	}})
	return approved, http.StatusOK, ""
}

func rejectProposalCore(ctx context.Context, deps Dependencies, actor *store.Actor, proposalID, expectedSHA, rawReason string) (*store.ProposalRecord, int, string) {
	if actor == nil || actor.Role != contracts.RoleAdmin {
		return nil, http.StatusForbidden, "admin role required to reject proposals"
	}
	safeReason := ""
	if reason := strings.TrimSpace(rawReason); reason != "" {
		if deps.Scanner != nil {
			sanitized, findings := deps.Scanner.SanitizeForIngestion(reason)
			if len(findings) == 0 {
				reason = sanitized
			} else {
				reason = "[REDACTED]"
			}
		}
		if runes := []rune(reason); len(runes) > 160 {
			reason = string(runes[:160]) + "..."
		}
		safeReason = reason
	}
	rejected, err := deps.Repo.RejectProposal(ctx, proposalID, expectedSHA, actor.ID, safeReason)
	if errors.Is(err, store.ErrNotFound) {
		return nil, http.StatusNotFound, "proposal not found"
	}
	if errors.Is(err, store.ErrConflict) {
		if cur, gErr := deps.Repo.GetProposal(ctx, proposalID); gErr == nil && cur != nil &&
			cur.Status == contracts.ProposalRejected && cur.BlobSHA256 == expectedSHA {
			return cur, http.StatusOK, ""
		}
		return nil, http.StatusConflict, "proposal status or sha256 mismatch"
	}
	if err != nil {
		return nil, http.StatusInternalServerError, "reject proposal failed"
	}
	safeTitle := rejected.Title
	if deps.Scanner != nil {
		if sanitized, f := deps.Scanner.SanitizeForIngestion(safeTitle); len(f) == 0 {
			safeTitle = sanitized
		} else {
			safeTitle = shortSHA(rejected.ID)
		}
	}
	summary := fmt.Sprintf("Proposal %q rejected by %s", safeTitle, actor.Name)
	_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventProposalRejected,
		EntityID: rejected.ID,
		SpecID:   rejected.SpecID,
		Summary:  summary,
		Payload: map[string]any{
			"proposal_id": rejected.ID,
			"sha256":      rejected.BlobSHA256,
			"reason":      safeReason,
			"reviewed_by": actor.ID,
		},
	})
	auditAgent, auditSession := auditAgentAndSession(ctx)
	_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    actor.ID,
		AgentKind:  auditAgent,
		SessionID:  auditSession,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "proposal.rejected",
		Decision:   "allow",
		Audience:   store.AudienceTeam,
		Reason:     "proposal_id=" + rejected.ID,
		FileSHA256: rejected.BlobSHA256,
	}})
	return rejected, http.StatusOK, ""
}

func openProposalDecisionPage(ctx context.Context, deps Dependencies, actor *store.Actor, proposalID string) (store.ActionPage, int, string) {
	if actor == nil || actor.Role == contracts.RoleViewer {
		return store.ActionPage{}, http.StatusForbidden, "viewer role cannot open decision pages"
	}
	pr, err := deps.Repo.GetProposal(ctx, strings.TrimSpace(proposalID))
	if errors.Is(err, store.ErrNotFound) {
		return store.ActionPage{}, http.StatusNotFound, "proposal not found"
	}
	if err != nil {
		return store.ActionPage{}, http.StatusInternalServerError, "get proposal failed"
	}
	if pr.Status != contracts.ProposalPending && pr.Status != contracts.ProposalPublishing {
		return store.ActionPage{}, http.StatusConflict, "proposal is already resolved"
	}
	if deps.Scanner == nil {
		return store.ActionPage{}, http.StatusServiceUnavailable, "scanner unavailable"
	}
	title := fmt.Sprintf("Утверждение предложения (%s): %s", pr.Kind, pr.Title)
	subtitle := fmt.Sprintf("Proposal %s · автор %s · sha256 %s", shortSHA(pr.ID), pr.AuthorActorID, shortSHA(pr.BlobSHA256))
	body := strings.TrimSpace(pr.BodyText)
	if body == "" {
		body = fmt.Sprintf("Предложение `%s` (%s) без дополнительного текста.", shortSHA(pr.ID), pr.Kind)
	}
	if !scanTextClean(deps.Scanner, title, subtitle, body) {
		return store.ActionPage{}, http.StatusUnprocessableEntity, "proposal contains blocked secrets or PII"
	}
	// Автоматически закрываем устаревшие открытые Decision Pages для этого proposal при изменении SHA.
	if existingPages, lErr := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		Kind:     store.ActionPageKindProposalApprove,
		TargetID: pr.ID,
		Status:   store.ActionPageStatusOpen,
		Limit:    5,
	}); lErr == nil {
		for _, ep := range existingPages {
			if ep.TargetSHA256 != pr.BlobSHA256 {
				_, _, _ = deps.Repo.CloseActionPage(ctx, ep.ID, actor.ID, "Заменено новой редакцией")
			}
		}
	}
	exec := executorFromCtx(ctx)
	createdByAgent := ""
	createdBySession := ""
	if exec.Kind == contracts.ExecutorAgent {
		createdByAgent = exec.AgentKind
		createdBySession = exec.SessionID
	}
	page, _, cErr := deps.Repo.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindProposalApprove,
		GateLevel:        store.GateLevelL2,
		TargetID:         pr.ID,
		TargetSHA256:     pr.BlobSHA256,
		TaskID:           strings.TrimSpace(pr.TaskUUID),
		CreatedBy:        actor.ID,
		CreatedByKind:    exec.Kind,
		CreatedByAgent:   createdByAgent,
		CreatedBySession: createdBySession,
		Audience:         store.AudienceTeam,
		Title:            title,
		Subtitle:         subtitle,
		BodyMarkdown:     body,
		Mode:             store.ActionPageModeSingle,
		AllowComment:     true,
		Options: []store.ActionPageOption{
			{ID: "approve", Label: "Утвердить и опубликовать", Description: "Опубликовать решение в базу команды и OpenViking", Style: "primary"},
			{ID: "reject", Label: "Отклонить", Description: "Отклонить предложение без публикации (причину укажите в комментарии)", Style: "danger"},
		},
	})
	if cErr != nil {
		if errors.Is(cErr, store.ErrNotFound) {
			return store.ActionPage{}, http.StatusNotFound, "linked task not found"
		}
		if errors.Is(cErr, store.ErrConflict) {
			return store.ActionPage{}, http.StatusConflict, "decision page conflict"
		}
		return store.ActionPage{}, http.StatusInternalServerError, "create proposal decision page failed"
	}
	return page, http.StatusOK, ""
}

func openSpecDecisionPage(ctx context.Context, deps Dependencies, actor *store.Actor, slug string) (store.ActionPage, int, string) {
	if actor == nil || actor.Role == contracts.RoleViewer {
		return store.ActionPage{}, http.StatusForbidden, "viewer role cannot open decision pages"
	}
	sp, err := deps.Repo.GetSpecBySlug(ctx, strings.TrimSpace(slug))
	if errors.Is(err, store.ErrNotFound) {
		return store.ActionPage{}, http.StatusNotFound, "spec not found"
	}
	if err != nil {
		return store.ActionPage{}, http.StatusInternalServerError, "get spec failed"
	}
	if sp.Status == contracts.SpecApproved {
		return store.ActionPage{}, http.StatusConflict, "spec is already approved"
	}
	if deps.Scanner == nil {
		return store.ActionPage{}, http.StatusServiceUnavailable, "scanner unavailable"
	}
	bodyText := strings.TrimSpace(sp.BodyText)
	if strings.TrimSpace(sp.SourceMaterialID) != "" {
		mat, mErr := deps.Repo.GetMaterial(ctx, sp.SourceMaterialID)
		if mErr != nil {
			if errors.Is(mErr, store.ErrNotFound) {
				return store.ActionPage{}, http.StatusNotFound, "spec source material not found"
			}
			return store.ActionPage{}, http.StatusInternalServerError, "load spec material failed"
		}
		if mat == nil || mat.Exposure != contracts.ExposureActive || (mat.Zone != contracts.ZoneConfirmed && mat.Zone != contracts.ZoneTeam) {
			return store.ActionPage{}, http.StatusNotFound, "spec source material unavailable"
		}
		if bodyText == "" {
			bodyText = strings.TrimSpace(mat.BodyText)
		}
	}
	if bodyText == "" {
		bodyText = fmt.Sprintf("Спецификация `%s` (ревизия %d, sha256 `%s`).", sp.Slug, sp.Revision, sp.CurrentSHA256)
	}
	specTitle := strings.TrimSpace(sp.Title)
	if specTitle == "" {
		specTitle = sp.Slug
	}
	title := "Утверждение спецификации: " + specTitle
	subtitle := fmt.Sprintf("Spec %s · rev %d · sha256 %s", sp.Slug, sp.Revision, shortSHA(sp.CurrentSHA256))
	body := fmt.Sprintf("## Спецификация `%s` (rev %d)\n\n- **SHA-256:** `%s`\n\n---\n\n%s", sp.Slug, sp.Revision, sp.CurrentSHA256, bodyText)
	if !scanTextClean(deps.Scanner, title, subtitle, body) {
		return store.ActionPage{}, http.StatusUnprocessableEntity, "spec contains blocked secrets or PII"
	}
	// Автоматически закрываем устаревшие открытые Decision Pages для этой спецификации при росте ревизии/SHA (без deadlock).
	if existingPages, lErr := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		Kind:     store.ActionPageKindSpecApprove,
		TargetID: sp.Slug,
		Status:   store.ActionPageStatusOpen,
		Limit:    5,
	}); lErr == nil {
		for _, ep := range existingPages {
			if ep.TargetSHA256 != sp.CurrentSHA256 || ep.TargetRevision != sp.Revision {
				_, _, _ = deps.Repo.CloseActionPage(ctx, ep.ID, actor.ID, "Заменено новой ревизией спецификации")
			}
		}
	}
	exec := executorFromCtx(ctx)
	createdByAgent := ""
	createdBySession := ""
	if exec.Kind == contracts.ExecutorAgent {
		createdByAgent = exec.AgentKind
		createdBySession = exec.SessionID
	}
	page, _, cErr := deps.Repo.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindSpecApprove,
		GateLevel:        store.GateLevelL2,
		TargetID:         sp.Slug,
		TargetSHA256:     sp.CurrentSHA256,
		TargetRevision:   sp.Revision,
		CreatedBy:        actor.ID,
		CreatedByKind:    exec.Kind,
		CreatedByAgent:   createdByAgent,
		CreatedBySession: createdBySession,
		Audience:         store.AudienceTeam,
		Title:            title,
		Subtitle:         subtitle,
		BodyMarkdown:     body,
		Mode:             store.ActionPageModeSingle,
		AllowComment:     true,
		Options: []store.ActionPageOption{
			{ID: "approve", Label: "Утвердить спецификацию", Description: "Закрепить текущую ревизию спецификации как approved", Style: "primary"},
			{ID: "request_changes", Label: "Вернуть на доработку", Description: "Оставить спецификацию в draft с комментарием", Style: "secondary"},
		},
	})
	if cErr != nil {
		if errors.Is(cErr, store.ErrConflict) {
			return store.ActionPage{}, http.StatusConflict, "decision page conflict"
		}
		return store.ActionPage{}, http.StatusInternalServerError, "create spec decision page failed"
	}
	return page, http.StatusOK, ""
}
