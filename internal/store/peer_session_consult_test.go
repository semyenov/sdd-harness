package store

import (
	"context"
	"errors"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPeerSessionConsultAndAntiPingPongMemory(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	if err := st.UpsertActor(ctx, Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, Active: true}); err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateTask(ctx, CreateTaskInput{Title: "Peer consult", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Self-consult той же сессии отклоняется с ErrConsultSelf.
	if _, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:               task.ID,
		AuthorActorID:        "dev-1",
		AuthorKind:           TaskMessageAuthorAgent,
		AuthorSession:        "sess-a",
		RecipientActorID:     "dev-1",
		RecipientSessionID:   "sess-a",
		RecipientWorktreeKey: "repo/feat/a",
		Kind:                 TaskMessageKindConsult,
		BodyMarkdown:         "self consult",
	}, nil); !errors.Is(err, ErrConsultSelf) {
		t.Fatalf("expected ErrConsultSelf for same session, got %v", err)
	}

	// 2. Consult того же актора без author_session отклоняется с ErrConsultSelf.
	if _, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		AuthorActorID:      "dev-1",
		AuthorKind:         TaskMessageAuthorAgent,
		RecipientActorID:   "dev-1",
		RecipientSessionID: "sess-b",
		Kind:               TaskMessageKindConsult,
		BodyMarkdown:       "missing author session",
	}, nil); !errors.Is(err, ErrConsultSelf) {
		t.Fatalf("expected ErrConsultSelf when author_session empty, got %v", err)
	}

	// 3. Межсессионный consult (dev-1/sess-a -> dev-1/sess-b) разрешен и сохраняет поля адресации.
	m1, isNew, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:               task.ID,
		AuthorActorID:        "dev-1",
		AuthorKind:           TaskMessageAuthorAgent,
		AuthorSession:        "sess-a",
		RecipientActorID:     "dev-1",
		RecipientSessionID:   "sess-b",
		RecipientWorktreeKey: "repo/feat/b",
		Kind:                 TaskMessageKindConsult,
		BodyMarkdown:         "Turn 1: check API contract",
	}, nil)
	if err != nil || !isNew {
		t.Fatalf("expected peer session consult to succeed, got err=%v isNew=%v", err, isNew)
	}
	if m1.RecipientSessionID != "sess-b" || m1.RecipientWorktreeKey != "repo/feat/b" {
		t.Fatalf("unexpected saved recipient fields: %+v", m1)
	}

	// 4. Цикл consult sess-a -> sess-b -> sess-a отклоняется с ErrConsultCycle.
	if _, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           m1.ID,
		AuthorActorID:      "dev-1",
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "sess-b",
		RecipientActorID:   "dev-1",
		RecipientSessionID: "sess-a",
		Kind:               TaskMessageKindConsult,
		BodyMarkdown:       "Cycle consult back to sess-a",
	}, nil); !errors.Is(err, ErrConsultCycle) {
		t.Fatalf("expected ErrConsultCycle for sess-a -> sess-b -> sess-a, got %v", err)
	}

	// 5. Anti-ping-pong: 4 последовательных агентских consult/reply проходят, 5-й отклоняется с ErrPeerConsultTurnLimit.
	m2, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           m1.ID,
		AuthorActorID:      "dev-1",
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "sess-b",
		RecipientActorID:   "dev-1",
		RecipientSessionID: "sess-a",
		Kind:               TaskMessageKindReply,
		BodyMarkdown:       "Turn 2",
	}, nil)
	if err != nil {
		t.Fatalf("turn 2 failed: %v", err)
	}
	m3, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           m2.ID,
		AuthorActorID:      "dev-1",
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "sess-a",
		RecipientActorID:   "dev-1",
		RecipientSessionID: "sess-b",
		Kind:               TaskMessageKindReply,
		BodyMarkdown:       "Turn 3",
	}, nil)
	if err != nil {
		t.Fatalf("turn 3 failed: %v", err)
	}
	m4, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           m3.ID,
		AuthorActorID:      "dev-1",
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "sess-b",
		RecipientActorID:   "dev-1",
		RecipientSessionID: "sess-a",
		Kind:               TaskMessageKindReply,
		BodyMarkdown:       "Turn 4",
	}, nil)
	if err != nil {
		t.Fatalf("turn 4 failed: %v", err)
	}

	// 5-я последовательная агентская реплика отклоняется.
	if _, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           m4.ID,
		AuthorActorID:      "dev-1",
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "sess-a",
		RecipientActorID:   "dev-1",
		RecipientSessionID: "sess-b",
		Kind:               TaskMessageKindReply,
		BodyMarkdown:       "Turn 5 should be rejected",
	}, nil); !errors.Is(err, ErrPeerConsultTurnLimit) {
		t.Fatalf("expected ErrPeerConsultTurnLimit on 5th consecutive agent turn, got %v", err)
	}

	// 6. Ответ человека сбрасывает счетчик, после чего новая агентская реплика проходит.
	humanMsg, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		ParentID:      m4.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    TaskMessageAuthorHuman,
		Kind:          TaskMessageKindReply,
		BodyMarkdown:  "Human decision: use approach B",
	}, nil)
	if err != nil {
		t.Fatalf("human reply failed: %v", err)
	}
	if _, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           humanMsg.ID,
		AuthorActorID:      "dev-1",
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "sess-a",
		RecipientActorID:   "dev-1",
		RecipientSessionID: "sess-b",
		Kind:               TaskMessageKindReply,
		BodyMarkdown:       "Agent turn after human reset",
	}, nil); err != nil {
		t.Fatalf("expected agent reply after human reset to succeed, got %v", err)
	}

	// 7. Смешанный цикл actor-level (dev-1 -> dev-2 без сессий) -> session-level (dev-2/sess -> dev-1/sess) -> ErrConsultCycle.
	if err := st.UpsertActor(ctx, Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, Active: true}); err != nil {
		t.Fatal(err)
	}
	actorConsult, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: "dev-2",
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "Actor-level consult dev-1 -> dev-2",
	}, nil)
	if err != nil {
		t.Fatalf("actor-level consult failed: %v", err)
	}
	if _, _, err := st.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           actorConsult.ID,
		AuthorActorID:      "dev-2",
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "sess-dev2",
		RecipientActorID:   "dev-1",
		RecipientSessionID: "sess-dev1",
		Kind:               TaskMessageKindConsult,
		BodyMarkdown:       "Mixed cycle back to dev-1",
	}, nil); !errors.Is(err, ErrConsultCycle) {
		t.Fatalf("expected ErrConsultCycle on mixed actor->session cycle, got %v", err)
	}
}
