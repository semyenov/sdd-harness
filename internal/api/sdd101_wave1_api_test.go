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
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSDD101Wave1ReposAndTasksAPI(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	tok := "member-sdd101-token"
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken(tok),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    mem,
		Scanner: scanner,
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	doPost := func(path, body string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do(%s): %v", path, err)
		}
		return resp
	}

	// 1. Register first repo org-a/api in project payments.
	resp := doPost("/api/v1/repos/register", `{"repo_id":"org-a/api","project_id":"payments"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first register status = %d, want 200", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 2. Colliding org-b/api in same project returns 409 Conflict.
	resp = doPost("/api/v1/repos/register", `{"repo_id":"org-b/api","project_id":"payments"}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("colliding register status = %d, want 409", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 3. Explicit repo_slug resolves collision with 200 OK.
	resp = doPost("/api/v1/repos/register", `{"repo_id":"org-b/api","project_id":"payments","repo_slug":"partner-api"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("override register status = %d, want 200", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 4. Reserved Level-2 repo slug returns 422 Unprocessable Entity.
	resp = doPost("/api/v1/repos/register", `{"repo_id":"org-c/tasks","project_id":"payments"}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("reserved slug register status = %d, want 422", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 5. Creating task with repo_id inherits project_key from primary repo.
	resp = doPost("/api/v1/tasks", `{"title":"Scoped task","ticket_key":"SDD-501","repo_id":"org-a/api"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create task status = %d, want 200", resp.StatusCode)
	}
	var created contracts.Task
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	_ = resp.Body.Close()
	if created.ProjectKey != "payments" {
		t.Fatalf("created.ProjectKey = %q, want payments", created.ProjectKey)
	}

	// 6. Creating task with reserved project_key returns 422.
	resp = doPost("/api/v1/tasks", `{"title":"Bad project","project_key":"api"}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("reserved project_key task status = %d, want 422", resp.StatusCode)
	}
	_ = resp.Body.Close()
}
