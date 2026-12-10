package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestUINotificationsListMarkReadAndFilterL0(t *testing.T) {
	mem := store.NewMemoryStore()
	ctx := context.Background()

	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "member-notif",
		Name:      "Notif Member",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-member-notif"),
		Active:    true,
	})

	task, err := mem.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:   "NOTIF-1",
		Title:       "Notification Center Task",
		Description: "Test notification center",
		CreatedBy:   "member-notif",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	// L1 action page
	pageL1, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		Kind:             store.ActionPageKindQuestion,
		GateLevel:        store.GateLevelL1,
		Title:            "L1 Question for Member",
		BodyMarkdown:     "Need quick clarification.",
		CreatedBy:        "member-notif",
		RecipientActorID: "member-notif",
		Audience:         store.AudienceTeam,
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("create L1 page: %v", err)
	}

	task2, err := mem.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:   "NOTIF-2",
		Title:       "Notification Center Task 2",
		Description: "Second task for L2",
		CreatedBy:   "member-notif",
	})
	if err != nil {
		t.Fatalf("create task2: %v", err)
	}

	// L2 action page
	pageL2, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task2.ID,
		Kind:             store.ActionPageKindQuestion,
		GateLevel:        store.GateLevelL2,
		Title:            "L2 Checkpoint Approval",
		BodyMarkdown:     "Approve checkpoint.",
		CreatedBy:        "member-notif",
		RecipientActorID: "member-notif",
		Audience:         store.AudienceTeam,
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("create L2 page: %v", err)
	}

	// L0 informational status note (must be excluded from Notification Center)
	_, _, err = mem.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "member-notif",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  "L0 background progress note",
	}, nil)
	if err != nil {
		t.Fatalf("create L0 status note: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("new scanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    mem,
		Scanner: scanner,
	})
	srv := httptest.NewServer(router)
	defer srv.Close()

	// 1. Unauthenticated request must return 401.
	unauthResp, err := http.Get(srv.URL + "/api/v1/ui/notifications")
	if err != nil {
		t.Fatalf("unauth GET: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthResp.StatusCode)
	}

	// 2. Authenticated GET lists 2 unread L1/L2 items (L0 excluded) with Cache-Control: no-store.
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/ui/notifications?unread=true&limit=20", nil)
	req.Header.Set("Authorization", "Bearer tok-member-notif")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("auth GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, string(body))
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control=no-store, got %q", cc)
	}
	var listBody UINotificationsBody
	if err := json.NewDecoder(resp.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if listBody.UnreadCount != 2 {
		t.Fatalf("expected unread_count=2, got %d (items=%+v)", listBody.UnreadCount, listBody.Items)
	}
	if len(listBody.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(listBody.Items))
	}
	for _, it := range listBody.Items {
		if it.Tier != store.GateLevelL1 && it.Tier != store.GateLevelL2 && it.Tier != store.GateLevelL3 {
			t.Fatalf("unexpected tier %q in notification center", it.Tier)
		}
		if it.Href == "" {
			t.Fatalf("expected non-empty href for item %s", it.ID)
		}
	}

	// 3. Mark L1 item as read -> unread_count decrements to 1.
	markReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/ui/notifications/"+pageL1.ID+"/read", nil)
	markReq.Header.Set("Authorization", "Bearer tok-member-notif")
	markResp, err := http.DefaultClient.Do(markReq)
	if err != nil {
		t.Fatalf("mark read: %v", err)
	}
	defer func() { _ = markResp.Body.Close() }()
	if markResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(markResp.Body)
		t.Fatalf("expected 200 on mark read, got %d: %s", markResp.StatusCode, string(body))
	}
	var markBody UINotificationActionBody
	if err := json.NewDecoder(markResp.Body).Decode(&markBody); err != nil {
		t.Fatalf("decode mark read: %v", err)
	}
	if !markBody.OK || markBody.UnreadCount != 1 {
		t.Fatalf("expected ok=true unread_count=1, got %+v", markBody)
	}

	// 4. Subsequent GET ?unread=true returns only pageL2.
	req2, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/ui/notifications?unread=true", nil)
	req2.Header.Set("Authorization", "Bearer tok-member-notif")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("auth GET 2: %v", err)
	}
	defer func() { _ = resp2.Body.Close() }()
	var listBody2 UINotificationsBody
	if err := json.NewDecoder(resp2.Body).Decode(&listBody2); err != nil {
		t.Fatalf("decode list 2: %v", err)
	}
	if listBody2.UnreadCount != 1 || len(listBody2.Items) != 1 || listBody2.Items[0].ID != pageL2.ID {
		t.Fatalf("expected only pageL2 (%s) unread, got %+v", pageL2.ID, listBody2)
	}

	// 5. Mark all as read -> unread_count becomes 0.
	allReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/ui/notifications/read-all", nil)
	allReq.Header.Set("Authorization", "Bearer tok-member-notif")
	allResp, err := http.DefaultClient.Do(allReq)
	if err != nil {
		t.Fatalf("read-all: %v", err)
	}
	defer func() { _ = allResp.Body.Close() }()
	if allResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on read-all, got %d", allResp.StatusCode)
	}
	var allBody UINotificationActionBody
	if err := json.NewDecoder(allResp.Body).Decode(&allBody); err != nil {
		t.Fatalf("decode read-all: %v", err)
	}
	if !allBody.OK || allBody.UnreadCount != 0 {
		t.Fatalf("expected ok=true unread_count=0, got %+v", allBody)
	}
}

func TestUINotificationCenterSSRAndDesktopPushAssets(t *testing.T) {
	mem := store.NewMemoryStore()
	ctx := context.Background()

	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "ui-notif-user",
		Name:      "UI Notif User",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-ui-notif"),
		Active:    true,
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("new scanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    mem,
		Scanner: scanner,
	})
	srv := httptest.NewServer(router)
	defer srv.Close()

	cookie := loginSessionCookieForToken(t, srv.URL, "tok-ui-notif")
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/tasks", nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /tasks: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /tasks, got %d", resp.StatusCode)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read /tasks body: %v", err)
	}
	html := string(bodyBytes)
	for _, needle := range []string{
		`id="ctx-notif-center"`,
		`id="ctx-notif-btn"`,
		`id="ctx-notif-badge"`,
		`id="ctx-notif-panel"`,
		`id="ctx-notif-push-toggle"`,
		`id="ctx-notif-read-all"`,
		`href="/inbox"`,
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("expected /tasks HTML to contain %q", needle)
		}
	}

	js := string(uiAssets.uiEnhance.body)
	for _, needle := range []string{
		"ctx_desktop_push_enabled",
		"Notification.requestPermission",
		"document.hidden",
		"/api/v1/ui/notifications",
		"__sddOnSSENotification",
	} {
		if !strings.Contains(js, needle) {
			t.Fatalf("expected ui_enhance.js to contain %q", needle)
		}
	}
}
