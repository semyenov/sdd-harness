package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/jobs"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/sources/achat"
	"github.com/sdd-harness/sdd-harness/internal/sources/owa"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestConnectorRoutes_RBACAndSafeStatus(t *testing.T) {
	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	if err := repo.UpsertActor(context.Background(), store.Actor{
		ID:          "dev-user",
		Name:        "Dev User",
		Role:        contracts.RoleMember,
		TokenHash:   store.HashToken("dev-token-123"),
		Active:      true,
	}); err != nil {
		t.Fatalf("UpsertActor dev: %v", err)
	}

	if err := repo.UpsertActor(context.Background(), store.Actor{
		ID:          "admin-user",
		Name:        "Admin",
		Role:        contracts.RoleAdmin,
		TokenHash:   store.HashToken("maint-token-456"),
		Active:      true,
	}); err != nil {
		t.Fatalf("UpsertActor admin: %v", err)
	}

	owaSecret := "super-secret-owa-password-xyz"
	achatSecret := "super-secret-achat-bot-token-xyz"
	rt := &jobs.ConnectorRuntime{
		OWA:   owa.ServerConfig{BaseURL: "https://owa.corp.local", Password: owaSecret, Token: "tok-owa"},
		AChat: achat.ServerConfig{BaseURL: "https://achat.corp.local", BotToken: achatSecret},
	}

	router, _ := NewRouter(Dependencies{
		Repo:             repo,
		Scanner:          scanner,
		ConnectorRuntime: rt,
		ConnectorIngestEnqueuer: func(_ context.Context, _ contracts.ConnectorIngestTrigger) (string, error) {
			return "job-123", nil
		},
	})

	// 1. Developer without maintainer/admin role gets 403 Forbidden.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/connectors/achat/ingest", bytes.NewBufferString(`{"target_ids":["chat-1"]}`))
	req.Header.Set("Authorization", "Bearer dev-token-123")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for developer, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Maintainer gets 202 Accepted.
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/connectors/owa/ingest", bytes.NewBufferString(`{"target_ids":["msg-1"],"max_items":5}`))
	req2.Header.Set("Authorization", "Bearer maint-token-456")
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for maintainer, got %d: %s", rec2.Code, rec2.Body.String())
	}

	// 3. Status endpoint returns safe status without leaking any secrets.
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/connectors/status", nil)
	req3.Header.Set("Authorization", "Bearer dev-token-123")
	rec3 := httptest.NewRecorder()
	router.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 for status, got %d: %s", rec3.Code, rec3.Body.String())
	}
	body := rec3.Body.String()
	if strings.Contains(body, owaSecret) || strings.Contains(body, achatSecret) || strings.Contains(body, "tok-owa") {
		t.Fatalf("secret leaked in /api/v1/connectors/status response: %s", body)
	}
	if !strings.Contains(body, `"enabled":true`) {
		t.Fatalf("expected enabled connectors in status response: %s", body)
	}
}
