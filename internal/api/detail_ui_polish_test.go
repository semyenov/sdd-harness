package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestDetailUIPolishAndTeamStructuredCards(t *testing.T) {
	ctx := context.Background()
	ts, mem, adminToken := newSimplifyWebUITestServer(t)

	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-detail-1",
		Name:      "Иван Разработчик",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev-detail-tok"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}

	task, err := mem.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Полировка детальных страниц CTX",
		Description:     "Единая грамматика карточек и сайдбара.",
		TicketKey:       "SDD-301",
		Status:          contracts.TaskStatusInProgress,
		CreatedBy:       "dev-detail-1",
		AssigneeActorID: "dev-detail-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	page, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        store.GateLevelL1,
		CreatedBy:        "dev-detail-1",
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "agy",
		CreatedBySession: "sess-detail-1",
		Audience:         store.AudienceTeam,
		Title:            "CHECKPOINT 1: ui-compact-chrome-and-details",
		Subtitle:         "Утвердить структуру детальных страниц",
		BodyMarkdown:     "# План\n\nПроверить `.tg-aside-head` и `.tg-ucard`.",
		Mode:             store.ActionPageModeSingle,
		Options: []store.ActionPageOption{
			{ID: "A", Label: "Утвердить", Style: "primary"},
			{ID: "B", Label: "Доработать", Style: "secondary"},
		},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/ui-compact-chrome-and-details",
		RepoName:        "sdd-harness",
		Branch:          "feat/ui-compact-chrome-and-details",
		ActorID:         "dev-detail-1",
		AgentKind:       "agy",
		SessionID:       "sess-detail-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWaitingHuman,
		WaitingPageID:   page.ID,
		TaskID:          task.ID,
		TaskProgress:    "3/5",
		ActivitySummary: "go test -race ./internal/api",
	}, 20*time.Minute, false, true); err != nil {
		t.Fatal(err)
	}

	if _, _, err := mem.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-detail-1",
		AuthorKind:    store.TaskMessageAuthorHuman,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindQuestion,
		BodyMarkdown:  "Проверьте компактные карточки и сайдбар.",
	}, nil); err != nil {
		t.Fatal(err)
	}

	mat, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "spec:ui-compact-chrome-and-details",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/specs/ui-compact-chrome-and-details/spec.md",
		Title:       "Capability: ui-compact-chrome-and-details",
		BodyText:    "# Capability: ui-compact-chrome-and-details\n\n## Requirements\nStructured aside and cards.",
	})
	if err != nil {
		t.Fatal(err)
	}
	specRec, _, err := mem.UpsertSpec(ctx, "ui-compact-chrome-and-details", "Компактный хром и детали", mat.ID, mat.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mem.ApproveSpec(ctx, specRec.Slug, specRec.CurrentSHA256, specRec.Revision, "admin-1"); err != nil {
		t.Fatal(err)
	}

	adminCookie, _ := actorLoginCookieSession(t, ts, adminToken)
	devCookie, _ := actorLoginCookieSession(t, ts, "dev-detail-tok")

	// 1. /t/{id}: active agent ucard, doc card ucard, message header/body, structured aside, no inline style="".
	code, _, threadBody := editorialGetHTML(t, ts, "/t/"+task.ID, []*http.Cookie{adminCookie})
	if code != http.StatusOK {
		t.Fatalf("GET /t/%s status=%d", task.ID, code)
	}
	for _, want := range []string{
		`id="task-active-agent"`,
		`class="tg-task-agent-row tg-ucard tg-ucard-compact tg-ucard-warn"`,
		`class="tg-ucard-head"`,
		`class="tg-ucard-head-start"`,
		`class="tg-ucard-head-end"`,
		`class="tg-ucard-body"`,
		`class="tg-agent-row-meta"`,
		`class="tg-agent-activity-chip"`,
		`class="tg-ucard-foot"`,
		`class="tg-doc-card tg-ucard tg-ucard-warn"`,
		`Открыть полностью &rarr;`,
		`class="tg-msg-head"`,
		`class="tg-msg-body tg-body tg-mb-0"`,
		`Проверьте компактные карточки и сайдбар.`,
		`class="tg-aside-head"`,
		`class="tg-aside-body"`,
	} {
		if !strings.Contains(threadBody, want) {
			t.Fatalf("GET /t/%s missing %q", task.ID, want)
		}
	}
	activeAgentChunk := extractHTMLChunk(t, threadBody, `<section id="task-active-agent"`, `</section>`)
	for _, want := range []string{`tg-ucard-head`, `tg-ucard-body`, `tg-ucard-foot`, `Ответить &rarr;`} {
		if !strings.Contains(activeAgentChunk, want) {
			t.Fatalf("#task-active-agent missing %q", want)
		}
	}
	docCardChunk := extractHTMLChunk(t, threadBody, `<article class="tg-doc-card tg-ucard`, `</article>`)
	for _, want := range []string{`tg-ucard-head`, `tg-ucard-body`, `tg-ucard-foot`} {
		if !strings.Contains(docCardChunk, want) {
			t.Fatalf(".tg-doc-card missing %q", want)
		}
	}
	if strings.Contains(threadBody, `style="`) {
		t.Fatalf("GET /t/%s must not contain inline style attribute", task.ID)
	}

	// 2. /p/{id}: structured aside card, no inline style="".
	code, _, actionBody := editorialGetHTML(t, ts, "/p/"+page.ID, []*http.Cookie{adminCookie})
	if code != http.StatusOK {
		t.Fatalf("GET /p/%s status=%d", page.ID, code)
	}
	for _, want := range []string{`class="tg-aside-card"`, `class="tg-aside-head"`, `class="tg-aside-body"`, `Сводка запроса`} {
		if !strings.Contains(actionBody, want) {
			t.Fatalf("GET /p/%s missing %q", page.ID, want)
		}
	}
	if strings.Contains(actionBody, `style="`) {
		t.Fatalf("GET /p/%s must not contain inline style attribute", page.ID)
	}

	// 3. /r/{id}: structured aside card, no inline style="".
	code, _, reviewBody := editorialGetHTML(t, ts, "/r/"+task.ID, []*http.Cookie{adminCookie})
	if code != http.StatusBadRequest && code != http.StatusOK {
		t.Fatalf("GET /r/%s unexpected status=%d", task.ID, code)
	}
	for _, want := range []string{`class="tg-aside-card"`, `class="tg-aside-head"`, `class="tg-aside-body"`, `Согласование`} {
		if !strings.Contains(reviewBody, want) {
			t.Fatalf("GET /r/%s missing %q", task.ID, want)
		}
	}
	if strings.Contains(reviewBody, `style="`) {
		t.Fatalf("GET /r/%s must not contain inline style attribute", task.ID)
	}

	// 4. /s/{slug}: structured aside passport card, no inline style="".
	code, _, specBody := editorialGetHTML(t, ts, "/s/"+specRec.Slug, []*http.Cookie{adminCookie})
	if code != http.StatusOK {
		t.Fatalf("GET /s/%s status=%d", specRec.Slug, code)
	}
	for _, want := range []string{`class="tg-aside-card tg-spec-passport"`, `class="tg-aside-head"`, `class="tg-aside-body"`, `Паспорт спецификации`} {
		if !strings.Contains(specBody, want) {
			t.Fatalf("GET /s/%s missing %q", specRec.Slug, want)
		}
	}
	if strings.Contains(specBody, `style="`) {
		t.Fatalf("GET /s/%s must not contain inline style attribute", specRec.Slug)
	}

	// 5. /team (admin): .tg-team-add-panel uses .tg-ucard bands and preserves CSRF/form contract, no inline style="".
	code, _, teamAdminBody := editorialGetHTML(t, ts, "/team", []*http.Cookie{adminCookie})
	if code != http.StatusOK {
		t.Fatalf("GET /team (admin) status=%d", code)
	}
	addPanelChunk := extractHTMLChunk(t, teamAdminBody, `<div class="tg-team-add-panel tg-ucard">`, `</details>`)
	for _, want := range []string{
		`class="tg-ucard-head"`,
		`Новый участник`,
		`class="tg-ucard-body"`,
		`class="tg-ucard-foot tg-team-add-actions"`,
		`class="tg-ucard-foot-meta"`,
		`class="tg-ucard-foot-actions"`,
		`name="csrf_token"`,
		`action="/team/actors"`,
		`Создать и выдать токен`,
	} {
		if !strings.Contains(addPanelChunk, want) {
			t.Fatalf("/team .tg-team-add-panel missing %q", want)
		}
	}
	if strings.Contains(teamAdminBody, `style="`) {
		t.Fatalf("GET /team (admin) must not contain inline style attribute")
	}

	// 6. /team (non-admin): create form is hidden by ACL, no inline style="".
	code, _, teamDevBody := editorialGetHTML(t, ts, "/team", []*http.Cookie{devCookie})
	if code != http.StatusOK {
		t.Fatalf("GET /team (member) status=%d", code)
	}
	for _, forbidden := range []string{`tg-team-add-panel`, `action="/team/actors"`, `Создать и выдать токен`} {
		if strings.Contains(teamDevBody, forbidden) {
			t.Fatalf("GET /team (member) must not render admin create form (%q)", forbidden)
		}
	}
	if !strings.Contains(teamDevBody, "Режим просмотра") {
		t.Fatalf("GET /team (member) missing read-only note")
	}
	if strings.Contains(teamDevBody, `style="`) {
		t.Fatalf("GET /team (member) must not contain inline style attribute")
	}
}
