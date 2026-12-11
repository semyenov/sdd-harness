package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func (m *MemoryStore) PostTaskMessage(_ context.Context, msg TaskMessage, ev *contracts.Event) (TaskMessage, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := msg.Normalize(); err != nil {
		return TaskMessage{}, false, err
	}
	if err := msg.Validate(); err != nil {
		return TaskMessage{}, false, err
	}
	if _, ok := m.tasks[msg.TaskID]; !ok {
		return TaskMessage{}, false, ErrNotFound
	}
	if len(m.actors) > 0 {
		if _, ok := m.actors[msg.AuthorActorID]; !ok {
			return TaskMessage{}, false, ErrNotFound
		}
	}
	if m.taskMessages == nil {
		m.taskMessages = make(map[string]TaskMessage)
	}
	if m.taskMessageIdem == nil {
		m.taskMessageIdem = make(map[string]string)
	}
	msg.ContentSHA256 = msg.ComputeContentSHA256()

	if msg.IdempotencyKey != "" {
		composite := msg.AuthorActorID + "\x00" + msg.IdempotencyKey
		if existingID, ok := m.taskMessageIdem[composite]; ok {
			existing := m.taskMessages[existingID]
			if existing.ContentSHA256 != msg.ContentSHA256 {
				return TaskMessage{}, false, ErrConflict
			}
			if apID := m.resolveMessageActionPageIDLocked(existing.ID); apID != "" {
				existing.ActionPageID = apID
			}
			existing.EnsureAddresses()
			return existing, false, nil
		}
	}

	if msg.Kind == TaskMessageKindConsult {
		if !isConsultTargetDistinct(msg) {
			return TaskMessage{}, false, ErrConsultSelf
		}
		msg.HopCount = 1
		msg.DelegationRootID = ""
	}
	if msg.ParentID != "" {
		parent, ok := m.taskMessages[msg.ParentID]
		if !ok || parent.TaskID != msg.TaskID {
			return TaskMessage{}, false, ErrNotFound
		}
		if msg.AuthorKind == TaskMessageAuthorAgent && isPeerTurnKind(msg.Kind) {
			consecutiveAgentTurns := 0
			visitedTurns := make(map[string]struct{}, 16)
			curID := msg.ParentID
			for steps := 0; curID != "" && steps < 64; steps++ {
				if _, seen := visitedTurns[curID]; seen {
					break
				}
				visitedTurns[curID] = struct{}{}
				anc, exists := m.taskMessages[curID]
				if !exists {
					break
				}
				if anc.AuthorKind == TaskMessageAuthorHuman || anc.AuthorKind == TaskMessageAuthorSystem {
					break
				}
				if anc.AuthorKind == TaskMessageAuthorAgent && isPeerTurnKind(anc.Kind) {
					consecutiveAgentTurns++
				}
				curID = anc.ParentID
			}
			if consecutiveAgentTurns >= MaxPeerConsultTurns {
				return TaskMessage{}, false, ErrPeerConsultTurnLimit
			}
		}
		if msg.Kind == TaskMessageKindConsult {
			// Обходим всю цепочку предков по parent_id (включая не-consult сообщения),
			// чтобы исключить обход max_hops=2 и циклов.
			consultAncestors := 0
			topConsultID := ""
			topConsultRoot := ""
			cycleDetected := false
			visited := make(map[string]struct{}, 16)
			curID := msg.ParentID
			for steps := 0; curID != "" && steps < 64; steps++ {
				if _, seen := visited[curID]; seen {
					break
				}
				visited[curID] = struct{}{}
				anc, exists := m.taskMessages[curID]
				if !exists {
					break
				}
				if anc.Kind == TaskMessageKindConsult {
					consultAncestors++
					topConsultID = anc.ID
					if anc.DelegationRootID != "" {
						topConsultRoot = anc.DelegationRootID
					}
					if msg.RecipientSessionID != "" {
						if anc.AuthorSession == msg.RecipientSessionID || anc.RecipientSessionID == msg.RecipientSessionID {
							cycleDetected = true
						} else if msg.RecipientActorID != "" && msg.RecipientActorID != msg.AuthorActorID &&
							((anc.AuthorSession == "" && anc.AuthorActorID == msg.RecipientActorID) ||
								(anc.RecipientSessionID == "" && anc.RecipientActorID == msg.RecipientActorID)) {
							cycleDetected = true
						}
					} else if anc.AuthorActorID == msg.RecipientActorID || anc.RecipientActorID == msg.RecipientActorID {
						cycleDetected = true
					}
				}
				curID = anc.ParentID
			}
			if consultAncestors > 0 {
				msg.HopCount = consultAncestors + 1
				if msg.HopCount > MaxConsultHops {
					return TaskMessage{}, false, ErrConsultHopLimit
				}
				rootID := topConsultRoot
				if rootID == "" {
					rootID = topConsultID
				}
				msg.DelegationRootID = rootID
				if cycleDetected {
					return TaskMessage{}, false, ErrConsultCycle
				}
				for _, existing := range m.taskMessages {
					if existing.Kind == TaskMessageKindConsult &&
						(existing.ID == rootID || existing.DelegationRootID == rootID) {
						if msg.RecipientSessionID != "" {
							if existing.AuthorSession == msg.RecipientSessionID || existing.RecipientSessionID == msg.RecipientSessionID {
								return TaskMessage{}, false, ErrConsultCycle
							}
							if msg.RecipientActorID != "" && msg.RecipientActorID != msg.AuthorActorID &&
								((existing.AuthorSession == "" && existing.AuthorActorID == msg.RecipientActorID) ||
									(existing.RecipientSessionID == "" && existing.RecipientActorID == msg.RecipientActorID)) {
								return TaskMessage{}, false, ErrConsultCycle
							}
						} else if existing.AuthorActorID == msg.RecipientActorID || existing.RecipientActorID == msg.RecipientActorID {
							return TaskMessage{}, false, ErrConsultCycle
						}
					}
				}
			}
		}
	}
	if msg.ActionPageID != "" {
		if _, ok := m.actionPages[msg.ActionPageID]; !ok {
			return TaskMessage{}, false, ErrNotFound
		}
	}

	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}
	// Почасовая квота для агента на пару (author, recipient) включая неадресные сообщения (кроме L0 status_note).
	if msg.AuthorKind == TaskMessageAuthorAgent && msg.Kind == TaskMessageKindConsult {
		cutoff := now.Add(-1 * time.Hour)
		var consultCount int
		for _, existing := range m.taskMessages {
			if existing.AuthorKind == TaskMessageAuthorAgent &&
				existing.Kind == TaskMessageKindConsult &&
				existing.AuthorActorID == msg.AuthorActorID &&
				existing.RecipientActorID == msg.RecipientActorID &&
				!existing.CreatedAt.Before(cutoff) {
				consultCount++
			}
		}
		if consultCount >= DefaultAgentConsultHourlyQuota {
			return TaskMessage{}, false, ErrConsultQuotaExceeded
		}
	}
	if msg.AuthorKind == TaskMessageAuthorAgent && msg.Kind != TaskMessageKindStatusNote {
		cutoff := now.Add(-1 * time.Hour)
		var count int
		for _, existing := range m.taskMessages {
			if existing.AuthorKind == TaskMessageAuthorAgent &&
				existing.Kind != TaskMessageKindStatusNote &&
				existing.AuthorActorID == msg.AuthorActorID &&
				existing.RecipientActorID == msg.RecipientActorID &&
				!existing.CreatedAt.Before(cutoff) {
				count++
			}
		}
		if count >= DefaultAgentMailHourlyQuota {
			return TaskMessage{}, false, ErrRateLimited
		}
	}

	if msg.ID == "" {
		msg.ID = uuid.NewString()
	} else if _, dup := m.taskMessages[msg.ID]; dup {
		return TaskMessage{}, false, ErrConflict
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = now
	}

	m.taskMessages[msg.ID] = msg
	if msg.ActionPageID != "" {
		if page, ok := m.actionPages[msg.ActionPageID]; ok {
			page.ParentMessageID = msg.ID
			m.actionPages[msg.ActionPageID] = page
		}
	}
	if msg.IdempotencyKey != "" {
		m.taskMessageIdem[msg.AuthorActorID+"\x00"+msg.IdempotencyKey] = msg.ID
	}
	if ev != nil {
		evCopy := *ev
		if evCopy.EntityID == "" {
			evCopy.EntityID = msg.ID
		}
		if evCopy.Payload == nil {
			evCopy.Payload = map[string]any{}
		}
		evCopy.Payload["message_id"] = msg.ID
		if msg.HopCount > 0 {
			evCopy.Payload["hop_count"] = msg.HopCount
		}
		if msg.DelegationRootID != "" {
			evCopy.Payload["delegation_root_id"] = msg.DelegationRootID
		}
		m.appendEventLocked(evCopy)
	}
	return msg, true, nil
}

func (m *MemoryStore) resolveMessageActionPageIDLocked(msgID string) string {
	var bestID string
	var bestTime time.Time
	found := false
	for _, ap := range m.actionPages {
		if ap.ParentMessageID != msgID {
			continue
		}
		if !found || ap.CreatedAt.After(bestTime) || (ap.CreatedAt.Equal(bestTime) && ap.ID < bestID) {
			bestID = ap.ID
			bestTime = ap.CreatedAt
			found = true
		}
	}
	return bestID
}

func (m *MemoryStore) SetTaskMessageActionPage(_ context.Context, messageID, actionPageID string) error {
	parsedMsg, err := uuid.Parse(strings.TrimSpace(messageID))
	if err != nil {
		return ErrTaskMessageInput
	}
	parsedPage, err := uuid.Parse(strings.TrimSpace(actionPageID))
	if err != nil {
		return ErrTaskMessageInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	msg, ok := m.taskMessages[parsedMsg.String()]
	if !ok {
		return ErrNotFound
	}
	page, ok := m.actionPages[parsedPage.String()]
	if !ok {
		return ErrNotFound
	}
	page.ParentMessageID = parsedMsg.String()
	m.actionPages[parsedPage.String()] = page
	msg.ActionPageID = parsedPage.String()
	m.taskMessages[parsedMsg.String()] = msg
	return nil
}

func (m *MemoryStore) GetTaskMessage(_ context.Context, id string) (TaskMessage, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return TaskMessage{}, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	msg, ok := m.taskMessages[parsed.String()]
	if !ok {
		return TaskMessage{}, ErrNotFound
	}
	if apID := m.resolveMessageActionPageIDLocked(msg.ID); apID != "" {
		msg.ActionPageID = apID
	}
	msg.EnsureAddresses()
	return msg, nil
}

func (m *MemoryStore) ListTaskMessages(_ context.Context, filter TaskMessageFilter) ([]TaskMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	taskID := strings.TrimSpace(filter.TaskID)
	if taskID != "" {
		parsed, err := uuid.Parse(taskID)
		if err != nil {
			return []TaskMessage{}, nil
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
			return []TaskMessage{}, nil
		}
	}
	recipient := strings.TrimSpace(filter.RecipientActorID)
	author := strings.TrimSpace(filter.AuthorActorID)
	kind := strings.TrimSpace(filter.Kind)
	queryLower := strings.ToLower(strings.TrimSpace(filter.Query))
	viewerID := strings.TrimSpace(filter.ViewerActorID)
	if filter.EnforceACL && viewerID == "" && !filter.ViewerIsAdmin {
		return []TaskMessage{}, nil
	}

	out := make([]TaskMessage, 0, len(m.taskMessages))
	for _, msg := range m.taskMessages {
		if taskID != "" && msg.TaskID != taskID {
			continue
		}
		if len(taskIDSet) > 0 {
			if _, ok := taskIDSet[msg.TaskID]; !ok {
				continue
			}
		}
		if recipient != "" && msg.RecipientActorID != recipient {
			continue
		}
		if author != "" && msg.AuthorActorID != author {
			continue
		}
		if kind != "" && msg.Kind != kind {
			continue
		}
		if viewerID != "" && !filter.ViewerIsAdmin && !m.canActorViewTaskMessageLocked(viewerID, msg) {
			continue
		}
		if queryLower != "" && !m.taskMessageMatchesQueryLocked(msg, queryLower) {
			continue
		}
		if apID := m.resolveMessageActionPageIDLocked(msg.ID); apID != "" {
			msg.ActionPageID = apID
		}
		msg.EnsureAddresses()
		out = append(out, msg)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if len(out) > limit {
		out = out[:limit]
	}
	// Для чтения конкретного треда возвращаем последние limit сообщений в хронологическом порядке (ASC).
	if taskID != "" {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

func (m *MemoryStore) taskMessageMatchesQueryLocked(msg TaskMessage, queryLower string) bool {
	if strings.Contains(strings.ToLower(msg.BodyMarkdown), queryLower) ||
		strings.Contains(strings.ToLower(msg.RequirementRef), queryLower) {
		return true
	}
	if t, ok := m.tasks[msg.TaskID]; ok {
		if strings.Contains(strings.ToLower(t.TicketKey), queryLower) ||
			strings.Contains(strings.ToLower(t.Title), queryLower) {
			return true
		}
	}
	return false
}

func (m *MemoryStore) canActorViewTaskMessageLocked(actorID string, msg TaskMessage) bool {
	if msg.Audience == "" || msg.Audience == AudienceTeam {
		return true
	}
	if strings.TrimSpace(msg.AuthorActorID) == actorID || strings.TrimSpace(msg.RecipientActorID) == actorID {
		return true
	}
	if m.canActorViewTaskLocked(actorID, msg.TaskID) {
		return true
	}
	apID := msg.ActionPageID
	if apID == "" {
		apID = m.resolveMessageActionPageIDLocked(msg.ID)
	}
	if apID != "" {
		if p, ok := m.actionPages[apID]; ok {
			if strings.TrimSpace(p.CreatedBy) == actorID || strings.TrimSpace(p.RecipientActorID) == actorID {
				return true
			}
		}
	}
	return false
}

func (m *MemoryStore) UpsertCapabilityMaintainer(_ context.Context, capability, reviewerActorID string) (CapabilityMaintainer, error) {
	capability = strings.TrimSpace(capability)
	reviewerActorID = strings.TrimSpace(reviewerActorID)
	if !IsValidCapabilityName(capability) || reviewerActorID == "" {
		return CapabilityMaintainer{}, ErrTaskMessageInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.actors[reviewerActorID]; !ok {
		return CapabilityMaintainer{}, ErrNotFound
	}
	if m.capabilityMaintainers == nil {
		m.capabilityMaintainers = make(map[string]CapabilityMaintainer)
	}
	rec := CapabilityMaintainer{
		Capability:      capability,
		ReviewerActorID: reviewerActorID,
		UpdatedAt:       m.nowUTC(),
	}
	m.capabilityMaintainers[maintainerKey("", capability)] = rec
	return rec, nil
}

func (m *MemoryStore) DeleteCapabilityMaintainer(_ context.Context, capability string) (bool, error) {
	capability = strings.TrimSpace(capability)
	if !IsValidCapabilityName(capability) {
		return false, ErrTaskMessageInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := maintainerKey("", capability)
	if _, ok := m.capabilityMaintainers[key]; !ok {
		return false, nil
	}
	delete(m.capabilityMaintainers, key)
	return true, nil
}

func (m *MemoryStore) GetCapabilityMaintainer(_ context.Context, capability string) (CapabilityMaintainer, error) {
	capability = strings.TrimSpace(capability)
	if capability == "" {
		return CapabilityMaintainer{}, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.capabilityMaintainers[maintainerKey("", capability)]
	if !ok {
		return CapabilityMaintainer{}, ErrNotFound
	}
	return rec, nil
}

func (m *MemoryStore) ListCapabilityMaintainers(_ context.Context) ([]CapabilityMaintainer, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]CapabilityMaintainer, 0, len(m.capabilityMaintainers))
	for k, rec := range m.capabilityMaintainers {
		if !strings.HasPrefix(k, "\x00") {
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Capability < out[j].Capability
	})
	return out, nil
}
