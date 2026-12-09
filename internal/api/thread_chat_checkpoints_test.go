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

func TestThreadUnifiedChronologicalChatAndCompactCheckpoints(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Тимлид",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("admin-tok"),
		Active:    true,
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Единая лента чата с чекпоинтами",
		Status:    contracts.TaskStatusInProgress,
		CreatedBy: "admin-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	baseTime := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

	m1, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "admin-1",
		AuthorKind:    store.TaskMessageAuthorHuman,
		Kind:          store.TaskMessageKindQuestion,
		Audience:      store.AudienceTeam,
		BodyMarkdown:  "Первое сообщение M1 до чекпоинта",
		CreatedAt:     baseTime.Add(1 * time.Minute),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	p1, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:         task.ID,
		Mode:           store.ActionPageModeSingle,
		GateLevel:      store.GateLevelL2,
		Audience:       store.AudienceTeam,
		Title:          "CHECKPOINT 1 (План): Единая лента",
		Subtitle:       "Краткое резюме плана",
		BodyMarkdown:   "# Длинный текст OpenSpec\n\nЭтот полный текст не должен рендериться инлайн в треде.",
		CreatedBy:      "admin-1",
		CreatedByKind:  store.TaskMessageAuthorAgent,
		CreatedByAgent: "codex",
		CreatedAt:      baseTime.Add(2 * time.Minute),
		Options: []store.ActionPageOption{
			{ID: "approve", Label: "Утвердить план"},
		},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.RecordActionPageResponseTx(ctx, p1.ID, p1.ContentSHA256, store.ActionPageResponse{
		ActorID:     "admin-1",
		ActorName:   "Тимлид",
		SelectedIDs: []string{"approve"},
		Comment:     "Отличный план",
		RespondedAt: baseTime.Add(2*time.Minute + 30*time.Second),
	}, nil); err != nil {
		t.Fatal(err)
	}

	m2, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "admin-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		AuthorAgent:   "codex",
		Kind:          store.TaskMessageKindReply,
		Audience:      store.AudienceTeam,
		BodyMarkdown:  "Второе сообщение M2 после чекпоинта",
		CreatedAt:     baseTime.Add(3 * time.Minute),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	mDecision, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "admin-1",
		AuthorKind:    store.TaskMessageAuthorHuman,
		Kind:          store.TaskMessageKindDecisionNote,
		Audience:      store.AudienceTeam,
		BodyMarkdown:  "Зафиксированное решение D1",
		CreatedAt:     baseTime.Add(4 * time.Minute),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	cookies := editorialLoginCookie(t, ts, "admin-tok")

	// 1. view=all: единый хронологический порядок M1 -> P1 -> M2 -> D1, компактная карточка P1 без инлайн-текста.
	code, _, htmlAll := editorialGetHTML(t, ts, "/tasks/"+task.ID, cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks/%s status=%d", task.ID, code)
	}
	idxM1 := strings.Index(htmlAll, `id="msg-`+m1.ID+`"`)
	idxP1 := strings.Index(htmlAll, `id="page-`+p1.ID+`"`)
	idxM2 := strings.Index(htmlAll, `id="msg-`+m2.ID+`"`)
	idxD1 := strings.Index(htmlAll, `id="msg-`+mDecision.ID+`"`)
	if idxM1 < 0 || idxP1 < 0 || idxM2 < 0 || idxD1 < 0 {
		t.Fatalf("missing timeline items in view=all: m1=%d p1=%d m2=%d d1=%d", idxM1, idxP1, idxM2, idxD1)
	}
	if !(idxM1 < idxP1 && idxP1 < idxM2 && idxM2 < idxD1) {
		t.Fatalf("expected chronological order M1 < P1 < M2 < D1, got %d, %d, %d, %d", idxM1, idxP1, idxM2, idxD1)
	}

	for _, want := range []string{
		`data-timeline-kind="checkpoint"`,
		`CHECKPOINT 1 (План): Единая лента`,
		`Краткое резюме плана`,
		`Ответ записан`,
		`href="/pages/` + p1.ID + `"`,
		`Открыть &rarr;`,
	} {
		if !strings.Contains(htmlAll, want) {
			t.Fatalf("view=all missing %q", want)
		}
	}
	for _, forbid := range []string{
		`Этот полный текст не должен рендериться инлайн в треде`,
		`Показать содержание документа`,
		`style="`,
	} {
		if strings.Contains(htmlAll, forbid) {
			t.Fatalf("view=all must not contain %q", forbid)
		}
	}

	// 2. view=docs: показывает чекпоинт P1 и решение D1, скрывает обычные сообщения M1 и M2.
	code, _, htmlDocs := editorialGetHTML(t, ts, "/tasks/"+task.ID+"?view=docs", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks/%s?view=docs status=%d", task.ID, code)
	}
	if !strings.Contains(htmlDocs, `id="page-`+p1.ID+`"`) || !strings.Contains(htmlDocs, `id="msg-`+mDecision.ID+`"`) {
		t.Fatalf("view=docs missing checkpoint P1 or decision D1")
	}
	if strings.Contains(htmlDocs, `id="msg-`+m1.ID+`"`) || strings.Contains(htmlDocs, `id="msg-`+m2.ID+`"`) {
		t.Fatalf("view=docs must not show regular chat messages M1/M2")
	}

	// 3. view=messages: показывает сообщения M1, M2, D1, скрывает карточку чекпоинта P1.
	code, _, htmlMsgs := editorialGetHTML(t, ts, "/tasks/"+task.ID+"?view=messages", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks/%s?view=messages status=%d", task.ID, code)
	}
	if !strings.Contains(htmlMsgs, `id="msg-`+m1.ID+`"`) || !strings.Contains(htmlMsgs, `id="msg-`+m2.ID+`"`) {
		t.Fatalf("view=messages missing M1 or M2")
	}
	if strings.Contains(htmlMsgs, `id="page-`+p1.ID+`"`) || strings.Contains(htmlMsgs, `data-timeline-kind="checkpoint"`) {
		t.Fatalf("view=messages must not show checkpoint card P1")
	}
}
