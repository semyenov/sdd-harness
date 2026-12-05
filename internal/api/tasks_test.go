package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestTasksAPILifecycleConflictAndContextPack(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, nil)
	ctx := context.Background()

	matSpec, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey:   "openspec/specs/auth/spec.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/specs/auth/spec.md",
		Title:         "Auth Spec",
		BodyText:      "# Auth Spec Body",
		SourceVersion: "c1",
	})
	sp, _, _ := repo.UpsertSpec(ctx, "auth", "Auth Spec", matSpec.ID, matSpec.BlobSHA256)
	matDoc, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey:   "git:docs:guide.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/git/docs/guide.md",
		Title:         "Team Guide",
		BodyText:      "Important guide details.",
		SourceVersion: "c2",
	})

	// 1. Запрещенный URI -> 422.
	badReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks", bytes.NewBufferString(`{"title":"Bad","pinned_uris":["viking://user/admin/secret.md"]}`))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("Authorization", "Bearer tok-dev")
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("bad task req: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for forbidden pinned_uri, got %d", badResp.StatusCode)
	}

	// 2. Создание задачи.
	createPayload, _ := json.Marshal(map[string]any{
		"ticket_key":        "RISKINT-169",
		"title":             "Web portal tasks",
		"description":       "Card and context pack",
		"assignee_actor_id": "dev-1",
		"spec_id":           sp.ID,
		"pinned_uris":       []string{matDoc.VikingURI},
	})
	createReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks", bytes.NewReader(createPayload))
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("Authorization", "Bearer tok-dev")
	createResp, err := http.DefaultClient.Do(createReq)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	defer func() { _ = createResp.Body.Close() }()
	if createResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 creating task, got %d", createResp.StatusCode)
	}
	var created contracts.Task
	_ = json.NewDecoder(createResp.Body).Decode(&created)
	if created.ID == "" || created.Revision != 1 || created.SpecSlug != "auth" {
		t.Fatalf("unexpected created task: %+v", created)
	}

	// 3. Обновление задачи с корректной ревизией.
	patchReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/tasks/"+created.ID, bytes.NewBufferString(`{"expected_revision":1,"status":"in_progress","phase":"implement"}`))
	patchReq.Header.Set("Content-Type", "application/json")
	patchReq.Header.Set("Authorization", "Bearer tok-dev")
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil {
		t.Fatalf("patch task: %v", err)
	}
	defer func() { _ = patchResp.Body.Close() }()
	if patchResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 patching task, got %d", patchResp.StatusCode)
	}
	var updated contracts.Task
	_ = json.NewDecoder(patchResp.Body).Decode(&updated)
	if updated.Revision != 2 || updated.Status != contracts.TaskStatusInProgress {
		t.Fatalf("unexpected updated task: %+v", updated)
	}

	// 4. Устаревшая ревизия -> 409 Conflict с актуальной ревизией.
	staleReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/tasks/"+created.ID, bytes.NewBufferString(`{"expected_revision":1,"status":"done"}`))
	staleReq.Header.Set("Content-Type", "application/json")
	staleReq.Header.Set("Authorization", "Bearer tok-dev")
	staleResp, err := http.DefaultClient.Do(staleReq)
	if err != nil {
		t.Fatalf("stale patch: %v", err)
	}
	var staleBody bytes.Buffer
	_, _ = staleBody.ReadFrom(staleResp.Body)
	_ = staleResp.Body.Close()
	if staleResp.StatusCode != http.StatusConflict || !strings.Contains(staleBody.String(), "2") {
		t.Fatalf("expected 409 Conflict mentioning revision 2, got %d: %s", staleResp.StatusCode, staleBody.String())
	}

	// 5. Прикрепление материала через PUT /api/v1/tasks/{task}/pins/{id} и проверка context/pack по task_id.
	pinBody, _ := json.Marshal(map[string]string{"expected": "", "next": matDoc.BlobSHA256})
	pinReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/tasks/"+created.ID+"/pins/"+matDoc.ID, bytes.NewReader(pinBody))
	pinReq.Header.Set("Content-Type", "application/json")
	pinReq.Header.Set("Authorization", "Bearer tok-dev")
	pinResp, _ := http.DefaultClient.Do(pinReq)
	_ = pinResp.Body.Close()
	if pinResp.StatusCode != http.StatusNoContent && pinResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 204/200 setting task pin, got %d", pinResp.StatusCode)
	}

	packPayload, _ := json.Marshal(map[string]any{"task_id": created.ID, "max_bytes": 60000})
	packReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/context/pack", bytes.NewReader(packPayload))
	packReq.Header.Set("Content-Type", "application/json")
	packReq.Header.Set("Authorization", "Bearer tok-viewer")
	packResp, err := http.DefaultClient.Do(packReq)
	if err != nil {
		t.Fatalf("context pack by task_id: %v", err)
	}
	defer func() { _ = packResp.Body.Close() }()
	if packResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on context pack, got %d", packResp.StatusCode)
	}
	var pack contextpack.Response
	_ = json.NewDecoder(packResp.Body).Decode(&pack)
	if pack.Spec == nil || pack.Spec.Slug != "auth" || len(pack.Materials) == 0 || pack.Materials[0].Reason != "pinned" {
		t.Fatalf("unexpected context pack response: %+v", pack)
	}

	// 6. Несуществующий task_id в context/pack -> 404.
	missingPackReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/context/pack", bytes.NewBufferString(`{"task_id":"00000000-0000-0000-0000-000000000042"}`))
	missingPackReq.Header.Set("Content-Type", "application/json")
	missingPackReq.Header.Set("Authorization", "Bearer tok-dev")
	missingPackResp, _ := http.DefaultClient.Do(missingPackReq)
	_ = missingPackResp.Body.Close()
	if missingPackResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown task_id in context/pack, got %d", missingPackResp.StatusCode)
	}

	// 7. Проверяем, что события task.created, task.updated, task.pins_updated попали в events.
	events, _ := repo.ListEventsSince(ctx, 0, 20)
	seenKinds := map[contracts.EventKind]bool{}
	for _, ev := range events {
		seenKinds[ev.Kind] = true
	}
	if !seenKinds[contracts.EventTaskCreated] || !seenKinds[contracts.EventTaskUpdated] || !seenKinds[contracts.EventTaskPinsUpdated] {
		t.Fatalf("expected task lifecycle events, got %+v", seenKinds)
	}
}
