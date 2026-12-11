package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestGlobalRepoSwitcherCookieAndPriority(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	rawToken := "tok-repo-switcher"
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken(rawToken),
		Active:    true,
	}); err != nil {
		t.Fatalf("upsert actor: %v", err)
	}
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-2",
		Name:      "Dev Two",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev-2"),
		Active:    true,
	}); err != nil {
		t.Fatalf("upsert actor 2: %v", err)
	}

	for _, rid := range []string{"service-a", "service-b"} {
		if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
			RepoID:        rid,
			DisplayName:   rid,
			DefaultBranch: "main",
			Kind:          "service",
			Stack:         "go",
		}); err != nil {
			t.Fatalf("upsert repo %s: %v", rid, err)
		}
	}

	// Create tasks linked to service-a and service-b
	taskA, err := mem.CreateTask(ctx, store.CreateTaskInput{
		ID:        uuid.NewString(),
		TicketKey: "SRV-A1",
		Title:     "Task Alpha Service A",
		Status:    contracts.TaskStatusInProgress,
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("create taskA: %v", err)
	}
	if err := mem.SetTaskRepositories(ctx, taskA.ID, []store.TaskRepositoryLink{{TaskID: taskA.ID, RepoID: "service-a", Role: "primary"}}); err != nil {
		t.Fatalf("link taskA: %v", err)
	}

	taskB, err := mem.CreateTask(ctx, store.CreateTaskInput{
		ID:        uuid.NewString(),
		TicketKey: "SRV-B1",
		Title:     "Task Beta Service B",
		Status:    contracts.TaskStatusInProgress,
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("create taskB: %v", err)
	}
	if err := mem.SetTaskRepositories(ctx, taskB.ID, []store.TaskRepositoryLink{{TaskID: taskB.ID, RepoID: "service-b", Role: "primary"}}); err != nil {
		t.Fatalf("link taskB: %v", err)
	}

	// Create action pages (inbox items) for taskA and taskB
	if _, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		ID:               uuid.NewString(),
		TaskID:           taskA.ID,
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        store.GateLevelL2,
		Mode:             store.ActionPageModeSingle,
		Status:           store.ActionPageStatusOpen,
		Title:            "Checkpoint Alpha",
		BodyMarkdown:     "Alpha body",
		RecipientActorID: "dev-1",
		CreatedBy:        "dev-1",
		Audience:         store.AudienceTeam,
		ContentSHA256:    "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	}); err != nil {
		t.Fatalf("create pageA: %v", err)
	}
	if _, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		ID:               uuid.NewString(),
		TaskID:           taskB.ID,
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        store.GateLevelL2,
		Mode:             store.ActionPageModeSingle,
		Status:           store.ActionPageStatusOpen,
		Title:            "Checkpoint Beta",
		BodyMarkdown:     "Beta body",
		RecipientActorID: "dev-1",
		CreatedBy:        "dev-1",
		Audience:         store.AudienceTeam,
		ContentSHA256:    "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	}); err != nil {
		t.Fatalf("create pageB: %v", err)
	}

	// Create specs for service-a and service-b
	matA, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/service-a/specs/auth",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/service-a/specs/auth/spec.md",
		Title:       "Auth A",
		BodyText:    "# Auth A",
	})
	if err != nil {
		t.Fatalf("upsert matA: %v", err)
	}
	if _, _, err := mem.UpsertSpecForRepo(ctx, "service-a", "auth", "Auth A", matA.ID, matA.BlobSHA256, "capability"); err != nil {
		t.Fatalf("upsert specA: %v", err)
	}
	matB, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/service-b/specs/auth",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/service-b/specs/auth/spec.md",
		Title:       "Auth B",
		BodyText:    "# Auth B",
	})
	if err != nil {
		t.Fatalf("upsert matB: %v", err)
	}
	if _, _, err := mem.UpsertSpecForRepo(ctx, "service-b", "auth", "Auth B", matB.ID, matB.BlobSHA256, "capability"); err != nil {
		t.Fatalf("upsert specB: %v", err)
	}

	// Create agent leases for taskA and taskB
	now := time.Now().UTC()
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "wt-a",
		SessionID:   "sess-a",
		TaskID:      taskA.ID,
		ActorID:     "dev-1",
		Role:        "worker",
		Phase:       "implement",
		State:       "working",
		Branch:      "feat/alpha",
		HeartbeatAt: now,
	}, 10*time.Minute, false, false); err != nil {
		t.Fatalf("upsert leaseA: %v", err)
	}
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "wt-b",
		SessionID:   "sess-b",
		TaskID:      taskB.ID,
		ActorID:     "dev-1",
		Role:        "worker",
		Phase:       "implement",
		State:       "working",
		Branch:      "feat/beta",
		HeartbeatAt: now,
	}, 10*time.Minute, false, false); err != nil {
		t.Fatalf("upsert leaseB: %v", err)
	}

	srv, _ := NewRouter(Dependencies{Repo: mem})

	// Scenario 1: POST /ui/repo sets ctx_repo cookie (Path=/, HttpOnly=false, SameSite=Lax) and redirects 303.
	form := url.Values{"repo": {"service-a"}, "return_to": {"/tasks"}}
	reqSet := httptest.NewRequest(http.MethodPost, "/ui/repo", strings.NewReader(form.Encode()))
	reqSet.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSet.Header.Set("Authorization", "Bearer "+rawToken)
	recSet := httptest.NewRecorder()
	srv.ServeHTTP(recSet, reqSet)
	if recSet.Code != http.StatusSeeOther {
		t.Fatalf("POST /ui/repo status = %d, want 303", recSet.Code)
	}
	if loc := recSet.Header().Get("Location"); loc != "/default/service-a/tasks" {
		t.Fatalf("POST /ui/repo Location = %q, want /default/service-a/tasks", loc)
	}
	var setCookie *http.Cookie
	for _, c := range recSet.Result().Cookies() {
		if c.Name == RepoCookieName {
			setCookie = c
		}
	}
	if setCookie == nil {
		t.Fatalf("expected %s cookie to be set", RepoCookieName)
	}
	if setCookie.Value != "service-a" || setCookie.Path != "/" || setCookie.HttpOnly || setCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected cookie attributes: %+v", setCookie)
	}

	// Scenario 2: POST /ui/repo with empty repo clears ctx_repo and strips stale ?repo= from return_to.
	formClear := url.Values{"repo": {""}, "return_to": {"/tasks?repo=service-a&status=active"}}
	reqClear := httptest.NewRequest(http.MethodPost, "/ui/repo", strings.NewReader(formClear.Encode()))
	reqClear.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqClear.Header.Set("Authorization", "Bearer "+rawToken)
	recClear := httptest.NewRecorder()
	srv.ServeHTTP(recClear, reqClear)
	if recClear.Code != http.StatusSeeOther {
		t.Fatalf("POST /ui/repo clear status = %d, want 303", recClear.Code)
	}
	if loc := recClear.Header().Get("Location"); loc != "/tasks?status=active" {
		t.Fatalf("POST /ui/repo clear Location = %q, want /tasks?status=active", loc)
	}
	var clearedCookie *http.Cookie
	for _, c := range recClear.Result().Cookies() {
		if c.Name == RepoCookieName {
			clearedCookie = c
		}
	}
	if clearedCookie == nil || clearedCookie.MaxAge >= 0 {
		t.Fatalf("expected %s cookie to be cleared (MaxAge < 0), got %+v", RepoCookieName, clearedCookie)
	}

	// Scenario 3: Open redirect protection on return_to.
	formEvil := url.Values{"repo": {"service-a"}, "return_to": {"https://evil.example/phish"}}
	reqEvil := httptest.NewRequest(http.MethodPost, "/ui/repo", strings.NewReader(formEvil.Encode()))
	reqEvil.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqEvil.Header.Set("Authorization", "Bearer "+rawToken)
	recEvil := httptest.NewRecorder()
	srv.ServeHTTP(recEvil, reqEvil)
	if loc := recEvil.Header().Get("Location"); loc != "/inbox" {
		t.Fatalf("open redirect Location = %q, want /inbox", loc)
	}

	// Scenario 4: Explicit ?repo=service-b overrides ctx_repo=service-a cookie.
	reqSpecsOverride := httptest.NewRequest(http.MethodGet, "/specs?repo=service-b", nil)
	reqSpecsOverride.Header.Set("Authorization", "Bearer "+rawToken)
	reqSpecsOverride.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "service-a"})
	recSpecsOverride := httptest.NewRecorder()
	srv.ServeHTTP(recSpecsOverride, reqSpecsOverride)
	if recSpecsOverride.Code != http.StatusOK {
		t.Fatalf("GET /specs?repo=service-b status = %d", recSpecsOverride.Code)
	}
	bodyOverride := recSpecsOverride.Body.String()
	if !strings.Contains(bodyOverride, "Auth B") || strings.Contains(bodyOverride, "Auth A") {
		t.Fatalf("expected ?repo=service-b to override ctx_repo=service-a")
	}

	// Scenario 5: Cookie ctx_repo=service-a filters /tasks and selects service-a in sidebar switcher.
	reqTasks := httptest.NewRequest(http.MethodGet, "/tasks", nil)
	reqTasks.Header.Set("Authorization", "Bearer "+rawToken)
	reqTasks.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "service-a"})
	recTasks := httptest.NewRecorder()
	srv.ServeHTTP(recTasks, reqTasks)
	if recTasks.Code != http.StatusOK {
		t.Fatalf("GET /tasks status = %d", recTasks.Code)
	}
	bodyTasks := recTasks.Body.String()
	if !strings.Contains(bodyTasks, "Task Alpha Service A") || strings.Contains(bodyTasks, "Task Beta Service B") {
		t.Fatalf("expected /tasks with ctx_repo=service-a to show only Task Alpha")
	}
	if !strings.Contains(bodyTasks, `data-active-repo="service-a"`) {
		t.Fatalf("expected sidebar repo switcher to reflect active repo service-a")
	}

	// Scenario 6: /inbox and sidebar Входящие counter reflect only service-a.
	reqInbox := httptest.NewRequest(http.MethodGet, "/inbox", nil)
	reqInbox.Header.Set("Authorization", "Bearer "+rawToken)
	reqInbox.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "service-a"})
	recInbox := httptest.NewRecorder()
	srv.ServeHTTP(recInbox, reqInbox)
	if recInbox.Code != http.StatusOK {
		t.Fatalf("GET /inbox status = %d", recInbox.Code)
	}
	bodyInbox := recInbox.Body.String()
	if !strings.Contains(bodyInbox, "Checkpoint Alpha") || strings.Contains(bodyInbox, "Checkpoint Beta") {
		t.Fatalf("expected /inbox with ctx_repo=service-a to show only Checkpoint Alpha")
	}
	if !strings.Contains(bodyInbox, `id="ctx-nav-inbox"`) || !strings.Contains(bodyInbox, `data-count="1"`) {
		t.Fatalf("expected sidebar inbox badge count to be 1 for service-a")
	}

	// Scenario 7: /agents filters by ctx_repo=service-a.
	reqAgents := httptest.NewRequest(http.MethodGet, "/agents", nil)
	reqAgents.Header.Set("Authorization", "Bearer "+rawToken)
	reqAgents.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "service-a"})
	recAgents := httptest.NewRecorder()
	srv.ServeHTTP(recAgents, reqAgents)
	if recAgents.Code != http.StatusOK {
		t.Fatalf("GET /agents status = %d", recAgents.Code)
	}
	bodyAgents := recAgents.Body.String()
	if !strings.Contains(bodyAgents, "feat/alpha") || strings.Contains(bodyAgents, "feat/beta") {
		t.Fatalf("expected /agents with ctx_repo=service-a to show only feat/alpha")
	}

	// Scenario 8: All Repositories mode shows both tasks with compact repo badges.
	reqTasksAll := httptest.NewRequest(http.MethodGet, "/tasks", nil)
	reqTasksAll.Header.Set("Authorization", "Bearer "+rawToken)
	recTasksAll := httptest.NewRecorder()
	srv.ServeHTTP(recTasksAll, reqTasksAll)
	if recTasksAll.Code != http.StatusOK {
		t.Fatalf("GET /tasks (all) status = %d", recTasksAll.Code)
	}
	bodyTasksAll := recTasksAll.Body.String()
	for _, want := range []string{"Task Alpha Service A", "Task Beta Service B", `data-repo-badge="service-a"`, `data-repo-badge="service-b"`} {
		if !strings.Contains(bodyTasksAll, want) {
			t.Fatalf("expected %q in /tasks All Repositories mode", want)
		}
	}

	// Scenario 9: /team remains global even when ctx_repo=service-a is set.
	reqTeam := httptest.NewRequest(http.MethodGet, "/team", nil)
	reqTeam.Header.Set("Authorization", "Bearer "+rawToken)
	reqTeam.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "service-a"})
	recTeam := httptest.NewRecorder()
	srv.ServeHTTP(recTeam, reqTeam)
	if recTeam.Code != http.StatusOK {
		t.Fatalf("GET /team status = %d", recTeam.Code)
	}
	bodyTeam := recTeam.Body.String()
	if !strings.Contains(bodyTeam, "Dev One") || !strings.Contains(bodyTeam, "Dev Two") {
		t.Fatalf("expected /team to display all members globally")
	}
	if !strings.Contains(bodyTeam, `data-active-repo="service-a"`) {
		t.Fatalf("expected /team sidebar to still render repo switcher reflecting service-a")
	}
}

func TestWorkspaceSwitcherPersistenceAcrossPages(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	rawToken := "switcher-persist-token"
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-persist",
		Name:      "Persist Dev",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken(rawToken),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	for _, r := range []struct {
		id, proj string
	}{
		{"org-a/repo-1", "org-a"},
		{"org-a/repo-2", "org-a"},
		{"org-b/repo-3", "org-b"},
	} {
		if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
			RepoID:        r.id,
			ProjectID:     r.proj,
			DisplayName:   r.id,
			DefaultBranch: "main",
			Kind:          "service",
			Stack:         "go",
		}); err != nil {
			t.Fatalf("UpsertRepository(%s): %v", r.id, err)
		}
	}
	srv, _ := NewRouter(Dependencies{Repo: mem})

	pages := []string{"/tasks", "/proposals", "/specs", "/adrs", "/architecture"}
	scopes := []string{"project:org-a", "org-a/repo-1"}

	for _, scope := range scopes {
		form := url.Values{}
		form.Set("repo", scope)
		form.Set("return_to", "/tasks")
		reqPost := httptest.NewRequest(http.MethodPost, "/ui/repo", strings.NewReader(form.Encode()))
		reqPost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		reqPost.Header.Set("Authorization", "Bearer "+rawToken)
		recPost := httptest.NewRecorder()
		srv.ServeHTTP(recPost, reqPost)

		if recPost.Code != http.StatusSeeOther {
			t.Fatalf("POST /ui/repo (%s) status = %d, want 303", scope, recPost.Code)
		}
		var repoCookie *http.Cookie
		for _, c := range recPost.Result().Cookies() {
			if c.Name == RepoCookieName {
				repoCookie = c
				break
			}
		}
		if repoCookie == nil || repoCookie.Value != scope || repoCookie.Path != "/" {
			t.Fatalf("POST /ui/repo (%s) unexpected cookie: %+v", scope, repoCookie)
		}

		for _, path := range pages {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer "+rawToken)
			req.AddCookie(repoCookie)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s with scope %s status = %d, want 200", path, scope, rec.Code)
			}
			body := rec.Body.String()
			wantAttr := `data-active-repo="` + scope + `"`
			if !strings.Contains(body, wantAttr) {
				t.Fatalf("GET %s with scope %s missing %s in sidebar", path, scope, wantAttr)
			}
			if !strings.Contains(body, `data-auto-submit="true"`) {
				t.Fatalf("GET %s missing data-auto-submit=\"true\" on sidebar switcher form", path)
			}
			if path == "/specs" && strings.Contains(body, `id="specs-repo-tabs"`) {
				t.Fatalf("GET /specs should not render duplicate horizontal repo tabs")
			}
			if path == "/architecture" && strings.Contains(body, `aria-label="Фильтр по репозиторию"`) {
				t.Fatalf("GET /architecture should not render duplicate horizontal repo tabs")
			}
		}
	}
}
