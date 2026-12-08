package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type fakeSkillOV struct {
	skills      []openviking.SkillSummary
	updateCalls int
	deleteCalls int
	lastSys     bool
}

func (f *fakeSkillOV) Health(context.Context) error { return nil }
func (f *fakeSkillOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}
func (f *fakeSkillOV) ListSkills(context.Context) ([]openviking.SkillSummary, error) {
	return f.skills, nil
}
func (f *fakeSkillOV) FindSkills(context.Context, string, int) ([]openviking.SkillSummary, error) {
	return f.skills, nil
}
func (f *fakeSkillOV) GetSkill(_ context.Context, name string) (map[string]any, error) {
	return map[string]any{"name": name, "content": "# Skill"}, nil
}
func (f *fakeSkillOV) ValidateSkill(context.Context, string) (*openviking.SkillValidation, error) {
	return &openviking.SkillValidation{Valid: true}, nil
}
func (f *fakeSkillOV) UpdateSkill(ctx context.Context, _, _ string) error {
	f.updateCalls++
	if id, ok := openviking.ActorIdentityFromContext(ctx); ok && id.SystemPublisher {
		f.lastSys = true
	}
	return nil
}
func (f *fakeSkillOV) DeleteSkill(ctx context.Context, _ string) error {
	f.deleteCalls++
	if id, ok := openviking.ActorIdentityFromContext(ctx); ok && id.SystemPublisher {
		f.lastSys = true
	}
	return nil
}

func TestOpenVikingSkillsFailClosedScannerAndRBAC(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "member-1", Name: "Member", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-member"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("tok-viewer"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	ov := &fakeSkillOV{
		skills: []openviking.SkillSummary{{Name: "sdd-harness", URI: "viking://agent/skills/sdd-harness"}},
	}
	h, _ := NewRouter(Dependencies{Repo: repo, OV: ov, Scanner: scanner})

	// 1. Viewer can list skills.
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/openviking/skills", nil)
	reqList.Header.Set("Authorization", "Bearer tok-viewer")
	recList := httptest.NewRecorder()
	h.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK {
		t.Fatalf("viewer list skills expected 200, got %d: %s", recList.Code, recList.Body.String())
	}

	// 2. Member and agent-admin are blocked (403) on PUT/DELETE.
	cleanPayload := []byte(`{"markdown":"# Clean Skill\n\nSafe instructions."}`)
	for _, tc := range []struct {
		tok   string
		agent bool
	}{
		{"tok-member", false},
		{"tok-admin", true},
	} {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/openviking/skills/my-skill", nil)
		req.Header.Set("Authorization", "Bearer "+tc.tok)
		if tc.agent {
			req.Header.Set(HeaderExecutorKind, contracts.ExecutorAgent)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for tok=%s agent=%v, got %d", tc.tok, tc.agent, rec.Code)
		}
	}

	// 3. Secret in skill body blocks PUT fail-closed (422) with 0 OpenViking calls.
	secretBody, _ := json.Marshal(map[string]string{
		"markdown": "# Bad Skill\naws_secret_access_key = AKIAIOSFODNN7EXAMPLE\n-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA1234567890\n-----END RSA PRIVATE KEY-----",
	})
	reqSec := httptest.NewRequest(http.MethodPut, "/api/v1/openviking/skills/my-skill", bytes.NewReader(secretBody))
	reqSec.Header.Set("Authorization", "Bearer tok-admin")
	reqSec.Header.Set("Content-Type", "application/json")
	recSec := httptest.NewRecorder()
	h.ServeHTTP(recSec, reqSec)
	if recSec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("secret skill expected 422, got %d: %s", recSec.Code, recSec.Body.String())
	}
	if ov.updateCalls != 0 {
		t.Fatalf("secret must block UpdateSkill completely, got %d calls", ov.updateCalls)
	}

	// 4. Human admin updates & deletes clean skill with audit events.
	reqUpd := httptest.NewRequest(http.MethodPut, "/api/v1/openviking/skills/my-skill", bytes.NewReader(cleanPayload))
	reqUpd.Header.Set("Authorization", "Bearer tok-admin")
	reqUpd.Header.Set("Content-Type", "application/json")
	recUpd := httptest.NewRecorder()
	h.ServeHTTP(recUpd, reqUpd)
	if recUpd.Code != http.StatusOK || ov.updateCalls != 1 || !ov.lastSys {
		t.Fatalf("admin update expected 200+sys, got %d calls=%d sys=%v body=%s", recUpd.Code, ov.updateCalls, ov.lastSys, recUpd.Body.String())
	}

	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/openviking/skills/my-skill", nil)
	reqDel.Header.Set("Authorization", "Bearer tok-admin")
	recDel := httptest.NewRecorder()
	h.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusOK || ov.deleteCalls != 1 {
		t.Fatalf("admin delete expected 200, got %d calls=%d", recDel.Code, ov.deleteCalls)
	}

	events, _ := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 10})
	var sawUpd, sawDel bool
	for _, ev := range events {
		if ev.HookEvent == "openviking.skill.updated" {
			sawUpd = true
		}
		if ev.HookEvent == "openviking.skill.deleted" {
			sawDel = true
		}
	}
	if !sawUpd || !sawDel {
		t.Fatalf("expected skill audit events, got %#v", events)
	}
}
