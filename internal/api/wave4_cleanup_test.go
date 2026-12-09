package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestWave4LegacyContextExplorerRemovedAndAuditAudienceSQLACL(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Legacy Web SPA Context Explorer маршруты удалены (404 Not Found).
	for _, legacyPath := range []string{
		"/api/v1/context/tree?uri=viking://resources",
		"/api/v1/context/node?uri=viking://resources",
		"/api/v1/context/skills",
	} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+legacyPath, nil)
		req.Header.Set("Authorization", "Bearer admin-tok")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for sunset route %s, got %d", legacyPath, resp.StatusCode)
		}
	}

	// GET /api/v1/actors сохранен и не раскрывает token_hash.
	reqActors, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/actors", nil)
	reqActors.Header.Set("Authorization", "Bearer dev1-tok")
	respActors, err := http.DefaultClient.Do(reqActors)
	if err != nil {
		t.Fatal(err)
	}
	var actorsBody map[string]any
	_ = json.NewDecoder(respActors.Body).Decode(&actorsBody)
	respActors.Body.Close()
	if respActors.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for GET /api/v1/actors, got %d", respActors.StatusCode)
	}
	rawActors, _ := json.Marshal(actorsBody)
	if string(rawActors) == "" || len(actorsBody["actors"].([]any)) < 3 {
		t.Fatalf("expected active actors list from GET /api/v1/actors, got %s", string(rawActors))
	}
	if strings.Contains(string(rawActors), "token_hash") || strings.Contains(string(rawActors), "admin-tok") {
		t.Fatalf("GET /api/v1/actors must not expose token_hash or tokens: %s", string(rawActors))
	}

	// 2. Audit ACL до LIMIT по явному полю audience (а НЕ по подстроке в reason):
	// старое видимое событие dev-1 НЕ вытесняется 210 новыми restricted-событиями dev-2.
	oldAt := time.Now().UTC().Add(-2 * time.Hour)
	if err := repo.InsertAuditEvents(ctx, []contracts.AuditEvent{
		{
			OccurredAt: oldAt,
			ActorID:    "dev-1",
			AgentKind:  "api",
			SessionID:  "s-old",
			Phase:      contracts.PhaseSpec,
			HookEvent:  "action_page.created",
			Decision:   "allow",
			Audience:   store.AudienceRestricted,
			Reason:     "mode=single",
			FilePath:   "/pages/own-restricted",
		},
		{
			OccurredAt: oldAt.Add(time.Second),
			ActorID:    "dev-2",
			AgentKind:  "api",
			SessionID:  "s-team",
			Phase:      contracts.PhaseSpec,
			HookEvent:  "pre_tool",
			Decision:   "allow",
			Audience:   store.AudienceTeam,
			Reason:     "note mentioning audience=restricted literally",
			FilePath:   "/pages/team-visible",
		},
	}); err != nil {
		t.Fatal(err)
	}
	fillers := make([]contracts.AuditEvent, 0, 210)
	baseAt := time.Now().UTC().Add(-10 * time.Minute)
	for i := range 210 {
		fillers = append(fillers, contracts.AuditEvent{
			OccurredAt: baseAt.Add(time.Duration(i) * time.Second),
			ActorID:    "dev-2",
			AgentKind:  "api",
			SessionID:  fmt.Sprintf("s-fill-%d", i),
			Phase:      contracts.PhaseSpec,
			HookEvent:  "task_message.posted",
			Decision:   "allow",
			Audience:   store.AudienceRestricted,
			Reason:     "kind=question",
			FilePath:   fmt.Sprintf("/tasks/hidden-%d", i),
		})
	}
	if err := repo.InsertAuditEvents(ctx, fillers); err != nil {
		t.Fatal(err)
	}

	getAudit := func(token string, limit int) []contracts.AuditEvent {
		req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/audit?limit=%d", ts.URL, limit), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/v1/audit status %d", resp.StatusCode)
		}
		var out struct {
			Events []contracts.AuditEvent `json:"events"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Events
	}

	dev1Events := getAudit("dev1-tok", 10)
	if len(dev1Events) != 2 {
		t.Fatalf("expected dev-1 to see exactly 2 events (own restricted + team), got %d: %+v", len(dev1Events), dev1Events)
	}
	for _, ev := range dev1Events {
		if ev.Audience == store.AudienceRestricted && ev.ActorID != "dev-1" {
			t.Fatalf("restricted audit event of another actor leaked to dev-1: %+v", ev)
		}
	}

	adminEvents := getAudit("admin-tok", 10)
	if len(adminEvents) != 10 {
		t.Fatalf("expected admin to see 10 newest events including restricted, got %d", len(adminEvents))
	}

	// Fail-closed EnforceACL с пустым ViewerActorID скрывает все restricted записи.
	failClosed, err := repo.ListAuditEvents(ctx, store.AuditFilter{EnforceACL: true, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range failClosed {
		if ev.Audience == store.AudienceRestricted {
			t.Fatalf("EnforceACL with empty viewer leaked restricted event: %+v", ev)
		}
	}
	if len(failClosed) != 1 || failClosed[0].FilePath != "/pages/team-visible" {
		t.Fatalf("expected only team event in fail-closed empty-viewer query, got %+v", failClosed)
	}
}
