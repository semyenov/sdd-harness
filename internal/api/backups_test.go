package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/backup"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type apiFakeBackupRunner struct{}

func (apiFakeBackupRunner) Run(_ context.Context, name string, args []string, _ []string) (string, string, error) {
	if name == "pg_dump" {
		if len(args) == 1 && args[0] == "--version" {
			return "pg_dump (PostgreSQL) 17.2\n", "", nil
		}
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--file" {
				_ = os.WriteFile(args[i+1], []byte("PGDMP-api-test"), 0o600)
			}
		}
	}
	return "", "", nil
}

func TestBackupEndpointsAndHealth(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})

	mgr := backup.NewManager(backup.ManagerConfig{
		DSN:             "postgres://sdd:pw@127.0.0.1:5432/context_hub",
		Dir:             t.TempDir(),
		Interval:        24 * time.Hour,
		SchemaVersionFn: func(context.Context) (int64, error) { return 24, nil },
		Runner:          apiFakeBackupRunner{},
	})

	router, _ := NewRouter(Dependencies{Repo: repo, Backups: mgr})

	// Member gets 403 on POST /api/v1/backups
	req := httptest.NewRequest(http.MethodPost, "/api/v1/backups", nil)
	req.Header.Set("Authorization", "Bearer dev-tok")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for member, got %d: %s", rec.Code, rec.Body.String())
	}

	// Admin creates backup
	req = httptest.NewRequest(http.MethodPost, "/api/v1/backups", nil)
	req.Header.Set("Authorization", "Bearer admin-tok")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin create, got %d: %s", rec.Code, rec.Body.String())
	}

	// GET /health reflects backup_enabled=true and backup_status=ok
	req = httptest.NewRequest(http.MethodGet, "/health", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", rec.Code)
	}
	var health HealthBody
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatalf("decode /health: %v", err)
	}
	if !health.BackupEnabled || health.BackupStatus != "ok" || health.LastBackupAt == nil {
		t.Fatalf("unexpected health backup fields: %+v", health)
	}

	// Admin lists backups
	req = httptest.NewRequest(http.MethodGet, "/api/v1/backups", nil)
	req.Header.Set("Authorization", "Bearer admin-tok")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin list, got %d: %s", rec.Code, rec.Body.String())
	}

	// Admin prunes backups (dry_run)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/backups/prune", bytes.NewBufferString(`{"keep_last":1,"retention_days":30,"dry_run":true}`))
	req.Header.Set("Authorization", "Bearer admin-tok")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin prune, got %d: %s", rec.Code, rec.Body.String())
	}
}
