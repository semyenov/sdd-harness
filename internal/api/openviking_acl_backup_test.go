package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type fakeACLPackOV struct {
	synced      int
	backupCalls int
	lastBackup  string
	lastSys     bool
}

func (f *fakeACLPackOV) Health(context.Context) error { return nil }
func (f *fakeACLPackOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}
func (f *fakeACLPackOV) SyncActor(ctx context.Context, _, _, _ string, _ bool) error {
	f.synced++
	if id, ok := openviking.ActorIdentityFromContext(ctx); ok && id.SystemPublisher {
		f.lastSys = true
	}
	return nil
}
func (f *fakeACLPackOV) GetACL(_ context.Context, uri string) (map[string]any, error) {
	return map[string]any{"uri": uri}, nil
}
func (f *fakeACLPackOV) GrantACL(context.Context, string, string, string) error  { return nil }
func (f *fakeACLPackOV) RevokeACL(context.Context, string, string) error         { return nil }
func (f *fakeACLPackOV) BackupOVPack(ctx context.Context, dest string, _ bool) (string, error) {
	f.backupCalls++
	f.lastBackup = dest
	if id, ok := openviking.ActorIdentityFromContext(ctx); ok && id.SystemPublisher {
		f.lastSys = true
	}
	return dest, nil
}
func (f *fakeACLPackOV) RestoreOVPack(_ context.Context, src, _, _ string) (string, error) {
	return src, nil
}

func TestOpenVikingACLAndBackupHumanAdminRBACAndAudit(t *testing.T) {
	t.Setenv("SDD_OVPACK_DIR", t.TempDir())
	repo := store.NewMemoryStore()
	ctx := context.Background()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "member-1", Name: "Member", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-member"), Active: true})

	ov := &fakeACLPackOV{}
	h, _ := NewRouter(Dependencies{Repo: repo, OV: ov})

	// 1. Agent executor with admin token MUST be blocked (403) on /backup.
	reqAgent := httptest.NewRequest(http.MethodPost, "/api/v1/openviking/backup", bytes.NewReader([]byte(`{"filename":"snap-1.ovpack"}`)))
	reqAgent.Header.Set("Authorization", "Bearer tok-admin")
	reqAgent.Header.Set(HeaderExecutorKind, contracts.ExecutorAgent)
	reqAgent.Header.Set("Content-Type", "application/json")
	recAgent := httptest.NewRecorder()
	h.ServeHTTP(recAgent, reqAgent)
	if recAgent.Code != http.StatusForbidden || ov.backupCalls != 0 {
		t.Fatalf("agent backup expected 403+0 calls, got %d calls=%d", recAgent.Code, ov.backupCalls)
	}

	// 2. Traversal filename rejected with 400.
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/openviking/backup", bytes.NewReader([]byte(`{"filename":"../evil.ovpack"}`)))
	reqBad.Header.Set("Authorization", "Bearer tok-admin")
	reqBad.Header.Set("Content-Type", "application/json")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest || ov.backupCalls != 0 {
		t.Fatalf("traversal filename expected 400, got %d", recBad.Code)
	}

	// 3. Human admin backup succeeds and records audit event.
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/openviking/backup", bytes.NewReader([]byte(`{"filename":"snap-1.ovpack","include_vectors":true}`)))
	reqOK.Header.Set("Authorization", "Bearer tok-admin")
	reqOK.Header.Set("Content-Type", "application/json")
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK || ov.backupCalls != 1 || !ov.lastSys || !strings.HasSuffix(ov.lastBackup, "snap-1.ovpack") {
		t.Fatalf("human admin backup failed: code=%d calls=%d sys=%v path=%q body=%s", recOK.Code, ov.backupCalls, ov.lastSys, ov.lastBackup, recOK.Body.String())
	}

	// 4. Human admin sync-actors succeeds.
	reqSync := httptest.NewRequest(http.MethodPost, "/api/v1/openviking/acl/sync-actors", nil)
	reqSync.Header.Set("Authorization", "Bearer tok-admin")
	recSync := httptest.NewRecorder()
	h.ServeHTTP(recSync, reqSync)
	if recSync.Code != http.StatusOK || ov.synced < 2 {
		t.Fatalf("sync-actors failed: code=%d synced=%d body=%s", recSync.Code, ov.synced, recSync.Body.String())
	}

	events, _ := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 10})
	var sawBackup, sawSync bool
	for _, ev := range events {
		if ev.HookEvent == "openviking.backup" {
			sawBackup = true
		}
		if ev.HookEvent == "openviking.acl.sync" {
			sawSync = true
		}
	}
	if !sawBackup || !sawSync {
		t.Fatalf("expected backup and acl.sync audit events, got %#v", events)
	}
}
