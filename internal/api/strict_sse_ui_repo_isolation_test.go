package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestExtractRepoFromPathOrgRepoAndSingleSegment(t *testing.T) {
	if got := extractRepoFromPath("viking://resources/repos/org-a/repo-a/specs/auth/spec.md"); got != "org-a/repo-a" {
		t.Fatalf("expected org-a/repo-a, got %q", got)
	}
	if got := extractRepoFromPath("viking://resources/repos/solo-repo/specs/auth/spec.md"); got != "solo-repo" {
		t.Fatalf("expected solo-repo, got %q", got)
	}
	if got := extractRepoFromPath("repos/Org-B/Service-API/proposals/p1"); got != "org-b/service-api" {
		t.Fatalf("expected org-b/service-api, got %q", got)
	}
}

func TestProposalRepoNoTitleSubstringMatching(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org-a/repo-a", ProjectID: "alpha"})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org-b/repo-b", ProjectID: "beta"})

	resolver := newRepoScopeResolver(ctx, repo)

	// Proposal with explicit RepoName whose title mentions repo-b must stay in org-a/repo-a.
	pExplicit := store.ProposalRecord{
		ID:       "prop-1",
		RepoName: "org-a/repo-a",
		Title:    "Sync contract with repo-b",
	}
	if got := resolver.ProposalRepo(pExplicit); got != "org-a/repo-a" {
		t.Fatalf("expected org-a/repo-a, got %q", got)
	}
	if !resolver.MatchesProposal(pExplicit, "org-a/repo-a") {
		t.Fatalf("expected explicit proposal to match org-a/repo-a")
	}
	if resolver.MatchesProposal(pExplicit, "org-b/repo-b") {
		t.Fatalf("expected explicit proposal NOT to match org-b/repo-b")
	}
	if !resolver.MatchesProposal(pExplicit, "project:alpha") {
		t.Fatalf("expected explicit proposal to match project:alpha")
	}
	if resolver.MatchesProposal(pExplicit, "project:beta") {
		t.Fatalf("expected explicit proposal NOT to match project:beta")
	}

	// Unlinked proposal without RepoName/ProjectID/SpecID must NOT match via title substring.
	pUnlinked := store.ProposalRecord{
		ID:    "prop-2",
		Title: "Notes about repo-b",
	}
	if got := resolver.ProposalRepo(pUnlinked); got != "" {
		t.Fatalf("expected empty repo for unlinked proposal, got %q", got)
	}
	if resolver.MatchesProposal(pUnlinked, "org-b/repo-b") {
		t.Fatalf("expected unlinked proposal NOT to match org-b/repo-b via title substring")
	}
}

func TestActiveScopeResolutionAndProjectNamespace(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/inbox?repo=org-b/repo-b", nil)
	req.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "org-a/repo-a"})
	if got := resolveActiveRepo(req); got != "org-b/repo-b" {
		t.Fatalf("expected ?repo= to override cookie, got %q", got)
	}

	reqAll := httptest.NewRequest(http.MethodGet, "/inbox?repo=all", nil)
	reqAll.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "org-a/repo-a"})
	if got := resolveActiveRepo(reqAll); got != "" {
		t.Fatalf("expected ?repo=all to clear scope, got %q", got)
	}

	scope := parseActiveScope("project:Alpha")
	if scope.Kind != "project" || scope.Value != "alpha" || scope.Raw != "project:alpha" {
		t.Fatalf("unexpected project scope: %+v", scope)
	}
}

func TestSSEEventsScopeIsolation(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	if _, err := repo.CreateActor(ctx, "dev-1", "Dev One", contracts.RoleAdmin, store.HashToken("tok-dev1")); err != nil {
		t.Fatalf("CreateActor: %v", err)
	}
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org-a/repo-a", ProjectID: "alpha"})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org-b/repo-b", ProjectID: "beta"})

	taskA, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Task A", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("CreateTask A: %v", err)
	}
	taskB, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Task B", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("CreateTask B: %v", err)
	}
	_ = repo.SetTaskRepositories(ctx, taskA.ID, []store.TaskRepositoryLink{{TaskID: taskA.ID, RepoID: "org-a/repo-a", Role: "primary"}})
	_ = repo.SetTaskRepositories(ctx, taskB.ID, []store.TaskRepositoryLink{{TaskID: taskB.ID, RepoID: "org-b/repo-b", Role: "primary"}})

	_, _ = repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventTaskUpdated,
		EntityID: taskA.ID,
		Summary:  "event-for-repo-a",
	})
	_, _ = repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventTaskUpdated,
		EntityID: taskB.ID,
		Summary:  "event-for-repo-b",
	})

	handler, _ := NewRouter(Dependencies{Repo: repo})
	ts := httptest.NewServer(handler)
	defer ts.Close()

	// 1. Scoped by ?repo=org-a/repo-a
	reqA, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/events?once=true&repo=org-a/repo-a", nil)
	reqA.Header.Set("Authorization", "Bearer tok-dev1")
	reqA.Header.Set("Recovery-Version", RecoveryV1Version)
	respA, err := http.DefaultClient.Do(reqA)
	if err != nil {
		t.Fatalf("GET events repo-a: %v", err)
	}
	bodyA, _ := io.ReadAll(respA.Body)
	respA.Body.Close()
	if respA.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", respA.StatusCode, string(bodyA))
	}
	if !strings.Contains(string(bodyA), "event-for-repo-a") {
		t.Fatalf("expected event-for-repo-a in scoped SSE, got: %s", string(bodyA))
	}
	if strings.Contains(string(bodyA), "event-for-repo-b") {
		t.Fatalf("unexpected event-for-repo-b leaked into org-a/repo-a SSE: %s", string(bodyA))
	}

	// 2. Scoped by ?repo=project:alpha
	reqProj, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/events?once=true&repo=project:alpha", nil)
	reqProj.Header.Set("Authorization", "Bearer tok-dev1")
	reqProj.Header.Set("Recovery-Version", RecoveryV1Version)
	respProj, err := http.DefaultClient.Do(reqProj)
	if err != nil {
		t.Fatalf("GET events project:alpha: %v", err)
	}
	bodyProj, _ := io.ReadAll(respProj.Body)
	respProj.Body.Close()
	if !strings.Contains(string(bodyProj), "event-for-repo-a") || strings.Contains(string(bodyProj), "event-for-repo-b") {
		t.Fatalf("expected only project:alpha events, got: %s", string(bodyProj))
	}

	// 3. Unscoped (daemon) receives both
	reqAll, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/events?once=true", nil)
	reqAll.Header.Set("Authorization", "Bearer tok-dev1")
	reqAll.Header.Set("Recovery-Version", RecoveryV1Version)
	respAll, err := http.DefaultClient.Do(reqAll)
	if err != nil {
		t.Fatalf("GET events all: %v", err)
	}
	bodyAll, _ := io.ReadAll(respAll.Body)
	respAll.Body.Close()
	if !strings.Contains(string(bodyAll), "event-for-repo-a") || !strings.Contains(string(bodyAll), "event-for-repo-b") {
		t.Fatalf("expected both events in unscoped SSE, got: %s", string(bodyAll))
	}
}

func TestSSERefreshJSContainsScopedBroadcastChannelAndLock(t *testing.T) {
	js, err := os.ReadFile("templates/ui/30_sse_refresh.js")
	if err != nil {
		t.Fatalf("read 30_sse_refresh.js: %v", err)
	}
	src := string(js)
	for _, want := range []string{
		`data-active-scope`,
		`new BroadcastChannel("sdd-sse-v1:" + scopeKey)`,
		`navigator.locks.request("sdd-sse-stream:" + scopeKey`,
		`"/api/v1/events?repo=" + encodeURIComponent(activeScope)`,
		`if (msg.scope && msg.scope !== scopeKey) return;`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("expected 30_sse_refresh.js to contain %q", want)
		}
	}
}

func TestUISearchNotificationsAndDecisionQueueScopeIsolation(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	actor, err := repo.CreateActor(ctx, "dev-1", "Dev One", contracts.RoleAdmin, store.HashToken("tok-dev1"))
	if err != nil {
		t.Fatalf("CreateActor: %v", err)
	}
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org-a/repo-a", ProjectID: "alpha"})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org-b/repo-b", ProjectID: "beta"})

	taskA, _ := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Deploy pipeline A1", CreatedBy: "dev-1"})
	taskA2, _ := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Deploy pipeline A2", CreatedBy: "dev-1"})
	taskB, _ := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Deploy pipeline B", CreatedBy: "dev-1"})
	_ = repo.SetTaskRepositories(ctx, taskA.ID, []store.TaskRepositoryLink{{TaskID: taskA.ID, RepoID: "org-a/repo-a", Role: "primary"}})
	_ = repo.SetTaskRepositories(ctx, taskA2.ID, []store.TaskRepositoryLink{{TaskID: taskA2.ID, RepoID: "org-a/repo-a", Role: "primary"}})
	_ = repo.SetTaskRepositories(ctx, taskB.ID, []store.TaskRepositoryLink{{TaskID: taskB.ID, RepoID: "org-b/repo-b", Role: "primary"}})

	pageA1, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           taskA.ID,
		Title:            "Approve deploy A1",
		BodyMarkdown:     "Review deploy A1",
		Mode:             store.ActionPageModeSingle,
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		RecipientActorID: actor.ID,
		CreatedBy:        "agent-1",
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage A1: %v", err)
	}
	pageA2, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           taskA2.ID,
		Title:            "Approve deploy A2",
		BodyMarkdown:     "Review deploy A2",
		Mode:             store.ActionPageModeSingle,
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		RecipientActorID: actor.ID,
		CreatedBy:        "agent-1",
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage A2: %v", err)
	}
	_, _, err = repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           taskB.ID,
		Title:            "Approve deploy B1",
		BodyMarkdown:     "Review deploy B1",
		Mode:             store.ActionPageModeSingle,
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		RecipientActorID: actor.ID,
		CreatedBy:        "agent-1",
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage B1: %v", err)
	}

	// 1. resolveDecisionQueue scoped to org-a/repo-a skips pageB1
	q := resolveDecisionQueue(ctx, repo, actor, "action_page", pageA1.ID, "/inbox", "org-a/repo-a")
	if q.Remaining != 1 {
		t.Fatalf("expected Remaining=1 in org-a/repo-a, got %d", q.Remaining)
	}
	if !strings.Contains(q.NextURL, pageA2.ID) {
		t.Fatalf("expected NextURL to point to %s, got %q", pageA2.ID, q.NextURL)
	}

	handler, _ := NewRouter(Dependencies{Repo: repo})
	ts := httptest.NewServer(handler)
	defer ts.Close()

	// 2. GET /api/v1/ui/search scoped by cookie ctx_repo=org-a/repo-a
	searchReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/ui/search?q=Deploy", nil)
	searchReq.Header.Set("Authorization", "Bearer tok-dev1")
	searchReq.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "org-a/repo-a"})
	searchResp, err := http.DefaultClient.Do(searchReq)
	if err != nil {
		t.Fatalf("GET ui/search: %v", err)
	}
	defer searchResp.Body.Close()
	if searchResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on ui/search, got %d", searchResp.StatusCode)
	}
	var searchBody UISearchBody
	if err := json.NewDecoder(searchResp.Body).Decode(&searchBody); err != nil {
		t.Fatalf("decode ui/search: %v", err)
	}
	for _, g := range searchBody.Groups {
		for _, it := range g.Items {
			if strings.Contains(it.Title, "B") {
				t.Fatalf("unexpected cross-repo item in ui/search: %+v", it)
			}
		}
	}

	// 3. GET /api/v1/ui/notifications scoped by cookie ctx_repo=org-a/repo-a
	notifReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/ui/notifications", nil)
	notifReq.Header.Set("Authorization", "Bearer tok-dev1")
	notifReq.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "org-a/repo-a"})
	notifResp, err := http.DefaultClient.Do(notifReq)
	if err != nil {
		t.Fatalf("GET ui/notifications: %v", err)
	}
	defer notifResp.Body.Close()
	if notifResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on ui/notifications, got %d", notifResp.StatusCode)
	}
	var notifBody UINotificationsBody
	if err := json.NewDecoder(notifResp.Body).Decode(&notifBody); err != nil {
		t.Fatalf("decode ui/notifications: %v", err)
	}
	if notifBody.UnreadCount != 2 {
		t.Fatalf("expected UnreadCount=2 for org-a/repo-a (excluding B1), got %d", notifBody.UnreadCount)
	}
	for _, it := range notifBody.Items {
		if strings.Contains(it.Title, "B1") {
			t.Fatalf("unexpected cross-repo notification leaked: %+v", it)
		}
	}
}
