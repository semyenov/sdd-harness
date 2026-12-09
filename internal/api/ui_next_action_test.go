package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestResolveNextActionPriorityAndDefaults(t *testing.T) {
	if got := resolveNextAction(nextActionInput{TaskPath: "/tasks/task-1"}); got != nil {
		t.Fatalf("expected nil when no action triggers, got %+v", got)
	}

	// Open review/checkpoint has highest priority over handoff and conflict.
	got := resolveNextAction(nextActionInput{
		TaskPath:        "/tasks/task-1",
		WaitingPagePath: "/pages/page-1",
		HasOpenHandoff:  true,
		HasConflict:     true,
	})
	if got == nil || got.Kind != "review" || got.Label != "Ждет ревью -> открыть чекпоинт" || got.Href != "/pages/page-1" {
		t.Fatalf("unexpected review next action: %+v", got)
	}

	// Open handoff takes priority over conflict.
	got = resolveNextAction(nextActionInput{
		TaskPath:       "/tasks/task-1",
		HasOpenHandoff: true,
		HasConflict:    true,
	})
	if got == nil || got.Kind != "handoff" || got.Label != "Ждет принятия -> открыть передачу" || got.Href != "/tasks/task-1#task-handoffs" {
		t.Fatalf("unexpected handoff next action: %+v", got)
	}

	// Custom handoff anchor is respected.
	got = resolveNextAction(nextActionInput{
		TaskPath:       "/tasks/task-1",
		HasOpenHandoff: true,
		HandoffPath:    "#task-handoffs",
	})
	if got == nil || got.Href != "#task-handoffs" {
		t.Fatalf("expected #task-handoffs, got %+v", got)
	}

	// File conflict links to task thread when TaskPath is present.
	got = resolveNextAction(nextActionInput{
		TaskPath:    "/tasks/task-1",
		HasConflict: true,
	})
	if got == nil || got.Kind != "conflict" || got.Tone != "danger" || got.Label != "Конфликт файлов -> открыть задачу" || got.Href != "/tasks/task-1" {
		t.Fatalf("unexpected conflict next action: %+v", got)
	}
}

func TestUINextActionThreadAndAgentsScenarios(t *testing.T) {
	ctx := context.Background()
	ts, mem, adminToken := newSimplifyWebUITestServer(t)

	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Developer One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-next-dev1"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-2",
		Name:      "Developer Two",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-next-dev2"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}

	adminCookie, _ := actorLoginCookieSession(t, ts, adminToken)
	dev2Cookie, _ := actorLoginCookieSession(t, ts, "tok-next-dev2")
	adminCookies := []*http.Cookie{adminCookie}
	dev2Cookies := []*http.Cookie{dev2Cookie}

	// Scenario 1: Open checkpoint shows review next action on both /tasks/{id} and /agents, respecting ACL.
	reviewTask, err := mem.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Review Next Action Task",
		TicketKey: "SDD-201",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	openPage, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		TaskID:           reviewTask.ID,
		CreatedBy:        "dev-1",
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "agy",
		CreatedBySession: "sess-review-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Checkpoint Review",
		BodyMarkdown:     "Review body.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:   "sdd-harness/feat/next-review",
		TaskID:        reviewTask.ID,
		RepoName:      "sdd-harness",
		Branch:        "feat/next-review",
		ActorID:       "dev-1",
		AgentKind:     "agy",
		SessionID:     "sess-review-1",
		Phase:         contracts.PhaseReview,
		State:         store.AgentLeaseStateWaitingHuman,
		WaitingPageID: openPage.ID,
	}, 30*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}

	// Scenario 2: Open handoff shows acceptance next action on both /tasks/{id} and /agents.
	handoffTask, err := mem.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Handoff Next Action Task",
		TicketKey: "SDD-202",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mem.CreateTaskHandoff(ctx, store.TaskHandoff{
		TaskID:           handoffTask.ID,
		FromActorID:      "dev-1",
		FromExecutorKind: contracts.ExecutorAgent,
		FromAgentKind:    "codex",
		ToActorID:        "admin-1",
		Capability:       "ui-next-action",
		Summary:          "Transferring task to reviewer",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/feat/next-handoff",
		TaskID:      handoffTask.ID,
		RepoName:    "sdd-harness",
		Branch:      "feat/next-handoff",
		ActorID:     "dev-1",
		AgentKind:   "codex",
		SessionID:   "sess-handoff-1",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 30*time.Minute, false, true); err != nil {
		t.Fatal(err)
	}

	// Scenario 3: File conflict shows conflict next action on both /tasks/{id} and /agents.
	conflictTask, err := mem.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Conflict Next Action Task",
		TicketKey: "SDD-203",
		CreatedBy: "admin-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/next-conflict",
		TaskID:          conflictTask.ID,
		RepoName:        "sdd-harness",
		Branch:          "feat/next-conflict",
		ActorID:         "admin-1",
		AgentKind:       "agy",
		SessionID:       "sess-conflict-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWorking,
		ConflictSummary: "overlap in internal/api/thread_page.go",
	}, 30*time.Minute, false, true); err != nil {
		t.Fatal(err)
	}

	// Check /tasks/{reviewTask} for admin (allowed) and dev-2 (restricted).
	code, _, reviewThreadAdmin := editorialGetHTML(t, ts, "/tasks/"+reviewTask.ID, adminCookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks/reviewTask status=%d", code)
	}
	for _, want := range []string{
		`id="task-next-action"`,
		`data-next-action-kind="review"`,
		`href="/pages/` + openPage.ID + `"`,
		`Ждет ревью -&gt; открыть чекпоинт`,
	} {
		if !strings.Contains(reviewThreadAdmin, want) {
			t.Fatalf("admin GET /tasks/reviewTask missing %q", want)
		}
	}

	code, _, reviewThreadDev2 := editorialGetHTML(t, ts, "/tasks/"+reviewTask.ID, dev2Cookies)
	if code != http.StatusOK {
		t.Fatalf("dev2 GET /tasks/reviewTask status=%d", code)
	}
	if strings.Contains(reviewThreadDev2, "/pages/"+openPage.ID) {
		t.Fatalf("dev2 must not receive restricted /pages/%s next-action link on /tasks/{id}", openPage.ID)
	}

	// Check /tasks/{handoffTask} in default and messages view.
	code, _, handoffThread := editorialGetHTML(t, ts, "/tasks/"+handoffTask.ID, adminCookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks/handoffTask status=%d", code)
	}
	for _, want := range []string{
		`data-next-action-kind="handoff"`,
		`href="#task-handoffs"`,
		`Ждет принятия -&gt; открыть передачу`,
	} {
		if !strings.Contains(handoffThread, want) {
			t.Fatalf("GET /tasks/handoffTask missing %q", want)
		}
	}
	code, _, handoffMessagesThread := editorialGetHTML(t, ts, "/tasks/"+handoffTask.ID+"?view=messages", adminCookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks/handoffTask?view=messages status=%d", code)
	}
	if !strings.Contains(handoffMessagesThread, `href="/tasks/`+handoffTask.ID+`?view=docs#task-handoffs"`) {
		t.Fatalf("GET /tasks/handoffTask?view=messages must link handoff next action to docs view anchor")
	}

	// Check /tasks/{conflictTask}.
	code, _, conflictThread := editorialGetHTML(t, ts, "/tasks/"+conflictTask.ID, adminCookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks/conflictTask status=%d", code)
	}
	for _, want := range []string{
		`data-next-action-kind="conflict"`,
		`href="/tasks/` + conflictTask.ID + `"`,
		`Конфликт файлов -&gt; открыть задачу`,
	} {
		if !strings.Contains(conflictThread, want) {
			t.Fatalf("GET /tasks/conflictTask missing %q", want)
		}
	}

	// Check /agents for admin: all three next-action variants present with direct links and no inline style.
	code, _, agentsAdmin := editorialGetHTML(t, ts, "/agents", adminCookies)
	if code != http.StatusOK {
		t.Fatalf("admin GET /agents status=%d", code)
	}
	for _, want := range []string{
		`data-next-action-kind="review"`,
		`href="/pages/` + openPage.ID + `"`,
		`Ждет ревью -&gt; открыть чекпоинт`,
		`data-next-action-kind="handoff"`,
		`href="/tasks/` + handoffTask.ID + `#task-handoffs"`,
		`Ждет принятия -&gt; открыть передачу`,
		`data-next-action-kind="conflict"`,
		`href="/tasks/` + conflictTask.ID + `"`,
		`Конфликт файлов -&gt; открыть задачу`,
	} {
		if !strings.Contains(agentsAdmin, want) {
			t.Fatalf("admin GET /agents missing %q", want)
		}
	}
	if strings.Contains(agentsAdmin, `style="`) {
		t.Fatalf("GET /agents must not emit inline style attributes")
	}

	// Check /agents for dev-2: restricted /pages/{id} next-action link must not leak.
	code, _, agentsDev2 := editorialGetHTML(t, ts, "/agents", dev2Cookies)
	if code != http.StatusOK {
		t.Fatalf("dev2 GET /agents status=%d", code)
	}
	if strings.Contains(agentsDev2, "/pages/"+openPage.ID) {
		t.Fatalf("dev2 must not receive restricted /pages/%s next-action link on /agents", openPage.ID)
	}
}

func TestAgentsPageStaleHeartbeatExcludedFromWorking(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Developer One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-stale-dev1"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-2",
		Name:      "Developer Two",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-stale-dev2"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/feat/fresh-working",
		Branch:      "feat/fresh-working",
		ActorID:     "dev-1",
		AgentKind:   "agy",
		SessionID:   "sess-fresh-1",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 30*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/feat/stale-working",
		Branch:      "feat/stale-working",
		ActorID:     "dev-2",
		AgentKind:   "codex",
		SessionID:   "sess-stale-2",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 30*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}

	wrapped := &staleHeartbeatRepo{
		Repository:  mem,
		overrideKey: "sdd-harness/feat/stale-working",
		overrideAt:  time.Now().UTC().Add(-10 * time.Minute),
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: wrapped, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-stale-dev1")
	cookies := []*http.Cookie{cookie}

	// GET /agents shows All=2, Working=1 (excluding stale), Stale=1, and explicit "Связь не подтверждена".
	code, _, allHTML := editorialGetHTML(t, ts, "/agents", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /agents status=%d", code)
	}
	for _, want := range []string{
		`Все <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">2</span>`,
		`В работе <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">1</span>`,
		`Без связи <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">1</span>`,
		`Связь не подтверждена`,
		`feat/fresh-working`,
		`feat/stale-working`,
	} {
		if !strings.Contains(allHTML, want) {
			t.Fatalf("GET /agents missing %q", want)
		}
	}
	if strings.Contains(allHTML, `style="`) {
		t.Fatalf("GET /agents must not emit inline style attributes")
	}

	// GET /agents?filter=working includes only fresh working agent and excludes stale agent.
	code, _, workingHTML := editorialGetHTML(t, ts, "/agents?filter=working", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /agents?filter=working status=%d", code)
	}
	if !strings.Contains(workingHTML, "feat/fresh-working") || strings.Contains(workingHTML, "feat/stale-working") {
		t.Fatalf("GET /agents?filter=working must include only fresh working agent and exclude stale agent")
	}

	// GET /agents?filter=stale includes only stale agent.
	code, _, staleHTML := editorialGetHTML(t, ts, "/agents?filter=stale", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /agents?filter=stale status=%d", code)
	}
	if !strings.Contains(staleHTML, "feat/stale-working") || strings.Contains(staleHTML, "feat/fresh-working") {
		t.Fatalf("GET /agents?filter=stale must include only stale agent")
	}
	if !strings.Contains(staleHTML, "Связь не подтверждена") {
		t.Fatalf("GET /agents?filter=stale must show Связь не подтверждена")
	}
}
