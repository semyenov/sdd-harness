package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAgentLeaseActivityAPIAndFailClosed(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	doJSON := func(baseURL, method, path, token string, hdrs map[string]string, body any) (int, []byte) {
		var r io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			r = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, baseURL+path, r)
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}

	hdrs := map[string]string{
		HeaderExecutorKind: "agent",
		HeaderAgentKind:    "agy",
		HeaderAgentSession: "sess-act-1",
	}

	// 1. Первый heartbeat сохраняет activity_summary и task_progress.
	code, raw := doJSON(ts.URL, http.MethodPost, "/api/v1/leases/heartbeat", "dev1-tok", hdrs, map[string]any{
		"worktree_key":     "sdd-harness/feat/demo",
		"phase":            "implement",
		"state":            "working",
		"activity_summary": "edit_file internal/api/server.go",
		"task_progress":    "2/6",
	})
	if code != http.StatusOK {
		t.Fatalf("expected 200 on first heartbeat, got %d: %s", code, string(raw))
	}
	if !strings.Contains(string(raw), `"activity_summary":"edit_file internal/api/server.go"`) ||
		!strings.Contains(string(raw), `"task_progress":"2/6"`) {
		t.Fatalf("expected activity_summary and task_progress in response, got %s", string(raw))
	}

	// 2. Повторный heartbeat от старого клиента того же владельца без полей сохраняет прежние значения.
	code, raw = doJSON(ts.URL, http.MethodPost, "/api/v1/leases/heartbeat", "dev1-tok", hdrs, map[string]any{
		"worktree_key": "sdd-harness/feat/demo",
		"phase":        "implement",
		"state":        "working",
	})
	if code != http.StatusOK {
		t.Fatalf("expected 200 on legacy client heartbeat, got %d: %s", code, string(raw))
	}
	if !strings.Contains(string(raw), `"activity_summary":"edit_file internal/api/server.go"`) ||
		!strings.Contains(string(raw), `"task_progress":"2/6"`) {
		t.Fatalf("expected preserved activity_summary/task_progress, got %s", string(raw))
	}

	// 3. Fail-closed 422 при PII/секрете в activity_summary и при невалидном task_progress; БД не меняется.
	for _, badBody := range []map[string]any{
		{
			"worktree_key":     "sdd-harness/feat/demo",
			"activity_summary": "edit_file contact user@example.com",
		},
		{
			"worktree_key":     "sdd-harness/feat/demo",
			"activity_summary": "edit_file contact user\x00@example.com",
		},
		{
			"worktree_key":     "sdd-harness/feat/demo",
			"activity_summary": "run_command ghp_1234567890abcdefghijklmnopqrstuv1234",
		},
		{
			"worktree_key":     "sdd-harness/feat/demo",
			"activity_summary": "run_command ghp_\x001234567890abcdefghijklmnopqrstuv1234",
		},
		{
			"worktree_key":  "sdd-harness/feat/demo",
			"task_progress": "invalid",
		},
		{
			"worktree_key":  "sdd-harness/feat/demo",
			"task_progress": "7/3",
		},
	} {
		code, raw = doJSON(ts.URL, http.MethodPost, "/api/v1/leases/heartbeat", "dev1-tok", hdrs, badBody)
		if code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for bad payload %+v, got %d: %s", badBody, code, string(raw))
		}
	}
	stored, err := repo.GetAgentLease(ctx, "sdd-harness/feat/demo")
	if err != nil || stored.ActivitySummary != "edit_file internal/api/server.go" || stored.TaskProgress != "2/6" {
		t.Fatalf("expected DB unchanged after 422 rejections, got lease=%+v err=%v", stored, err)
	}

	// 4. Недоступность сканера -> fail-closed 503 Service Unavailable.
	routerNoScanner, _ := NewRouter(Dependencies{Repo: repo, Scanner: nil})
	tsNoScanner := httptest.NewServer(routerNoScanner)
	defer tsNoScanner.Close()
	code, raw = doJSON(tsNoScanner.URL, http.MethodPost, "/api/v1/leases/heartbeat", "dev1-tok", hdrs, map[string]any{
		"worktree_key":     "sdd-harness/feat/demo",
		"activity_summary": "run_command go test",
	})
	if code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when scanner unavailable, got %d: %s", code, string(raw))
	}

	// 5. Release очищает activity_summary и task_progress.
	code, raw = doJSON(ts.URL, http.MethodPost, "/api/v1/leases/release", "dev1-tok", nil, map[string]any{
		"worktree_key": "sdd-harness/feat/demo",
	})
	if code != http.StatusOK {
		t.Fatalf("expected 200 on release, got %d: %s", code, string(raw))
	}
	released, err := repo.GetAgentLease(ctx, "sdd-harness/feat/demo")
	if err != nil || released.ActivitySummary != "" || released.TaskProgress != "" {
		t.Fatalf("expected cleared activity/progress after release, got %+v err=%v", released, err)
	}
}

func TestAgentLeaseLiveActivityUIAndACL(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Developer 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	getHTML := func(path string, cookie *http.Cookie) string {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, resp.StatusCode)
		}
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}

	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	dev2Cookie, _ := loginCookieSession(t, ts.URL, "dev2-tok")

	// Создаем задачу T1 (SDD-42, "Улучшить статус агентов").
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Улучшить статус агентов",
		TicketKey:       "SDD-42",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Командная L0-заметка status_note.
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  "Завершаю миграцию agent_leases",
	}, nil); err != nil {
		t.Fatal(err)
	}

	// Активный lease dev-1 в фазе implement.
	lease, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/agent-live-activity-ui",
		TaskID:          task.ID,
		RepoName:        "sdd-harness",
		Branch:          "feat/agent-live-activity-ui",
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-ui-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWorking,
		ActivitySummary: "edit_file internal/api/agent_leases.go",
		TaskProgress:    "2/6",
	}, 120*time.Second, false, false)
	if err != nil {
		t.Fatal(err)
	}
	expectedUTC := lease.HeartbeatAt.UTC().Format("15:04:05 UTC")

	// Scenario 1: /inbox и /tasks без .tg-agents-strip, с живым #tg-nav-agents; /agents рендерит полную карточку агента.
	for _, path := range []string{"/inbox", "/tasks"} {
		html := getHTML(path, dev1Cookie)
		for _, want := range []string{
			`id="tg-nav-agents"`,
			`href="/agents"`,
			`data-count="1"`,
			`data-agents-state="working"`,
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("GET %s missing %q", path, want)
			}
		}
		for _, forbid := range []string{`class="tg-agents-strip"`, `<details class="tg-agents-details"`} {
			if strings.Contains(html, forbid) {
				t.Fatalf("GET %s must not contain %q", path, forbid)
			}
		}
	}
	agentsHTML := getHTML("/agents", dev1Cookie)
	for _, want := range []string{
		`id="tg-nav-agents"`,
		`data-count="1"`,
		`data-agents-state="working"`,
		"Developer 1",
		"Агент · agy",
		"Реализация",
		"SDD-42",
		"Улучшить статус агентов",
		"2/6",
		`<progress class="tg-agent-progress-bar" value="2" max="6"`,
		"edit_file internal/api/agent_leases.go",
		"Завершаю миграцию agent_leases",
		`title="` + expectedUTC + `"`,
		"/t/" + task.ID,
		"Освободить",
	} {
		if !strings.Contains(agentsHTML, want) {
			t.Fatalf("GET /agents missing %q", want)
		}
	}
	if strings.Contains(agentsHTML, "phase=implement") {
		t.Fatalf("GET /agents must not contain raw phase=implement")
	}
	if strings.Contains(agentsHTML, `<details`) {
		t.Fatalf("GET /agents must not render collapsed details")
	}

	// Scenario 3: карточка задачи на /tasks содержит прогресс 3/5 и активность run_command go test.
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/agent-live-activity-ui",
		TaskID:          task.ID,
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-ui-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWorking,
		ActivitySummary: "run_command go test",
		TaskProgress:    "3/5",
	}, 120*time.Second, false, false); err != nil {
		t.Fatal(err)
	}
	tasksHTML := getHTML("/tasks", dev1Cookie)
	idxCard := strings.Index(tasksHTML, `id="tasks-list-wrap"`)
	if idxCard < 0 {
		t.Fatalf("missing tasks-list-wrap in /tasks")
	}
	cardsSection := tasksHTML[idxCard:]
	if !strings.Contains(cardsSection, "3/5") || !strings.Contains(cardsSection, "run_command go test") {
		t.Fatalf("expected task card on /tasks to include progress 3/5 and activity 'run_command go test'")
	}

	// Scenario 2: строгая ACL-фильтрация restricted status_note и restricted waiting_page_id.
	restrPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "agy",
		CreatedBySession: "sess-ui-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Приватный гейт",
		BodyMarkdown:     "Скрытая страница только для dev-1 и admin-1.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Более свежая restricted заметка status_note (видна dev-1 и admin-1, скрыта от dev-2).
	time.Sleep(5 * time.Millisecond)
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       store.TaskMessageAuthorAgent,
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Kind:             store.TaskMessageKindStatusNote,
		BodyMarkdown:     "Приватный статус только для dev-1",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/agent-live-activity-ui",
		TaskID:          task.ID,
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-ui-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWaitingHuman,
		WaitingPageID:   restrPage.ID,
		ConflictSummary: "file overlap conflict",
	}, 120*time.Second, false, false); err != nil {
		t.Fatal(err)
	}

	dev1AgentsHTML := getHTML("/agents", dev1Cookie)
	if !strings.Contains(dev1AgentsHTML, "/p/"+restrPage.ID) {
		t.Fatalf("dev-1 must see /p/%s on /agents", restrPage.ID)
	}
	if !strings.Contains(dev1AgentsHTML, "Приватный статус только для dev-1") {
		t.Fatalf("dev-1 must see restricted status_note on /agents")
	}
	if !strings.Contains(dev1AgentsHTML, "Освободить") {
		t.Fatalf("dev-1 must see release button on /agents")
	}

	for _, path := range []string{"/agents", "/inbox", "/tasks"} {
		dev2HTML := getHTML(path, dev2Cookie)
		if strings.Contains(dev2HTML, "/p/"+restrPage.ID) {
			t.Fatalf("dev-2 must NOT see restricted /p/%s on %s", restrPage.ID, path)
		}
		if strings.Contains(dev2HTML, "Приватный статус только для dev-1") {
			t.Fatalf("dev-2 must NOT see restricted status_note on %s", path)
		}
		if strings.Contains(dev2HTML, "Освободить") {
			t.Fatalf("dev-2 must NOT see release button for dev-1 lease on %s", path)
		}
	}

	// Проверка строгого ограничения длины StatusNote <= 140 рун (включая "...").
	longNote := strings.Repeat("а", 180)
	truncated := truncateMaxRunes(longNote, 140)
	if len([]rune(truncated)) > 140 || !strings.HasSuffix(truncated, "...") {
		t.Fatalf("expected truncated status note <= 140 runes with ellipsis, got len=%d val=%q", len([]rune(truncated)), truncated)
	}
}
