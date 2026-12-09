package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestTaskMessageHistoricalAddressDerivation(t *testing.T) {
	st := NewMemoryStore()
	ctx := context.Background()

	_, _ = st.CreateActor(ctx, "admin", "Admin", contracts.RoleAdmin, HashToken("tok-admin"))
	_, _ = st.CreateActor(ctx, "alice", "Alice", contracts.RoleMember, HashToken("tok-alice"))
	task, err := st.CreateTask(ctx, CreateTaskInput{
		Title:     "Historical mail test",
		CreatedBy: "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// Имитируем историческую запись без заполненных from_address, to_address и recipient_kind.
	msgID := uuid.NewString()
	st.mu.Lock()
	if st.taskMessages == nil {
		st.taskMessages = make(map[string]TaskMessage)
	}
	st.taskMessages[msgID] = TaskMessage{
		ID:               msgID,
		TaskID:           task.ID,
		AuthorActorID:    "admin",
		AuthorKind:       TaskMessageAuthorAgent,
		AuthorAgent:      "codex",
		RecipientActorID: "alice",
		Audience:         AudienceTeam,
		Kind:             TaskMessageKindQuestion,
		BodyMarkdown:     "Historical message body",
		CreatedAt:        time.Now().UTC(),
	}
	st.mu.Unlock()

	got, err := st.GetTaskMessage(ctx, msgID)
	if err != nil {
		t.Fatalf("GetTaskMessage: %v", err)
	}
	if got.FromAddress != "codex@admin" || got.ToAddress != "alice@human" || got.RecipientKind != contracts.MailRecipientHuman {
		t.Fatalf("GetTaskMessage derived = (%q, %q, %q), want (codex@admin, alice@human, human)",
			got.FromAddress, got.ToAddress, got.RecipientKind)
	}

	list, err := st.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task.ID})
	if err != nil {
		t.Fatalf("ListTaskMessages: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("ListTaskMessages len = %d, want 1", len(list))
	}
	if list[0].FromAddress != "codex@admin" || list[0].ToAddress != "alice@human" {
		t.Fatalf("ListTaskMessages[0] derived = (%q, %q), want (codex@admin, alice@human)",
			list[0].FromAddress, list[0].ToAddress)
	}
}
