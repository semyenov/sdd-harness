package store

import (
	"context"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func (m *MemoryStore) CreateActionPage(_ context.Context, page ActionPage) (ActionPage, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := page.Normalize(); err != nil {
		return ActionPage{}, false, err
	}
	if err := page.Validate(); err != nil {
		return ActionPage{}, false, err
	}
	if page.TaskID != "" {
		if _, ok := m.tasks[page.TaskID]; !ok {
			return ActionPage{}, false, ErrNotFound
		}
	}
	if page.ParentMessageID != "" {
		if m.taskMessages == nil || page.TaskID == "" {
			return ActionPage{}, false, ErrNotFound
		}
		parent, ok := m.taskMessages[page.ParentMessageID]
		if !ok || parent.TaskID != page.TaskID {
			return ActionPage{}, false, ErrNotFound
		}
		if parent.Audience == AudienceRestricted {
			page.Audience = AudienceRestricted
		}
	}
	// Всегда пересчитываем канонический SHA-256 снимка.
	page.ContentSHA256 = page.ComputeContentSHA256()

	if m.actionPages == nil {
		m.actionPages = make(map[string]ActionPage)
	}
	if m.actionPageIdem == nil {
		m.actionPageIdem = make(map[string]string)
	}
	if page.IdempotencyKey != "" {
		composite := page.CreatedBy + "\x00" + page.IdempotencyKey
		if existingID, ok := m.actionPageIdem[composite]; ok {
			existing := m.actionPages[existingID]
			if existing.ContentSHA256 != page.ContentSHA256 {
				return ActionPage{}, false, ErrConflict
			}
			return cloneActionPage(existing), false, nil
		}
	}
	// Дедупликация открытых Decision Pages по (kind, target_id) для proposals/specs.
	if page.TargetID != "" {
		for _, existing := range m.actionPages {
			if existing.Status == ActionPageStatusOpen &&
				existing.Kind == page.Kind &&
				existing.TargetID == page.TargetID {
				return cloneActionPage(existing), false, nil
			}
		}
	}
	// Анти-спам дедупликация в пределах created_by: не более одного открытого запроса на (created_by, task, recipient, version, requirement, mode)
	// за исключением страниц подписи черновиков (signoff), у каждой из которых свой parent_message_id.
	if page.Kind != ActionPageKindSignoff && page.TaskID != "" && page.RecipientActorID != "" {
		for _, existing := range m.actionPages {
			if existing.Status == ActionPageStatusOpen &&
				existing.Kind != ActionPageKindSignoff &&
				existing.CreatedBy == page.CreatedBy &&
				existing.TaskID == page.TaskID &&
				existing.RecipientActorID == page.RecipientActorID &&
				existing.VersionRef == page.VersionRef &&
				existing.RequirementRef == page.RequirementRef &&
				existing.Mode == page.Mode {
				return cloneActionPage(existing), false, nil
			}
		}
	}
	if page.ID == "" {
		page.ID = uuid.NewString()
	} else if _, dup := m.actionPages[page.ID]; dup {
		return ActionPage{}, false, ErrConflict
	}
	if page.CreatedAt.IsZero() {
		page.CreatedAt = time.Now().UTC()
	}
	page.Status = ActionPageStatusOpen
	page.Response = nil
	page.RespondedAt = nil
	page.ClosedBy = ""
	page.CloseReason = ""
	page.ClosedAt = nil

	stored := cloneActionPage(page)
	m.actionPages[stored.ID] = stored
	if page.IdempotencyKey != "" {
		m.actionPageIdem[stored.CreatedBy+"\x00"+page.IdempotencyKey] = stored.ID
	}
	if stored.TaskID != "" {
		m.ensureHumanTaskSubscriptionLocked(stored.TaskID, stored.CreatedBy, stored.CreatedAt)
		if stored.RecipientActorID != "" && stored.RecipientActorID != stored.CreatedBy {
			m.ensureHumanTaskSubscriptionLocked(stored.TaskID, stored.RecipientActorID, stored.CreatedAt)
		}
	}
	return cloneActionPage(stored), true, nil
}

func (m *MemoryStore) GetActionPage(_ context.Context, id string) (ActionPage, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return ActionPage{}, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.actionPages[parsed.String()]
	if !ok {
		return ActionPage{}, ErrNotFound
	}
	return cloneActionPage(p), nil
}

func (m *MemoryStore) GetActionPageByIdempotency(_ context.Context, createdBy, key string) (ActionPage, error) {
	createdBy = strings.TrimSpace(createdBy)
	key = strings.TrimSpace(key)
	if createdBy == "" || key == "" {
		return ActionPage{}, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if existingID, ok := m.actionPageIdem[createdBy+"\x00"+key]; ok {
		if p, found := m.actionPages[existingID]; found {
			return cloneActionPage(p), nil
		}
	}
	return ActionPage{}, ErrNotFound
}

func (m *MemoryStore) ListActionPages(_ context.Context, filter ActionPageFilter) ([]ActionPage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	taskID := strings.TrimSpace(filter.TaskID)
	if taskID != "" {
		parsed, err := uuid.Parse(taskID)
		if err != nil {
			return []ActionPage{}, nil
		}
		taskID = parsed.String()
	}
	var taskIDSet map[string]struct{}
	if len(filter.TaskIDs) > 0 {
		taskIDSet = make(map[string]struct{}, len(filter.TaskIDs))
		for _, rawID := range filter.TaskIDs {
			if parsed, err := uuid.Parse(strings.TrimSpace(rawID)); err == nil {
				taskIDSet[parsed.String()] = struct{}{}
			}
		}
		if len(taskIDSet) == 0 {
			return []ActionPage{}, nil
		}
	}
	repo := strings.TrimSpace(filter.RepoName)
	recipient := strings.TrimSpace(filter.RecipientActorID)
	status := strings.TrimSpace(filter.Status)
	kind := strings.TrimSpace(filter.Kind)
	gateLevel := strings.ToUpper(strings.TrimSpace(filter.GateLevel))
	targetID := strings.TrimSpace(filter.TargetID)
	queryLower := strings.ToLower(strings.TrimSpace(filter.Query))
	viewerID := strings.TrimSpace(filter.ViewerActorID)
	if filter.EnforceACL && viewerID == "" && !filter.ViewerIsAdmin {
		return []ActionPage{}, nil
	}

	out := make([]ActionPage, 0, len(m.actionPages))
	for _, p := range m.actionPages {
		if repo != "" && p.RepoName != repo {
			continue
		}
		if taskID != "" && p.TaskID != taskID {
			continue
		}
		if len(taskIDSet) > 0 {
			if _, ok := taskIDSet[p.TaskID]; !ok {
				continue
			}
		}
		if recipient != "" && p.RecipientActorID != recipient {
			continue
		}
		if status != "" && p.Status != status {
			continue
		}
		if kind != "" && p.Kind != kind {
			continue
		}
		if gateLevel != "" && strings.ToUpper(p.GateLevel) != gateLevel {
			continue
		}
		if targetID != "" && p.TargetID != targetID {
			continue
		}
		if viewerID != "" && !filter.ViewerIsAdmin && !m.canActorViewActionPageLocked(viewerID, p) {
			continue
		}
		if queryLower != "" && !m.actionPageMatchesQueryLocked(p, queryLower) {
			continue
		}
		out = append(out, cloneActionPage(p))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) RecordActionPageResponse(ctx context.Context, id string, expectedSHA string, resp ActionPageResponse) (ActionPage, error) {
	updated, _, err := m.RecordActionPageResponseTx(ctx, id, expectedSHA, resp, nil)
	return updated, err
}

func (m *MemoryStore) RecordActionPageResponseTx(_ context.Context, id string, expectedSHA string, resp ActionPageResponse, ev *contracts.Event) (ActionPage, *TaskMessage, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return ActionPage{}, nil, ErrNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.actionPages[parsed.String()]
	if !ok {
		return ActionPage{}, nil, ErrNotFound
	}
	if p.Status != ActionPageStatusOpen || p.ContentSHA256 != strings.TrimSpace(expectedSHA) {
		return ActionPage{}, nil, ErrConflict
	}
	if strings.TrimSpace(resp.ActorID) == "" {
		return ActionPage{}, nil, ErrActionPageInput
	}
	resp.Comment = strings.TrimSpace(resp.Comment)
	if (resp.Comment != "" || len(resp.Annotations) > 0) && !p.AllowComment {
		return ActionPage{}, nil, ErrActionPageInput
	}
	clean, err := p.ValidateSelection(resp.SelectedIDs)
	if err != nil {
		return ActionPage{}, nil, err
	}
	normAnnotations, err := NormalizeReviewAnnotations(resp.Annotations)
	if err != nil {
		return ActionPage{}, nil, err
	}
	if resp.RespondedAt.IsZero() {
		resp.RespondedAt = time.Now().UTC()
	}
	resp.ActorID = strings.TrimSpace(resp.ActorID)
	resp.SelectedIDs = clean
	resp.Annotations = normAnnotations
	resp.PageSHA256 = p.ContentSHA256
	ts := resp.RespondedAt

	p.Status = ActionPageStatusAnswered
	respCopy := resp
	p.Response = &respCopy
	p.RespondedAt = &ts
	m.actionPages[parsed.String()] = cloneActionPage(p)

	if ev != nil {
		evCopy := *ev
		if evCopy.Payload == nil {
			evCopy.Payload = map[string]any{}
		} else {
			evCopy.Payload = maps.Clone(evCopy.Payload)
		}
		if p.CreatedByKind != "" {
			evCopy.Payload["created_by_kind"] = p.CreatedByKind
		}
		if p.CreatedByKind == contracts.ExecutorAgent {
			if p.CreatedByAgent != "" {
				evCopy.Payload["created_by_agent"] = p.CreatedByAgent
			}
			if p.CreatedBySession != "" {
				evCopy.Payload["created_by_session"] = p.CreatedBySession
			}
		}
		m.appendEventLocked(evCopy)
	}
	return cloneActionPage(p), nil, nil
}

func (m *MemoryStore) canActorViewTaskLocked(actorID, taskID string) bool {
	if taskID == "" || actorID == "" {
		return false
	}
	if t, ok := m.tasks[taskID]; ok {
		if strings.TrimSpace(t.CreatedBy) == actorID || strings.TrimSpace(t.AssigneeActorID) == actorID {
			return true
		}
	}
	for _, sub := range m.taskSubscriptions[taskID] {
		if strings.TrimSpace(sub.ActorID) == actorID {
			return true
		}
	}
	if raw, ok := m.workflows[taskID]; ok {
		if wf, err := decodeWorkflow(raw); err == nil {
			if wf.Pending != nil && strings.TrimSpace(wf.Pending.Reviewer) == actorID {
				return true
			}
			for _, a := range wf.Assignments {
				if strings.TrimSpace(a.Assignee) == actorID {
					return true
				}
			}
		}
	}
	return false
}

func (m *MemoryStore) actionPageMatchesQueryLocked(p ActionPage, queryLower string) bool {
	if strings.Contains(strings.ToLower(p.Title), queryLower) ||
		strings.Contains(strings.ToLower(p.Subtitle), queryLower) ||
		strings.Contains(strings.ToLower(p.BodyMarkdown), queryLower) ||
		strings.Contains(strings.ToLower(p.RequirementRef), queryLower) {
		return true
	}
	if p.Response != nil && strings.Contains(strings.ToLower(p.Response.Comment), queryLower) {
		return true
	}
	if p.TaskID != "" {
		if t, ok := m.tasks[p.TaskID]; ok {
			if strings.Contains(strings.ToLower(t.TicketKey), queryLower) ||
				strings.Contains(strings.ToLower(t.Title), queryLower) {
				return true
			}
		}
	}
	return false
}

func (m *MemoryStore) canActorViewActionPageLocked(actorID string, p ActionPage) bool {
	if p.Audience == "" || p.Audience == AudienceTeam {
		return true
	}
	if strings.TrimSpace(p.CreatedBy) == actorID || strings.TrimSpace(p.RecipientActorID) == actorID {
		return true
	}
	return m.canActorViewTaskLocked(actorID, p.TaskID)
}

func (m *MemoryStore) CloseActionPage(_ context.Context, id, actorID, reason string) (ActionPage, bool, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return ActionPage{}, false, ErrNotFound
	}
	actorID = strings.TrimSpace(actorID)
	reason = strings.TrimSpace(reason)
	if actorID == "" {
		return ActionPage{}, false, ErrActionPageInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.actionPages[parsed.String()]
	if !ok {
		return ActionPage{}, false, ErrNotFound
	}
	if p.Status == ActionPageStatusClosed {
		return cloneActionPage(p), false, nil
	}
	if p.Status != ActionPageStatusOpen {
		return ActionPage{}, false, ErrConflict
	}
	now := time.Now().UTC()
	p.Status = ActionPageStatusClosed
	p.ClosedBy = actorID
	p.CloseReason = reason
	p.ClosedAt = &now
	m.actionPages[parsed.String()] = cloneActionPage(p)
	return cloneActionPage(p), true, nil
}
