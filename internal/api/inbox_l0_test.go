package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestInboxAllGateL0MixedThreadSearchAndACL(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin 1", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task1, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Журнал релизов альфа",
		TicketKey:       "SDD-101",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	task2, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Закрытая задача dev-1",
		TicketKey:       "SDD-102",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	task3, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Только вопрос без L0",
		TicketKey:       "SDD-103",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	t0 := time.Now().UTC().Add(-10 * time.Minute)
	// T1: сначала L0 status_note, затем более новый L1 question, затем L1 reply.
	l0Msg, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task1.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  "проверки пройдены успешно",
		CreatedAt:     t0,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	qMsg, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task1.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindQuestion,
		BodyMarkdown:  "Нужно ли уточнять контракт?",
		CreatedAt:     t0.Add(2 * time.Minute),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task1.ID,
		ParentID:      qMsg.ID,
		AuthorActorID: "dev-2",
		AuthorKind:    store.TaskMessageAuthorHuman,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindReply,
		BodyMarkdown:  "проверки пройдены повторно, уникальный-ответ-l1",
		CreatedAt:     t0.Add(4 * time.Minute),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// T2: приватная restricted L0-заметка (видна dev-1 и admin-1, но НЕ dev-2).
	restrictedL0, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task2.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceRestricted,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  "Приватный статус выполнения T2",
		CreatedAt:     t0.Add(5 * time.Minute),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// T3: тред без L0-сообщений (только L1 question).
	_, _, err = repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task3.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindQuestion,
		BodyMarkdown:  "Обычный вопрос без status_note",
		CreatedAt:     t0.Add(6 * time.Minute),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	getInbox := func(path, token string) []InboxItem {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s failed %d: %s", path, resp.StatusCode, string(raw))
		}
		var out struct {
			Items []InboxItem `json:"items"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		return out.Items
	}

	// 1. /api/v1/inbox?scope=all&gate=L0 для dev-1: видит T1 (с якорем на status_note!) и приватный T2, но не T3.
	dev1Items := getInbox("/api/v1/inbox?scope=all&gate=L0", "dev1-tok")
	if len(dev1Items) != 2 {
		t.Fatalf("dev-1 expected 2 L0 items (T1 and T2), got %d: %+v", len(dev1Items), dev1Items)
	}
	foundT1, foundT2 := false, false
	for _, it := range dev1Items {
		if it.GateLevel != store.GateLevelL0 {
			t.Fatalf("expected gate_level=L0, got %+v", it)
		}
		if it.TaskID == task1.ID {
			foundT1 = true
			if it.ID != l0Msg.ID || it.Kind != store.TaskMessageKindStatusNote {
				t.Fatalf("expected T1 anchored to status_note %s, got %+v", l0Msg.ID, it)
			}
		}
		if it.TaskID == task2.ID {
			foundT2 = true
			if it.ID != restrictedL0.ID || it.Audience != store.AudienceRestricted {
				t.Fatalf("expected T2 anchored to restricted status_note %s, got %+v", restrictedL0.ID, it)
			}
		}
	}
	if !foundT1 || !foundT2 {
		t.Fatalf("dev-1 missing expected threads: foundT1=%v foundT2=%v items=%+v", foundT1, foundT2, dev1Items)
	}

	// 2. /api/v1/inbox?scope=all&gate=L0 для dev-2: видит T1, но НЕ видит приватную T2 (строгий ACL).
	dev2Items := getInbox("/api/v1/inbox?scope=all&gate=L0", "dev2-tok")
	if len(dev2Items) != 1 || dev2Items[0].TaskID != task1.ID || dev2Items[0].ID != l0Msg.ID || dev2Items[0].GateLevel != store.GateLevelL0 {
		t.Fatalf("dev-2 expected only T1 L0 status_note, got %+v", dev2Items)
	}

	// 3. HTML /inbox?scope=all&gate=L0 для dev-1 и dev-2.
	getHTML := func(path, token string) string {
		t.Helper()
		cookie, _ := loginCookieSession(t, ts.URL, token)
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s HTML failed %d: %s", path, resp.StatusCode, string(raw))
		}
		return string(raw)
	}

	htmlDev1 := getHTML("/inbox?scope=all&gate=L0", "dev1-tok")
	if !strings.Contains(htmlDev1, "проверки пройдены успешно") || !strings.Contains(htmlDev1, "Приватный статус выполнения T2") {
		t.Fatalf("dev-1 HTML /inbox?scope=all&gate=L0 missing expected L0 notes")
	}
	htmlDev2 := getHTML("/inbox?scope=all&gate=L0", "dev2-tok")
	if !strings.Contains(htmlDev2, "проверки пройдены успешно") {
		t.Fatalf("dev-2 HTML /inbox?scope=all&gate=L0 missing team L0 note")
	}
	if strings.Contains(htmlDev2, "Приватный статус выполнения T2") || strings.Contains(htmlDev2, task2.ID) {
		t.Fatalf("dev-2 HTML /inbox?scope=all&gate=L0 leaked restricted L0 note")
	}

	// 4. Поиск q с фильтром gate=L0 сопоставляет только L0-сообщения (не сбивается на более новый reply).
	qMatches := getInbox("/api/v1/inbox?scope=all&gate=L0&q="+url.QueryEscape("проверки"), "dev2-tok")
	if len(qMatches) != 1 || qMatches[0].TaskID != task1.ID || qMatches[0].ID != l0Msg.ID || qMatches[0].GateLevel != store.GateLevelL0 {
		t.Fatalf("expected q=проверки&gate=L0 to anchor to status_note %s, got %+v", l0Msg.ID, qMatches)
	}

	// 5. Поиск q, совпадающий только с L1 reply, не должен возвращать тред при gate=L0.
	qOnlyL1 := getInbox("/api/v1/inbox?scope=all&gate=L0&q="+url.QueryEscape("уникальный-ответ-l1"), "dev2-tok")
	if len(qOnlyL1) != 0 {
		t.Fatalf("expected no L0 items when q matches only L1 reply, got %+v", qOnlyL1)
	}

	// 6. Поиск q по заголовку и ticket_key задачи при gate=L0 возвращает тред с якорем на L0.
	qByTitle := getInbox("/api/v1/inbox?scope=all&gate=L0&q="+url.QueryEscape("альфа"), "dev2-tok")
	if len(qByTitle) != 1 || qByTitle[0].ID != l0Msg.ID || qByTitle[0].GateLevel != store.GateLevelL0 {
		t.Fatalf("expected q by task title with gate=L0 to anchor to status_note, got %+v", qByTitle)
	}
	qByTicket := getInbox("/api/v1/inbox?scope=all&gate=L0&q="+url.QueryEscape("SDD-101"), "dev2-tok")
	if len(qByTicket) != 1 || qByTicket[0].ID != l0Msg.ID || qByTicket[0].GateLevel != store.GateLevelL0 {
		t.Fatalf("expected q by ticket_key with gate=L0 to anchor to status_note, got %+v", qByTicket)
	}

	// 7. scope=waiting&gate=L0 всегда пусто (даже при совпадении q).
	if waitItems := getInbox("/api/v1/inbox?scope=waiting&gate=L0", "dev1-tok"); len(waitItems) != 0 {
		t.Fatalf("expected 0 items for waiting&gate=L0, got %+v", waitItems)
	}
	if waitQItems := getInbox("/api/v1/inbox?scope=waiting&gate=L0&q="+url.QueryEscape("проверки"), "dev1-tok"); len(waitQItems) != 0 {
		t.Fatalf("expected 0 items for waiting&gate=L0&q, got %+v", waitQItems)
	}

	// 8. POST status_note через HTTP API не сбивает scope=all&gate=L0 и обновляет якорь на более свежий L0.
	payload, _ := json.Marshal(map[string]any{
		"kind":          "status_note",
		"body_markdown": "Вторая L0-заметка после вопроса",
	})
	postReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks/"+task1.ID+"/messages", bytes.NewReader(payload))
	postReq.Header.Set("Authorization", "Bearer dev1-tok")
	postReq.Header.Set("Content-Type", "application/json")
	postResp, err := http.DefaultClient.Do(postReq)
	if err != nil {
		t.Fatal(err)
	}
	postBody, _ := io.ReadAll(postResp.Body)
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusOK {
		t.Fatalf("POST status_note failed %d: %s", postResp.StatusCode, string(postBody))
	}
	var posted struct {
		Message store.TaskMessage `json:"message"`
	}
	_ = json.Unmarshal(postBody, &posted)
	dev2After := getInbox("/api/v1/inbox?scope=all&gate=L0", "dev2-tok")
	if len(dev2After) != 1 || dev2After[0].ID != posted.Message.ID {
		t.Fatalf("expected newest status_note %s as anchor, got %+v", posted.Message.ID, dev2After)
	}
}

func TestInboxGateL0NotStarvedPast500L1Messages(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	l0Task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Старый L0 журнал",
		TicketKey:       "SDD-501",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Старое decision_note",
		TicketKey:       "SDD-502",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	noisyTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Шумный L1 тред",
		TicketKey:       "SDD-503",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	baseTime := time.Now().UTC().Add(-2 * time.Hour)
	oldStatus, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        l0Task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  "Старая L0 status_note до 520 L1-сообщений",
		CreatedAt:     baseTime,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	oldDecision, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        decisionTask.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorSystem,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindDecisionNote,
		BodyMarkdown:  "Старая L0 decision_note до 520 L1-сообщений",
		CreatedAt:     baseTime.Add(time.Second),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Создаем >500 более свежих L1-сообщений (включая в том же треде l0Task и в шумном треде).
	for i := 0; i < 520; i++ {
		targetTaskID := noisyTask.ID
		if i%10 == 0 {
			targetTaskID = l0Task.ID
		}
		_, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
			TaskID:        targetTaskID,
			AuthorActorID: "dev-1",
			AuthorKind:    store.TaskMessageAuthorHuman,
			Audience:      store.AudienceTeam,
			Kind:          store.TaskMessageKindReply,
			BodyMarkdown:  "L1 reply flood item",
			CreatedAt:     baseTime.Add(time.Minute + time.Duration(i)*time.Second),
		}, nil)
		if err != nil {
			t.Fatalf("post flood reply %d: %v", i, err)
		}
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/inbox?scope=all&gate=L0", nil)
	req.Header.Set("Authorization", "Bearer dev1-tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET inbox gate=L0 failed %d: %s", resp.StatusCode, string(raw))
	}
	var out struct {
		Items []InboxItem `json:"items"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 {
		t.Fatalf("expected both L0 threads to survive >500 L1 messages, got %d: %+v", len(out.Items), out.Items)
	}
	seenIDs := map[string]bool{}
	for _, it := range out.Items {
		if it.GateLevel != store.GateLevelL0 {
			t.Fatalf("expected gate_level=L0, got %+v", it)
		}
		seenIDs[it.ID] = true
	}
	if !seenIDs[oldStatus.ID] || !seenIDs[oldDecision.ID] {
		t.Fatalf("missing expected L0 anchors (%s, %s), got %+v", oldStatus.ID, oldDecision.ID, out.Items)
	}

	// Поиск по ticket_key задачи, у которой >500 более свежих L1 сообщений, все равно находит L0-якорь.
	qReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/inbox?scope=all&gate=L0&q=SDD-501", nil)
	qReq.Header.Set("Authorization", "Bearer dev1-tok")
	qResp, err := http.DefaultClient.Do(qReq)
	if err != nil {
		t.Fatal(err)
	}
	defer qResp.Body.Close()
	qRaw, _ := io.ReadAll(qResp.Body)
	var qOut struct {
		Items []InboxItem `json:"items"`
	}
	if err := json.Unmarshal(qRaw, &qOut); err != nil {
		t.Fatal(err)
	}
	if len(qOut.Items) != 1 || qOut.Items[0].ID != oldStatus.ID {
		t.Fatalf("expected ticket_key search to find old status_note %s despite L1 flood, got %+v", oldStatus.ID, qOut.Items)
	}
}
