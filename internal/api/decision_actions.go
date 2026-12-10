package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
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
	vikingURI := fmt.Sprintf("viking://resources/team/decisions/%s-%s.md", openviking.Slugify(sanitizedTitle), shortID)
	prov := map[string]any{
		"kind":        "team_proposal",
		"proposal_id": pr.ID,
		"author":      pr.AuthorActorID,
		"approved_by": pr.ReviewedBy,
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
	res, cErr := deps.Repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "team:proposal:" + pr.ID + ":" + pr.BlobSHA256,
		Material:      matIn,
		EventSpecID:   pr.SpecID,
		EventSummary:  fmt.Sprintf("Approved team %s: %s", pr.Kind, sanitizedTitle),
		EventPayload:  map[string]any{"proposal_id": pr.ID, "viking_uri": vikingURI, "sha256": pr.BlobSHA256},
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
		if taskID == "" {
			creatorID := strings.TrimSpace(approved.AuthorActorID)
			if creatorID == "" {
				creatorID = actor.ID
			}
			desc := sanitizedBody
			if runes := []rune(desc); len(runes) > 8000 {
				desc = string(runes[:8000]) + "\n..."
			}
			createdTask, tErr := deps.Repo.CreateTask(ctx, store.CreateTaskInput{
				Title:            sanitizedTitle,
				Description:      desc,
				SpecID:           approved.SpecID,
				Status:           contracts.TaskStatusTodo,
				Phase:            contracts.PhaseSpec,
				CreatedBy:        creatorID,
				SourceProposalID: approved.ID,
			})
			if tErr == nil && createdTask != nil {
				taskID = createdTask.ID
				linkedTicketKey = createdTask.TicketKey
				if lErr := deps.Repo.LinkProposalTask(ctx, approved.ID, createdTask.ID); lErr == nil {
					approved.TaskUUID = createdTask.ID
				}
			} else if tErr != nil {
				slog.WarnContext(ctx, "approve proposal: auto-create task failed", "proposal_id", approved.ID, "err", tErr)
			}
		} else if existingTask, gErr := deps.Repo.GetTask(ctx, taskID); gErr == nil && existingTask != nil {
			linkedTicketKey = existingTask.TicketKey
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
	_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventProposalApproved,
		EntityID: approved.ID,
		SpecID:   approved.SpecID,
		Summary:  eventSummary,
		Payload: map[string]any{
			"proposal_id":          approved.ID,
			"proposal_kind":        string(approved.Kind),
			"task_id":              approved.TaskUUID,
			"ticket_key":           linkedTicketKey,
			"author_actor_id":      approved.AuthorActorID,
			"reviewed_by":          approved.ReviewedBy,
			"viking_uri":           vikingURI,
			"subscriber_addresses": subscriberAddresses,
		},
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
	title := fmt.Sprintf("Утверждение спецификации: %s", specTitle)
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

type ProposalDecisionPageInput struct {
	ID string `path:"id"`
}

type SpecDecisionPageInput struct {
	Slug string `path:"slug"`
}

func registerDecisionActionRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "open-proposal-decision-page",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/decision-page",
		Summary:     "Открыть или переиспользовать Go SSR Decision Page (/pages/{id}) для согласования предложения",
	}, func(ctx context.Context, in *ProposalDecisionPageInput) (*ActionPageOutput, error) {
		page, status, msg := openProposalDecisionPage(ctx, deps, actorFromCtx(ctx), in.ID)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		out := &ActionPageOutput{}
		out.Body.Page = page
		out.Body.PagePath = "/pages/" + page.ID
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "open-spec-decision-page",
		Method:      http.MethodPost,
		Path:        "/api/v1/specs/{slug}/decision-page",
		Summary:     "Открыть или переиспользовать Go SSR Decision Page (/pages/{id}) для утверждения спецификации",
	}, func(ctx context.Context, in *SpecDecisionPageInput) (*ActionPageOutput, error) {
		page, status, msg := openSpecDecisionPage(ctx, deps, actorFromCtx(ctx), in.Slug)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		out := &ActionPageOutput{}
		out.Body.Page = page
		out.Body.PagePath = "/pages/" + page.ID
		return out, nil
	})
}

func registerProposalHTMLRoutes(r chi.Router, deps Dependencies) {
	r.Get("/proposals", func(w http.ResponseWriter, req *http.Request) {
		handleGetProposalsHTML(w, req, deps)
	})
	r.Get("/proposals/{id}", func(w http.ResponseWriter, req *http.Request) {
		handleGetProposalDetailHTML(w, req, deps)
	})
	r.Post("/proposals/{id}/open-decision", func(w http.ResponseWriter, req *http.Request) {
		handleOpenProposalDecisionHTML(w, req, deps)
	})
	r.Post("/proposals/{id}/approve", func(w http.ResponseWriter, req *http.Request) {
		handleApproveProposalHTML(w, req, deps)
	})
	r.Post("/proposals/{id}/reject", func(w http.ResponseWriter, req *http.Request) {
		handleRejectProposalHTML(w, req, deps)
	})
	r.Post("/specs/{slug}/open-decision", func(w http.ResponseWriter, req *http.Request) {
		handleOpenSpecDecisionHTML(w, req, deps)
	})
}

const stalePublishingProposalThreshold = 5 * time.Minute

func proposalStatusLabel(status contracts.ProposalStatus) string {
	return proposalStatusLabelAt(status, time.Time{}, time.Time{})
}

func proposalStatusLabelAt(status contracts.ProposalStatus, createdAt, now time.Time) string {
	switch status {
	case contracts.ProposalPending:
		return "Ожидает"
	case contracts.ProposalPublishing:
		if !createdAt.IsZero() && !now.IsZero() && now.Sub(createdAt) > stalePublishingProposalThreshold {
			return "Публикация прервана"
		}
		return "Публикуется"
	case contracts.ProposalApproved:
		return "Утверждено"
	case contracts.ProposalRejected:
		return "Отклонено"
	default:
		if s := strings.TrimSpace(string(status)); s != "" {
			return s
		}
		return "Ожидает"
	}
}

func proposalKindLabel(kind contracts.ProposalKind) string {
	switch kind {
	case contracts.ProposalDecision:
		return "Решение"
	case contracts.ProposalNote:
		return "Заметка"
	case contracts.ProposalSpecDelta:
		return "Дельта спецификации"
	default:
		return strings.TrimSpace(string(kind))
	}
}

func normalizeProposalStatusFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pending", "approved", "rejected":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func matchesProposalStatusFilter(status contracts.ProposalStatus, filter string) bool {
	switch filter {
	case "pending":
		return status == contracts.ProposalPending || status == contracts.ProposalPublishing
	case "approved":
		return status == contracts.ProposalApproved
	case "rejected":
		return status == contracts.ProposalRejected
	default:
		return true
	}
}

func buildProposalsURL(status, query string) string {
	return buildListFilterURL("/proposals", status, query)
}

func buildProposalsEmptyState(totalCount int, status, query, clearSearchURL string) (title, body, actionLabel, actionURL string) {
	if totalCount == 0 && status == "all" && query == "" {
		return "Предложений пока нет.", "", "", ""
	}
	if query != "" {
		return "Ничего не найдено",
			fmt.Sprintf("По запросу %q в выбранной категории предложений совпадений нет.", query),
			"Сбросить поиск",
			clearSearchURL
	}
	if status != "all" {
		return "Ничего не найдено",
			"В выбранной категории предложений пока нет.",
			"Показать все предложения",
			buildProposalsURL("all", "")
	}
	return "Предложений пока нет.", "", "", ""
}

func handleGetProposalsHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}
	ctx := req.Context()
	statusFilter := normalizeProposalStatusFilter(req.URL.Query().Get("status"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	needle := strings.ToLower(query)

	proposals, err := deps.Repo.ListProposals(ctx, "")
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	pendingCount := 0
	for _, pr := range proposals {
		if pr.Status == contracts.ProposalPending || pr.Status == contracts.ProposalPublishing {
			pendingCount++
		}
	}
	openPages, _ := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		Kind:          store.ActionPageKindProposalApprove,
		Status:        store.ActionPageStatusOpen,
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: res.Actor.Role == contracts.RoleAdmin,
		EnforceACL:    true,
		Limit:         200,
	})
	pageByProposalID := make(map[string]string, len(openPages))
	for _, p := range openPages {
		if p.TargetID != "" {
			pageByProposalID[p.TargetID] = "/pages/" + p.ID
		}
	}
	sort.Slice(proposals, func(i, j int) bool {
		if !proposals[i].CreatedAt.Equal(proposals[j].CreatedAt) {
			return proposals[i].CreatedAt.After(proposals[j].CreatedAt)
		}
		return proposals[i].ID > proposals[j].ID
	})
	actorNames := loadActorNames(ctx, deps.Repo)
	items := make([]views.ProposalOverviewItem, 0, len(proposals))
	var tabAllCount, tabPendingCount, tabApprovedCount, tabRejectedCount int
	for _, pr := range proposals {
		kindLabel := proposalKindLabel(pr.Kind)
		authorName := resolveActorName(actorNames, pr.AuthorActorID)
		reviewedByName := resolveActorName(actorNames, pr.ReviewedBy)
		if !matchesLiteralQuery(needle, pr.Title, pr.BodyText, string(pr.Kind), kindLabel, pr.BlobSHA256, pr.AuthorActorID, authorName, pr.ReviewedBy, reviewedByName) {
			continue
		}
		tabAllCount++
		switch pr.Status {
		case contracts.ProposalPending, contracts.ProposalPublishing:
			tabPendingCount++
		case contracts.ProposalApproved:
			tabApprovedCount++
		case contracts.ProposalRejected:
			tabRejectedCount++
		}
		if !matchesProposalStatusFilter(pr.Status, statusFilter) {
			continue
		}
		bodyHTML, _ := renderSafeMarkdown(pr.BodyText)
		isPending := pr.Status == contracts.ProposalPending || pr.Status == contracts.ProposalPublishing
		escapedID := url.PathEscape(pr.ID)
		decisionPagePath := pageByProposalID[pr.ID]
		primaryHref := "/proposals/" + escapedID
		if isPending {
			if decisionPagePath != "" {
				primaryHref = decisionPagePath
			} else {
				primaryHref = "/proposals/" + escapedID + "#decision"
			}
		}
		items = append(items, views.ProposalOverviewItem{
			ID:               pr.ID,
			Title:            pr.Title,
			Kind:             string(pr.Kind),
			KindLabel:        kindLabel,
			Status:           string(pr.Status),
			StatusLabel:      proposalStatusLabelAt(pr.Status, pr.CreatedAt, time.Now().UTC()),
			IsPending:        isPending,
			IsRejected:       pr.Status == contracts.ProposalRejected,
			AuthorActorID:    pr.AuthorActorID,
			AuthorName:       authorName,
			AuthorBadge:      formatExecutorBadge(pr.AuthorKind, pr.AuthorAgent),
			ReviewedBy:       pr.ReviewedBy,
			ReviewedByName:   reviewedByName,
			FullSHA:          pr.BlobSHA256,
			ShortSHA:         shortSHA(pr.BlobSHA256),
			Snippet:          truncateSnippet(stripMarkdownSnippetNoise(pr.BodyText), 180),
			BodyHTML:         string(bodyHTML),
			DecisionPagePath: decisionPagePath,
			OpenDecisionPath: "/proposals/" + escapedID + "/open-decision",
			PrimaryHref:      primaryHref,
			ApprovePath:      "/proposals/" + escapedID + "/approve",
			RejectPath:       "/proposals/" + escapedID + "/reject",
			CreatedAt:        pr.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}
	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	csrf := ""
	if res.Session != nil {
		csrf = res.Session.CSRFToken
	}
	clearSearchURL := buildProposalsURL(statusFilter, "")
	emptyTitle, emptyBody, emptyActionLabel, emptyActionURL := buildProposalsEmptyState(len(proposals), statusFilter, query, clearSearchURL)
	pageData := views.ProposalsPageData{
		Shell:            toViewNavShell(buildNavShellForAuth(ctx, deps.Repo, res, navShellOpts{ProposalsCount: &pendingCount})),
		ActorID:          res.Actor.ID,
		ActorName:        actorName,
		CanOpen:          res.AuthMode == "cookie" && res.Session != nil && res.Actor.Role != contracts.RoleViewer,
		CanApprove:       res.AuthMode == "cookie" && res.Session != nil && res.Actor.Role == contracts.RoleAdmin,
		CSRFToken:        csrf,
		Status:           statusFilter,
		Query:            query,
		HasQuery:         query != "",
		AllURL:           buildProposalsURL("all", query),
		PendingURL:       buildProposalsURL("pending", query),
		ApprovedURL:      buildProposalsURL("approved", query),
		RejectedURL:      buildProposalsURL("rejected", query),
		AllCount:         tabAllCount,
		PendingCount:     tabPendingCount,
		ApprovedCount:    tabApprovedCount,
		RejectedCount:    tabRejectedCount,
		ClearSearchURL:   clearSearchURL,
		EmptyTitle:       emptyTitle,
		EmptyBody:        emptyBody,
		EmptyActionLabel: emptyActionLabel,
		EmptyActionURL:   emptyActionURL,
		Items:            items,
	}
	renderTempl(w, ctx, http.StatusOK, views.ProposalsPage(pageData, uiAssets.viewPaths()))
}

func handleGetProposalDetailHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}
	ctx := req.Context()
	proposalID := strings.TrimSpace(chi.URLParam(req, "id"))
	if proposalID == "" {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Предложение не найдено.")
		return
	}
	pr, err := deps.Repo.GetProposal(ctx, proposalID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Предложение не найдено или было удалено.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if pr == nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Предложение не найдено.")
		return
	}

	actorNames := loadActorNames(ctx, deps.Repo)
	authorName := resolveActorName(actorNames, pr.AuthorActorID)
	reviewedByName := resolveActorName(actorNames, pr.ReviewedBy)

	decisionPagePath := ""
	if pages, pErr := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		Kind:          store.ActionPageKindProposalApprove,
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: res.Actor.Role == contracts.RoleAdmin,
		EnforceACL:    true,
		Limit:         200,
	}); pErr == nil {
		for _, p := range pages {
			if p.TargetID != pr.ID {
				continue
			}
			if p.Status == store.ActionPageStatusOpen {
				decisionPagePath = "/pages/" + p.ID
				break
			}
			if decisionPagePath == "" {
				decisionPagePath = "/pages/" + p.ID
			}
		}
	}

	taskLabel := ""
	taskPath := ""
	if strings.TrimSpace(pr.TaskUUID) != "" {
		taskPath = "/tasks/" + url.PathEscape(pr.TaskUUID)
		taskLabel = shortSHA(pr.TaskUUID)
		if t, tErr := deps.Repo.GetTask(ctx, pr.TaskUUID); tErr == nil && t != nil {
			if k := strings.TrimSpace(t.TicketKey); k != "" {
				taskLabel = k
			} else if title := strings.TrimSpace(t.Title); title != "" {
				taskLabel = title
			}
		}
	}

	renderBody := stripDuplicateLeadingH1(pr.BodyText, pr.Title)
	bodyHTML, toc, err := renderEditorialMarkdown(renderBody)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}

	shortID := pr.ID[:min(8, len(pr.ID))]
	statusLabel := proposalStatusLabelAt(pr.Status, pr.CreatedAt, time.Now().UTC())
	shell := buildNavShellForAuth(ctx, deps.Repo, res)
	shell.BreadcrumbTitle = shortID
	shell.BreadcrumbSubtitle = pr.Title
	shell.BreadcrumbStatus = statusLabel
	switch pr.Status {
	case contracts.ProposalApproved:
		shell.BreadcrumbTone = "ok"
	case contracts.ProposalPending, contracts.ProposalPublishing:
		shell.BreadcrumbTone = "warn"
	case contracts.ProposalRejected:
		shell.BreadcrumbTone = "danger"
	}

	csrf := ""
	if res.Session != nil {
		csrf = res.Session.CSRFToken
	}
	canOpen := res.AuthMode == "cookie" && res.Session != nil && res.Actor.Role != contracts.RoleViewer
	canApprove := res.AuthMode == "cookie" && res.Session != nil && res.Actor.Role == contracts.RoleAdmin
	escapedID := url.PathEscape(pr.ID)

	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return proposalDetailPageTmpl.Execute(buf, proposalDetailPageView{
			Shell:            shell,
			TOC:              toc,
			ID:               pr.ID,
			ShortID:          shortID,
			Title:            pr.Title,
			Kind:             string(pr.Kind),
			KindLabel:        proposalKindLabel(pr.Kind),
			Status:           string(pr.Status),
			StatusLabel:      statusLabel,
			IsPending:        pr.Status == contracts.ProposalPending || pr.Status == contracts.ProposalPublishing,
			IsRejected:       pr.Status == contracts.ProposalRejected,
			AuthorActorID:    pr.AuthorActorID,
			AuthorName:       authorName,
			AuthorBadge:      formatExecutorBadge(pr.AuthorKind, pr.AuthorAgent),
			ReviewedBy:       pr.ReviewedBy,
			ReviewedByName:   reviewedByName,
			Reason:           strings.TrimSpace(pr.Reason),
			FullSHA:          pr.BlobSHA256,
			ShortSHA:         shortSHA(pr.BlobSHA256),
			TaskUUID:         pr.TaskUUID,
			TaskLabel:        taskLabel,
			TaskPath:         taskPath,
			CreatedAt:        pr.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
			BodyHTML:         bodyHTML,
			DecisionPagePath: decisionPagePath,
			OpenDecisionPath: "/proposals/" + escapedID + "/open-decision",
			ApprovePath:      "/proposals/" + escapedID + "/approve",
			RejectPath:       "/proposals/" + escapedID + "/reject",
			CanonicalPath:    "/proposals/" + escapedID,
			CanOpen:          canOpen,
			CanApprove:       canApprove,
			CSRFToken:        csrf,
		})
	})
}

func handleOpenProposalDecisionHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "cookie session required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(req.PostFormValue("csrf_token"), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	page, status, msg := openProposalDecisionPage(webCtx, deps, res.Actor, chi.URLParam(req, "id"))
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	http.Redirect(w, req, "/pages/"+page.ID, http.StatusSeeOther)
}

func sanitizeProposalReturnURL(raw, fallback string) string {
	v := strings.TrimSpace(raw)
	if v == "" || strings.HasPrefix(v, "//") || strings.ContainsAny(v, "\r\n") {
		return fallback
	}
	if v == "/proposals" || strings.HasPrefix(v, "/proposals?") || strings.HasPrefix(v, "/proposals/") {
		return v
	}
	return fallback
}

func handleApproveProposalHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "cookie session required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(req.PostFormValue("csrf_token"), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	proposalID := strings.TrimSpace(chi.URLParam(req, "id"))
	expectedSHA := strings.TrimSpace(req.PostFormValue("blob_sha256"))
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	_, status, msg := approveProposalCore(webCtx, deps, res.Actor, proposalID, expectedSHA)
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	fallback := "/proposals/" + url.PathEscape(proposalID)
	http.Redirect(w, req, sanitizeProposalReturnURL(req.PostFormValue("return_to"), fallback), http.StatusSeeOther)
}

func handleRejectProposalHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "cookie session required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(req.PostFormValue("csrf_token"), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	proposalID := strings.TrimSpace(chi.URLParam(req, "id"))
	expectedSHA := strings.TrimSpace(req.PostFormValue("blob_sha256"))
	reason := req.PostFormValue("reason")
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	_, status, msg := rejectProposalCore(webCtx, deps, res.Actor, proposalID, expectedSHA, reason)
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	fallback := "/proposals/" + url.PathEscape(proposalID)
	http.Redirect(w, req, sanitizeProposalReturnURL(req.PostFormValue("return_to"), fallback), http.StatusSeeOther)
}

func handleOpenSpecDecisionHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "cookie session required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(req.PostFormValue("csrf_token"), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	rawSlug := chi.URLParam(req, "slug")
	if req.URL.RawPath != "" {
		if unescaped, uErr := url.PathUnescape(rawSlug); uErr == nil {
			rawSlug = unescaped
		}
	}
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	page, status, msg := openSpecDecisionPage(webCtx, deps, res.Actor, rawSlug)
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	http.Redirect(w, req, "/pages/"+page.ID, http.StatusSeeOther)
}
