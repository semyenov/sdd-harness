package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestTaskMailPostgresMigrationIdempotencyQuotaAndTxRollback(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	pg := NewPGStore(pool)

	suffix := uuid.NewString()[:8]
	devID := "pg-dev-" + suffix
	leadID := "pg-lead-" + suffix
	if err := pg.UpsertActor(ctx, Actor{ID: devID, Name: "PG Dev", Role: contracts.RoleMember, TokenHash: HashToken("pg-dev-" + suffix), Active: true}); err != nil {
		t.Fatalf("UpsertActor dev: %v", err)
	}
	if err := pg.UpsertActor(ctx, Actor{ID: leadID, Name: "PG Lead", Role: contracts.RoleAdmin, TokenHash: HashToken("pg-lead-" + suffix), Active: true}); err != nil {
		t.Fatalf("UpsertActor lead: %v", err)
	}
	task, err := pg.CreateTask(ctx, CreateTaskInput{Title: "PG Mail " + suffix, TicketKey: "PG-" + suffix, CreatedBy: devID})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// 1. G3: restricted parent + CreateActionPage с IdempotencyKey и Audience="team" -> наследование restricted + идемпотентный повтор без ложного ErrConflict.
	parentMsg, isNew, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		IdempotencyKey:   "pg-parent-" + suffix,
		AuthorActorID:    devID,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: leadID,
		Audience:         AudienceRestricted,
		Kind:             TaskMessageKindQuestion,
		RequirementRef:   "R3",
		VersionRef:       "v1",
		BodyMarkdown:     "Restricted PG parent",
	}, nil)
	if err != nil || !isNew {
		t.Fatalf("PostTaskMessage parent: isNew=%v err=%v", isNew, err)
	}
	pageReq := ActionPage{
		IdempotencyKey:   "pg-page-" + suffix,
		TaskID:           task.ID,
		CreatedBy:        devID,
		RecipientActorID: leadID,
		Audience:         AudienceTeam,
		RequirementRef:   "R3",
		VersionRef:       "v1",
		ParentMessageID:  parentMsg.ID,
		Title:            "PG Restricted Child",
		BodyMarkdown:     "Выберите вариант",
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "a", Label: "A"}},
		AllowComment:     true,
	}
	p1, created1, err := pg.CreateActionPage(ctx, pageReq)
	if err != nil || !created1 || p1.Audience != AudienceRestricted {
		t.Fatalf("G3 PG CreateActionPage 1: audience=%s created=%v err=%v", p1.Audience, created1, err)
	}
	p2, created2, err := pg.CreateActionPage(ctx, pageReq)
	if err != nil || created2 || p2.ID != p1.ID {
		t.Fatalf("G3 PG CreateActionPage idempotent replay failed: id=%s want=%s created=%v err=%v", p2.ID, p1.ID, created2, err)
	}

	// 2. Атомарный откат RecordActionPageResponseTx при конфликте SHA и последующий атомарный коммит.
	msgsBefore, _ := pg.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task.ID, Limit: 50})
	eventsBefore, _ := pg.ListEventsSince(ctx, 0, 500)
	if _, _, err := pg.RecordActionPageResponseTx(ctx, p1.ID, "wrong-sha", ActionPageResponse{
		ActorID:     leadID,
		ActorName:   "PG Lead",
		SelectedIDs: []string{"a"},
	}, &contracts.Event{Kind: contracts.EventActionPageResponded, EntityID: p1.ID, Summary: "should rollback"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on wrong SHA, got %v", err)
	}
	msgsAfterFail, _ := pg.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task.ID, Limit: 50})
	eventsAfterFail, _ := pg.ListEventsSince(ctx, 0, 500)
	if len(msgsAfterFail) != len(msgsBefore) || len(eventsAfterFail) != len(eventsBefore) {
		t.Fatalf("RecordActionPageResponseTx leaked partial state on rollback: msgs %d->%d events %d->%d", len(msgsBefore), len(msgsAfterFail), len(eventsBefore), len(eventsAfterFail))
	}

	updated, replyMsg, err := pg.RecordActionPageResponseTx(ctx, p1.ID, p1.ContentSHA256, ActionPageResponse{
		ActorID:     leadID,
		ActorName:   "PG Lead",
		SelectedIDs: []string{"a"},
		Comment:     "Ок в PG",
	}, &contracts.Event{Kind: contracts.EventActionPageResponded, EntityID: p1.ID, Summary: "committed"})
	if err != nil || updated.Status != ActionPageStatusAnswered || replyMsg != nil {
		t.Fatalf("RecordActionPageResponseTx commit failed: updated=%+v reply=%+v err=%v", updated, replyMsg, err)
	}
	msgsAfterCommit, _ := pg.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task.ID, Limit: 50})
	if len(msgsAfterCommit) != len(msgsBefore) {
		t.Fatalf("expected no echo message in PG task_messages after ActionPage response, before=%d after=%d", len(msgsBefore), len(msgsAfterCommit))
	}

	// 3. G4: неадресная квота агента + идемпотентный повтор на 20-м сообщении не возвращает ложный ErrRateLimited.
	var key20 string
	for i := 0; i < DefaultAgentMailHourlyQuota; i++ {
		k := fmt.Sprintf("pg-unaddr-%s-%d", suffix, i)
		if i == DefaultAgentMailHourlyQuota-1 {
			key20 = k
		}
		if _, _, err := pg.PostTaskMessage(ctx, TaskMessage{
			TaskID:         task.ID,
			IdempotencyKey: k,
			AuthorActorID:  devID,
			AuthorKind:     TaskMessageAuthorAgent,
			Kind:           TaskMessageKindQuestion,
			BodyMarkdown:   fmt.Sprintf("unaddr %d", i),
		}, nil); err != nil {
			t.Fatalf("PG unaddressed msg %d failed: %v", i, err)
		}
	}
	// Повтор 20-го сообщения с тем же ключом должен вернуть существующее сообщение, а НЕ ErrRateLimited.
	if _, isNewReplay, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:         task.ID,
		IdempotencyKey: key20,
		AuthorActorID:  devID,
		AuthorKind:     TaskMessageAuthorAgent,
		Kind:           TaskMessageKindQuestion,
		BodyMarkdown:   fmt.Sprintf("unaddr %d", DefaultAgentMailHourlyQuota-1),
	}, nil); err != nil || isNewReplay {
		t.Fatalf("G4: idempotent replay at quota boundary must succeed, isNew=%v err=%v", isNewReplay, err)
	}
	// 21-е новое сообщение -> ErrRateLimited.
	if _, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: devID,
		AuthorKind:    TaskMessageAuthorAgent,
		Kind:          TaskMessageKindQuestion,
		BodyMarkdown:  "unaddr overflow",
	}, nil); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("G4: expected ErrRateLimited on 21st unaddressed PG message, got %v", err)
	}

	// 4. SDD-7: CloseActionPage в PostgreSQL -- open -> closed (closedNow=true), идемпотентный повтор (closedNow=false),
	// освобождение idx_action_pages_open_dedup и ErrConflict при попытке закрыть answered-страницу.
	closePage, createdClose, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:           task.ID,
		CreatedBy:        devID,
		RecipientActorID: leadID,
		Audience:         AudienceTeam,
		RequirementRef:   "R-CLOSE",
		VersionRef:       "v1",
		Title:            "PG Closeable",
		BodyMarkdown:     "Body",
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "a", Label: "A"}},
	})
	if err != nil || !createdClose {
		t.Fatalf("PG CreateActionPage for close: created=%v err=%v", createdClose, err)
	}
	closedPG, closedNowPG, err := pg.CloseActionPage(ctx, closePage.ID, devID, "Подтверждено в чате")
	if err != nil || !closedNowPG || closedPG.Status != ActionPageStatusClosed || closedPG.CloseReason != "Подтверждено в чате" || closedPG.ClosedAt == nil {
		t.Fatalf("PG CloseActionPage 1: page=%+v closedNow=%v err=%v", closedPG, closedNowPG, err)
	}
	closedPG2, closedNowPG2, err := pg.CloseActionPage(ctx, closePage.ID, leadID, "Повтор")
	if err != nil || closedNowPG2 || closedPG2.ClosedBy != devID || closedPG2.CloseReason != "Подтверждено в чате" {
		t.Fatalf("PG CloseActionPage idempotent replay: page=%+v closedNow=%v err=%v", closedPG2, closedNowPG2, err)
	}
	reopenedSlot, createdSlot, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:           task.ID,
		CreatedBy:        devID,
		RecipientActorID: leadID,
		Audience:         AudienceTeam,
		RequirementRef:   "R-CLOSE",
		VersionRef:       "v1",
		Title:            "PG New After Close",
		BodyMarkdown:     "Body 2",
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "a", Label: "A"}},
	})
	if err != nil || !createdSlot || reopenedSlot.ID == closePage.ID {
		t.Fatalf("PG closed page must free idx_action_pages_open_dedup slot: id=%s created=%v err=%v", reopenedSlot.ID, createdSlot, err)
	}
	if _, closedAnsNow, err := pg.CloseActionPage(ctx, p1.ID, devID, "Нельзя"); !errors.Is(err, ErrConflict) || closedAnsNow {
		t.Fatalf("PG CloseActionPage on answered page must return ErrConflict, got closedNow=%v err=%v", closedAnsNow, err)
	}
}

func TestWave3PostgresDecisionDedupSQLACLSearchAndBatchWorkflows(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	pg := NewPGStore(pool)

	suffix := uuid.NewString()[:8]
	adminID := "w3-admin-" + suffix
	dev1ID := "w3-dev1-" + suffix
	dev2ID := "w3-dev2-" + suffix
	for _, a := range []Actor{
		{ID: adminID, Name: "W3 Admin", Role: contracts.RoleAdmin, TokenHash: HashToken(adminID), Active: true},
		{ID: dev1ID, Name: "W3 Dev1", Role: contracts.RoleMember, TokenHash: HashToken(dev1ID), Active: true},
		{ID: dev2ID, Name: "W3 Dev2", Role: contracts.RoleMember, TokenHash: HashToken(dev2ID), Active: true},
	} {
		if err := pg.UpsertActor(ctx, a); err != nil {
			t.Fatalf("UpsertActor %s: %v", a.ID, err)
		}
	}

	// 1. 00012: kind/target_id open-target dedup + освобождение слота после закрытия.
	targetID := "prop-" + suffix
	dp1, isNew1, err := pg.CreateActionPage(ctx, ActionPage{
		Kind:         ActionPageKindProposalApprove,
		TargetID:     targetID,
		TargetSHA256: "sha-v1",
		CreatedBy:    dev1ID,
		Audience:     AudienceTeam,
		Title:        "Decision " + suffix,
		BodyMarkdown: "Body",
		Mode:         ActionPageModeSingle,
		Options:      []ActionPageOption{{ID: "approve", Label: "Approve"}},
	})
	if err != nil || !isNew1 || dp1.Kind != ActionPageKindProposalApprove || dp1.TargetID != targetID {
		t.Fatalf("CreateActionPage decision 1: page=%+v isNew=%v err=%v", dp1, isNew1, err)
	}
	dp2, isNew2, err := pg.CreateActionPage(ctx, ActionPage{
		Kind:         ActionPageKindProposalApprove,
		TargetID:     targetID,
		TargetSHA256: "sha-v1",
		CreatedBy:    adminID,
		Audience:     AudienceTeam,
		Title:        "Decision dup " + suffix,
		BodyMarkdown: "Body 2",
		Mode:         ActionPageModeSingle,
		Options:      []ActionPageOption{{ID: "approve", Label: "Approve"}},
	})
	if err != nil || isNew2 || dp2.ID != dp1.ID {
		t.Fatalf("CreateActionPage open-target dedup failed: id=%s want=%s isNew=%v err=%v", dp2.ID, dp1.ID, isNew2, err)
	}

	// 2. SQL ACL ДО LIMIT (>200 чужих restricted страниц не вытесняют страницу dev1) + поиск STRPOS с кириллицей и спецсимволами % _ '.
	minePage, _, err := pg.CreateActionPage(ctx, ActionPage{
		CreatedBy:        adminID,
		RecipientActorID: dev1ID,
		Audience:         AudienceRestricted,
		Title:            "Кириллица 100%_тест 'кавычка' " + suffix,
		BodyMarkdown:     "Текст для dev1",
		Mode:             ActionPageModeConfirm,
		Options:          []ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage mine: %v", err)
	}
	for i := 0; i < 205; i++ {
		if _, _, err := pg.CreateActionPage(ctx, ActionPage{
			CreatedBy:        adminID,
			RecipientActorID: dev2ID,
			Audience:         AudienceRestricted,
			Title:            fmt.Sprintf("Restricted filler %s %d", suffix, i),
			BodyMarkdown:     "hidden",
			Mode:             ActionPageModeConfirm,
			Options:          []ActionPageOption{{ID: "ok", Label: "OK"}},
		}); err != nil {
			t.Fatalf("CreateActionPage filler %d: %v", i, err)
		}
	}
	foundPages, err := pg.ListActionPages(ctx, ActionPageFilter{
		Query:         "100%_ТЕСТ 'кавычка' " + suffix,
		ViewerActorID: dev1ID,
		EnforceACL:    true,
		Limit:         10,
	})
	if err != nil || len(foundPages) != 1 || foundPages[0].ID != minePage.ID {
		t.Fatalf("PG SQL ACL + literal STRPOS search failed: len=%d err=%v", len(foundPages), err)
	}
	// Fail-closed EnforceACL с пустым ViewerActorID не возвращает restricted страницы.
	emptyActorPages, err := pg.ListActionPages(ctx, ActionPageFilter{
		Query:      "100%_ТЕСТ 'кавычка' " + suffix,
		EnforceACL: true,
		Limit:      10,
	})
	if err != nil || len(emptyActorPages) != 0 {
		t.Fatalf("expected fail-closed empty result for EnforceACL without viewer, got len=%d err=%v", len(emptyActorPages), err)
	}

	// 3. PGStore.ListWorkflows: игнорирует невалидный UUID и включает задачи без строки в task_workflows (LEFT JOIN).
	taskNoWF, err := pg.CreateTask(ctx, CreateTaskInput{Title: "No WF " + suffix, CreatedBy: dev1ID})
	if err != nil {
		t.Fatalf("CreateTask noWF: %v", err)
	}
	taskWithWF, err := pg.CreateTask(ctx, CreateTaskInput{Title: "With WF " + suffix, CreatedBy: dev1ID})
	if err != nil {
		t.Fatalf("CreateTask withWF: %v", err)
	}
	if _, err := pg.WriteWorkflow(ctx, taskWithWF.ID, dev1ID, WorkflowCommand{
		Key:      "k-draft-" + suffix,
		Action:   "draft",
		Expected: 0,
		Version:  "v1",
		Spec:     &WorkflowVersion{Requirements: map[string]string{"R1": "Req 1"}},
	}, false); err != nil {
		t.Fatalf("WriteWorkflow draft: %v", err)
	}
	if _, err := pg.WriteWorkflow(ctx, taskWithWF.ID, dev1ID, WorkflowCommand{
		Key:      "k-req-" + suffix,
		Action:   "request",
		Expected: 1,
		Decision: &WorkflowDecision{
			Reviewer: dev2ID,
			Action:   "approve",
			Version:  "v1",
			Key:      "d-" + suffix,
		},
	}, false); err != nil {
		t.Fatalf("WriteWorkflow request: %v", err)
	}
	wfs, err := pg.ListWorkflows(ctx, []string{"not-a-uuid", taskNoWF.ID, taskWithWF.ID})
	if err != nil {
		t.Fatalf("ListWorkflows: %v", err)
	}
	if _, ok := wfs[taskNoWF.ID]; !ok {
		t.Fatalf("expected task without workflow row to be present in ListWorkflows map")
	}
	if wf, ok := wfs[taskWithWF.ID]; !ok || wf.Pending == nil || wf.Pending.Reviewer != dev2ID {
		t.Fatalf("expected pending workflow in ListWorkflows, got %+v", wf)
	}
	// Workflow reviewer (dev2) видит restricted сообщение в задаче через SQL ACL.
	restrMsg, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:        taskWithWF.ID,
		AuthorActorID: dev1ID,
		AuthorKind:    TaskMessageAuthorHuman,
		Audience:      AudienceRestricted,
		Kind:          TaskMessageKindQuestion,
		BodyMarkdown:  "Приватный %_вопрос для ревьюера " + suffix,
	}, nil)
	if err != nil {
		t.Fatalf("PostTaskMessage restricted: %v", err)
	}
	reviewerMsgs, err := pg.ListTaskMessages(ctx, TaskMessageFilter{
		TaskID:        taskWithWF.ID,
		Query:         "%_ВОПРОС ДЛЯ РЕВЬЮЕРА " + suffix,
		ViewerActorID: dev2ID,
		EnforceACL:    true,
		Limit:         10,
	})
	if err != nil || len(reviewerMsgs) != 1 || reviewerMsgs[0].ID != restrMsg.ID {
		t.Fatalf("expected workflow reviewer to see restricted message via SQL ACL, got len=%d err=%v", len(reviewerMsgs), err)
	}
}

func TestTaskMailQuotaLockKeyNoNULAndInjective(t *testing.T) {
	cases := [][2]string{
		{"dev-1", "dev-1"},
		{"dev-1", ""},
		{"", "dev-2"},
		{"a:b", "c"},
		{"a", "b:c"},
		{"dev\x00-1", "dev\x00-2"},
	}
	for _, tc := range cases {
		key := taskMailQuotaLockKey(tc[0], tc[1])
		if strings.ContainsRune(key, 0) {
			t.Fatalf("taskMailQuotaLockKey(%q, %q) contains NUL byte: %q", tc[0], tc[1], key)
		}
		if !utf8.ValidString(key) {
			t.Fatalf("taskMailQuotaLockKey(%q, %q) is not valid UTF-8: %q", tc[0], tc[1], key)
		}
	}
	if k1, k2 := taskMailQuotaLockKey("a:b", "c"), taskMailQuotaLockKey("a", "b:c"); k1 == k2 {
		t.Fatalf("expected distinct lock keys for (a:b, c) and (a, b:c), both got %q", k1)
	}
	if k1, k2 := taskMailQuotaLockKey("dev-1", ""), taskMailQuotaLockKey("", "dev-1"); k1 == k2 {
		t.Fatalf("expected distinct lock keys for (dev-1, '') and ('', dev-1), both got %q", k1)
	}
}
