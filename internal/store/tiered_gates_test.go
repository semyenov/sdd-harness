package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestMemoryStoreTieredGatesAnnotationsAndStatusNote(t *testing.T) {
	ctx := context.Background()
	m := NewMemoryStore()
	_ = m.UpsertActor(ctx, Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: HashToken("t1"), Active: true})
	task, err := m.CreateTask(ctx, CreateTaskInput{Title: "Wave 3 Store", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Обратная совместимость ComputeContentSHA256 для дефолтного L2 vs явного ""
	pEmpty := ActionPage{
		CreatedBy:    "dev-1",
		Title:        "Same page",
		BodyMarkdown: "Body",
		Mode:         ActionPageModeSingle,
		Options:      []ActionPageOption{{ID: "A", Label: "A"}},
	}
	pL2 := pEmpty
	pL2.GateLevel = GateLevelL2
	if pEmpty.ComputeContentSHA256() != pL2.ComputeContentSHA256() {
		t.Fatalf("expected identical SHA for empty and explicit L2 gate_level")
	}
	pL3 := pEmpty
	pL3.GateLevel = GateLevelL3
	if pL3.ComputeContentSHA256() == pL2.ComputeContentSHA256() {
		t.Fatalf("expected different SHA for L3 vs L2")
	}

	// 2. Создание L1, L2 (default), L3 и фильтрация по GateLevel.
	cL1, _, err := m.CreateActionPage(ctx, ActionPage{
		TaskID: task.ID, CreatedBy: "dev-1", GateLevel: GateLevelL1, Title: "L1 Q", BodyMarkdown: "Body", Mode: ActionPageModeSingle, Options: []ActionPageOption{{ID: "A", Label: "A"}}, AllowComment: true,
	})
	if err != nil || cL1.GateLevel != GateLevelL1 {
		t.Fatalf("create L1: err=%v p=%+v", err, cL1)
	}
	cL2, _, err := m.CreateActionPage(ctx, ActionPage{
		TaskID: task.ID, CreatedBy: "dev-1", Title: "L2 Default", BodyMarkdown: "Body", Mode: ActionPageModeSingle, Options: []ActionPageOption{{ID: "A", Label: "A"}}, AllowComment: true,
	})
	if err != nil || cL2.GateLevel != GateLevelL2 {
		t.Fatalf("create L2 default: err=%v p=%+v", err, cL2)
	}
	cL3, _, err := m.CreateActionPage(ctx, ActionPage{
		TaskID: task.ID, CreatedBy: "dev-1", GateLevel: GateLevelL3, Title: "L3 Escalation", BodyMarkdown: "Body", Mode: ActionPageModeSingle, Options: []ActionPageOption{{ID: "A", Label: "A"}}, AllowComment: true,
	})
	if err != nil || cL3.GateLevel != GateLevelL3 {
		t.Fatalf("create L3: err=%v p=%+v", err, cL3)
	}
	onlyL3, err := m.ListActionPages(ctx, ActionPageFilter{GateLevel: GateLevelL3})
	if err != nil || len(onlyL3) != 1 || onlyL3[0].ID != cL3.ID {
		t.Fatalf("expected only L3 page, got %+v err=%v", onlyL3, err)
	}

	// 3. Сохранение и валидация ReviewAnnotation (отклонение абсолютного пути и ..).
	for _, bad := range [][]ReviewAnnotation{
		{{FilePath: "/Users/secret/a.go", Comment: "bad"}},
		{{FilePath: "../escape.go", Comment: "bad"}},
		{{FilePath: `win\path.go`, Comment: "bad"}},
		{{FilePath: "ok.go", LineRange: "abc", Comment: "bad"}},
		{{FilePath: "ok.go", Comment: ""}},
	} {
		if _, err := NormalizeReviewAnnotations(bad); !errors.Is(err, ErrActionPageInput) {
			t.Fatalf("expected ErrActionPageInput for %+v, got %v", bad, err)
		}
	}

	ans, _, err := m.RecordActionPageResponseTx(ctx, cL2.ID, cL2.ContentSHA256, ActionPageResponse{
		ActorID:     "dev-1",
		SelectedIDs: []string{"A"},
		Annotations: []ReviewAnnotation{{FilePath: "internal/api/action_pages.go", LineRange: "10-20", RequirementRef: "R3", Comment: "Проверить L3"}},
		RespondedAt: time.Now().UTC(),
	}, nil)
	if err != nil || ans.Response == nil || len(ans.Response.Annotations) != 1 || ans.Response.Annotations[0].FilePath != "internal/api/action_pages.go" {
		t.Fatalf("expected saved annotations, got err=%v resp=%+v", err, ans.Response)
	}

	// 4. TaskMessage kind=status_note (L0 FYI).
	msg, _, err := m.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    TaskMessageAuthorAgent,
		Kind:          TaskMessageKindStatusNote,
		BodyMarkdown:  "L0: main updated",
	}, nil)
	if err != nil || msg.Kind != TaskMessageKindStatusNote {
		t.Fatalf("status_note failed: err=%v msg=%+v", err, msg)
	}

	// 5. WorkflowEvent.Annotations сохраняются в WriteWorkflow.
	if _, err := m.WriteWorkflow(ctx, task.ID, "dev-1", WorkflowCommand{
		Key: "k-draft", Expected: 0, Action: "draft",
		Spec: &WorkflowVersion{Requirements: map[string]string{"R1": "Rule 1"}},
	}, true); err != nil {
		t.Fatalf("draft: %v", err)
	}
	wf, _ := m.ReadWorkflow(ctx, task.ID)
	if _, err := m.WriteWorkflow(ctx, task.ID, "dev-1", WorkflowCommand{
		Key: "k-app", Expected: wf.Revision, Action: "approve", Version: wf.Draft, DecisionID: "dec-1",
		Annotations: []ReviewAnnotation{{FilePath: "spec.md", RequirementRef: "R1", Comment: "Утверждено с замечанием"}},
	}, true); err != nil {
		t.Fatalf("approve with annotations: %v", err)
	}
	wfAfter, _ := m.ReadWorkflow(ctx, task.ID)
	lastEv := wfAfter.Events[len(wfAfter.Events)-1]
	if len(lastEv.Annotations) != 1 || lastEv.Annotations[0].RequirementRef != "R1" {
		t.Fatalf("expected annotations on WorkflowEvent, got %+v", lastEv.Annotations)
	}
}
