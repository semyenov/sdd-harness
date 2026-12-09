package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestCreateActionPagePublishesSSEEvent(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev Two", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-3", Name: "Dev Three", Role: contracts.RoleMember, TokenHash: store.HashToken("dev3-tok"), Active: true})

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Test task for action page notify",
		Status:    contracts.TaskStatusInProgress,
		Phase:     contracts.PhaseSpec,
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	postPage := func(payload map[string]any) (int, struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
	}) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer dev1-tok")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /api/v1/pages: %v", err)
		}
		defer resp.Body.Close()
		var out struct {
			Page     store.ActionPage `json:"page"`
			PagePath string           `json:"page_path"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	rawBodyMarker := "UNIQUE_RAW_MARKDOWN_BODY_SHOULD_NOT_LEAK_TO_SSE"
	payload1 := map[string]any{
		"idempotency_key":    "notify-event-idem-1",
		"task_id":            task.ID,
		"recipient_actor_id": "dev-2",
		"gate_level":         "L2",
		"title":              "CHECKPOINT 1: approve plan",
		"body_markdown":      "## Plan\n\n" + rawBodyMarker,
		"mode":               "single",
		"options": []map[string]any{
			{"id": "A", "label": "Approve", "style": "primary"},
		},
	}

	status, created := postPage(payload1)
	if status != http.StatusOK {
		t.Fatalf("expected 200 for create page, got %d", status)
	}
	if created.Page.ID == "" {
		t.Fatalf("expected non-empty page ID")
	}

	// Повторный идемпотентный запрос не должен создавать дублирующее событие.
	status2, created2 := postPage(payload1)
	if status2 != http.StatusOK {
		t.Fatalf("expected 200 for idempotent repeat, got %d", status2)
	}
	if created2.Page.ID != created.Page.ID {
		t.Fatalf("expected same page ID on idempotent repeat, got %s vs %s", created2.Page.ID, created.Page.ID)
	}

	events, err := repo.ListEventsSince(ctx, 0, 100)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	var matched []contracts.Event
	for _, ev := range events {
		if ev.Kind == contracts.EventActionPageCreated && ev.EntityID == created.Page.ID {
			matched = append(matched, ev)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("expected exactly 1 %s event for page %s, got %d", contracts.EventActionPageCreated, created.Page.ID, len(matched))
	}
	ev := matched[0]
	if ev.Payload["page_path"] != "/pages/"+created.Page.ID {
		t.Fatalf("expected page_path=/pages/%s, got %v", created.Page.ID, ev.Payload["page_path"])
	}
	if ev.Payload["recipient_actor_id"] != "dev-2" {
		t.Fatalf("expected recipient_actor_id=dev-2, got %v", ev.Payload["recipient_actor_id"])
	}
	if ev.Payload["gate_level"] != "L2" {
		t.Fatalf("expected gate_level=L2, got %v", ev.Payload["gate_level"])
	}
	if ev.Payload["task_id"] != task.ID {
		t.Fatalf("expected task_id=%s, got %v", task.ID, ev.Payload["task_id"])
	}
	rawEv, _ := json.Marshal(ev)
	if strings.Contains(string(rawEv), rawBodyMarker) {
		t.Fatalf("raw markdown body leaked into SSE event: %s", string(rawEv))
	}

	// Restricted страница должна включать visible_actors и не включать постороннего dev-3.
	restrictedPayload := map[string]any{
		"idempotency_key":    "notify-event-restricted-1",
		"audience":           store.AudienceRestricted,
		"recipient_actor_id": "dev-2",
		"title":              "Restricted checkpoint",
		"body_markdown":      "Restricted body content",
		"mode":               "confirm",
		"options": []map[string]any{
			{"id": "ok", "label": "OK", "style": "primary"},
		},
	}
	statusR, createdR := postPage(restrictedPayload)
	if statusR != http.StatusOK {
		t.Fatalf("expected 200 for restricted page, got %d", statusR)
	}

	events, err = repo.ListEventsSince(ctx, 0, 100)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	var restrictedEv *contracts.Event
	for i := range events {
		if events[i].Kind == contracts.EventActionPageCreated && events[i].EntityID == createdR.Page.ID {
			restrictedEv = &events[i]
			break
		}
	}
	if restrictedEv == nil {
		t.Fatalf("expected %s event for restricted page %s", contracts.EventActionPageCreated, createdR.Page.ID)
	}
	if restrictedEv.Payload["audience"] != store.AudienceRestricted {
		t.Fatalf("expected audience=restricted, got %v", restrictedEv.Payload["audience"])
	}
	rawVisible, _ := json.Marshal(restrictedEv.Payload["visible_actors"])
	var visible []string
	if err := json.Unmarshal(rawVisible, &visible); err != nil {
		t.Fatalf("decode visible_actors (%s): %v", string(rawVisible), err)
	}
	hasDev1, hasDev2, hasDev3 := false, false, false
	for _, id := range visible {
		switch id {
		case "dev-1":
			hasDev1 = true
		case "dev-2":
			hasDev2 = true
		case "dev-3":
			hasDev3 = true
		}
	}
	if !hasDev1 || !hasDev2 || hasDev3 {
		t.Fatalf("unexpected visible_actors for restricted page: %v", visible)
	}
}
