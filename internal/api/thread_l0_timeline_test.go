package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestThreadCompactL0TimelineAndCollapseDuplicates(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	repo := store.NewMemoryStore()
	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Developer 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev1-tok"),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "L0 Timeline Task",
		Status:    "in_progress",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// Create 3 consecutive identical status_note messages.
	for range 3 {
		if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
			TaskID:        task.ID,
			AuthorActorID: "dev-1",
			AuthorKind:    store.TaskMessageAuthorAgent,
			Kind:          "status_note",
			Audience:      store.AudienceTeam,
			BodyMarkdown:  "Переход worktree feat/demo в фазу review (spec=demo).",
		}, nil); err != nil {
			t.Fatalf("PostTaskMessage status_note: %v", err)
		}
	}
	// Create a normal question message to ensure full card rendering is preserved.
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorHuman,
		Kind:          "question",
		Audience:      store.AudienceTeam,
		BodyMarkdown:  "Обычный вопрос по задаче",
	}, nil); err != nil {
		t.Fatalf("PostTaskMessage question: %v", err)
	}

	r, _ := NewRouter(Dependencies{Repo: repo})
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)
	cookies := editorialLoginCookie(t, ts, "dev1-tok")

	code, _, html := editorialGetHTML(t, ts, "/t/"+task.ID, cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /t/%s status=%d", task.ID, code)
	}
	if !strings.Contains(html, `class="tg-msg tg-msg-l0 depth-0"`) {
		t.Fatalf("expected compact L0 row class tg-msg-l0 in /t/%s", task.ID)
	}
	if !strings.Contains(html, `<span class="tg-pill tg-msg-l0-repeat">&times;3</span>`) {
		t.Fatalf("expected collapsed repeat badge &times;3 in /t/%s", task.ID)
	}
	if got := strings.Count(html, "Переход worktree feat/demo в фазу review (spec=demo)."); got != 1 {
		t.Fatalf("expected 3 duplicate L0 messages collapsed to 1, got %d", got)
	}
	if !strings.Contains(html, "Обычный вопрос по задаче") {
		t.Fatalf("expected normal question message to be rendered")
	}
}
