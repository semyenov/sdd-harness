package api

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// canAccessTaskMail реализует единый ACL для HTML-страниц, REST API, /inbox и SSE.
func canAccessTaskMail(ctx context.Context, repo store.Repository, actor *store.Actor, audience, authorID, recipientID, taskID string, extraActorIDs ...string) bool {
	if actor == nil || !actor.Active {
		return false
	}
	if actor.Role == contracts.RoleAdmin {
		return true
	}
	aud := strings.TrimSpace(audience)
	if aud == "" || aud == store.AudienceTeam {
		return true
	}
	return slices.Contains(collectRestrictedAudienceActors(ctx, repo, authorID, recipientID, taskID, extraActorIDs...), actor.ID)
}

func actionPageActorIDs(ctx context.Context, repo store.Repository, actionPageID string) []string {
	actionPageID = strings.TrimSpace(actionPageID)
	if actionPageID == "" || repo == nil {
		return nil
	}
	p, err := repo.GetActionPage(ctx, actionPageID)
	if err != nil {
		return nil
	}
	return []string{p.CreatedBy, p.RecipientActorID}
}

func collectRestrictedAudienceActors(ctx context.Context, repo store.Repository, authorID, recipientID, taskID string, extraActorIDs ...string) []string {
	seen := make(map[string]struct{}, 6+len(extraActorIDs))
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	add(authorID)
	add(recipientID)
	for _, extra := range extraActorIDs {
		add(extra)
	}
	if strings.TrimSpace(taskID) != "" && repo != nil {
		if task, err := repo.GetTask(ctx, taskID); err == nil && task != nil {
			add(task.CreatedBy)
			add(task.AssigneeActorID)
		}
		if wf, err := repo.ReadWorkflow(ctx, taskID); err == nil {
			if wf.Pending != nil {
				add(wf.Pending.Reviewer)
			}
			for _, a := range wf.Assignments {
				add(a.Assignee)
			}
		}
	}
	sort.Strings(out)
	return out
}

// canActorSeeEvent проверяет, имеет ли право подписчик SSE получить событие ev по живому ACL.
func canActorSeeEvent(ctx context.Context, repo store.Repository, actor *store.Actor, ev contracts.Event) bool {
	if actor == nil || !actor.Active {
		return false
	}
	if actor.Role == contracts.RoleAdmin {
		return true
	}
	if ev.Payload == nil {
		return true
	}
	aud, _ := ev.Payload["audience"].(string)
	if strings.TrimSpace(aud) != store.AudienceRestricted {
		return true
	}
	if repo != nil {
		authorID, _ := ev.Payload["author_actor_id"].(string)
		if authorID == "" {
			authorID, _ = ev.Payload["created_by"].(string)
		}
		recipientID, _ := ev.Payload["recipient_actor_id"].(string)
		taskID, _ := ev.Payload["task_id"].(string)
		var extra []string
		for _, key := range []string{"actor_id", "created_by", "author_actor_id"} {
			if id, _ := ev.Payload[key].(string); strings.TrimSpace(id) != "" {
				extra = append(extra, id)
			}
		}
		if pageID, _ := ev.Payload["page_id"].(string); strings.TrimSpace(pageID) != "" {
			extra = append(extra, actionPageActorIDs(ctx, repo, pageID)...)
		}
		return canAccessTaskMail(ctx, repo, actor, aud, authorID, recipientID, taskID, extra...)
	}
	switch raw := ev.Payload["visible_actors"].(type) {
	case []string:
		if slices.Contains(raw, actor.ID) {
			return true
		}
	case []any:
		for _, item := range raw {
			if id, ok := item.(string); ok && id == actor.ID {
				return true
			}
		}
	}
	for _, key := range []string{"actor_id", "created_by", "author_actor_id", "recipient_actor_id"} {
		if id, _ := ev.Payload[key].(string); id == actor.ID {
			return true
		}
	}
	return false
}

func latestWorkflowVersion(wf store.Workflow) string {
	if strings.TrimSpace(wf.Draft) != "" {
		return strings.TrimSpace(wf.Draft)
	}
	if strings.TrimSpace(wf.Approved) != "" {
		return strings.TrimSpace(wf.Approved)
	}
	for _, v := range slices.Backward(wf.Events) {
		if v := strings.TrimSpace(v.Version); v != "" {
			return v
		}
	}
	return ""
}

func isStaleVersionRef(versionRef, latestVersion string) bool {
	v := strings.TrimSpace(versionRef)
	l := strings.TrimSpace(latestVersion)
	return v != "" && l != "" && v != l
}

func taskDisplayLabel(task *contracts.Task) string {
	if task == nil {
		return ""
	}
	if strings.TrimSpace(task.TicketKey) != "" {
		return strings.TrimSpace(task.TicketKey)
	}
	return strings.TrimSpace(task.Title)
}

func isActiveAssignableActor(ctx context.Context, repo store.Repository, actorID string) bool {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" || repo == nil {
		return false
	}
	a, err := repo.GetActorByID(ctx, actorID)
	return err == nil && a != nil && a.Active && a.Role != contracts.RoleViewer
}

func resolveMaintainerActor(ctx context.Context, repo store.Repository, capability, taskID string) (string, string) {
	capName := strings.TrimSpace(capability)
	if capName != "" {
		if rec, err := repo.GetCapabilityMaintainer(ctx, capName); err == nil && isActiveAssignableActor(ctx, repo, rec.ReviewerActorID) {
			return rec.ReviewerActorID, "maintainer"
		}
	}
	if tid := strings.TrimSpace(taskID); tid != "" {
		if task, err := repo.GetTask(ctx, tid); err == nil && task != nil && isActiveAssignableActor(ctx, repo, task.AssigneeActorID) {
			return strings.TrimSpace(task.AssigneeActorID), "task_assignee"
		}
	}
	if actors, err := repo.ListActors(ctx); err == nil {
		for _, a := range actors {
			if a.Active && a.Role == contracts.RoleAdmin {
				return a.ID, "admin_fallback"
			}
		}
	}
	return "", "none"
}

func recordWorkflowDecisionNote(ctx context.Context, repo store.Repository, taskID, reviewerID, action, version, decisionID, snapshotSHA string, revision int64) {
	if repo == nil || strings.TrimSpace(taskID) == "" || strings.TrimSpace(reviewerID) == "" {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Подтверждено решение **%s** (rev=%d", action, revision)
	if strings.TrimSpace(version) != "" {
		fmt.Fprintf(&b, ", версия %s", strings.TrimSpace(version))
	}
	reviewLink := resolveReviewCanonicalURLWithFallback(ctx, repo, nil, taskID)
	if sha := strings.TrimSpace(snapshotSHA); sha != "" {
		reviewLink += "?snapshot=" + sha
	}
	fmt.Fprintf(&b, ") через [%s](%s).", reviewLink, reviewLink)

	msg := store.TaskMessage{
		TaskID:         taskID,
		IdempotencyKey: "decision-note/" + strings.TrimSpace(decisionID),
		AuthorActorID:  reviewerID,
		AuthorKind:     store.TaskMessageAuthorSystem,
		Audience:       store.AudienceTeam,
		Kind:           store.TaskMessageKindDecisionNote,
		VersionRef:     strings.TrimSpace(version),
		DecisionID:     strings.TrimSpace(decisionID),
		BodyMarkdown:   b.String(),
	}
	// Системная заметка не эмитит task_message.posted, т.к. уже публикуется workflow.decision_recorded.
	_, _, _ = repo.PostTaskMessage(ctx, msg, nil)
}

func toTaskMessageDTOWithPath(m store.TaskMessage, latestVersion, msgPath string) TaskMessageDTO {
	if strings.TrimSpace(msgPath) == "" {
		msgPath = fmt.Sprintf("/tasks/%s#msg-%s", m.TaskID, m.ID)
	}
	return TaskMessageDTO{
		TaskMessage:      m,
		LatestVersion:    latestVersion,
		StaleVersion:     isStaleVersionRef(m.VersionRef, latestVersion),
		UntrustedContent: m.AuthorKind != store.TaskMessageAuthorSystem,
		MessagePath:      msgPath,
	}
}

func normalizeInboxScope(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "waiting":
		return "waiting"
	case "all":
		return "all"
	default:
		return "mine"
	}
}

func normalizeGateFilter(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case store.GateLevelL0:
		return store.GateLevelL0
	case store.GateLevelL1:
		return store.GateLevelL1
	case store.GateLevelL2:
		return store.GateLevelL2
	case store.GateLevelL3:
		return store.GateLevelL3
	default:
		return ""
	}
}

func gateLevelLabel(gate string) string {
	switch strings.ToUpper(strings.TrimSpace(gate)) {
	case store.GateLevelL3:
		return "L3 · Эскалация"
	case store.GateLevelL2:
		return "L2 · Чекпоинт"
	case store.GateLevelL1:
		return "L1 · Уточнение"
	case store.GateLevelL0:
		return "L0 · Инфо"
	default:
		return ""
	}
}

func gatePriorityRank(gate string) int {
	switch strings.ToUpper(strings.TrimSpace(gate)) {
	case store.GateLevelL3:
		return 3
	case store.GateLevelL2:
		return 2
	case store.GateLevelL1:
		return 1
	default:
		return 0
	}
}

func isInboxStatusOpen(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case store.ActionPageStatusOpen, "pending", "active":
		return true
	default:
		return false
	}
}

func formatActionPageResponseSummary(p store.ActionPage) string {
	if p.Response == nil {
		return ""
	}
	labelByID := make(map[string]string, len(p.Options))
	for _, opt := range p.Options {
		labelByID[opt.ID] = opt.Label
	}
	selected := make([]string, 0, len(p.Response.SelectedIDs))
	for _, id := range p.Response.SelectedIDs {
		if lbl, ok := labelByID[id]; ok && strings.TrimSpace(lbl) != "" {
			selected = append(selected, lbl)
		} else if strings.TrimSpace(id) != "" {
			selected = append(selected, id)
		}
	}
	who := strings.TrimSpace(p.Response.ActorName)
	if who == "" {
		who = strings.TrimSpace(p.Response.ActorID)
	}
	switch {
	case who != "" && len(selected) > 0:
		return fmt.Sprintf("Ответил %s: %s", who, strings.Join(selected, ", "))
	case len(selected) > 0:
		return "Выбрано: " + strings.Join(selected, ", ")
	case who != "":
		return "Ответил " + who
	default:
		return "Ответ записан"
	}
}

func formatActionPageClosedSummary(p store.ActionPage) string {
	reason := strings.TrimSpace(p.CloseReason)
	by := strings.TrimSpace(p.ClosedBy)
	switch {
	case reason != "" && by != "":
		return fmt.Sprintf("Закрыт (%s): %s", by, reason)
	case reason != "":
		return "Закрыт: " + reason
	case by != "":
		return "Закрыт (" + by + ")"
	default:
		return "Запрос закрыт"
	}
}

func matchesInboxScope(scope, actorID, authorID, recipientID string) bool {
	switch scope {
	case "mine":
		if recipientID != "" {
			return recipientID == actorID
		}
		return authorID != actorID
	case "waiting":
		return authorID == actorID && (recipientID == "" || recipientID != actorID)
	default:
		return true
	}
}

func matchesDecisionPageInboxScope(scope, actorID string, isAdmin bool, createdBy string) bool {
	switch scope {
	case "mine":
		return isAdmin
	case "waiting":
		return !isAdmin && createdBy == actorID
	default:
		return true
	}
}

func taskMessageMatchesText(m store.TaskMessage, qLower string) bool {
	if qLower == "" {
		return false
	}
	return strings.Contains(strings.ToLower(m.BodyMarkdown), qLower) ||
		strings.Contains(strings.ToLower(m.RequirementRef), qLower) ||
		strings.Contains(strings.ToLower(m.VersionRef), qLower) ||
		strings.Contains(strings.ToLower(m.AuthorActorID), qLower) ||
		strings.Contains(strings.ToLower(m.RecipientActorID), qLower)
}
