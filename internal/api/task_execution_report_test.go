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

func TestPatchTaskDonePublishesExecutionReportMessage(t *testing.T) {
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(context.Background(), store.Actor{
		ID:        "dev-1",
		Name:      "Developer 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev-token"),
		Active:    true,
	})

	task, err := repo.CreateTask(context.Background(), store.CreateTaskInput{
		Title:           "Mechanical Report Task",
		Status:          contracts.TaskStatusInProgress,
		Phase:           contracts.PhaseImplement,
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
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

	// 1. Transition to in_review with execution_report should NOT post a report message.
	inReviewBody, _ := json.Marshal(map[string]any{
		"expected_revision": task.Revision,
		"status":            contracts.TaskStatusInReview,
		"execution_report": map[string]any{
			"commit_sha": "aaa111",
			"summary":    "Not done yet",
		},
	})
	req1 := httptest.NewRequest(http.MethodPatch, "/api/v1/tasks/"+task.ID, bytes.NewReader(inReviewBody))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Authorization", "Bearer dev-token")
	rec1 := httptest.NewRecorder()
	router.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("PATCH in_review status=%d body=%s", rec1.Code, rec1.Body.String())
	}
	msgs, err := repo.ListTaskMessages(context.Background(), store.TaskMessageFilter{TaskID: task.ID, Limit: 20})
	if err != nil {
		t.Fatalf("ListTaskMessages after in_review: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("expected 0 messages on in_review, got %d", len(msgs))
	}

	// Create and approve CHECKPOINT 2 action page so the acceptance gate allows transition to done.
	cpPage, _, err := repo.CreateActionPage(context.Background(), store.ActionPage{
		Kind:         store.ActionPageKindCheckpoint,
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Title:        "CHECKPOINT 2: Review",
		BodyMarkdown: "Ready for review",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}
	if _, err := repo.RecordActionPageResponse(context.Background(), cpPage.ID, cpPage.ContentSHA256, store.ActionPageResponse{
		ActorID:     "dev-1",
		SelectedIDs: []string{"A"},
	}); err != nil {
		t.Fatalf("RecordActionPageResponse: %v", err)
	}

	// 2. Transition to done with execution_report MUST post a status_note to team@all.
	var updatedTask contracts.Task
	if err := json.Unmarshal(rec1.Body.Bytes(), &updatedTask); err != nil {
		t.Fatalf("unmarshal updated task: %v", err)
	}
	doneBody, _ := json.Marshal(map[string]any{
		"expected_revision": updatedTask.Revision,
		"status":            contracts.TaskStatusDone,
		"execution_report": map[string]any{
			"commit_sha":    "deadbeef1234",
			"summary":       "All requirements implemented",
			"files_changed": []string{"internal/api/tasks.go", "cmd/ctx/agent_close.go"},
			"checks_passed": []string{"go test -race", "arch check"},
		},
	})
	req2 := httptest.NewRequest(http.MethodPatch, "/api/v1/tasks/"+task.ID, bytes.NewReader(doneBody))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Authorization", "Bearer dev-token")
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("PATCH done status=%d body=%s", rec2.Code, rec2.Body.String())
	}

	msgs, err = repo.ListTaskMessages(context.Background(), store.TaskMessageFilter{TaskID: task.ID, Limit: 20})
	if err != nil {
		t.Fatalf("ListTaskMessages after done: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("expected 1 execution report message, got %d", len(msgs))
	}
	msg := msgs[0]
	if msg.Kind != store.TaskMessageKindStatusNote {
		t.Fatalf("expected kind=%q, got %q", store.TaskMessageKindStatusNote, msg.Kind)
	}
	if msg.ToAddress != "team@all" {
		t.Fatalf("expected to_address=team@all, got %q", msg.ToAddress)
	}
	for _, want := range []string{"deadbeef1234", "All requirements implemented", "internal/api/tasks.go", "go test -race"} {
		if !strings.Contains(msg.BodyMarkdown, want) {
			t.Fatalf("expected report body to contain %q, got:\n%s", want, msg.BodyMarkdown)
		}
	}
}

func TestPatchTaskDoneAcceptanceCheckpointGate(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Developer 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev-token"),
		Active:    true,
	})
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Admin 1",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("admin-token"),
		Active:    true,
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
	})

	patchTask := func(taskID, token string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/tasks/"+taskID, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// Task 1: member without approved checkpoint -> 409; member with force: true -> 409; member with approved checkpoint -> 200.
	task1, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Gate Test Task 1",
		Status:          contracts.TaskStatusInReview,
		Phase:           contracts.PhaseReview,
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask 1: %v", err)
	}

	rec := patchTask(task1.ID, "dev-token", map[string]any{
		"expected_revision": task1.Revision,
		"status":            contracts.TaskStatusDone,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 without approved checkpoint, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "CHECKPOINT 2") {
		t.Fatalf("expected Russian CHECKPOINT 2 message, got %s", rec.Body.String())
	}

	recForceMember := patchTask(task1.ID, "dev-token", map[string]any{
		"expected_revision": task1.Revision,
		"status":            contracts.TaskStatusDone,
		"force":             true,
	})
	if recForceMember.Code != http.StatusConflict {
		t.Fatalf("expected 409 for non-admin force=true, got %d body=%s", recForceMember.Code, recForceMember.Body.String())
	}

	cpPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindCheckpoint,
		TaskID:       task1.ID,
		CreatedBy:    "dev-1",
		Title:        "CHECKPOINT 2",
		BodyMarkdown: "Review ready",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}
	if _, err := repo.RecordActionPageResponse(ctx, cpPage.ID, cpPage.ContentSHA256, store.ActionPageResponse{
		ActorID:     "admin-1",
		SelectedIDs: []string{"A"},
	}); err != nil {
		t.Fatalf("RecordActionPageResponse: %v", err)
	}

	recApproved := patchTask(task1.ID, "dev-token", map[string]any{
		"expected_revision": task1.Revision,
		"status":            contracts.TaskStatusDone,
	})
	if recApproved.Code != http.StatusOK {
		t.Fatalf("expected 200 with approved checkpoint, got %d body=%s", recApproved.Code, recApproved.Body.String())
	}

	// Task 2: admin with force: true -> 200 even without approved checkpoint.
	task2, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Gate Test Task 2",
		Status:          contracts.TaskStatusInReview,
		Phase:           contracts.PhaseReview,
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask 2: %v", err)
	}
	recForceAdmin := patchTask(task2.ID, "admin-token", map[string]any{
		"expected_revision": task2.Revision,
		"status":            contracts.TaskStatusDone,
		"force":             true,
	})
	if recForceAdmin.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin force=true, got %d body=%s", recForceAdmin.Code, recForceAdmin.Body.String())
	}
}
