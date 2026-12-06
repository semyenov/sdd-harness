package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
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

	stored := cloneActionPage(page)
	m.actionPages[stored.ID] = stored
	if page.IdempotencyKey != "" {
		m.actionPageIdem[stored.CreatedBy+"\x00"+page.IdempotencyKey] = stored.ID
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
	status := strings.TrimSpace(filter.Status)

	out := make([]ActionPage, 0, len(m.actionPages))
	for _, p := range m.actionPages {
		if taskID != "" && p.TaskID != taskID {
			continue
		}
		if status != "" && p.Status != status {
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

func (m *MemoryStore) RecordActionPageResponse(_ context.Context, id string, expectedSHA string, resp ActionPageResponse) (ActionPage, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return ActionPage{}, ErrNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.actionPages[parsed.String()]
	if !ok {
		return ActionPage{}, ErrNotFound
	}
	if p.Status != ActionPageStatusOpen || p.ContentSHA256 != strings.TrimSpace(expectedSHA) {
		return ActionPage{}, ErrConflict
	}
	if strings.TrimSpace(resp.ActorID) == "" {
		return ActionPage{}, ErrActionPageInput
	}
	resp.Comment = strings.TrimSpace(resp.Comment)
	if resp.Comment != "" && !p.AllowComment {
		return ActionPage{}, ErrActionPageInput
	}
	clean, err := p.ValidateSelection(resp.SelectedIDs)
	if err != nil {
		return ActionPage{}, err
	}
	if resp.RespondedAt.IsZero() {
		resp.RespondedAt = time.Now().UTC()
	}
	resp.ActorID = strings.TrimSpace(resp.ActorID)
	resp.SelectedIDs = clean
	resp.PageSHA256 = p.ContentSHA256
	ts := resp.RespondedAt

	p.Status = ActionPageStatusAnswered
	respCopy := resp
	p.Response = &respCopy
	p.RespondedAt = &ts
	m.actionPages[parsed.String()] = cloneActionPage(p)
	return cloneActionPage(p), nil
}
