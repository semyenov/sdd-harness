package api_test

import (
	"encoding/json"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func TestResolveProjectTaskAcceptsRepoIDInBody(t *testing.T) {
	server, _, _, _ := setupTestServer(t)

	member := ctxclient.New(server.URL, "tok-member")
	ctx := t.Context()

	raw, err := member.DoJSON(ctx, "PUT", "/api/v1/projects/demo/tickets/TEAM-42", map[string]string{
		"title":   "Ensure task with repo_id",
		"repo_id": "billing-svc",
	})
	if err != nil {
		t.Fatalf("PUT resolve-project-task with repo_id failed: %v", err)
	}
	var got api.ProjectTaskIdentity
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal ProjectTaskIdentity: %v", err)
	}
	if got.ID == "" {
		t.Fatalf("expected non-empty task ID, got %+v", got)
	}

	// Idempotent second call with the same ticket and repo_id returns the same ID.
	raw2, err := member.DoJSON(ctx, "PUT", "/api/v1/projects/demo/tickets/TEAM-42", map[string]string{
		"title":   "Ensure task with repo_id",
		"repo_id": "billing-svc",
	})
	if err != nil {
		t.Fatalf("second PUT resolve-project-task failed: %v", err)
	}
	var got2 api.ProjectTaskIdentity
	if err := json.Unmarshal(raw2, &got2); err != nil {
		t.Fatalf("unmarshal second ProjectTaskIdentity: %v", err)
	}
	if got2.ID != got.ID {
		t.Fatalf("expected same task ID %q, got %q", got.ID, got2.ID)
	}
}
