package api

import (
	"context"
	"net/url"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type decisionQueueInfo struct {
	NextURL   string
	NextTitle string
	Remaining int
}

func appendDecisionReturnTo(path, returnTo string) string {
	safe := safeInboxReturnPath(returnTo)
	if safe == "" || (!strings.HasPrefix(path, "/pages/") && !strings.HasPrefix(path, "/reviews/") && !strings.HasPrefix(path, "/review/")) || strings.Contains(path, "return_to=") {
		return path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "return_to=" + url.QueryEscape(safe)
}

// resolveDecisionQueue вычисляет следующий открытый элемент решений в очереди mine
// для текущего пользователя с соблюдением audience ACL (team/restricted), активного scope и пробросом return_to.
func resolveDecisionQueue(ctx context.Context, repo store.Repository, actor *store.Actor, currentItemType, currentID, returnTo string, activeRepoOpt ...string) decisionQueueInfo {
	if actor == nil || !actor.Active || actor.Role == contracts.RoleViewer {
		return decisionQueueInfo{}
	}
	items, err := buildUnifiedInbox(ctx, repo, actor, "mine", "", "", "", 100)
	if err != nil || len(items) == 0 {
		return decisionQueueInfo{}
	}
	activeScope := ""
	if len(activeRepoOpt) > 0 {
		activeScope = normalizeRepoFilter(activeRepoOpt[0])
	}
	var scopeResolver *repoScopeResolver
	if activeScope != "" {
		scopeResolver = newRepoScopeResolver(ctx, repo)
	}
	safeReturn := safeInboxReturnPath(returnTo)
	var actionable []InboxItem
	for _, it := range items {
		if it.ItemType == currentItemType && it.ID == currentID {
			continue
		}
		if scopeResolver != nil && !scopeResolver.MatchesInboxItem(it, activeScope) {
			continue
		}
		switch it.ItemType {
		case "action_page":
			if it.Status != store.ActionPageStatusOpen {
				continue
			}
			isGov := it.PageKind == store.ActionPageKindProposalApprove || it.PageKind == store.ActionPageKindSpecApprove
			if isGov && actor.Role != contracts.RoleAdmin {
				continue
			}
			if it.RecipientActorID != "" && it.RecipientActorID != actor.ID && actor.Role != contracts.RoleAdmin {
				continue
			}
			actionable = append(actionable, it)
		case "review":
			if it.Status != "pending" || actor.Role != contracts.RoleAdmin || strings.TrimSpace(it.RecipientActorID) != actor.ID {
				continue
			}
			actionable = append(actionable, it)
		}
	}
	if len(actionable) == 0 {
		return decisionQueueInfo{}
	}
	nextURL := actionable[0].URLPath
	if safeReturn != "" {
		nextURL = appendDecisionReturnTo(nextURL, safeReturn)
	}
	return decisionQueueInfo{
		NextURL:   nextURL,
		NextTitle: actionable[0].Title,
		Remaining: len(actionable),
	}
}

// resolveLatestOpenActionPage ищет более свежий открытый ActionPage того же вида
// для той же задачи (или того же TargetID для spec_approve) с соблюдением ACL и пробросом return_to.
func resolveLatestOpenActionPage(ctx context.Context, repo store.Repository, actor *store.Actor, page store.ActionPage, returnTo string) (string, string) {
	if actor == nil || !actor.Active {
		return "", ""
	}
	taskID := strings.TrimSpace(page.TaskID)
	targetID := strings.TrimSpace(page.TargetID)
	if taskID == "" && (page.Kind != store.ActionPageKindSpecApprove || targetID == "") {
		return "", ""
	}
	pages, err := repo.ListActionPages(ctx, store.ActionPageFilter{
		TaskID:        taskID,
		Status:        store.ActionPageStatusOpen,
		ViewerActorID: actor.ID,
		ViewerIsAdmin: actor.Role == contracts.RoleAdmin,
		EnforceACL:    true,
		Limit:         50,
	})
	if err != nil || len(pages) == 0 {
		return "", ""
	}
	var best *store.ActionPage
	for i := range pages {
		cand := pages[i]
		if cand.ID == page.ID || cand.Status != store.ActionPageStatusOpen || cand.Kind != page.Kind {
			continue
		}
		if targetID != "" && strings.TrimSpace(cand.TargetID) != targetID {
			continue
		}
		isNewer := cand.CreatedAt.After(page.CreatedAt) ||
			(page.TargetRevision > 0 && cand.TargetRevision > page.TargetRevision) ||
			(cand.CreatedAt.Equal(page.CreatedAt) && (page.Status != store.ActionPageStatusOpen || cand.VersionRef != page.VersionRef))
		if !isNewer {
			continue
		}
		if best == nil ||
			cand.CreatedAt.After(best.CreatedAt) ||
			(cand.CreatedAt.Equal(best.CreatedAt) && cand.TargetRevision > best.TargetRevision) {
			cp := cand
			best = &cp
		}
	}
	if best == nil {
		return "", ""
	}
	path := "/pages/" + best.ID
	if safeReturn := safeInboxReturnPath(returnTo); safeReturn != "" {
		path = appendDecisionReturnTo(path, safeReturn)
	}
	return path, best.Title
}
