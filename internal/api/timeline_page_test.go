package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestTimelineTimeBucketsAndCollapsing(t *testing.T) {
	now := time.Date(2026, 4, 10, 15, 0, 0, 0, time.UTC)

	cases := []struct {
		name    string
		ts      time.Time
		wantKey string
		wantLbl string
	}{
		{"now", now.Add(-3 * time.Minute), "now", "Сейчас"},
		{"hour", now.Add(-25 * time.Minute), "hour", "Последний час"},
		{"today", now.Add(-4 * time.Hour), "today", "Сегодня"},
		{"yesterday", now.AddDate(0, 0, -1), "yesterday", "Вчера"},
		{"earlier", now.AddDate(0, 0, -4), "earlier", "Ранее"},
	}
	for _, tc := range cases {
		k, lbl := timelineTimeBucket(now, tc.ts)
		if k != tc.wantKey || lbl != tc.wantLbl {
			t.Fatalf("%s: got (%q, %q), want (%q, %q)", tc.name, k, lbl, tc.wantKey, tc.wantLbl)
		}
	}

	nodes := []views.TimelineNode{
		{Seq: 5, Kind: "context.updated", KindLabel: "Обновлен контекст", Tone: "neutral", Summary: "sync 3", CollapsedCount: 1, IsSystem: true},
		{Seq: 4, Kind: "context.updated", KindLabel: "Обновлен контекст", Tone: "neutral", Summary: "sync 2", CollapsedCount: 1, IsSystem: true},
		{Seq: 3, Kind: "context.updated", KindLabel: "Обновлен контекст", Tone: "neutral", Summary: "sync 1", CollapsedCount: 1, IsSystem: true},
		{Seq: 2, Kind: "proposal.approved", KindLabel: "Предложение утверждено", Tone: "ok", Summary: "approved", CollapsedCount: 1, IsSystem: false},
		{Seq: 1, Kind: "task.created", KindLabel: "Создана задача", Tone: "accent", Summary: "old task", CollapsedCount: 1, IsSystem: false},
	}
	timestamps := []time.Time{
		now.Add(-2 * time.Minute),
		now.Add(-3 * time.Minute),
		now.Add(-4 * time.Minute),
		now.Add(-30 * time.Minute),
		now.AddDate(0, 0, -3),
	}

	groups := buildTimelineGroups(now, nodes, timestamps, true)
	if len(groups) != 3 {
		t.Fatalf("expected 3 groups (now, hour, earlier), got %d", len(groups))
	}
	if groups[0].Key != "now" || len(groups[0].Nodes) != 1 || groups[0].Nodes[0].CollapsedCount != 3 {
		t.Fatalf("expected 3 consecutive system events collapsed in 'now', got %+v", groups[0])
	}
	if groups[1].Key != "hour" || len(groups[1].Nodes) != 1 {
		t.Fatalf("expected 1 node in 'hour', got %+v", groups[1])
	}
	if groups[2].Key != "earlier" || len(groups[2].Nodes) != 1 {
		t.Fatalf("expected 1 node in 'earlier', got %+v", groups[2])
	}
}

func TestTimelinePageSSRFilterLinksCSPAndNav(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Seed important events across 5-color tones and canonical links, plus technical noise.
	seedEvents := []contracts.Event{
		{
			Kind:     contracts.EventSpecUpdated,
			SpecID:   "web-ui-and-design-system",
			EntityID: "web-ui-and-design-system",
			Summary:  "Обновлена спецификация таймлайна",
		},
		{
			Kind:     contracts.EventActionPageCreated,
			EntityID: "page-checkpoint-1",
			Summary:  "Чекпоинт согласования плана",
		},
		{
			Kind:     contracts.EventTaskCreated,
			EntityID: "task-timeline-1",
			Summary:  "Создана задача таймлайна",
		},
		{
			Kind:     contracts.EventProposalRejected,
			EntityID: "prop-reject-1",
			Summary:  "Отклонено спорное предложение",
		},
		{
			Kind:     contracts.EventWorkflowDecisionRecorded,
			EntityID: "dec-1",
			Summary:  "Утверждено решение по ревью",
			Payload:  map[string]any{"review_id": "rev-42"},
		},
		{
			Kind:     contracts.EventContextUpdated,
			SpecID:   "web-ui-and-design-system",
			Summary:  "Шум синхронизации контекста 1",
		},
		{
			Kind:     contracts.EventContextUpdated,
			SpecID:   "web-ui-and-design-system",
			Summary:  "Шум синхронизации контекста 2",
		},
		{
			Kind:     contracts.EventKind("git.doc_updated"),
			Summary:  "Массовое обновление git.doc_updated",
		},
	}
	for _, ev := range seedEvents {
		if _, err := repo.AppendEvent(ctx, ev); err != nil {
			t.Fatalf("append event %s: %v", ev.Kind, err)
		}
	}

	// 1. Unauthenticated request -> login form only, no event leak.
	codeUnauth, hdrUnauth, htmlUnauth := editorialGetHTML(t, ts, "/timeline", nil)
	if codeUnauth != http.StatusOK || hdrUnauth.Get("Content-Security-Policy") != actionPageCSP || hdrUnauth.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected unauth /timeline status=%d csp=%q cc=%q", codeUnauth, hdrUnauth.Get("Content-Security-Policy"), hdrUnauth.Get("Cache-Control"))
	}
	if !strings.Contains(htmlUnauth, `id="login-form"`) || strings.Contains(htmlUnauth, "Обновлена спецификация таймлайна") {
		t.Fatalf("unauth /timeline leaked data or missed login-form")
	}

	// 2. Authenticated default mode ("important").
	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	codeImp, hdrImp, htmlImp := editorialGetHTML(t, ts, "/timeline", adminCookies)
	if codeImp != http.StatusOK || hdrImp.Get("Content-Security-Policy") != actionPageCSP || hdrImp.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected auth /timeline status=%d csp=%q cc=%q", codeImp, hdrImp.Get("Content-Security-Policy"), hdrImp.Get("Cache-Control"))
	}
	if strings.Contains(htmlImp, `style="`) {
		t.Fatalf("/timeline HTML must not contain inline style= attribute")
	}
	if strings.Contains(htmlImp, "http://") {
		t.Fatalf("/timeline HTML must not contain http:// URLs")
	}

	for _, want := range []string{
		`href="/timeline"`,
		`>Таймлайн</span>`,
		`Таймлайн — CTX`,
		`data-timeline-group="now"`,
		`Сейчас`,
		`data-timeline-tone="ok"`,
		`data-timeline-tone="warn"`,
		`data-timeline-tone="accent"`,
		`data-timeline-tone="danger"`,
		`href="/specs/web-ui-and-design-system"`,
		`href="/pages/page-checkpoint-1"`,
		`href="/tasks/task-timeline-1"`,
		`href="/proposals/prop-reject-1"`,
		`href="/reviews/rev-42"`,
		"Обновлена спецификация таймлайна",
		"Чекпоинт согласования плана",
		"Создана задача таймлайна",
		"Отклонено спорное предложение",
		"Утверждено решение по ревью",
	} {
		if !strings.Contains(htmlImp, want) {
			t.Fatalf("/timeline (important) missing %q", want)
		}
	}
	for _, noise := range []string{
		"Шум синхронизации контекста 1",
		"Массовое обновление git.doc_updated",
	} {
		if strings.Contains(htmlImp, noise) {
			t.Fatalf("/timeline (important) should hide technical noise %q", noise)
		}
	}

	// 3. Mode "all" shows technical events and collapses consecutive same-kind system events.
	codeAll, _, htmlAll := editorialGetHTML(t, ts, "/timeline?mode=all", adminCookies)
	if codeAll != http.StatusOK {
		t.Fatalf("/timeline?mode=all status=%d", codeAll)
	}
	for _, want := range []string{
		`data-timeline-tone="neutral"`,
		"Массовое обновление git.doc_updated",
		"×2",
	} {
		if !strings.Contains(htmlAll, want) {
			t.Fatalf("/timeline?mode=all missing %q", want)
		}
	}
}
