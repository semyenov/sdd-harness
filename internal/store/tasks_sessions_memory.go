package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

type memWebSession struct {
	session   contracts.WebSession
	tokenHash string
}

func (m *MemoryStore) nowUTC() time.Time {
	if m.nowFn != nil {
		return m.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (m *MemoryStore) GetActorByID(_ context.Context, id string) (*Actor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.actors[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := a
	return &cp, nil
}

func (m *MemoryStore) ListActors(_ context.Context) ([]Actor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Actor, 0, len(m.actors))
	for _, a := range m.actors {
		if a.Active {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *MemoryStore) CreateTask(_ context.Context, in CreateTaskInput) (*contracts.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.createTaskLocked(in)
}

func (m *MemoryStore) createTaskLocked(in CreateTaskInput) (*contracts.Task, error) {

	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = uuid.NewString()
	} else {
		parsed, err := uuid.Parse(id)
		if err != nil {
			return nil, fmt.Errorf("invalid task uuid: %w", err)
		}
		id = parsed.String()
	}
	assigneeID := strings.TrimSpace(in.AssigneeActorID)
	specID := strings.TrimSpace(in.SpecID)
	if _, exists := m.tasks[id]; exists {
		return nil, ErrConflict
	}
	if _, ok := m.actors[in.CreatedBy]; !ok {
		return nil, fmt.Errorf("creator actor %q: %w", in.CreatedBy, ErrNotFound)
	}
	if assigneeID != "" {
		if a, ok := m.actors[assigneeID]; !ok || !a.Active {
			return nil, fmt.Errorf("assignee actor %q: %w", assigneeID, ErrNotFound)
		}
	}
	specSlug := ""
	if specID != "" {
		found := false
		for _, sp := range m.specs {
			if sp.ID == specID {
				specSlug = sp.Slug
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("spec %q: %w", specID, ErrNotFound)
		}
	}

	status := in.Status
	if status == "" {
		status = contracts.TaskStatusTodo
	}
	phase := in.Phase
	if phase == "" {
		phase = contracts.PhaseSpec
	}
	now := m.nowUTC()
	uris := make([]string, len(in.PinnedURIs))
	copy(uris, in.PinnedURIs)

	projectKey := strings.ToLower(strings.TrimSpace(in.ProjectKey))
	if projectKey == "" {
		if primaryRepo := strings.ToLower(strings.TrimSpace(in.PrimaryRepoID)); primaryRepo != "" {
			repoRec, ok := m.repositories[primaryRepo]
			if !ok {
				return nil, fmt.Errorf("primary repo %q: %w", primaryRepo, ErrNotFound)
			}
			projectKey = strings.ToLower(strings.TrimSpace(repoRec.ProjectID))
		}
	}
	if projectKey != "" {
		if err := contracts.ValidateProjectSegment(projectKey); err != nil {
			return nil, err
		}
	}

	ticketKey := strings.TrimSpace(in.TicketKey)
	if ticketKey == "" {
		ticketKey = extractTicketKeyFromSlug(in.ChangeSlug)
	}
	if ticketKey == "" {
		ticketKey = m.nextAutoTicketKeyLocked(projectKey)
	}
	if ticketKey != "" {
		for _, existing := range m.tasks {
			if existing.TicketKey != "" &&
				strings.EqualFold(existing.ProjectKey, projectKey) &&
				strings.EqualFold(existing.TicketKey, ticketKey) {
				return nil, ErrConflict
			}
		}
	}

	sourceProposalID := strings.TrimSpace(in.SourceProposalID)
	if sourceProposalID != "" {
		pr, ok := m.proposals[sourceProposalID]
		if !ok {
			return nil, fmt.Errorf("source proposal %q: %w", sourceProposalID, ErrNotFound)
		}
		if pr.TaskUUID != "" {
			return nil, ErrConflict
		}
		for _, existing := range m.tasks {
			if existing.SourceProposalID == sourceProposalID {
				return nil, ErrConflict
			}
		}
	}

	task := contracts.Task{
		ID:               id,
		ProjectKey:       projectKey,
		TicketKey:        ticketKey,
		ChangeSlug:       strings.TrimSpace(in.ChangeSlug),
		Title:            strings.TrimSpace(in.Title),
		SourceProposalID: sourceProposalID,
		Description:      in.Description,
		Status:           status,
		Phase:            phase,
		AssigneeActorID:  assigneeID,
		CreatedBy:        in.CreatedBy,
		SpecID:           specID,
		SpecSlug:         specSlug,
		PinnedURIs:       uris,
		Revision:         1,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	m.tasks[id] = task
	if sourceProposalID != "" {
		pr := m.proposals[sourceProposalID]
		pr.TaskUUID = id
		m.proposals[sourceProposalID] = pr
	}
	if len(uris) > 0 {
		m.syncTaskPinsFromURIsLocked(id, uris, false)
	}
	m.ensureHumanTaskSubscriptionLocked(id, in.CreatedBy, now)
	if assigneeID != "" && assigneeID != strings.TrimSpace(in.CreatedBy) {
		m.ensureHumanTaskSubscriptionLocked(id, assigneeID, now)
	}
	enriched := m.enrichTaskLocked(task)
	return &enriched, nil
}

func (m *MemoryStore) ensureHumanTaskSubscriptionLocked(taskID, actorID string, now time.Time) {
	taskID = strings.TrimSpace(taskID)
	actorID = strings.TrimSpace(actorID)
	if taskID == "" || actorID == "" {
		return
	}
	if len(m.actors) > 0 {
		if _, ok := m.actors[actorID]; !ok {
			return
		}
	}
	if m.taskSubscriptions == nil {
		m.taskSubscriptions = make(map[string]map[string]TaskSubscription)
	}
	if m.taskSubscriptions[taskID] == nil {
		m.taskSubscriptions[taskID] = make(map[string]TaskSubscription)
	}
	addr := actorID + "@human"
	if _, exists := m.taskSubscriptions[taskID][addr]; exists {
		return
	}
	m.taskSubscriptions[taskID][addr] = TaskSubscription{
		TaskID:            taskID,
		SubscriberAddress: addr,
		SubscriberKind:    contracts.MailRecipientHuman,
		ActorID:           actorID,
		Source:            TaskSubscriptionSourceAuto,
		CreatedAt:         now,
	}
}

func (m *MemoryStore) syncTaskPinsFromURIsLocked(taskID string, uris []string, replace bool) {
	if m.pins == nil {
		m.pins = make(map[string]map[string]PinnedMaterial)
	}
	if replace || m.pins[taskID] == nil {
		m.pins[taskID] = make(map[string]PinnedMaterial)
	}
	if len(uris) == 0 {
		return
	}
	uriSet := make(map[string]struct{}, len(uris))
	for _, u := range uris {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			uriSet[trimmed] = struct{}{}
		}
	}
	if len(uriSet) == 0 {
		return
	}
	for _, mat := range m.materials {
		if mat.CurrentVersionID == "" {
			continue
		}
		if _, ok := uriSet[mat.VikingURI]; !ok {
			continue
		}
		if _, exists := m.pins[taskID][mat.ID]; exists {
			continue
		}
		m.pins[taskID][mat.ID] = PinnedMaterial{
			ID:      mat.ID,
			Title:   mat.Title,
			SHA:     mat.BlobSHA256,
			Source:  mat.ExternalKey,
			Version: mat.SourceVersion,
			Body:    mat.BodyText,
		}
	}
}

func (m *MemoryStore) nextAutoTicketKeyLocked(projectKey string) string {
	for {
		m.nextTicketNum++
		cand := formatDefaultTicketKey(m.nextTicketNum)
		taken := false
		for _, existing := range m.tasks {
			if strings.EqualFold(existing.ProjectKey, projectKey) && strings.EqualFold(existing.TicketKey, cand) {
				taken = true
				break
			}
		}
		if !taken {
			return cand
		}
	}
}

func (m *MemoryStore) GetTask(_ context.Context, id string) (*contracts.Task, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return nil, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tasks[parsed.String()]
	if !ok {
		return nil, ErrNotFound
	}
	enriched := m.enrichTaskLocked(t)
	return &enriched, nil
}

func (m *MemoryStore) GetTaskByProjectTicket(_ context.Context, projectKey, ticketKey string) (*contracts.Task, error) {
	proj := strings.ToLower(strings.TrimSpace(projectKey))
	ticket := strings.TrimSpace(ticketKey)
	if ticket == "" {
		return nil, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.tasks {
		if t.TicketKey != "" &&
			strings.EqualFold(t.ProjectKey, proj) &&
			strings.EqualFold(t.TicketKey, ticket) {
			enriched := m.enrichTaskLocked(t)
			return &enriched, nil
		}
	}
	return nil, ErrNotFound
}

func (m *MemoryStore) ListTasks(_ context.Context, filter TaskFilter) ([]contracts.Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var statusSet map[contracts.TaskStatus]struct{}
	if len(filter.Statuses) > 0 {
		statusSet = make(map[contracts.TaskStatus]struct{}, len(filter.Statuses))
		for _, st := range filter.Statuses {
			if st != "" {
				statusSet[st] = struct{}{}
			}
		}
	}

	q := strings.ToLower(strings.TrimSpace(filter.Query))
	out := make([]contracts.Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		if filter.Status != "" && t.Status != filter.Status {
			continue
		}
		if len(statusSet) > 0 {
			if _, ok := statusSet[t.Status]; !ok {
				continue
			}
		}
		if filter.Phase != "" && t.Phase != filter.Phase {
			continue
		}
		if filter.AssigneeActorID != "" && t.AssigneeActorID != filter.AssigneeActorID {
			continue
		}
		if filter.SpecID != "" && t.SpecID != filter.SpecID {
			continue
		}
		if pk := strings.ToLower(strings.TrimSpace(filter.ProjectKey)); pk != "" && !strings.EqualFold(t.ProjectKey, pk) {
			continue
		}
		if repoID := strings.TrimSpace(filter.RepoID); repoID != "" {
			matched := false
			for _, link := range m.taskRepos[t.ID] {
				if link.RepoID == repoID {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if cs := strings.TrimSpace(filter.ChangeSlug); cs != "" && t.ChangeSlug != cs {
			continue
		}
		enriched := m.enrichTaskLocked(t)
		if q != "" && !m.taskMatchesQueryLocked(enriched, q) {
			continue
		}
		out = append(out, enriched)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if filter.Offset > 0 {
		if filter.Offset >= len(out) {
			return []contracts.Task{}, nil
		}
		out = out[filter.Offset:]
	}
	if filter.Limit > 0 && len(out) > filter.Limit {
		out = out[:filter.Limit]
	}
	return out, nil
}

func (m *MemoryStore) taskMatchesQueryLocked(t contracts.Task, q string) bool {
	createdByName := ""
	if a, ok := m.actors[t.CreatedBy]; ok {
		createdByName = a.Name
	}
	assigneeName := ""
	if t.AssigneeActorID != "" {
		if a, ok := m.actors[t.AssigneeActorID]; ok {
			assigneeName = a.Name
		}
	}
	for _, field := range []string{
		t.ID,
		t.TicketKey,
		t.ChangeSlug,
		t.SpecSlug,
		t.Title,
		t.Description,
		t.CreatedBy,
		createdByName,
		t.AssigneeActorID,
		assigneeName,
	} {
		if field != "" && strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

func (m *MemoryStore) UpdateTask(_ context.Context, id string, in UpdateTaskInput) (*contracts.Task, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return nil, ErrNotFound
	}
	normID := parsed.String()
	m.mu.Lock()
	defer m.mu.Unlock()

	t, ok := m.tasks[normID]
	if !ok {
		return nil, ErrNotFound
	}
	if in.ExpectedRevision <= 0 || t.Revision != in.ExpectedRevision {
		return nil, ErrConflict
	}
	if in.AssigneeActorID != nil {
		trimmed := strings.TrimSpace(*in.AssigneeActorID)
		if trimmed != "" {
			if a, ok := m.actors[trimmed]; !ok || !a.Active {
				return nil, fmt.Errorf("assignee actor %q: %w", trimmed, ErrNotFound)
			}
		}
	}
	if in.SpecID != nil {
		trimmed := strings.TrimSpace(*in.SpecID)
		if trimmed != "" {
			found := false
			for _, sp := range m.specs {
				if sp.ID == trimmed {
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("spec %q: %w", trimmed, ErrNotFound)
			}
		}
	}

	if in.TicketKey != nil {
		nextTicket := strings.TrimSpace(*in.TicketKey)
		if t.ProjectKey != "" && !strings.EqualFold(t.TicketKey, nextTicket) {
			return nil, ErrConflict
		}
		for key, linked := range m.projectTasks {
			if linked == normID && !strings.EqualFold(key.Ticket, nextTicket) {
				return nil, ErrConflict
			}
		}
		if nextTicket != "" {
			for otherID, other := range m.tasks {
				if otherID != normID &&
					other.TicketKey != "" &&
					strings.EqualFold(other.ProjectKey, t.ProjectKey) &&
					strings.EqualFold(other.TicketKey, nextTicket) {
					return nil, ErrConflict
				}
			}
		}
		t.TicketKey = nextTicket
	}
	if in.ChangeSlug != nil {
		t.ChangeSlug = strings.TrimSpace(*in.ChangeSlug)
	}
	if in.Title != nil {
		t.Title = strings.TrimSpace(*in.Title)
	}
	if in.Description != nil {
		t.Description = *in.Description
	}
	if in.Status != nil {
		t.Status = *in.Status
	}
	if in.Phase != nil {
		t.Phase = *in.Phase
	}
	if in.AssigneeActorID != nil {
		t.AssigneeActorID = strings.TrimSpace(*in.AssigneeActorID)
	}
	if in.SpecID != nil {
		t.SpecID = strings.TrimSpace(*in.SpecID)
	}
	if in.PinnedURIs != nil {
		uris := make([]string, len(*in.PinnedURIs))
		copy(uris, *in.PinnedURIs)
		t.PinnedURIs = uris
		m.syncTaskPinsFromURIsLocked(normID, uris, true)
	}
	t.Revision++
	now := m.nowUTC()
	t.UpdatedAt = now
	m.tasks[normID] = t
	if t.AssigneeActorID != "" {
		m.ensureHumanTaskSubscriptionLocked(normID, t.AssigneeActorID, now)
	}
	if t.Status == contracts.TaskStatusDone || t.Status == contracts.TaskStatusArchived {
		m.releaseTaskLeasesLocked(normID, now)
	}
	enriched := m.enrichTaskLocked(t)
	return &enriched, nil
}

func (m *MemoryStore) releaseTaskLeasesLocked(taskID string, now time.Time) {
	if m.agentLeases == nil {
		return
	}
	releasedSessions := make(map[string]struct{})
	for k, l := range m.agentLeases {
		if l.TaskID != taskID || l.State == AgentLeaseStateReleased {
			continue
		}
		l.State = AgentLeaseStateReleased
		l.WaitingPageID = ""
		l.ActivitySummary = ""
		l.TaskProgress = ""
		if l.ExpiresAt.After(now) {
			l.ExpiresAt = now
		}
		l.UpdatedAt = now
		m.agentLeases[k] = l
		if l.SessionID != "" {
			releasedSessions[l.SessionID] = struct{}{}
		}
	}
	if m.agentSessions == nil {
		return
	}
	for sessID := range releasedSessions {
		hasOtherActive := false
		for _, other := range m.agentLeases {
			if other.SessionID == sessID && other.IsActive(now) {
				hasOtherActive = true
				break
			}
		}
		if !hasOtherActive {
			if sess, ok := m.agentSessions[sessID]; ok && sess.Status != AgentSessionStatusEnded {
				sess.Status = AgentSessionStatusIdle
				sess.LastSeenAt = now
				m.agentSessions[sessID] = sess
			}
		}
	}
}

func (m *MemoryStore) enrichTaskLocked(t contracts.Task) contracts.Task {
	cp := t
	if cp.PinnedURIs == nil {
		cp.PinnedURIs = []string{}
	} else {
		uris := make([]string, len(cp.PinnedURIs))
		copy(uris, cp.PinnedURIs)
		cp.PinnedURIs = uris
	}
	cp.SpecSlug = ""
	if cp.SpecID != "" {
		for _, sp := range m.specs {
			if sp.ID == cp.SpecID {
				cp.SpecSlug = sp.Slug
				break
			}
		}
	}
	pinsCount := 0
	for _, pin := range m.pins[cp.ID] {
		if shareable(m.materials[pin.ID]) {
			pinsCount++
		}
	}
	cp.PinsCount = pinsCount

	proposalsCount := 0
	for _, p := range m.proposals {
		if p.TaskUUID == cp.ID {
			proposalsCount++
		}
	}
	cp.ProposalsCount = proposalsCount
	return cp
}

func (m *MemoryStore) CreateWebSession(_ context.Context, session contracts.WebSession, sessionTokenHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.actors[session.ActorID]; !ok {
		return fmt.Errorf("actor %q: %w", session.ActorID, ErrNotFound)
	}
	if session.ID == "" {
		session.ID = uuid.NewString()
	}
	now := m.nowUTC()
	if session.CreatedAt.IsZero() {
		session.CreatedAt = now
	}
	if session.LastSeenAt.IsZero() {
		session.LastSeenAt = now
	}
	m.webSessions[session.ID] = memWebSession{
		session:   session,
		tokenHash: sessionTokenHash,
	}
	return nil
}

func (m *MemoryStore) GetWebSessionByTokenHash(_ context.Context, sessionTokenHash string) (*contracts.WebSession, *Actor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := m.nowUTC()
	for _, ws := range m.webSessions {
		if ws.tokenHash != sessionTokenHash {
			continue
		}
		if !ws.session.ExpiresAt.After(now) {
			return nil, nil, ErrNotFound
		}
		actor, ok := m.actors[ws.session.ActorID]
		if !ok || !actor.Active {
			return nil, nil, ErrNotFound
		}
		sessCopy := ws.session
		actorCopy := actor
		return &sessCopy, &actorCopy, nil
	}
	return nil, nil, ErrNotFound
}

func (m *MemoryStore) TouchWebSession(_ context.Context, id string, seenAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ws, ok := m.webSessions[id]
	if !ok {
		return ErrNotFound
	}
	ws.session.LastSeenAt = seenAt.UTC()
	m.webSessions[id] = ws
	return nil
}

func (m *MemoryStore) DeleteWebSession(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.webSessions, id)
	return nil
}

func (m *MemoryStore) DeleteExpiredWebSessions(_ context.Context, before time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, ws := range m.webSessions {
		if !ws.session.ExpiresAt.After(before) {
			delete(m.webSessions, id)
		}
	}
	return nil
}
