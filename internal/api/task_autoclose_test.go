package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestPatchTaskDoneAutoClosesOnlyOpenTaskActionPages(t *testing.T) {
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(context.Background(), store.Actor{
		ID:        "dev-1",
		Name:      "Developer 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev-token"),
		Active:    true,
	})

	task1, err := repo.CreateTask(context.Background(), store.CreateTaskInput{
		Title:           "Task 1",
		Status:          contracts.TaskStatusInProgress,
		Phase:           contracts.PhaseImplement,
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask T1: %v", err)
	}
	task2, err := repo.CreateTask(context.Background(), store.CreateTaskInput{
		Title:           "Task 2",
		Status:          contracts.TaskStatusInProgress,
		Phase:           contracts.PhaseImplement,
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask T2: %v", err)
	}

	openT1, _, err := repo.CreateActionPage(context.Background(), store.ActionPage{
		Kind:         store.ActionPageKindQuestion,
		TaskID:       task1.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "T1 Open Question",
		BodyMarkdown: "Still open",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Yes"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage openT1: %v", err)
	}
	ansT1, _, err := repo.CreateActionPage(context.Background(), store.ActionPage{
		Kind:         store.ActionPageKindQuestion,
		TaskID:       task1.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "T1 Answered Question",
		BodyMarkdown: "Already answered",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Yes"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage ansT1: %v", err)
	}
	if _, err := repo.RecordActionPageResponse(context.Background(), ansT1.ID, ansT1.ContentSHA256, store.ActionPageResponse{
		ActorID:     "dev-1",
		ActorName:   "Developer 1",
		SelectedIDs: []string{"A"},
		PageSHA256:  ansT1.ContentSHA256,
	}); err != nil {
		t.Fatalf("RecordActionPageResponse ansT1: %v", err)
	}

	openT2, _, err := repo.CreateActionPage(context.Background(), store.ActionPage{
		Kind:         store.ActionPageKindQuestion,
		TaskID:       task2.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "T2 Open Question",
		BodyMarkdown: "Other task",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Yes"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage openT2: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	body, _ := json.Marshal(map[string]any{
		"expected_revision": task1.Revision,
		"status":            contracts.TaskStatusDone,
	})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/tasks/"+task1.ID, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev-token")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/v1/tasks/%s status=%d body=%s", task1.ID, rec.Code, rec.Body.String())
	}

	gotOpenT1, err := repo.GetActionPage(context.Background(), openT1.ID)
	if err != nil || gotOpenT1.Status != store.ActionPageStatusClosed {
		t.Fatalf("expected openT1 auto-closed, got status=%q err=%v", gotOpenT1.Status, err)
	}
	gotAnsT1, err := repo.GetActionPage(context.Background(), ansT1.ID)
	if err != nil || gotAnsT1.Status != store.ActionPageStatusAnswered {
		t.Fatalf("expected ansT1 to remain answered, got status=%q err=%v", gotAnsT1.Status, err)
	}
	gotOpenT2, err := repo.GetActionPage(context.Background(), openT2.ID)
	if err != nil || gotOpenT2.Status != store.ActionPageStatusOpen {
		t.Fatalf("expected openT2 to remain open, got status=%q err=%v", gotOpenT2.Status, err)
	}
}
