package api

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/service"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type threadExtrasKey struct {
	taskID    string
	actorID   string
	csrfToken string
	status    string
}

type threadExtrasValue struct {
	continuity   *views.ThreadContinuityView
	relevantADRs []views.RelatedADRItem
}

var (
	threadExtrasMu    sync.RWMutex
	threadExtrasCache = make(map[threadExtrasKey]threadExtrasValue)
)

func putThreadExtras(key threadExtrasKey, val threadExtrasValue) {
	threadExtrasMu.Lock()
	defer threadExtrasMu.Unlock()
	if len(threadExtrasCache) >= 512 {
		clear(threadExtrasCache)
	}
	threadExtrasCache[key] = val
}

func getThreadExtras(key threadExtrasKey) (threadExtrasValue, bool) {
	threadExtrasMu.RLock()
	defer threadExtrasMu.RUnlock()
	v, ok := threadExtrasCache[key]
	return v, ok
}

func buildThreadPipelineSteps(status contracts.TaskStatus, hasPendingReview bool, activeAgents []activeAgentLeaseView) []threadPipelineStepView {
	steps := []threadPipelineStepView{
		{Key: "spec", Label: "Спецификация", State: "upcoming"},
		{Key: "implement", Label: "Реализация", State: "upcoming"},
		{Key: "review", Label: "Ревью", State: "upcoming"},
		{Key: "done", Label: "Завершена", State: "upcoming"},
	}
	if status == contracts.TaskStatusDone || status == contracts.TaskStatusArchived {
		for i := range steps {
			steps[i].State = "done"
			steps[i].IsDone = true
		}
		return steps
	}

	curIdx := 0
	if status == contracts.TaskStatusInReview || hasPendingReview {
		curIdx = 2
	} else if len(activeAgents) > 0 {
		switch contracts.SDDPhase(strings.ToLower(strings.TrimSpace(activeAgents[0].Phase))) {
		case contracts.PhaseReview:
			curIdx = 2
		case contracts.PhaseImplement:
			curIdx = 1
		case contracts.PhaseSpec:
			curIdx = 0
		default:
			if status == contracts.TaskStatusInProgress {
				curIdx = 1
			}
		}
	} else if status == contracts.TaskStatusInProgress {
		curIdx = 1
	}

	for i := range steps {
		switch {
		case i < curIdx:
			steps[i].State = "done"
			steps[i].IsDone = true
		case i == curIdx:
			steps[i].State = "current"
			steps[i].IsCurrent = true
		default:
			steps[i].State = "upcoming"
		}
	}
	return steps
}

func buildTaskThreadView(ctx context.Context, deps Dependencies, taskID string, res *authResult, viewFilter, errMsg string) (threadPageView, int, error) {
	viewFilter = normalizeThreadViewFilter(viewFilter)
	viewerID := ""
	viewerAdmin := false
	if res != nil && res.Actor != nil {
		viewerID = res.Actor.ID
		viewerAdmin = res.Actor.Role == contracts.RoleAdmin
	}
	bundle, err := service.NewThreadService(deps.Repo).LoadThreadBundle(ctx, taskID, viewerID, viewerAdmin)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return threadPageView{}, http.StatusNotFound, err
		}
		return threadPageView{}, http.StatusInternalServerError, err
	}
	task := bundle.Task
	msgs := bundle.Messages
	allPages := bundle.ActionPages

	actorNames := make(map[string]string)
	var humanRecipientOptions []threadRecipientOptionView
	for _, a := range bundle.Actors {
		if strings.TrimSpace(a.Name) != "" {
			actorNames[a.ID] = strings.TrimSpace(a.Name)
		}
		if a.Active && a.Role != contracts.RoleViewer && (res == nil || res.Actor == nil || a.ID != res.Actor.ID) {
			addr := contracts.FormatHumanMailAddress(a.ID)
			if addr == "" {
				continue
			}
			label := addr
			if strings.TrimSpace(a.Name) != "" && strings.TrimSpace(a.Name) != a.ID {
				label = strings.TrimSpace(a.Name) + " (" + addr + ")"
			}
			humanRecipientOptions = append(humanRecipientOptions, threadRecipientOptionView{
				ID:    addr,
				Label: label,
			})
		}
	}
	sort.Slice(humanRecipientOptions, func(i, j int) bool {
		return humanRecipientOptions[i].Label < humanRecipientOptions[j].Label
	})

	wf := bundle.Workflow
	latestVer := latestWorkflowVersion(wf)
	taskCanonicalPath := resolveTaskCanonicalURLWithFallback(ctx, deps.Repo, task)
	reviewBasePath := resolveReviewCanonicalURLWithFallback(ctx, deps.Repo, task, task.ID)
	reviewPath := ""
	if wf.Pending != nil {
		if preview, pErr := decisionBody(task.ID, wf); pErr == nil {
			reviewPath = reviewBasePath + "?snapshot=" + store.HashBytes([]byte(preview))
		} else {
			reviewPath = reviewBasePath
		}
	}

	seenTOC := make(map[string]bool)
	var threadTOC []tocHeadingView
	var descHTML template.HTML
	if strings.TrimSpace(task.Description) != "" {
		renderedDesc, descTOC, dErr := renderEditorialMarkdownWithSeen(task.Description, seenTOC)
		if dErr != nil {
			return threadPageView{}, http.StatusInternalServerError, dErr
		}
		descHTML = renderedDesc
		threadTOC = append(threadTOC, descTOC...)
	}

	// Все видимые по SQL ACL страницы действий по задаче (и открытые, и отвеченные) -- полноценные карточки документов.
	visiblePages := make([]store.ActionPage, 0, len(allPages))
	visiblePageIDs := make(map[string]bool, len(allPages))
	var hasRestricted bool
	for _, p := range allPages {
		if p.Audience == store.AudienceRestricted {
			hasRestricted = true
		}
		visiblePages = append(visiblePages, p)
		visiblePageIDs[p.ID] = true
	}
	sort.Slice(visiblePages, func(i, j int) bool {
		if !visiblePages[i].CreatedAt.Equal(visiblePages[j].CreatedAt) {
			return visiblePages[i].CreatedAt.Before(visiblePages[j].CreatedAt)
		}
		return visiblePages[i].ID < visiblePages[j].ID
	})

	taskPages := make([]threadTaskPageView, 0, len(visiblePages))
	pageTimes := make([]time.Time, 0, len(visiblePages))
	for _, p := range visiblePages {
		isAnswered := p.Status == store.ActionPageStatusAnswered && p.Response != nil
		isClosed := p.Status == store.ActionPageStatusClosed
		statusLabel := "Ожидает ответа"
		respSummary := ""
		respComment := ""
		respTime := ""
		var respAnns []reviewAnnotationView
		if isAnswered {
			statusLabel = "Ответ записан"
			respSummary = formatActionPageResponseSummary(p)
			respComment = strings.TrimSpace(p.Response.Comment)
			for _, a := range p.Response.Annotations {
				respAnns = append(respAnns, reviewAnnotationView{
					FilePath:       a.FilePath,
					LineRange:      a.LineRange,
					RequirementRef: a.RequirementRef,
					Comment:        a.Comment,
				})
			}
			if !p.Response.RespondedAt.IsZero() {
				respTime = p.Response.RespondedAt.UTC().Format("2006-01-02 15:04 UTC")
			}
		} else if isClosed {
			statusLabel = "Закрыт"
			respSummary = formatActionPageClosedSummary(p)
			if p.ClosedAt != nil && !p.ClosedAt.IsZero() {
				respTime = p.ClosedAt.UTC().Format("2006-01-02 15:04 UTC")
			}
		}
		pGate := p.GateLevel
		if pGate == "" {
			pGate = store.GateLevelL2
		}
		taskPages = append(taskPages, threadTaskPageView{
			ID:                  p.ID,
			Title:               p.Title,
			Subtitle:            p.Subtitle,
			GateLevel:           pGate,
			GateLabel:           gateLevelLabel(pGate),
			IsL3:                pGate == store.GateLevelL3,
			Path:                resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, p),
			CreatedByName:       displayActorName(actorNames, p.CreatedBy),
			CreatedByBadge:      formatExecutorBadge(p.CreatedByKind, p.CreatedByAgent),
			RecipientName:       displayActorName(actorNames, p.RecipientActorID),
			AudienceLabel:       audienceLabel(p.Audience),
			IsRestricted:        p.Audience == store.AudienceRestricted,
			RefLabel:            formatRefVersionLabel(p.RequirementRef, p.VersionRef),
			VersionRef:          p.VersionRef,
			LatestVersion:       latestVer,
			StaleVersion:        isStaleVersionRef(p.VersionRef, latestVer),
			StatusLabel:         statusLabel,
			IsAnswered:          isAnswered,
			IsClosed:            isClosed,
			OpenByDefault:       !isClosed && (!isAnswered || len(visiblePages) == 1),
			ResponseSummary:     respSummary,
			ResponseComment:     respComment,
			ResponseAnnotations: respAnns,
			ResponseTime:        respTime,
			CreatedAt:           p.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
		pageTimes = append(pageTimes, p.CreatedAt)
	}

	// Сообщения уже отфильтрованы по SQL/store ACL; новые ответы ActionPage не дублируются в task_messages.
	// Для обратной совместимости мягко скрываем только исторические авто-реплики ActionPage без дочерних ответов.
	parentSet := make(map[string]bool, len(msgs))
	for _, m := range msgs {
		if m.Audience == store.AudienceRestricted {
			hasRestricted = true
		}
		if m.ParentID != "" {
			parentSet[m.ParentID] = true
		}
	}
	cleanMsgs := make([]store.TaskMessage, 0, len(msgs))
	for _, m := range msgs {
		if m.ActionPageID != "" && visiblePageIDs[m.ActionPageID] && !parentSet[m.ID] {
			continue
		}
		cleanMsgs = append(cleanMsgs, m)
	}

	ordered := orderThreadMessagesTree(cleanMsgs)
	hasChild := make(map[string]bool, len(ordered))
	for _, item := range ordered {
		if item.msg.ParentID != "" {
			hasChild[item.msg.ParentID] = true
		}
	}
	msgViews := make([]threadMessageView, 0, len(ordered))
	msgTimes := make([]time.Time, 0, len(ordered))
	lastCompactKey := ""
	for _, item := range ordered {
		m := item.msg
		isCompactL0 := m.Kind == "status_note" && item.depth == 0 && !hasChild[m.ID] && m.ActionPageID == ""
		compactKey := ""
		if isCompactL0 {
			compactKey = m.AuthorActorID + "\x00" + strings.TrimSpace(m.BodyMarkdown)
			if len(msgViews) > 0 && msgViews[len(msgViews)-1].IsCompactL0 && lastCompactKey == compactKey {
				msgViews[len(msgViews)-1].RepeatCount++
				msgViews[len(msgViews)-1].CreatedAt = m.CreatedAt.UTC().Format("2006-01-02 15:04 UTC")
				msgTimes[len(msgTimes)-1] = m.CreatedAt
				continue
			}
		}
		lastCompactKey = compactKey
		bodyHTML, rErr := renderSafeMarkdown(m.BodyMarkdown)
		if rErr != nil {
			return threadPageView{}, http.StatusInternalServerError, rErr
		}
		quote := buildQuoteSnippet(m.BodyMarkdown)
		excerpt := truncateSnippet(stripMarkdownSnippetNoise(m.BodyMarkdown), 120)
		msgViews = append(msgViews, threadMessageView{
			ID:               m.ID,
			ShortID:          shortSHA(m.ID),
			ParentID:         m.ParentID,
			Depth:            item.depth,
			AuthorActorID:    m.AuthorActorID,
			AuthorName:       displayActorName(actorNames, m.AuthorActorID),
			AuthorKind:       m.AuthorKind,
			AuthorKindLabel:  formatExecutorBadge(m.AuthorKind, m.AuthorAgent),
			FromAddress:      m.FromAddress,
			ToAddress:        m.ToAddress,
			RecipientKind:    m.RecipientKind,
			RecipientActorID: m.RecipientActorID,
			RecipientName:    displayActorName(actorNames, m.RecipientActorID),
			AudienceLabel:    audienceLabel(m.Audience),
			IsRestricted:     m.Audience == store.AudienceRestricted,
			Kind:             m.Kind,
			KindLabel:        messageKindLabel(m.Kind),
			RefLabel:         formatRefVersionLabel(m.RequirementRef, m.VersionRef),
			VersionRef:       m.VersionRef,
			LatestVersion:    latestVer,
			StaleVersion:     isStaleVersionRef(m.VersionRef, latestVer),
			ActionPagePath:   resolveActionPageIDCanonicalURLIfNonEmpty(ctx, deps.Repo, m.ActionPageID),
			DecisionID:       m.DecisionID,
			BodyHTML:         bodyHTML,
			QuoteText:        quote,
			ReplyExcerpt:     excerpt,
			CreatedAt:        m.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
			IsCompactL0:      isCompactL0,
			RepeatCount:      1,
		})
		msgTimes = append(msgTimes, m.CreatedAt)
	}

	canReply := res != nil && res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer
	csrfToken := ""
	currentActorID := ""
	if res != nil && res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}
	if res != nil && res.Actor != nil {
		currentActorID = res.Actor.ID
	}

	var handoffViews []threadHandoffView
	if handoffs, hErr := deps.Repo.ListTaskHandoffs(ctx, store.TaskHandoffFilter{TaskID: task.ID, Limit: 50}); hErr == nil {
		for _, h := range handoffs {
			stLabel := h.Status
			switch h.Status {
			case store.TaskHandoffStatusOpen:
				stLabel = "Ожидает принятия"
			case store.TaskHandoffStatusAccepted:
				stLabel = "Принята"
			case store.TaskHandoffStatusCompleted:
				stLabel = "Завершена"
			case store.TaskHandoffStatusDeclined:
				stLabel = "Отклонена"
			}
			canAccept := canReply && h.Status == store.TaskHandoffStatusOpen && (viewerAdmin || currentActorID == h.ToActorID)
			canComplete := canReply && h.Status == store.TaskHandoffStatusAccepted && (viewerAdmin || currentActorID == h.ToActorID || currentActorID == h.AcceptedBy || currentActorID == h.FromActorID)
			canDecline := canReply && h.Status == store.TaskHandoffStatusOpen && (viewerAdmin || currentActorID == h.ToActorID || currentActorID == h.FromActorID)
			handoffViews = append(handoffViews, threadHandoffView{
				ID:             h.ID,
				Status:         h.Status,
				StatusLabel:    stLabel,
				FromActorID:    h.FromActorID,
				FromName:       displayActorName(actorNames, h.FromActorID),
				FromBadge:      formatExecutorBadge(h.FromExecutorKind, h.FromAgentKind),
				ToActorID:      h.ToActorID,
				ToName:         displayActorName(actorNames, h.ToActorID),
				Capability:     h.Capability,
				WorktreeKey:    h.WorktreeKey,
				TransferLease:  h.TransferLease,
				Summary:        h.Summary,
				ContextRefs:    h.ContextRefs,
				ResolutionNote: h.ResolutionNote,
				AcceptedByName: displayActorName(actorNames, h.AcceptedBy),
				ResolvedByName: displayActorName(actorNames, h.ResolvedBy),
				CanAccept:      canAccept,
				CanComplete:    canComplete,
				CanDecline:     canDecline,
				CreatedAt:      h.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
			})
		}
	}

	visLabel := "Видно команде"
	if hasRestricted {
		visLabel = "Есть приватные записи"
	}
	var taskContextItems []taskContextItemView
	if task.SpecSlug != "" {
		if sp, sErr := deps.Repo.GetSpecBySlug(ctx, task.SpecSlug); sErr == nil && sp != nil {
			l0 := strings.TrimSpace(sp.AbstractL0)
			if l0 == "" {
				l0, _ = store.ExtractDeterministicTiers(sp.Title, sp.BodyText, nil)
			}
			taskContextItems = append(taskContextItems, taskContextItemView{
				Title:      firstNonEmpty(sp.Title, sp.Slug),
				VikingURI:  "viking://resources/specs/" + sp.Slug + "/spec.md",
				ShortSHA:   shortSHA(sp.CurrentSHA256),
				FullSHA:    sp.CurrentSHA256,
				AbstractL0: l0,
				URLPath:    resolveSpecCanonicalURLWithFallback(ctx, deps.Repo, sp),
			})
		}
	}
	if pins, pErr := deps.Repo.TaskPins(ctx, task.ID); pErr == nil {
		for _, pin := range pins {
			l0, _ := store.ExtractDeterministicTiers(pin.Title, pin.Body, nil)
			taskContextItems = append(taskContextItems, taskContextItemView{
				Title:      firstNonEmpty(pin.Title, pin.ID),
				VikingURI:  pin.ID,
				ShortSHA:   shortSHA(pin.SHA),
				FullSHA:    pin.SHA,
				AbstractL0: l0,
			})
		}
	}
	if len(task.PinnedURIs) > 0 {
		if activeMats, mErr := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam}); mErr == nil {
			byURI := make(map[string]store.MaterialRecord, len(activeMats))
			for _, am := range activeMats {
				byURI[am.VikingURI] = am
			}
			seenURI := make(map[string]bool, len(taskContextItems))
			for _, it := range taskContextItems {
				seenURI[it.VikingURI] = true
			}
			for _, pu := range task.PinnedURIs {
				if seenURI[pu] {
					continue
				}
				if m, ok := byURI[pu]; ok {
					seenURI[pu] = true
					l0 := strings.TrimSpace(m.AbstractL0)
					if l0 == "" {
						l0, _ = store.ExtractDeterministicTiers(m.Title, m.BodyText, m.TOC)
					}
					taskContextItems = append(taskContextItems, taskContextItemView{
						Title:      firstNonEmpty(m.Title, m.VikingURI),
						VikingURI:  m.VikingURI,
						ShortSHA:   shortSHA(m.BlobSHA256),
						FullSHA:    m.BlobSHA256,
						AbstractL0: l0,
					})
				}
			}
		}
	}
	var activeAgents []activeAgentLeaseView
	var recipientOptions []threadRecipientOptionView
	if leases, lErr := deps.Repo.ListAgentLeases(ctx, store.AgentLeaseFilter{
		TaskID:     task.ID,
		ActiveOnly: true,
		Limit:      10,
	}); lErr == nil && len(leases) > 0 {
		activeAgents, _ = buildActiveAgentLeaseViewsFromLeases(ctx, deps.Repo, res, actorNames, allPages, leases, false)
		seenAgentAddr := make(map[string]bool, len(leases))
		for _, l := range leases {
			addr := contracts.FormatAgentMailAddress(l.AgentKind, l.WorktreeKey, l.ActorID)
			if addr == "" || seenAgentAddr[addr] {
				continue
			}
			seenAgentAddr[addr] = true
			recipientOptions = append(recipientOptions, threadRecipientOptionView{
				ID:    addr,
				Label: "Агент: " + addr,
			})
		}
	}
	recipientOptions = append(recipientOptions, humanRecipientOptions...)
	pipelineSteps := buildThreadPipelineSteps(task.Status, wf.Pending != nil, activeAgents)

	var decisionNotes []threadMessageView
	for _, m := range msgViews {
		if m.Kind == store.TaskMessageKindDecisionNote {
			decisionNotes = append(decisionNotes, m)
		}
	}
	docsCount := len(taskPages) + len(handoffViews) + len(decisionNotes)
	messagesCount := len(msgViews)
	timeline := buildThreadTimeline(viewFilter, taskPages, pageTimes, msgViews, msgTimes)

	shell := buildNavShellForAuth(ctx, deps.Repo, res)
	shell.BreadcrumbTitle = taskDisplayLabel(task)
	shell.BreadcrumbSubtitle = task.Title
	shell.BreadcrumbStatus = taskStatusLabel(task.Status)
	switch strings.ToLower(string(task.Status)) {
	case "done":
		shell.BreadcrumbTone = "ok"
	case "in_review":
		shell.BreadcrumbTone = "accent"
	default:
		shell.BreadcrumbTone = "warn"
	}

	subs, _ := deps.Repo.ListTaskSubscriptions(ctx, task.ID)
	currentHumanAddr := contracts.FormatHumanMailAddress(currentActorID)
	isSubscribed := false
	for _, s := range subs {
		if contracts.EqualMailAddress(s.SubscriberAddress, currentHumanAddr) {
			isSubscribed = true
			break
		}
	}
	canToggleSub := res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil

	var continuityView *views.ThreadContinuityView
	if contSum, cErr := service.NewTaskContinuityService(deps.Repo).BuildSummary(ctx, task.ID, viewerID, viewerAdmin); cErr == nil && contSum != nil {
		continuityView = toThreadContinuityView(contSum, canReply)
	}
	relevantADRs := loadTaskRelevantADRs(ctx, deps.Repo, task)
	statusLbl := taskStatusLabel(task.Status)
	putThreadExtras(threadExtrasKey{
		taskID:    task.ID,
		actorID:   currentActorID,
		csrfToken: csrfToken,
		status:    statusLbl,
	}, threadExtrasValue{
		continuity:   continuityView,
		relevantADRs: relevantADRs,
	})

	sourceProposalPath := ""
	if strings.TrimSpace(task.SourceProposalID) != "" {
		if pr, pErr := deps.Repo.GetProposal(ctx, strings.TrimSpace(task.SourceProposalID)); pErr == nil && pr != nil {
			sourceProposalPath = resolveProposalCanonicalURLWithFallback(ctx, deps.Repo, pr)
		} else {
			sourceProposalPath = safeFlatEntityPath("/proposals/", task.SourceProposalID, "/proposals")
		}
	}

	return threadPageView{
		Shell:                 shell,
		TOC:                   threadTOC,
		TaskID:                task.ID,
		TaskLabel:             taskDisplayLabel(task),
		TaskTitle:             task.Title,
		TaskDescriptionHTML:   descHTML,
		TaskStatusLabel:       statusLbl,
		TaskCreatedByName:     displayActorName(actorNames, task.CreatedBy),
		TaskAssigneeName:      displayActorName(actorNames, task.AssigneeActorID),
		LatestVersion:         latestVer,
		ReviewPath:            reviewPath,
		AudienceLabel:         visLabel,
		PipelineSteps:         pipelineSteps,
		ActiveAgents:          activeAgents,
		View:                  viewFilter,
		ViewAllURL:            taskCanonicalPath,
		ViewDocsURL:           taskCanonicalPath + "?view=docs",
		ViewMessagesURL:       taskCanonicalPath + "?view=messages",
		DocsCount:             docsCount,
		MessagesCount:         messagesCount,
		DecisionNotes:         decisionNotes,
		TaskPages:             taskPages,
		Handoffs:              handoffViews,
		Messages:              msgViews,
		Timeline:              timeline,
		RecipientOptions:      recipientOptions,
		CurrentActorID:        currentActorID,
		CanReply:              canReply,
		CSRFToken:             csrfToken,
		ErrorMessage:          errMsg,
		TaskContextItems:      taskContextItems,
		SourceProposalID:      task.SourceProposalID,
		SourceProposalPath:    sourceProposalPath,
		CanonicalPath:         taskCanonicalPath,
		Subscriptions:         subs,
		IsSubscribed:          isSubscribed,
		CanToggleSubscription: canToggleSub,
	}, http.StatusOK, nil
}

type threadPageRenderView struct {
	threadPageView
	NextAction *nextActionView
}

func buildTaskThreadRenderView(view threadPageView) threadPageRenderView {
	waitingPagePath := ""
	hasConflict := false
	for _, ag := range view.ActiveAgents {
		if waitingPagePath == "" && strings.TrimSpace(ag.WaitingPagePath) != "" {
			waitingPagePath = strings.TrimSpace(ag.WaitingPagePath)
		}
		if strings.TrimSpace(ag.ConflictSummary) != "" {
			hasConflict = true
		}
	}
	if waitingPagePath == "" {
		for _, p := range slices.Backward(view.TaskPages) {

			if !p.IsAnswered && !p.IsClosed && strings.TrimSpace(p.Path) != "" {
				waitingPagePath = strings.TrimSpace(p.Path)
				break
			}
		}
	}
	hasOpenHandoff := false
	for _, h := range view.Handoffs {
		if h.Status == store.TaskHandoffStatusOpen {
			hasOpenHandoff = true
			break
		}
	}
	handoffPath := "#task-handoffs"
	if view.View == "messages" && strings.TrimSpace(view.ViewDocsURL) != "" {
		handoffPath = view.ViewDocsURL + "#task-handoffs"
	}
	taskPath := strings.TrimSpace(view.CanonicalPath)
	if taskPath == "" && strings.TrimSpace(view.TaskID) != "" {
		taskPath = "/tasks/" + strings.TrimSpace(view.TaskID)
	}
	return threadPageRenderView{
		threadPageView: view,
		NextAction: resolveNextAction(nextActionInput{
			TaskPath:        taskPath,
			WaitingPagePath: waitingPagePath,
			HasOpenHandoff:  hasOpenHandoff,
			HandoffPath:     handoffPath,
			HasConflict:     hasConflict,
		}),
	}
}

func buildTaskThreadTemplData(view threadPageView) views.ThreadPageData {
	rv := buildTaskThreadRenderView(view)

	steps := make([]views.ThreadPipelineStep, 0, len(rv.PipelineSteps))
	for _, s := range rv.PipelineSteps {
		steps = append(steps, views.ThreadPipelineStep{
			Key:       s.Key,
			Label:     s.Label,
			State:     s.State,
			IsDone:    s.IsDone,
			IsCurrent: s.IsCurrent,
		})
	}

	var nextAction *views.ThreadNextAction
	if rv.NextAction != nil {
		nextAction = &views.ThreadNextAction{
			Kind:  rv.NextAction.Kind,
			Label: rv.NextAction.Label,
			Href:  rv.NextAction.Href,
			Tone:  rv.NextAction.Tone,
		}
	}

	activeAgents := make([]views.ThreadActiveAgent, 0, len(rv.ActiveAgents))
	for _, ag := range rv.ActiveAgents {
		activeAgents = append(activeAgents, views.ThreadActiveAgent{
			ActorName:         ag.ActorName,
			StateLabel:        ag.StateLabel,
			IsWaiting:         ag.IsWaiting,
			PhaseLabel:        ag.PhaseLabel,
			TaskProgress:      ag.TaskProgress,
			Branch:            ag.Branch,
			WorktreeKey:       ag.WorktreeKey,
			HeartbeatAt:       ag.HeartbeatAt,
			HeartbeatRelative: ag.HeartbeatRelative,
			ActivitySummary:   ag.ActivitySummary,
			ConflictSummary:   ag.ConflictSummary,
			WaitingPagePath:   ag.WaitingPagePath,
		})
	}

	handoffs := make([]views.ThreadHandoff, 0, len(rv.Handoffs))
	for _, h := range rv.Handoffs {
		handoffs = append(handoffs, views.ThreadHandoff{
			ID:             h.ID,
			Status:         h.Status,
			StatusLabel:    h.StatusLabel,
			FromActorID:    h.FromActorID,
			FromName:       h.FromName,
			FromBadge:      h.FromBadge,
			ToActorID:      h.ToActorID,
			ToName:         h.ToName,
			Capability:     h.Capability,
			WorktreeKey:    h.WorktreeKey,
			TransferLease:  h.TransferLease,
			Summary:        h.Summary,
			ContextRefs:    h.ContextRefs,
			ResolutionNote: h.ResolutionNote,
			AcceptedByName: h.AcceptedByName,
			ResolvedByName: h.ResolvedByName,
			CanAccept:      h.CanAccept,
			CanComplete:    h.CanComplete,
			CanDecline:     h.CanDecline,
			CreatedAt:      h.CreatedAt,
		})
	}

	timeline := make([]views.ThreadTimelineEntry, 0, len(rv.Timeline))
	for _, entry := range rv.Timeline {
		te := views.ThreadTimelineEntry{Kind: entry.Kind}
		if entry.Page != nil {
			p := entry.Page
			te.Page = &views.ThreadTaskPage{
				ID:              p.ID,
				Title:           p.Title,
				Subtitle:        p.Subtitle,
				GateLevel:       p.GateLevel,
				GateLabel:       p.GateLabel,
				IsL3:            p.IsL3,
				Path:            p.Path,
				CreatedByName:   p.CreatedByName,
				CreatedByBadge:  p.CreatedByBadge,
				RecipientName:   p.RecipientName,
				AudienceLabel:   p.AudienceLabel,
				IsRestricted:    p.IsRestricted,
				RefLabel:        p.RefLabel,
				VersionRef:      p.VersionRef,
				LatestVersion:   p.LatestVersion,
				StaleVersion:    p.StaleVersion,
				StatusLabel:     p.StatusLabel,
				IsAnswered:      p.IsAnswered,
				IsClosed:        p.IsClosed,
				OpenByDefault:   p.OpenByDefault,
				ResponseSummary: p.ResponseSummary,
				ResponseComment: p.ResponseComment,
				ResponseTime:    p.ResponseTime,
				CreatedAt:       p.CreatedAt,
			}
		}
		if entry.Message != nil {
			m := entry.Message
			te.Message = &views.ThreadMessage{
				ID:               m.ID,
				ShortID:          m.ShortID,
				ParentID:         m.ParentID,
				Depth:            m.Depth,
				AuthorActorID:    m.AuthorActorID,
				AuthorName:       m.AuthorName,
				AuthorKind:       m.AuthorKind,
				AuthorKindLabel:  m.AuthorKindLabel,
				FromAddress:      m.FromAddress,
				ToAddress:        m.ToAddress,
				RecipientKind:    m.RecipientKind,
				RecipientActorID: m.RecipientActorID,
				RecipientName:    m.RecipientName,
				AudienceLabel:    m.AudienceLabel,
				IsRestricted:     m.IsRestricted,
				Kind:             m.Kind,
				KindLabel:        m.KindLabel,
				RefLabel:         m.RefLabel,
				VersionRef:       m.VersionRef,
				LatestVersion:    m.LatestVersion,
				StaleVersion:     m.StaleVersion,
				ActionPagePath:   m.ActionPagePath,
				DecisionID:       m.DecisionID,
				BodyHTML:         string(m.BodyHTML),
				QuoteText:        m.QuoteText,
				ReplyExcerpt:     m.ReplyExcerpt,
				CreatedAt:        m.CreatedAt,
				IsCompactL0:      m.IsCompactL0,
				RepeatCount:      m.RepeatCount,
			}
		}
		timeline = append(timeline, te)
	}

	recipientOptions := make([]views.ThreadRecipientOption, 0, len(rv.RecipientOptions))
	for _, opt := range rv.RecipientOptions {
		recipientOptions = append(recipientOptions, views.ThreadRecipientOption{
			ID:    opt.ID,
			Label: opt.Label,
		})
	}

	contextItems := make([]views.ThreadContextItem, 0, len(rv.TaskContextItems))
	for _, item := range rv.TaskContextItems {
		contextItems = append(contextItems, views.ThreadContextItem{
			Title:      item.Title,
			VikingURI:  item.VikingURI,
			ShortSHA:   item.ShortSHA,
			FullSHA:    item.FullSHA,
			AbstractL0: item.AbstractL0,
			URLPath:    item.URLPath,
		})
	}

	subs := make([]views.ThreadSubscription, 0, len(rv.Subscriptions))
	for _, s := range rv.Subscriptions {
		subs = append(subs, views.ThreadSubscription{
			SubscriberAddress: s.SubscriberAddress,
			SubscriberKind:    s.SubscriberKind,
		})
	}

	extras, _ := getThreadExtras(threadExtrasKey{
		taskID:    rv.TaskID,
		actorID:   rv.CurrentActorID,
		csrfToken: rv.CSRFToken,
		status:    rv.TaskStatusLabel,
	})

	return views.ThreadPageData{
		Shell:                 toViewNavShell(rv.Shell),
		TOC:                   rv.TOC,
		TaskID:                rv.TaskID,
		TaskLabel:             rv.TaskLabel,
		TaskTitle:             rv.TaskTitle,
		TaskDescriptionHTML:   string(rv.TaskDescriptionHTML),
		TaskStatusLabel:       rv.TaskStatusLabel,
		TaskCreatedByName:     rv.TaskCreatedByName,
		TaskAssigneeName:      rv.TaskAssigneeName,
		LatestVersion:         rv.LatestVersion,
		ReviewPath:            rv.ReviewPath,
		AudienceLabel:         rv.AudienceLabel,
		PipelineSteps:         steps,
		NextAction:            nextAction,
		Continuity:            extras.continuity,
		RelevantADRs:          extras.relevantADRs,
		ActiveAgents:          activeAgents,
		View:                  rv.View,
		ViewAllURL:            rv.ViewAllURL,
		ViewDocsURL:           rv.ViewDocsURL,
		ViewMessagesURL:       rv.ViewMessagesURL,
		DocsCount:             rv.DocsCount,
		MessagesCount:         rv.MessagesCount,
		TaskPagesCount:        len(rv.TaskPages),
		Handoffs:              handoffs,
		Timeline:              timeline,
		RecipientOptions:      recipientOptions,
		CurrentActorID:        rv.CurrentActorID,
		CanReply:              rv.CanReply,
		CSRFToken:             rv.CSRFToken,
		ErrorMessage:          rv.ErrorMessage,
		TaskContextItems:      contextItems,
		SourceProposalID:      rv.SourceProposalID,
		SourceProposalPath:    rv.SourceProposalPath,
		CanonicalPath:         rv.CanonicalPath,
		Subscriptions:         subs,
		IsSubscribed:          rv.IsSubscribed,
		CanToggleSubscription: rv.CanToggleSubscription,
	}
}

func loadTaskRelevantADRs(ctx context.Context, repo store.Repository, task *contracts.Task) []views.RelatedADRItem {
	if repo == nil || task == nil {
		return nil
	}
	repoLinks, _ := repo.ListTaskRepositories(ctx, task.ID)
	repoIDs := make(map[string]bool, len(repoLinks))
	for _, l := range repoLinks {
		if id := strings.TrimSpace(l.RepoID); id != "" {
			repoIDs[id] = true
		}
	}
	allADRs, err := repo.ListADRs(ctx, contracts.ADRFilter{
		ProjectID: strings.TrimSpace(task.ProjectKey),
		Limit:     100,
	})
	if err != nil || len(allADRs) == 0 {
		return nil
	}
	var matched []contracts.ADR
	for _, a := range allADRs {
		if adrMatchesTask(a, task, repoIDs) {
			matched = append(matched, a)
		}
	}
	sortADRsDeterministic(matched)
	out := make([]views.RelatedADRItem, 0, len(matched))
	for _, a := range matched {
		out = append(out, views.RelatedADRItem{
			ID:          a.ID,
			ADRNumber:   formatADRNumber(a.ADRNumber),
			Title:       a.Title,
			Status:      string(a.Status),
			StatusLabel: adrStatusLabel(a.Status),
			URLPath:     resolveADRCanonicalURLWithFallback(ctx, repo, &a),
		})
	}
	return out
}

func resolveActionPageIDCanonicalURLIfNonEmpty(ctx context.Context, repo store.Repository, pageID string) string {
	id := strings.TrimSpace(pageID)
	if id == "" {
		return ""
	}
	return resolveActionPageIDCanonicalURLWithFallback(ctx, repo, id)
}

func continuityFactStatusLabel(status string) string {
	switch status {
	case service.FactStatusConfirmed:
		return "Подтверждено"
	case service.FactStatusQueued:
		return "В очереди"
	case service.FactStatusPending:
		return "Ожидание"
	case service.FactStatusFailed:
		return "Ошибка"
	case service.FactStatusNotApplicable:
		return "Не применимо"
	case service.FactStatusMissing:
		return "Отсутствует"
	case "accepted":
		return "Принята"
	case "in_review":
		return "На ревью"
	case "in_progress":
		return "В работе"
	case "ready":
		return "Доступно в поиске"
	default:
		return status
	}
}

func toThreadContinuityView(sum *service.TaskContinuitySummary, canRetry bool) *views.ThreadContinuityView {
	if sum == nil {
		return nil
	}
	v := &views.ThreadContinuityView{
		State:                   sum.State,
		NextStepCode:            sum.NextStep.Code,
		NextStepLabel:           sum.NextStep.Label,
		NextStepDescription:     sum.NextStep.Description,
		NextStepActionLabel:     sum.NextStep.ActionLabel,
		NextStepActionURL:       sum.NextStep.ActionURL,
		AcceptanceStatus:        sum.CompletionFacts.AcceptanceStatus,
		AcceptanceStatusLabel:   continuityFactStatusLabel(sum.CompletionFacts.AcceptanceStatus),
		SearchAvailability:      sum.CompletionFacts.SearchAvailability,
		SearchAvailabilityLabel: continuityFactStatusLabel(sum.CompletionFacts.SearchAvailability),
		CanRetrySync:            canRetry && sum.CompletionFacts.Retryable,
		RetrySourceName:         sum.CompletionFacts.RetrySourceName,
	}
	if sum.CurrentSnapshot != nil {
		v.CurrentSnapshotRef = sum.CurrentSnapshot.SnapshotRef
		v.CurrentSnapshotShort = sum.CurrentSnapshot.ShortRef
		v.CurrentSnapshotSource = sum.CurrentSnapshot.Source
	}
	if sum.ActiveDecision != nil {
		v.ActiveDecision = &views.ThreadContinuityDecisionView{
			Status:      sum.ActiveDecision.Status,
			Verdict:     sum.ActiveDecision.Verdict,
			SnapshotRef: sum.ActiveDecision.SnapshotRef,
			ShortRef:    sum.ActiveDecision.ShortRef,
			ActorName:   sum.ActiveDecision.ActorName,
			Title:       firstNonEmpty(sum.ActiveDecision.Title, sum.ActiveDecision.Verdict),
			URLPath:     sum.ActiveDecision.URLPath,
		}
	}
	if sum.HistoricalDecision != nil {
		v.HistoricalDecision = &views.ThreadContinuityDecisionView{
			Status:      sum.HistoricalDecision.Status,
			Verdict:     sum.HistoricalDecision.Verdict,
			SnapshotRef: sum.HistoricalDecision.SnapshotRef,
			ShortRef:    sum.HistoricalDecision.ShortRef,
			ActorName:   sum.HistoricalDecision.ActorName,
			Title:       firstNonEmpty(sum.HistoricalDecision.Title, sum.HistoricalDecision.Verdict),
			URLPath:     sum.HistoricalDecision.URLPath,
		}
	}
	if sum.Verification != nil {
		v.HasVerification = true
		v.VerificationPassed = sum.Verification.ChecksPassed
		statusTxt := "пройдены"
		if !sum.Verification.ChecksPassed {
			statusTxt = "есть ошибки"
		}
		v.VerificationSummary = fmt.Sprintf("Проверки %s (%d/%d)", statusTxt, sum.Verification.PassedCount, sum.Verification.TotalCount)
		if sum.Verification.ShortRef != "" {
			v.VerificationSummary += " · снимок " + sum.Verification.ShortRef
		}
	}
	for _, actor := range sum.EligibleActors {
		lbl := actor.DisplayName
		if actor.Reason != "" {
			lbl += " (" + actor.Reason + ")"
		}
		v.EligibleActors = append(v.EligibleActors, lbl)
	}
	if sum.FinalCommit != nil {
		v.FinalCommitSHA = sum.FinalCommit.CommitSHA
		v.FinalCommitShort = sum.FinalCommit.ShortSHA
		v.FinalCommitRepo = sum.FinalCommit.RepoID
		v.FinalCommitURL = sum.FinalCommit.URLPath
	}
	for _, m := range sum.MissingConfirmations {
		v.MissingConfirmations = append(v.MissingConfirmations, m.Message)
	}

	// Build the 3 verifiable completion facts.
	gitDetail := ""
	if sum.CompletionFacts.GitCommit.CommitSHA != "" {
		gitDetail = "commit=" + sum.CompletionFacts.GitCommit.CommitSHA
		if sum.CompletionFacts.GitCommit.Branch != "" {
			gitDetail += " branch=" + sum.CompletionFacts.GitCommit.Branch
		}
	}
	hubDetail := ""
	if sum.CompletionFacts.HubSpecPublication.SpecSlug != "" {
		hubDetail = fmt.Sprintf("spec=%s rev=%d sha=%s",
			sum.CompletionFacts.HubSpecPublication.SpecSlug,
			sum.CompletionFacts.HubSpecPublication.Revision,
			sum.CompletionFacts.HubSpecPublication.ShortSHA,
		)
	}
	searchDetail := ""
	if sum.CompletionFacts.SearchIndex.TargetSHA256 != "" {
		searchDetail = "target=" + shortSHA(sum.CompletionFacts.SearchIndex.TargetSHA256)
		if sum.CompletionFacts.SearchIndex.IndexedSHA256 != "" {
			searchDetail += " indexed=" + shortSHA(sum.CompletionFacts.SearchIndex.IndexedSHA256)
		}
	}

	v.Facts = []views.ThreadContinuityFactView{
		{
			Key:         "git_commit",
			Label:       "1. Коммит в Git",
			Status:      sum.CompletionFacts.GitCommit.Status,
			StatusLabel: continuityFactStatusLabel(sum.CompletionFacts.GitCommit.Status),
			RepoID:      sum.CompletionFacts.GitCommit.RepoID,
			Detail:      gitDetail,
			Source:      sum.CompletionFacts.GitCommit.Source,
		},
		{
			Key:         "hub_spec_publication",
			Label:       "2. Публикация спецификации в Hub",
			Status:      sum.CompletionFacts.HubSpecPublication.Status,
			StatusLabel: continuityFactStatusLabel(sum.CompletionFacts.HubSpecPublication.Status),
			RepoID:      sum.CompletionFacts.HubSpecPublication.RepoID,
			Detail:      hubDetail,
			Source:      sum.CompletionFacts.HubSpecPublication.Source,
			LastError:   sum.CompletionFacts.HubSpecPublication.LastError,
		},
		{
			Key:         "search_index",
			Label:       "3. Индексация в поиске (OpenViking)",
			Status:      sum.CompletionFacts.SearchIndex.Status,
			StatusLabel: continuityFactStatusLabel(sum.CompletionFacts.SearchIndex.Status),
			RepoID:      sum.CompletionFacts.SearchIndex.RepoID,
			Detail:      searchDetail,
			Source:      sum.CompletionFacts.SearchIndex.Source,
			LastError:   sum.CompletionFacts.SearchIndex.LastError,
		},
	}
	return v
}
