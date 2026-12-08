package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestTasksChangeSlugCreateFilterAndPatch(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-dev"), Active: true})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Создаем задачу с change_slug.
	createBody := `{"title":"Wave 2 Demo","change_slug":"wave2-demo","phase":"spec","status":"in_progress"}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks", strings.NewReader(createBody))
	req.Header.Set("Authorization", "Bearer tok-dev")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var created contracts.Task
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || created.ChangeSlug != "wave2-demo" || created.Revision != 1 {
		t.Fatalf("unexpected create response: code=%d task=%+v", resp.StatusCode, created)
	}

	// 2. Фильтр GET /api/v1/tasks?change_slug=wave2-demo находит именно эту задачу.
	reqList, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/tasks?change_slug=wave2-demo", nil)
	reqList.Header.Set("Authorization", "Bearer tok-dev")
	respList, err := http.DefaultClient.Do(reqList)
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Tasks []contracts.Task `json:"tasks"`
	}
	_ = json.NewDecoder(respList.Body).Decode(&listed)
	respList.Body.Close()
	if respList.StatusCode != http.StatusOK || len(listed.Tasks) != 1 || listed.Tasks[0].ID != created.ID {
		t.Fatalf("expected 1 task by change_slug, got code=%d tasks=%+v", respList.StatusCode, listed.Tasks)
	}

	// 3. PATCH обновляет phase, status и change_slug с проверкой expected_revision.
	patchBody, _ := json.Marshal(map[string]any{
		"expected_revision": created.Revision,
		"phase":             "review",
		"status":            "in_review",
		"change_slug":       "wave2-demo-v2",
	})
	reqPatch, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/tasks/"+created.ID, bytes.NewReader(patchBody))
	reqPatch.Header.Set("Authorization", "Bearer tok-dev")
	reqPatch.Header.Set("Content-Type", "application/json")
	respPatch, err := http.DefaultClient.Do(reqPatch)
	if err != nil {
		t.Fatal(err)
	}
	var patched contracts.Task
	_ = json.NewDecoder(respPatch.Body).Decode(&patched)
	respPatch.Body.Close()
	if respPatch.StatusCode != http.StatusOK || patched.Phase != contracts.PhaseReview || patched.Status != contracts.TaskStatusInReview || patched.ChangeSlug != "wave2-demo-v2" || patched.Revision != 2 {
		t.Fatalf("unexpected patched task: code=%d task=%+v", respPatch.StatusCode, patched)
	}

	// 4. Несуществующий task_id в pins и proposals возвращает 404 (не 500).
	mat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		Title:       "Rule",
		ExternalKey: "docs:rule",
		Zone:        contracts.ZoneConfirmed,
		BodyText:    "rule body",
	})
	if err != nil {
		t.Fatal(err)
	}
	missingTaskID := "11111111-1111-4111-8111-111111111111"
	pinReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/tasks/"+missingTaskID+"/pins/"+mat.ID, strings.NewReader(`{"expected":"","next":"`+mat.BlobSHA256+`"}`))
	pinReq.Header.Set("Authorization", "Bearer tok-dev")
	pinReq.Header.Set("Content-Type", "application/json")
	pinResp, err := http.DefaultClient.Do(pinReq)
	if err != nil {
		t.Fatal(err)
	}
	pinResp.Body.Close()
	if pinResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown task pin, got %d", pinResp.StatusCode)
	}
	propReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals", strings.NewReader(`{"task_uuid":"`+missingTaskID+`","kind":"decision","title":"Orphan","body":"body"}`))
	propReq.Header.Set("Authorization", "Bearer tok-dev")
	propReq.Header.Set("Content-Type", "application/json")
	propResp, err := http.DefaultClient.Do(propReq)
	if err != nil {
		t.Fatal(err)
	}
	propResp.Body.Close()
	if propResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown task proposal, got %d", propResp.StatusCode)
	}
}
