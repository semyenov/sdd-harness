package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestTaskMailStoreIdempotencyQuotaDedupAndTransactionalResponse(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()

	_ = st.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("t1"), Active: true})
	_ = st.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("t2"), Active: true})
	_ = st.UpsertActor(ctx, store.Actor{ID: "lead-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("t3"), Active: true})

	task, err := st.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Task mail test",
		TicketKey: "SDD-4",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// 1. Идемпотентность сообщений: тот же ключ + то же тело -> возвращается исходная запись, другое тело -> ErrConflict.
	ev := contracts.Event{Kind: contracts.EventTaskMessagePosted, Summary: "q1", Payload: map[string]any{"task_id": task.ID}}
	msg1, isNew1, err := st.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           task.ID,
		IdempotencyKey:   "q-r3-v1",
		AuthorActorID:    "dev-1",
		AuthorKind:       store.TaskMessageAuthorAgent,
		RecipientActorID: "lead-1",
		Audience:         store.AudienceTeam,
		Kind:             store.TaskMessageKindQuestion,
		RequirementRef:   "R3",
		VersionRef:       "v1",
		BodyMarkdown:     "Уточнить поведение R3?",
	}, &ev)
	if err != nil || !isNew1 {
		t.Fatalf("PostTaskMessage 1: isNew=%v err=%v", isNew1, err)
	}
	msg1Retry, isNewRetry, err := st.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           task.ID,
		IdempotencyKey:   "q-r3-v1",
		AuthorActorID:    "dev-1",
		AuthorKind:       store.TaskMessageAuthorAgent,
		RecipientActorID: "lead-1",
		Audience:         store.AudienceTeam,
		Kind:             store.TaskMessageKindQuestion,
		RequirementRef:   "R3",
		VersionRef:       "v1",
		BodyMarkdown:     "Уточнить поведение R3?",
	}, &ev)
	if err != nil || isNewRetry || msg1Retry.ID != msg1.ID {
		t.Fatalf("expected idempotent replay, got id=%s want=%s isNew=%v err=%v", msg1Retry.ID, msg1.ID, isNewRetry, err)
	}
	if _, _, err := st.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           task.ID,
		IdempotencyKey:   "q-r3-v1",
		AuthorActorID:    "dev-1",
		AuthorKind:       store.TaskMessageAuthorAgent,
		RecipientActorID: "lead-1",
		Audience:         store.AudienceTeam,
		Kind:             store.TaskMessageKindQuestion,
		RequirementRef:   "R3",
		VersionRef:       "v1",
		BodyMarkdown:     "Другой текст с тем же ключом",
	}, nil); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("expected ErrConflict on mismatched idempotency body, got %v", err)
	}

	// 2. Почасовая квота агента (DefaultAgentMailHourlyQuota): 21-е сообщение -> ErrRateLimited.
	for i := 1; i < store.DefaultAgentMailHourlyQuota; i++ {
		if _, _, err := st.PostTaskMessage(ctx, store.TaskMessage{
			TaskID:           task.ID,
			AuthorActorID:    "dev-1",
			AuthorKind:       store.TaskMessageAuthorAgent,
			RecipientActorID: "lead-1",
			Kind:             store.TaskMessageKindQuestion,
			BodyMarkdown:     fmt.Sprintf("msg #%d", i),
		}, nil); err != nil {
			t.Fatalf("message %d failed unexpectedly: %v", i, err)
		}
	}
	if _, _, err := st.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       store.TaskMessageAuthorAgent,
		RecipientActorID: "lead-1",
		Kind:             store.TaskMessageKindQuestion,
		BodyMarkdown:     "quota exceeded",
	}, nil); !errors.Is(err, store.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on quota overflow, got %v", err)
	}

	// 3. Дедупликация открытых ActionPage по (created_by, task, recipient, version, requirement, mode) — F1.
	p1, created1, err := st.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "lead-1",
		Audience:         store.AudienceRestricted,
		RequirementRef:   "R3",
		VersionRef:       "v1",
		Title:            "Выбор по R3",
		BodyMarkdown:     "Выберите вариант",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "a", Label: "Вариант A"}},
		AllowComment:     true,
	})
	if err != nil || !created1 {
		t.Fatalf("CreateActionPage 1: created=%v err=%v", created1, err)
	}
	// Повтор от того же создателя dev-1 -> дедуплицируется и возвращает p1.
	p1Dup, createdDup, err := st.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "lead-1",
		Audience:         store.AudienceRestricted,
		RequirementRef:   "R3",
		VersionRef:       "v1",
		Title:            "Повторный запрос по R3",
		BodyMarkdown:     "Другой текст",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "b", Label: "Вариант B"}},
		AllowComment:     true,
	})
	if err != nil || createdDup || p1Dup.ID != p1.ID {
		t.Fatalf("expected same-creator open action page dedup returning %s, got id=%s created=%v err=%v", p1.ID, p1Dup.ID, createdDup, err)
	}
	// Запрос от другого создателя dev-2 НЕ должен возвращать чужую restricted страницу p1!
	p2Other, createdOther, err := st.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-2",
		RecipientActorID: "lead-1",
		Audience:         store.AudienceTeam,
		RequirementRef:   "R3",
		VersionRef:       "v1",
		Title:            "Запрос от dev-2",
		BodyMarkdown:     "Отдельная страница",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "b", Label: "Вариант B"}},
		AllowComment:     true,
	})
	if err != nil || !createdOther || p2Other.ID == p1.ID {
		t.Fatalf("different creator must NOT deduplicate into dev-1 restricted page %s, got id=%s created=%v err=%v", p1.ID, p2Other.ID, createdOther, err)
	}

	// 4. Транзакционный RecordActionPageResponseTx атомарно обновляет страницу и пишет SSE event (без эхо-дубля в task_messages).
	eventsBefore, _ := st.ListEventsSince(ctx, 0, 100)
	msgsBefore, _ := st.ListTaskMessages(ctx, store.TaskMessageFilter{TaskID: task.ID, Limit: 50})
	respEv := contracts.Event{
		Kind:     contracts.EventActionPageResponded,
		EntityID: p1.ID,
		Summary:  "answered",
		Payload:  map[string]any{"page_id": p1.ID, "task_id": task.ID},
	}
	updated, replyMsg, err := st.RecordActionPageResponseTx(ctx, p1.ID, p1.ContentSHA256, store.ActionPageResponse{
		ActorID:     "lead-1",
		ActorName:   "Lead",
		SelectedIDs: []string{"a"},
		Comment:     "Ок, берем A",
	}, &respEv)
	if err != nil || updated.Status != store.ActionPageStatusAnswered || replyMsg != nil {
		t.Fatalf("RecordActionPageResponseTx failed: updated=%+v reply=%+v err=%v", updated, replyMsg, err)
	}
	msgsAfter, _ := st.ListTaskMessages(ctx, store.TaskMessageFilter{TaskID: task.ID, Limit: 50})
	if len(msgsAfter) != len(msgsBefore) {
		t.Fatalf("expected no echo row in task_messages after ActionPage response, before=%d after=%d", len(msgsBefore), len(msgsAfter))
	}
	eventsAfter, _ := st.ListEventsSince(ctx, 0, 100)
	if len(eventsAfter) != len(eventsBefore)+1 {
		t.Fatalf("expected 1 new event appended atomically, before=%d after=%d", len(eventsBefore), len(eventsAfter))
	}

	// 5. CapabilityMaintainer upsert & lookup.
	rec, err := st.UpsertCapabilityMaintainer(ctx, "tui-cli", "lead-1")
	if err != nil || rec.ReviewerActorID != "lead-1" {
		t.Fatalf("UpsertCapabilityMaintainer: %+v err=%v", rec, err)
	}
	got, err := st.GetCapabilityMaintainer(ctx, "tui-cli")
	if err != nil || got.ReviewerActorID != "lead-1" {
		t.Fatalf("GetCapabilityMaintainer: %+v err=%v", got, err)
	}
}

func TestTaskMailStoreQuotaUnaddressedWindowOrderingAndUnicodeRefs(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()

	_ = st.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("t1"), Active: true})
	_ = st.UpsertActor(ctx, store.Actor{ID: "lead-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("t3"), Active: true})
	task, err := st.CreateTask(ctx, store.CreateTaskInput{Title: "Quota & Window", TicketKey: "SDD-4", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}

	// F13: 40-рунная кириллическая ссылка на требование допустима (80 байт > 64, но 40 рун <= 64).
	cyrRef := "Требование-авторизации-и-аудита-почты-01"
	if _, _, err := st.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:         task.ID,
		AuthorActorID:  "lead-1",
		AuthorKind:     store.TaskMessageAuthorHuman,
		Kind:           store.TaskMessageKindQuestion,
		RequirementRef: cyrRef,
		BodyMarkdown:   "Кириллический ref",
	}, nil); err != nil {
		t.Fatalf("expected 40-rune Cyrillic requirement_ref to pass validation, got %v", err)
	}

	// F5: Неадресные агентские сообщения (RecipientActorID == "") также подчиняются квоте DefaultAgentMailHourlyQuota.
	for i := 0; i < store.DefaultAgentMailHourlyQuota; i++ {
		if _, _, err := st.PostTaskMessage(ctx, store.TaskMessage{
			TaskID:        task.ID,
			AuthorActorID: "dev-1",
			AuthorKind:    store.TaskMessageAuthorAgent,
			Kind:          store.TaskMessageKindQuestion,
			BodyMarkdown:  fmt.Sprintf("unaddressed #%d", i),
		}, nil); err != nil {
			t.Fatalf("unaddressed msg %d failed: %v", i, err)
		}
	}
	if _, _, err := st.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Kind:          store.TaskMessageKindQuestion,
		BodyMarkdown:  "unaddressed overflow",
	}, nil); !errors.Is(err, store.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited for unaddressed agent messages, got %v", err)
	}

	// F8: ListTaskMessages для конкретного task_id при Limit < total возвращает ПОСЛЕДНИЕ N сообщений в порядке ASC.
	task2, err := st.CreateTask(ctx, store.CreateTaskInput{Title: "Window ordering", TicketKey: "SDD-5", CreatedBy: "lead-1"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := 1; i <= 5; i++ {
		if i > 1 {
			time.Sleep(2 * time.Millisecond)
		}
		m, _, err := st.PostTaskMessage(ctx, store.TaskMessage{
			TaskID:        task2.ID,
			AuthorActorID: "lead-1",
			AuthorKind:    store.TaskMessageAuthorHuman,
			Kind:          store.TaskMessageKindReply,
			BodyMarkdown:  fmt.Sprintf("m%d", i),
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	window, err := st.ListTaskMessages(ctx, store.TaskMessageFilter{TaskID: task2.ID, Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(window) != 3 || window[0].ID != ids[2] || window[1].ID != ids[3] || window[2].ID != ids[4] {
		t.Fatalf("expected newest 3 messages in ASC order (%v), got %+v", ids[2:], window)
	}
}

func TestMemoryStoreCloseActionPageAndRaceWithRespond(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()

	_ = st.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("t1"), Active: true})
	_ = st.UpsertActor(ctx, store.Actor{ID: "lead-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("t2"), Active: true})
	task, err := st.CreateTask(ctx, store.CreateTaskInput{Title: "Close store", TicketKey: "SDD-7", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}

	p1, _, err := st.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "lead-1",
		Audience:         store.AudienceTeam,
		RequirementRef:   "R1",
		VersionRef:       "v1",
		Title:            "Close target",
		BodyMarkdown:     "Body",
		Mode:             store.ActionPageModeConfirm,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	closed1, closedNow1, err := st.CloseActionPage(ctx, p1.ID, "dev-1", "Подтверждено в чате")
	if err != nil || !closedNow1 || closed1.Status != store.ActionPageStatusClosed || closed1.CloseReason != "Подтверждено в чате" || closed1.ClosedAt == nil {
		t.Fatalf("unexpected first close: page=%+v closedNow=%v err=%v", closed1, closedNow1, err)
	}

	// Повторное закрытие идемпотентно: closedNow=false, исходная причина и автор сохраняются.
	closed2, closedNow2, err := st.CloseActionPage(ctx, p1.ID, "lead-1", "Повторная причина")
	if err != nil || closedNow2 || closed2.ClosedBy != "dev-1" || closed2.CloseReason != "Подтверждено в чате" {
		t.Fatalf("unexpected second close: page=%+v closedNow=%v err=%v", closed2, closedNow2, err)
	}

	// Отвеченную страницу закрыть нельзя -> ErrConflict.
	p2, _, err := st.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Answered page",
		BodyMarkdown: "Body",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RecordActionPageResponseTx(ctx, p2.ID, p2.ContentSHA256, store.ActionPageResponse{
		ActorID:     "lead-1",
		ActorName:   "Lead",
		SelectedIDs: []string{"ok"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, closedNowAns, err := st.CloseActionPage(ctx, p2.ID, "dev-1", "Поздно"); !errors.Is(err, store.ErrConflict) || closedNowAns {
		t.Fatalf("expected ErrConflict on closing answered page, got closedNow=%v err=%v", closedNowAns, err)
	}

	// Гонка (-race): параллельные CloseActionPage и RecordActionPageResponseTx -- ровно один побеждает, второй получает ErrConflict.
	pRace, _, err := st.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Race page",
		BodyMarkdown: "Body",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var closeErr, respErr error
	var closeNow bool
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, closeNow, closeErr = st.CloseActionPage(ctx, pRace.ID, "dev-1", "Гонка")
	}()
	go func() {
		defer wg.Done()
		_, _, respErr = st.RecordActionPageResponseTx(ctx, pRace.ID, pRace.ContentSHA256, store.ActionPageResponse{
			ActorID:     "lead-1",
			ActorName:   "Lead",
			SelectedIDs: []string{"ok"},
		}, nil)
	}()
	wg.Wait()

	if (closeErr == nil && respErr == nil) || (closeErr != nil && respErr != nil) {
		t.Fatalf("expected exactly one winner in close vs respond race: closeErr=%v closeNow=%v respErr=%v", closeErr, closeNow, respErr)
	}
	if closeErr == nil && (!closeNow || !errors.Is(respErr, store.ErrConflict)) {
		t.Fatalf("when close wins, expected closeNow=true and respErr=ErrConflict, got closeNow=%v respErr=%v", closeNow, respErr)
	}
	if respErr == nil && !errors.Is(closeErr, store.ErrConflict) {
		t.Fatalf("when respond wins, expected closeErr=ErrConflict, got %v", closeErr)
	}
}
