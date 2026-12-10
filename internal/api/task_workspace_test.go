package api

import (
	"context"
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

func TestBuildActiveAgentLeaseViewsFromLeases(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	leases := []store.AgentLease{
		{
			WorktreeKey:     "feat/task-ws",
			TaskID:          "task-1",
			ActorID:         "dev-1",
			AgentKind:       "agy",
			SessionID:       "sess-1",
			Phase:           contracts.PhaseImplement,
			State:           store.AgentLeaseStateWaitingHuman,
			WaitingPageID:   "page-restr",
			ActivitySummary: "edit <script>alert(1)</script> thread.html",
			TaskProgress:    "2/5",
			HeartbeatAt:     now.Add(-30 * time.Second),
		},
	}
	actorNames := map[string]string{"dev-1": "Алексей"}

	// 1. Viewer with visible open page sees WaitingPagePath.
	visiblePages := []store.ActionPage{
		{ID: "page-restr", Status: store.ActionPageStatusOpen, CreatedBy: "dev-1", CreatedBySession: "sess-1"},
	}
	views, _ := buildActiveAgentLeaseViewsFromLeases(ctx, nil, nil, actorNames, visiblePages, leases, false)
	if len(views) != 1 {
		t.Fatalf("expected 1 view, got %d", len(views))
	}
	if views[0].WaitingPagePath != "/pages/page-restr" {
		t.Fatalf("expected waiting page path /pages/page-restr, got %q", views[0].WaitingPagePath)
	}
	if views[0].PhaseLabel != "Реализация" || views[0].StateLabel != "Ждет ответа" {
		t.Fatalf("unexpected phase/state labels: %+v", views[0])
	}
	if views[0].StatusNote != "" {
		t.Fatalf("expected empty status note when loadTaskMeta=false, got %q", views[0].StatusNote)
	}

	// 2. Viewer without page in visibleOpenPages must NOT receive WaitingPagePath.
	viewsHidden, _ := buildActiveAgentLeaseViewsFromLeases(ctx, nil, nil, actorNames, nil, leases, false)
	if len(viewsHidden) != 1 {
		t.Fatalf("expected 1 view, got %d", len(viewsHidden))
	}
	if viewsHidden[0].WaitingPagePath != "" {
		t.Fatalf("expected empty waiting page path for unauthorized viewer, got %q", viewsHidden[0].WaitingPagePath)
	}
}

func TestBuildThreadPipelineStepsAndNormalizeViewFilter(t *testing.T) {
	if got := normalizeThreadViewFilter(""); got != "all" {
		t.Fatalf("expected all for empty, got %q", got)
	}
	if got := normalizeThreadViewFilter("DOCS"); got != "docs" {
		t.Fatalf("expected docs, got %q", got)
	}
	if got := normalizeThreadViewFilter(" messages "); got != "messages" {
		t.Fatalf("expected messages, got %q", got)
	}
	if got := normalizeThreadViewFilter("unknown"); got != "all" {
		t.Fatalf("expected all for unknown, got %q", got)
	}

	assertStates := func(name string, steps []threadPipelineStepView, want [4]string) {
		t.Helper()
		if len(steps) != 4 {
			t.Fatalf("%s: expected 4 steps, got %d", name, len(steps))
		}
		for i, w := range want {
			if steps[i].State != w {
				t.Fatalf("%s: step %d (%s) expected %q, got %q", name, i, steps[i].Key, w, steps[i].State)
			}
		}
	}

	assertStates("todo", buildThreadPipelineSteps(contracts.TaskStatusTodo, false, nil), [4]string{"current", "upcoming", "upcoming", "upcoming"})
	assertStates("in_progress_no_lease", buildThreadPipelineSteps(contracts.TaskStatusInProgress, false, nil), [4]string{"done", "current", "upcoming", "upcoming"})
	assertStates("in_progress_lease_spec", buildThreadPipelineSteps(contracts.TaskStatusInProgress, false, []activeAgentLeaseView{{Phase: "spec"}}), [4]string{"current", "upcoming", "upcoming", "upcoming"})
	assertStates("in_progress_lease_implement", buildThreadPipelineSteps(contracts.TaskStatusInProgress, false, []activeAgentLeaseView{{Phase: "implement"}}), [4]string{"done", "current", "upcoming", "upcoming"})
	assertStates("in_progress_lease_review", buildThreadPipelineSteps(contracts.TaskStatusInProgress, false, []activeAgentLeaseView{{Phase: "review"}}), [4]string{"done", "done", "current", "upcoming"})
	assertStates("pending_review_overrides_lease", buildThreadPipelineSteps(contracts.TaskStatusInProgress, true, []activeAgentLeaseView{{Phase: "implement"}}), [4]string{"done", "done", "current", "upcoming"})
	assertStates("in_review", buildThreadPipelineSteps(contracts.TaskStatusInReview, false, nil), [4]string{"done", "done", "current", "upcoming"})
	assertStates("done", buildThreadPipelineSteps(contracts.TaskStatusDone, false, nil), [4]string{"done", "done", "done", "done"})
	assertStates("archived", buildThreadPipelineSteps(contracts.TaskStatusArchived, false, nil), [4]string{"done", "done", "done", "done"})
}

func TestTaskThreadPipelineAndActiveAgentStripAndACL(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Александр", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Мария", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Тимлид", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Рабочее пространство задачи",
		Description:     "Описание задачи",
		TicketKey:       "SDD-42",
		Status:          contracts.TaskStatusInProgress,
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Open restricted page visible to dev-1 and admin-1, NOT visible to dev-2.
	restrictedPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		CreatedBySession: "sess-ws-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Секретный чекпоинт для лида",
		BodyMarkdown:     "Приватное тело страницы",
		Mode:             store.ActionPageModeConfirm,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Принять"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Active unexpired lease bound to task.ID with XSS payload in activity_summary.
	_, err = repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "feat/task-ws",
		TaskID:          task.ID,
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-ws-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWorking,
		ActivitySummary: "edit <script>alert(1)</script> thread.html",
		TaskProgress:    "2/5",
	}, 5*time.Minute, false, false)
	if err != nil {
		t.Fatal(err)
	}

	getHTML := func(path string, cookie *http.Cookie) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(raw)
	}

	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	dev2Cookie, _ := loginCookieSession(t, ts.URL, "dev2-tok")

	// Scenario 1: pipeline + active agent strip with HTML escaping.
	code, htmlDev1 := getHTML("/tasks/"+task.ID, dev1Cookie)
	if code != http.StatusOK {
		t.Fatalf("expected 200 for dev-1, got %d", code)
	}
	for _, want := range []string{
		`id="task-status-header"`,
		`Спецификация`,
		`aria-current="step"`,
		`Реализация`,
		`Ревью`,
		`Завершена`,
		`id="task-active-agent"`,
		`Александр`,
		`feat/task-ws`,
		`2/5`,
		`UTC"`,
		`edit &lt;script&gt;alert(1)&lt;/script&gt; thread.html`,
	} {
		if !strings.Contains(htmlDev1, want) {
			t.Fatalf("expected %q in dev-1 /tasks/{id}:\n%s", want, htmlDev1)
		}
	}
	if strings.Contains(htmlDev1, "<script>alert(1)</script>") {
		t.Fatalf("raw script tag leaked in activity_summary:\n%s", htmlDev1)
	}

	// Scenario 2: strict ACL on /pages/{id} waiting link in active agent badge.
	_, err = repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:   "feat/task-ws",
		TaskID:        task.ID,
		ActorID:       "dev-1",
		AgentKind:     "agy",
		SessionID:     "sess-ws-1",
		Phase:         contracts.PhaseImplement,
		State:         store.AgentLeaseStateWaitingHuman,
		WaitingPageID: restrictedPage.ID,
	}, 5*time.Minute, false, false)
	if err != nil {
		t.Fatal(err)
	}

	_, htmlDev1Wait := getHTML("/tasks/"+task.ID, dev1Cookie)
	if !strings.Contains(htmlDev1Wait, "/pages/"+restrictedPage.ID) {
		t.Fatalf("expected dev-1 to see /pages/%s link in #task-active-agent:\n%s", restrictedPage.ID, htmlDev1Wait)
	}

	codeDev2, htmlDev2Wait := getHTML("/tasks/"+task.ID, dev2Cookie)
	if codeDev2 != http.StatusOK {
		t.Fatalf("expected 200 for dev-2, got %d", codeDev2)
	}
	if !strings.Contains(htmlDev2Wait, `id="task-active-agent"`) || !strings.Contains(htmlDev2Wait, "feat/task-ws") {
		t.Fatalf("expected dev-2 to see active agent status:\n%s", htmlDev2Wait)
	}
	if strings.Contains(htmlDev2Wait, restrictedPage.ID) || strings.Contains(htmlDev2Wait, restrictedPage.Title) || strings.Contains(htmlDev2Wait, "Приватное тело страницы") {
		t.Fatalf("restricted waiting page leaked to dev-2:\n%s", htmlDev2Wait)
	}
}

func TestTaskThreadViewFilterHTMXFallbackAndACL(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Александр", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Мария", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Фильтр ленты задачи",
		TicketKey: "SDD-43",
		Status:    contracts.TaskStatusInProgress,
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1 team page.
	_, _, err = repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Командный чекпоинт",
		BodyMarkdown: "Публичное содержимое документа",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1 restricted page (only dev-1).
	_, _, err = repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceRestricted,
		Title:            "Приватный документ dev-1",
		BodyMarkdown:     "Скрытый текст документа",
		Mode:             store.ActionPageModeConfirm,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1 handoff.
	_, _, err = repo.CreateTaskHandoff(ctx, store.TaskHandoff{
		TaskID:      task.ID,
		FromActorID: "dev-1",
		ToActorID:   "dev-2",
		Summary:     "Передача задачи на проверку",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1 decision_note (team), 1 question (team), 1 restricted message (only dev-1).
	_, _, err = repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorHuman,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindDecisionNote,
		BodyMarkdown:  "Зафиксированное решение по задаче",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorHuman,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindQuestion,
		BodyMarkdown:  "Обычный вопрос в переписке",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    "dev-1",
		RecipientActorID: "dev-1",
		AuthorKind:       store.TaskMessageAuthorHuman,
		Audience:         store.AudienceRestricted,
		Kind:             store.TaskMessageKindReply,
		BodyMarkdown:     "Приватная заметка только для dev-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	getHTML := func(path string, cookie *http.Cookie) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(raw)
	}

	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	dev2Cookie, _ := loginCookieSession(t, ts.URL, "dev2-tok")

	assertReplyBoxOutsideLiveRegion := func(t *testing.T, html string) {
		t.Helper()
		liveIdx := strings.Index(html, `id="task-live-region"`)
		replyIdx := strings.Index(html, `id="reply-box"`)
		if liveIdx < 0 || replyIdx < 0 {
			t.Fatalf("missing #task-live-region (%d) or #reply-box (%d)", liveIdx, replyIdx)
		}
		if replyIdx < liveIdx {
			t.Fatalf("#reply-box must appear after #task-live-region")
		}
		between := html[liveIdx:replyIdx]
		if !strings.Contains(between, "</div>") {
			t.Fatalf("expected #task-live-region to close before #reply-box")
		}
		// Ensure #reply-box is NOT nested inside #task-live-region by checking div depth.
		// liveIdx points after "<div ", so starting depth is 1.
		depth := 1
		s := between
		for len(s) > 0 {
			openIdx := strings.Index(s, "<div")
			closeIdx := strings.Index(s, "</div>")
			if openIdx >= 0 && (closeIdx < 0 || openIdx < closeIdx) {
				depth++
				s = s[openIdx+4:]
			} else if closeIdx >= 0 {
				depth--
				s = s[closeIdx+6:]
			} else {
				break
			}
		}
		if depth != 0 {
			t.Fatalf("expected #task-live-region div depth 0 before #reply-box, got %d", depth)
		}
	}

	// Scenario 3: dev-1 checks all, docs, messages, unknown.
	_, htmlAll := getHTML("/tasks/"+task.ID, dev1Cookie)
	for _, want := range []string{
		`id="task-live-region" data-task-id="` + task.ID + `" data-view="all"`,
		`id="task-view-tabs"`,
		`hx-boost="true"`,
		`hx-target="#task-live-region"`,
		`hx-select="#task-live-region"`,
		`hx-swap="outerHTML"`,
		`hx-push-url="true"`,
		`Документы и решения <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">4</span>`, // 2 pages + 1 handoff + 1 decision_note
		`Переписка <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">3</span>`,           // 3 visible messages for dev-1
		`id="task-handoffs"`,
		`data-timeline-kind="checkpoint"`,
		`id="task-messages"`,
	} {
		if !strings.Contains(htmlAll, want) {
			t.Fatalf("expected %q in view=all:\n%s", want, htmlAll)
		}
	}
	assertReplyBoxOutsideLiveRegion(t, htmlAll)

	_, htmlDocs := getHTML("/tasks/"+task.ID+"?view=docs", dev1Cookie)
	for _, want := range []string{
		`data-view="docs"`,
		`id="task-handoffs"`,
		`data-timeline-kind="checkpoint"`,
		`id="task-messages"`,
		`Зафиксированное решение по задаче`,
		`href="/tasks/` + task.ID + `?view=messages#task-messages"`,
	} {
		if !strings.Contains(htmlDocs, want) {
			t.Fatalf("expected %q in view=docs:\n%s", want, htmlDocs)
		}
	}
	if strings.Contains(htmlDocs, "Обычный вопрос в переписке") {
		t.Fatalf("view=docs must not render regular questions:\n%s", htmlDocs)
	}
	assertReplyBoxOutsideLiveRegion(t, htmlDocs)

	_, htmlMsgs := getHTML("/tasks/"+task.ID+"?view=messages", dev1Cookie)
	if !strings.Contains(htmlMsgs, `data-view="messages"`) || !strings.Contains(htmlMsgs, `id="task-messages"`) || !strings.Contains(htmlMsgs, "Обычный вопрос в переписке") || !strings.Contains(htmlMsgs, `href="/tasks/`+task.ID+`?view=docs"`) {
		t.Fatalf("expected #task-messages in view=messages:\n%s", htmlMsgs)
	}
	if strings.Contains(htmlMsgs, `id="task-handoffs"`) || strings.Contains(htmlMsgs, `data-timeline-kind="checkpoint"`) {
		t.Fatalf("view=messages must not render #task-handoffs or checkpoint items:\n%s", htmlMsgs)
	}
	assertReplyBoxOutsideLiveRegion(t, htmlMsgs)

	_, htmlUnknown := getHTML("/tasks/"+task.ID+"?view=unknown", dev1Cookie)
	if !strings.Contains(htmlUnknown, `data-view="all"`) || !strings.Contains(htmlUnknown, `data-timeline-kind="checkpoint"`) || !strings.Contains(htmlUnknown, `id="task-messages"`) {
		t.Fatalf("view=unknown must fall back to view=all:\n%s", htmlUnknown)
	}
	assertReplyBoxOutsideLiveRegion(t, htmlUnknown)

	// Scenario 4: dev-2 sees ACL-filtered counts (3 docs: 1 team page + 1 handoff + 1 team decision_note; 2 messages: decision_note + question) and NO restricted content.
	_, htmlDev2Docs := getHTML("/tasks/"+task.ID+"?view=docs", dev2Cookie)
	if !strings.Contains(htmlDev2Docs, `Документы и решения <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">3</span>`) || !strings.Contains(htmlDev2Docs, `Переписка <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">2</span>`) {
		t.Fatalf("expected ACL-filtered tab counts (3 docs, 2 messages) for dev-2:\n%s", htmlDev2Docs)
	}
	if strings.Contains(htmlDev2Docs, "Приватный документ dev-1") || strings.Contains(htmlDev2Docs, "Скрытый текст документа") {
		t.Fatalf("restricted document leaked to dev-2 in view=docs:\n%s", htmlDev2Docs)
	}

	_, htmlDev2Msgs := getHTML("/tasks/"+task.ID+"?view=messages", dev2Cookie)
	if !strings.Contains(htmlDev2Msgs, `Переписка <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">2</span>`) {
		t.Fatalf("expected ACL-filtered message count (2) for dev-2:\n%s", htmlDev2Msgs)
	}
	if strings.Contains(htmlDev2Msgs, "Приватная заметка только для dev-1") {
		t.Fatalf("restricted message leaked to dev-2 in view=messages:\n%s", htmlDev2Msgs)
	}

	// Empty state in view=docs when task has no docs/handoffs/decisions/pending review.
	emptyTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Пустая задача без документов",
		Status:    contracts.TaskStatusTodo,
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, htmlEmptyDocs := getHTML("/tasks/"+emptyTask.ID+"?view=docs", dev1Cookie)
	if !strings.Contains(htmlEmptyDocs, "Показать всю ленту") || !strings.Contains(htmlEmptyDocs, `href="/tasks/`+emptyTask.ID+`"`) {
		t.Fatalf("expected empty state with link to view=all in empty view=docs:\n%s", htmlEmptyDocs)
	}
}

func TestThreadLiveRefreshAndUIEnhanceAsset(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Александр", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Живой SSE soft-refresh треда",
		TicketKey: "SDD-44",
		Status:    contracts.TaskStatusInProgress,
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks/"+task.ID+"?view=all", nil)
	req.AddCookie(dev1Cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rawHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	html := string(rawHTML)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on GET /tasks/{id}?view=all, got %d", resp.StatusCode)
	}

	for _, want := range []string{
		`id="task-status-header"`,
		`id="task-live-region" data-task-id="` + task.ID + `" data-view="all"`,
		`id="reply-box"`,
		uiAssets.uiEnhance.path,
		uiAssets.styles.path,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("expected %q in GET /tasks/{id}?view=all:\n%s", want, html)
		}
	}

	// Verify versioned ui_enhance.js asset contains /tasks/ soft-refresh, focus isolation, #task-status-header sync, and silent events.
	jsResp, err := http.Get(ts.URL + uiAssets.uiEnhance.path)
	if err != nil {
		t.Fatal(err)
	}
	rawJS, _ := io.ReadAll(jsResp.Body)
	jsResp.Body.Close()
	js := string(rawJS)
	if jsResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on %s, got %d", uiAssets.uiEnhance.path, jsResp.StatusCode)
	}
	for _, want := range []string{
		`window.location.pathname.startsWith("/tasks/")`,
		`"#task-live-region"`,
		`function canAutoSoftRefresh(targetSelector)`,
		`if (targetSelector !== "#task-live-region") return false;`,
		`targetEl.contains(active)`,
		`doc.getElementById("task-live-region")`,
		`nextTaskID === curTaskID`,
		`doc.getElementById("task-status-header")`,
		`document.importNode(nextTaskHeader, true)`,
		`xhr.status >= 200 && xhr.status < 300`,
		`form[data-thread-composer]`,
		`case "action_page.closed":`,
		`case "task_handoff_updated":`,
		`case "agent_lease.updated":`,
		`silent: true`,
		`eventTaskID !== currentTaskID`,
		`if (forceToast || epochMismatch)`,
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("expected %q in %s", want, uiAssets.uiEnhance.path)
		}
	}
	if strings.Contains(js, "innerHTML") {
		t.Fatalf("ui_enhance.js must not use innerHTML")
	}

	// Verify versioned styles.css asset contains pipeline and active agent strip rules.
	cssResp, err := http.Get(ts.URL + uiAssets.styles.path)
	if err != nil {
		t.Fatal(err)
	}
	rawCSS, _ := io.ReadAll(cssResp.Body)
	cssResp.Body.Close()
	css := string(rawCSS)
	if cssResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on %s, got %d", uiAssets.styles.path, cssResp.StatusCode)
	}
	for _, want := range []string{
		`.ctx-shell`,
		`.ctx-sidebar`,
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("expected %q in %s", want, uiAssets.styles.path)
		}
	}
}
