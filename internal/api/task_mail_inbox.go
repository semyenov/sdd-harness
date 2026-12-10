package api

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// InboxViewer описывает почтовую идентичность вызывающего при построении /inbox (human vs agent).
type InboxViewer struct {
	ActorID     string
	Kind        string // human | agent
	AgentKind   string
	SessionID   string
	WorktreeKey string
	Address     string
}

func resolveInboxViewer(ctx context.Context, repo store.Repository, actor *store.Actor) InboxViewer {
	v := InboxViewer{
		ActorID: actor.ID,
		Kind:    contracts.MailRecipientHuman,
		Address: contracts.FormatHumanMailAddress(actor.ID),
	}
	exec := executorFromCtx(ctx)
	if authModeFromCtx(ctx) == "cookie" || exec.ExplicitHuman {
		return v
	}
	if exec.Kind == contracts.ExecutorAgent || exec.SessionID != "" {
		v.Kind = contracts.MailRecipientAgent
		v.AgentKind = exec.AgentKind
		v.SessionID = exec.SessionID
		if v.SessionID != "" && repo != nil {
			if leases, err := repo.ListAgentLeases(ctx, store.AgentLeaseFilter{ActiveOnly: true, Limit: 200}); err == nil {
				for _, l := range leases {
					if strings.TrimSpace(l.SessionID) == v.SessionID {
						v.WorktreeKey = contracts.SanitizeWorktreeKey(l.WorktreeKey)
						if v.AgentKind == "" {
							v.AgentKind = contracts.SanitizeAgentKind(l.AgentKind)
						}
						break
					}
				}
			}
		}
		v.Address = contracts.FormatAgentMailAddress(v.AgentKind, v.WorktreeKey, actor.ID)
	}
	return v
}

func matchesGateFilter(itemGate, gateFilter string) bool {
	switch gateFilter {
	case "":
		return true
	case store.GateLevelL0:
		return strings.EqualFold(strings.TrimSpace(itemGate), store.GateLevelL0)
	case store.GateLevelL1:
		return gatePriorityRank(itemGate) >= 1
	case store.GateLevelL2:
		return gatePriorityRank(itemGate) >= 2
	case store.GateLevelL3:
		return gatePriorityRank(itemGate) >= 3
	default:
		return strings.EqualFold(strings.TrimSpace(itemGate), gateFilter)
	}
}

func buildUnifiedInbox(ctx context.Context, repo store.Repository, actor *store.Actor, scope, gateFilter, filterTaskID, query string, limit int) ([]InboxItem, error) {
	if actor == nil || !actor.Active {
		return []InboxItem{}, nil
	}
	if filterTaskID != "" {
		parsed, err := uuid.Parse(filterTaskID)
		if err != nil {
			return []InboxItem{}, nil //nolint:nilerr // invalid task_id filter matches no inbox items
		}
		filterTaskID = parsed.String()
	}
	query = strings.TrimSpace(query)
	qLower := strings.ToLower(query)
	if limit <= 0 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	isAdmin := actor.Role == contracts.RoleAdmin
	viewer := resolveInboxViewer(ctx, repo, actor)
	agentContextTaskIDs := make(map[string]bool)
	if viewer.Kind == contracts.MailRecipientAgent && repo != nil {
		if viewer.Address != "" {
			if subIDs, err := repo.ListSubscribedTaskIDs(ctx, viewer.Address); err == nil {
				for _, tid := range subIDs {
					agentContextTaskIDs[tid] = true
				}
			}
		}
		if viewer.SessionID != "" || viewer.WorktreeKey != "" {
			if leases, err := repo.ListAgentLeases(ctx, store.AgentLeaseFilter{ActiveOnly: true, Limit: 200}); err == nil {
				for _, l := range leases {
					if l.TaskID == "" {
						continue
					}
					if (viewer.SessionID != "" && l.SessionID == viewer.SessionID) ||
						(viewer.WorktreeKey != "" && l.WorktreeKey == viewer.WorktreeKey) {
						agentContextTaskIDs[l.TaskID] = true
					}
				}
			}
		}
	}

	// 1. Загружаем задачи и пакетно workflows (без N+1 ReadWorkflow).
	var tasks []contracts.Task
	var err error
	if filterTaskID != "" {
		if t, gErr := repo.GetTask(ctx, filterTaskID); gErr == nil && t != nil {
			tasks = []contracts.Task{*t}
		} else if gErr != nil && !errors.Is(gErr, store.ErrNotFound) {
			return nil, gErr
		}
	} else {
		tasks, err = repo.ListTasks(ctx, store.TaskFilter{Limit: 200})
		if err != nil {
			return nil, err
		}
		if query != "" {
			if qTasks, qErr := repo.ListTasks(ctx, store.TaskFilter{Query: query, Limit: 200}); qErr == nil && len(qTasks) > 0 {
				seenTask := make(map[string]struct{}, len(tasks))
				for i := range tasks {
					seenTask[tasks[i].ID] = struct{}{}
				}
				for _, qt := range qTasks {
					if _, dup := seenTask[qt.ID]; !dup {
						seenTask[qt.ID] = struct{}{}
						tasks = append(tasks, qt)
					}
				}
			}
		}
	}
	taskCache := make(map[string]*contracts.Task, len(tasks))
	taskIDs := make([]string, 0, len(tasks))
	for i := range tasks {
		t := tasks[i]
		taskCache[t.ID] = &t
		taskIDs = append(taskIDs, t.ID)
	}
	wfCache, wfErr := repo.ListWorkflows(ctx, taskIDs)
	if wfErr != nil || wfCache == nil {
		wfCache = make(map[string]store.Workflow)
	}
	getTask := func(id string) *contracts.Task {
		if id == "" {
			return nil
		}
		if t, ok := taskCache[id]; ok {
			return t
		}
		t, _ := repo.GetTask(ctx, id)
		taskCache[id] = t
		return t
	}
	getWorkflow := func(id string) store.Workflow {
		if id == "" {
			return store.Workflow{}
		}
		if wf, ok := wfCache[id]; ok {
			return wf
		}
		wf, _ := repo.ReadWorkflow(ctx, id)
		wfCache[id] = wf
		return wf
	}

	var items []InboxItem

	// 2. Страницы действий /pages/{id}: ACL и поиск выполняются на уровне SQL/store ДО LIMIT.
	gateFilter = normalizeGateFilter(gateFilter)
	if gateFilter != store.GateLevelL0 {
		pageStatus := store.ActionPageStatusOpen
		if scope == "all" {
			pageStatus = ""
		}
		pageGateFilter := ""
		if gateFilter == store.GateLevelL3 {
			pageGateFilter = store.GateLevelL3
		}
		pages, err := repo.ListActionPages(ctx, store.ActionPageFilter{
			TaskID:        filterTaskID,
			Status:        pageStatus,
			GateLevel:     pageGateFilter,
			Query:         query,
			ViewerActorID: actor.ID,
			ViewerIsAdmin: isAdmin,
			EnforceACL:    true,
			Limit:         200,
		})
		if err != nil {
			return nil, err
		}
		for _, p := range pages {
			aud := p.Audience
			if aud == "" {
				aud = store.AudienceTeam
			}
			gateLvl := p.GateLevel
			if gateLvl == "" {
				gateLvl = store.GateLevelL2
			}
			if !matchesGateFilter(gateLvl, gateFilter) {
				continue
			}
			if p.Kind == store.ActionPageKindProposalApprove || p.Kind == store.ActionPageKindSpecApprove {
				if !matchesDecisionPageInboxScope(scope, actor.ID, isAdmin, p.CreatedBy) {
					continue
				}
			} else if !matchesInboxScope(scope, actor.ID, p.CreatedBy, p.RecipientActorID) {
				isAgentTeamCheckpointForHuman := scope == "mine" &&
					viewer.Kind == contracts.MailRecipientHuman &&
					p.Status == store.ActionPageStatusOpen &&
					p.CreatedByKind == contracts.ExecutorAgent &&
					p.RecipientActorID == "" &&
					aud == store.AudienceTeam &&
					gatePriorityRank(gateLvl) >= 1
				if !isAgentTeamCheckpointForHuman {
					continue
				}
			}
			task := getTask(p.TaskID)
			latestVer := latestWorkflowVersion(getWorkflow(p.TaskID))
			updatedAt := p.CreatedAt
			respSummary := ""
			if p.Status == store.ActionPageStatusAnswered && p.Response != nil {
				if !p.Response.RespondedAt.IsZero() {
					updatedAt = p.Response.RespondedAt
				}
				respSummary = formatActionPageResponseSummary(p)
			} else if p.Status == store.ActionPageStatusClosed {
				if p.ClosedAt != nil && !p.ClosedAt.IsZero() {
					updatedAt = *p.ClosedAt
				}
				respSummary = formatActionPageClosedSummary(p)
			}
			kind := p.Kind
			if kind == "" || kind == store.ActionPageKindQuestion {
				kind = p.Mode
			}
			items = append(items, InboxItem{
				ItemType:         "action_page",
				ID:               p.ID,
				TaskID:           p.TaskID,
				TaskLabel:        taskDisplayLabel(task),
				Title:            p.Title,
				Subtitle:         p.Subtitle,
				URLPath:          "/pages/" + p.ID,
				AuthorActorID:    p.CreatedBy,
				AuthorKind:       p.CreatedByKind,
				AuthorAgent:      p.CreatedByAgent,
				RecipientActorID: p.RecipientActorID,
				Audience:         aud,
				Kind:             kind,
				GateLevel:        gateLvl,
				RequirementRef:   p.RequirementRef,
				VersionRef:       p.VersionRef,
				LatestVersion:    latestVer,
				StaleVersion:     isStaleVersionRef(p.VersionRef, latestVer),
				Status:           p.Status,
				ResponseSummary:  respSummary,
				UpdatedAt:        updatedAt,
				PageSHA256:       p.ContentSHA256,
				PageMode:         p.Mode,
				PageOptions:      p.Options,
				PageKind:         p.Kind,
			})
		}
	}

	// 3. Ожидающие формальные решения /reviews/{task_id} (из пакетного wfCache, без N+1).
	if matchesGateFilter(store.GateLevelL2, gateFilter) {
		for i := range tasks {
			t := tasks[i]
			wf := wfCache[t.ID]
			if wf.Pending == nil {
				continue
			}
			if !matchesInboxScope(scope, actor.ID, t.CreatedBy, wf.Pending.Reviewer) {
				continue
			}
			title := fmt.Sprintf("Согласование (%s): %s", wf.Pending.Action, t.Title)
			if qLower != "" &&
				!strings.Contains(strings.ToLower(title), qLower) &&
				!strings.Contains(strings.ToLower(wf.Pending.Reason), qLower) &&
				!strings.Contains(strings.ToLower(t.TicketKey), qLower) &&
				!strings.Contains(strings.ToLower(t.Title), qLower) {
				continue
			}
			reviewPath := "/reviews/" + t.ID
			if preview, err := decisionBody(t.ID, wf); err == nil {
				reviewPath += "?snapshot=" + store.HashBytes([]byte(preview))
			}
			latestVer := latestWorkflowVersion(wf)
			items = append(items, InboxItem{
				ItemType:         "review",
				ID:               t.ID,
				TaskID:           t.ID,
				TaskLabel:        taskDisplayLabel(&t),
				Title:            title,
				Subtitle:         wf.Pending.Reason,
				URLPath:          reviewPath,
				AuthorActorID:    t.CreatedBy,
				AuthorKind:       contracts.ExecutorHuman,
				RecipientActorID: wf.Pending.Reviewer,
				Audience:         store.AudienceTeam,
				Kind:             wf.Pending.Action,
				GateLevel:        store.GateLevelL2,
				VersionRef:       wf.Pending.Version,
				LatestVersion:    latestVer,
				StaleVersion:     isStaleVersionRef(wf.Pending.Version, latestVer),
				Status:           "pending",
				UpdatedAt:        t.UpdatedAt,
			})
		}
	}

	// 4. Активные треды task_messages: ACL и поиск q выполняются на уровне SQL/store ДО LIMIT.
	// Вкладка waiting с gate=L0 всегда пуста: L0-заметки не требуют ответа.
	if !(scope == "waiting" && gateFilter == store.GateLevelL0) {
		var msgs []store.TaskMessage
		if gateFilter == store.GateLevelL0 {
			// При gate=L0 запрашиваем status_note и decision_note на уровне store ДО LIMIT 500,
			// чтобы >500 более свежих L1-реплик не вытесняли L0-заметки из выборки.
			statusMsgs, sErr := repo.ListTaskMessages(ctx, store.TaskMessageFilter{
				TaskID:        filterTaskID,
				Kind:          store.TaskMessageKindStatusNote,
				Query:         query,
				ViewerActorID: actor.ID,
				ViewerIsAdmin: isAdmin,
				EnforceACL:    true,
				Limit:         500,
			})
			if sErr != nil {
				return nil, sErr
			}
			decisionMsgs, dErr := repo.ListTaskMessages(ctx, store.TaskMessageFilter{
				TaskID:        filterTaskID,
				Kind:          store.TaskMessageKindDecisionNote,
				Query:         query,
				ViewerActorID: actor.ID,
				ViewerIsAdmin: isAdmin,
				EnforceACL:    true,
				Limit:         500,
			})
			if dErr != nil {
				return nil, dErr
			}
			msgs = make([]store.TaskMessage, 0, len(statusMsgs)+len(decisionMsgs))
			seenL0 := make(map[string]struct{}, len(statusMsgs)+len(decisionMsgs))
			for _, m := range statusMsgs {
				if _, dup := seenL0[m.ID]; !dup {
					seenL0[m.ID] = struct{}{}
					msgs = append(msgs, m)
				}
			}
			for _, m := range decisionMsgs {
				if _, dup := seenL0[m.ID]; !dup {
					seenL0[m.ID] = struct{}{}
					msgs = append(msgs, m)
				}
			}
		} else {
			msgs, err = repo.ListTaskMessages(ctx, store.TaskMessageFilter{
				TaskID:        filterTaskID,
				Query:         query,
				ViewerActorID: actor.ID,
				ViewerIsAdmin: isAdmin,
				EnforceACL:    true,
				Limit:         500,
			})
			if err != nil {
				return nil, err
			}
		}
		type threadAgg struct {
			taskID string
			count  int
			latest store.TaskMessage
			msgs   []store.TaskMessage
		}
		threads := make(map[string]*threadAgg)
		for _, m := range msgs {
			agg, ok := threads[m.TaskID]
			if !ok {
				agg = &threadAgg{taskID: m.TaskID, latest: m}
				threads[m.TaskID] = agg
			}
			agg.count++
			agg.msgs = append(agg.msgs, m)
			if m.CreatedAt.After(agg.latest.CreatedAt) || (m.CreatedAt.Equal(agg.latest.CreatedAt) && m.ID > agg.latest.ID) {
				agg.latest = m
			}
		}
		selectNewest := func(candidates []store.TaskMessage) (store.TaskMessage, bool) {
			if len(candidates) == 0 {
				return store.TaskMessage{}, false
			}
			best := candidates[0]
			for _, c := range candidates[1:] {
				if c.CreatedAt.After(best.CreatedAt) || (c.CreatedAt.Equal(best.CreatedAt) && c.ID > best.ID) {
					best = c
				}
			}
			return best, true
		}
		for _, agg := range threads {
			scopeMsgs := agg.msgs
			// Если активен поиск q, подгружаем полный видимый тред и объединяем с найденными сообщениями,
			// чтобы старые совпадения за пределами 500 последних реплик не терялись, а сортировка и счетчик были точными.
			if qLower != "" {
				if fullThread, fErr := repo.ListTaskMessages(ctx, store.TaskMessageFilter{
					TaskID:        agg.taskID,
					ViewerActorID: actor.ID,
					ViewerIsAdmin: isAdmin,
					EnforceACL:    true,
					Limit:         500,
				}); fErr == nil && len(fullThread) > 0 {
					merged := make([]store.TaskMessage, 0, len(fullThread)+len(agg.msgs))
					seenMsg := make(map[string]struct{}, len(fullThread))
					for _, fm := range fullThread {
						seenMsg[fm.ID] = struct{}{}
						merged = append(merged, fm)
					}
					for _, am := range agg.msgs {
						if _, dup := seenMsg[am.ID]; !dup {
							seenMsg[am.ID] = struct{}{}
							merged = append(merged, am)
						}
					}
					scopeMsgs = merged
				}
			}
			fullLatest, _ := selectNewest(scopeMsgs)
			repliedParents := make(map[string]bool, len(scopeMsgs))
			var nonStatusMsgs []store.TaskMessage
			for _, m := range scopeMsgs {
				if m.Kind != store.TaskMessageKindStatusNote && m.Kind != store.TaskMessageKindDecisionNote {
					nonStatusMsgs = append(nonStatusMsgs, m)
					if m.ParentID != "" {
						repliedParents[m.ParentID] = true
					}
				}
			}
			nonStatusLatest, hasNonStatus := selectNewest(nonStatusMsgs)

			// Выбираем самую свежую реплику, непосредственно совпавшую с q в тексте/метаданных сообщения.
			var textMatchedMsgs []store.TaskMessage
			if qLower != "" {
				for _, m := range agg.msgs {
					isL0 := m.Kind == store.TaskMessageKindStatusNote || m.Kind == store.TaskMessageKindDecisionNote
					if gateFilter == store.GateLevelL0 {
						if !isL0 {
							continue
						}
					} else if (scope == "mine" || scope == "waiting") && isL0 {
						continue
					}
					if taskMessageMatchesText(m, qLower) {
						textMatchedMsgs = append(textMatchedMsgs, m)
					}
				}
			}
			newestTextMatch, hasTextMatch := selectNewest(textMatchedMsgs)

			anchor := fullLatest
			if hasNonStatus && gateFilter != store.GateLevelL0 &&
				(fullLatest.Kind == store.TaskMessageKindStatusNote || fullLatest.Kind == store.TaskMessageKindDecisionNote) {
				anchor = nonStatusLatest
			}
			if hasTextMatch {
				anchor = newestTextMatch
			}
			// Собираем ID сообщений, привязанных к формальным task_handoffs, чтобы не дублировать их в треде/inbox.
			handoffMsgIDs := make(map[string]struct{})
			if taskHandoffs, hErr := repo.ListTaskHandoffs(ctx, store.TaskHandoffFilter{TaskID: agg.taskID, Limit: 200}); hErr == nil {
				for _, h := range taskHandoffs {
					if h.MessageID != "" {
						handoffMsgIDs[h.MessageID] = struct{}{}
					}
				}
			}

			task := getTask(agg.taskID)
			if gateFilter == store.GateLevelL0 && (scope == "mine" || scope == "all") {
				taskMatchesQuery := qLower != "" && task != nil &&
					(strings.Contains(strings.ToLower(task.Title), qLower) || strings.Contains(strings.ToLower(task.TicketKey), qLower))
				l0Source := scopeMsgs
				if qLower != "" && !taskMatchesQuery {
					l0Source = textMatchedMsgs
				}
				var l0Candidates []store.TaskMessage
				for _, m := range l0Source {
					if m.Kind == store.TaskMessageKindStatusNote || m.Kind == store.TaskMessageKindDecisionNote {
						l0Candidates = append(l0Candidates, m)
					}
				}
				if len(l0Candidates) == 0 {
					continue
				}
				if !hasTextMatch {
					anchor, _ = selectNewest(l0Candidates)
				}
			} else {
				switch scope {
				case "mine":
					var mineCandidates []store.TaskMessage
					for _, m := range scopeMsgs {
						if m.Kind == store.TaskMessageKindDecisionNote || m.Kind == store.TaskMessageKindStatusNote {
							continue
						}
						if _, isHandoffBacker := handoffMsgIDs[m.ID]; isHandoffBacker {
							continue
						}
						if m.Kind == store.TaskMessageKindDraftAnswer && m.ActionPageID != "" {
							continue
						}
						isActionableKind := m.Kind == store.TaskMessageKindQuestion || m.Kind == store.TaskMessageKindHandoff || m.Kind == store.TaskMessageKindConsult
						isLatestOrUnreplied := (hasNonStatus && m.ID == nonStatusLatest.ID) || (isActionableKind && !repliedParents[m.ID])
						isBroadcast := m.ToAddress == contracts.MailAddressTeamAll || (m.ToAddress == "" && m.RecipientActorID == "")
						isFromSelf := contracts.EqualMailAddress(m.FromAddress, viewer.Address) ||
							(viewer.Kind == contracts.MailRecipientAgent && viewer.SessionID != "" && m.AuthorSession == viewer.SessionID)

						if viewer.Kind == contracts.MailRecipientAgent {
							addressedToAgent := (viewer.SessionID != "" && m.RecipientSessionID == viewer.SessionID) ||
								(viewer.WorktreeKey != "" && m.RecipientWorktreeKey == viewer.WorktreeKey) ||
								(viewer.Address != "" && contracts.EqualMailAddress(m.ToAddress, viewer.Address))
							if addressedToAgent && !isFromSelf {
								if isLatestOrUnreplied {
									mineCandidates = append(mineCandidates, m)
								}
							} else if m.AuthorKind == store.TaskMessageAuthorHuman && m.Kind != store.TaskMessageKindStatusNote && agentContextTaskIDs[m.TaskID] && !isFromSelf {
								if isLatestOrUnreplied {
									mineCandidates = append(mineCandidates, m)
								}
							} else if isBroadcast && !isFromSelf && isActionableKind && !repliedParents[m.ID] &&
								(m.AuthorKind == store.TaskMessageAuthorHuman || m.AuthorActorID != actor.ID) {
								mineCandidates = append(mineCandidates, m)
							} else if m.RecipientActorID == actor.ID && !isFromSelf && (m.AuthorActorID != actor.ID || m.RecipientKind != contracts.MailRecipientHuman) {
								if isLatestOrUnreplied {
									mineCandidates = append(mineCandidates, m)
								}
							}
						} else {
							addressedToHuman := contracts.EqualMailAddress(m.ToAddress, viewer.Address) ||
								(m.RecipientActorID == actor.ID && m.RecipientKind != contracts.MailRecipientAgent)
							if addressedToHuman && !isFromSelf {
								if isLatestOrUnreplied {
									mineCandidates = append(mineCandidates, m)
								}
							} else if isBroadcast && !isFromSelf && m.AuthorActorID != actor.ID && isActionableKind && !repliedParents[m.ID] {
								mineCandidates = append(mineCandidates, m)
							}
						}
					}
					if len(mineCandidates) == 0 {
						continue
					}
					if !hasTextMatch {
						anchor, _ = selectNewest(mineCandidates)
					}
				case "waiting":
					var waitCandidates []store.TaskMessage
					for _, m := range scopeMsgs {
						if _, isHandoffBacker := handoffMsgIDs[m.ID]; isHandoffBacker {
							continue
						}
						if m.Kind == store.TaskMessageKindDraftAnswer && m.ActionPageID != "" {
							continue
						}
						isFromViewer := contracts.EqualMailAddress(m.FromAddress, viewer.Address) ||
							(viewer.SessionID == "" && m.AuthorActorID == actor.ID)
						isToSelf := contracts.EqualMailAddress(m.ToAddress, viewer.Address)
						if (m.Kind == store.TaskMessageKindQuestion || m.Kind == store.TaskMessageKindHandoff || m.Kind == store.TaskMessageKindConsult) &&
							isFromViewer &&
							!isToSelf &&
							!repliedParents[m.ID] {
							waitCandidates = append(waitCandidates, m)
						}
					}
					if len(waitCandidates) == 0 {
						continue
					}
					if !hasTextMatch {
						anchor, _ = selectNewest(waitCandidates)
					}
				}
			}
			latestVer := latestWorkflowVersion(getWorkflow(agg.taskID))
			title := taskDisplayLabel(task)
			if task != nil && task.Title != "" && task.Title != title {
				title = title + ": " + task.Title
			}
			if title == "" {
				title = "Тред " + shortSHA(agg.taskID)
			}
			updatedAt := anchor.CreatedAt
			if updatedAt.IsZero() {
				updatedAt = fullLatest.CreatedAt
			}
			threadGate := store.GateLevelL1
			if anchor.Kind == store.TaskMessageKindStatusNote || anchor.Kind == store.TaskMessageKindDecisionNote {
				threadGate = store.GateLevelL0
			}
			if !matchesGateFilter(threadGate, gateFilter) {
				continue
			}
			items = append(items, InboxItem{
				ItemType:         "thread",
				ID:               anchor.ID,
				TaskID:           agg.taskID,
				TaskLabel:        taskDisplayLabel(task),
				Title:            title,
				Subtitle:         truncateSnippet(anchor.BodyMarkdown, 140),
				URLPath:          fmt.Sprintf("/tasks/%s#msg-%s", agg.taskID, anchor.ID),
				AuthorActorID:    anchor.AuthorActorID,
				AuthorKind:       anchor.AuthorKind,
				AuthorAgent:      anchor.AuthorAgent,
				FromAddress:      anchor.FromAddress,
				ToAddress:        anchor.ToAddress,
				RecipientKind:    anchor.RecipientKind,
				RecipientActorID: anchor.RecipientActorID,
				Audience:         anchor.Audience,
				Kind:             anchor.Kind,
				GateLevel:        threadGate,
				RequirementRef:   anchor.RequirementRef,
				VersionRef:       anchor.VersionRef,
				LatestVersion:    latestVer,
				StaleVersion:     isStaleVersionRef(anchor.VersionRef, latestVer),
				MessageCount:     len(scopeMsgs),
				Status:           "active",
				UpdatedAt:        updatedAt,
			})
		}
	}

	// 5. Открытые формальные передачи задач (task_handoffs) как L2-элементы в /inbox.
	if matchesGateFilter(store.GateLevelL2, gateFilter) {
		hFilter := store.TaskHandoffFilter{
			TaskID: filterTaskID,
			Limit:  100,
		}
		if scope == "mine" {
			hFilter.ToActorID = actor.ID
			hFilter.Status = store.TaskHandoffStatusOpen
		} else if scope == "waiting" {
			hFilter.FromActorID = actor.ID
			hFilter.Status = store.TaskHandoffStatusOpen
		}
		if handoffs, hErr := repo.ListTaskHandoffs(ctx, hFilter); hErr == nil {
			for _, h := range handoffs {
				task := getTask(h.TaskID)
				if qLower != "" {
					hay := strings.ToLower(h.Summary + " " + h.Capability + " " + h.WorktreeKey + " " + h.FromActorID + " " + h.ToActorID)
					if task != nil {
						hay += " " + strings.ToLower(task.TicketKey+" "+task.Title)
					}
					if !strings.Contains(hay, qLower) {
						continue
					}
				}
				title := "Передача задачи"
				if lbl := taskDisplayLabel(task); lbl != "" {
					title += " · " + lbl
				}
				items = append(items, InboxItem{
					ItemType:         "handoff",
					ID:               h.ID,
					TaskID:           h.TaskID,
					TaskLabel:        taskDisplayLabel(task),
					Title:            title,
					Subtitle:         truncateSnippet(h.Summary, 140),
					URLPath:          fmt.Sprintf("/tasks/%s#handoff-%s", h.TaskID, h.ID),
					AuthorActorID:    h.FromActorID,
					AuthorKind:       h.FromExecutorKind,
					AuthorAgent:      h.FromAgentKind,
					RecipientActorID: h.ToActorID,
					Audience:         store.AudienceTeam,
					Kind:             "handoff",
					GateLevel:        store.GateLevelL2,
					Status:           h.Status,
					UpdatedAt:        h.UpdatedAt,
				})
			}
		}
	}

	sort.Slice(items, func(i, j int) bool {
		openI := isInboxStatusOpen(items[i].Status)
		openJ := isInboxStatusOpen(items[j].Status)
		if openI != openJ {
			return openI
		}
		if openI {
			rankI := gatePriorityRank(items[i].GateLevel)
			rankJ := gatePriorityRank(items[j].GateLevel)
			if rankI != rankJ {
				return rankI > rankJ
			}
		}
		if !items[i].UpdatedAt.Equal(items[j].UpdatedAt) {
			return items[i].UpdatedAt.After(items[j].UpdatedAt)
		}
		return items[i].ID > items[j].ID
	})
	if len(items) > limit {
		items = items[:limit]
	}
	if items == nil {
		items = []InboxItem{}
	}
	return items, nil
}
