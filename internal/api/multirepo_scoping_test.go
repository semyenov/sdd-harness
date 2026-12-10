package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestMultirepoEntityScopingAPI(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, nil)
	ctx := context.Background()

	// Register two repositories: service-a and service-b.
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "service-a", DisplayName: "Service A"}); err != nil {
		t.Fatalf("upsert service-a: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "service-b", DisplayName: "Service B"}); err != nil {
		t.Fatalf("upsert service-b: %v", err)
	}

	matSpecA, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey:   "openspec/specs/billing/spec.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/repos/service-a/specs/billing/spec.md",
		Title:         "Billing Spec",
		BodyText:      "# Billing",
		SourceVersion: "c1",
	})
	if err != nil {
		t.Fatalf("upsert material: %v", err)
	}
	specA, _, err := repo.UpsertSpecForRepo(ctx, "service-a", "billing", "Billing Spec", matSpecA.ID, matSpecA.BlobSHA256, "internal")
	if err != nil {
		t.Fatalf("upsert spec: %v", err)
	}

	doJSON := func(method, path, body string) *http.Response {
		t.Helper()
		var req *http.Request
		if body != "" {
			req, _ = http.NewRequest(method, ts.URL+path, bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")
		} else {
			req, _ = http.NewRequest(method, ts.URL+path, nil)
		}
		req.Header.Set("Authorization", "Bearer tok-dev")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return resp
	}

	// 1. Unknown repo_id -> 422 on tasks, proposals, pages.
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/api/v1/tasks", `{"title":"Bad Repo Task","repo_id":"unknown-repo"}`},
		{"/api/v1/proposals", `{"kind":"note","title":"Bad Repo Prop","body":"content","repo_id":"unknown-repo"}`},
		{"/api/v1/pages", `{"title":"Bad Repo Page","body_markdown":"body","mode":"single","repo_id":"unknown-repo","options":[{"id":"ok","label":"OK"}]}`},
	} {
		resp := doJSON(http.MethodPost, tc.path, tc.body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("POST %s with unknown repo_id: got %d, want 422", tc.path, resp.StatusCode)
		}
	}

	// 2. Create task with explicit repo_id and repo_ids (primary + affected).
	resp := doJSON(http.MethodPost, "/api/v1/tasks", `{"title":"Task A+B","repo_id":"service-a","repo_ids":["service-a","service-b"]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create task A+B: got %d, want 200", resp.StatusCode)
	}
	var taskAB contracts.Task
	if err := json.NewDecoder(resp.Body).Decode(&taskAB); err != nil {
		t.Fatalf("decode taskAB: %v", err)
	}
	resp.Body.Close()

	links, err := repo.ListTaskRepositories(ctx, taskAB.ID)
	if err != nil {
		t.Fatalf("ListTaskRepositories: %v", err)
	}
	if len(links) != 2 {
		t.Fatalf("expected 2 task_repositories links, got %d", len(links))
	}
	roleByRepo := map[string]string{}
	for _, l := range links {
		roleByRepo[l.RepoID] = l.Role
	}
	if roleByRepo["service-a"] != "primary" || roleByRepo["service-b"] != "affected" {
		t.Fatalf("unexpected roles: %+v", roleByRepo)
	}

	// 3. Create task bound only to service-a (via spec_id inheritance) and task bound to service-b.
	resp = doJSON(http.MethodPost, "/api/v1/tasks", `{"title":"Task A only","spec_id":"`+specA.ID+`"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create task A only: got %d, want 200", resp.StatusCode)
	}
	var taskA contracts.Task
	_ = json.NewDecoder(resp.Body).Decode(&taskA)
	resp.Body.Close()

	resp = doJSON(http.MethodPost, "/api/v1/tasks", `{"title":"Task B only","repo_id":"service-b"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create task B only: got %d, want 200", resp.StatusCode)
	}
	var taskB contracts.Task
	_ = json.NewDecoder(resp.Body).Decode(&taskB)
	resp.Body.Close()

	// 4. Repository conflict on POST /api/v1/tasks (spec belongs to service-a, repo_id is service-b) -> 422.
	resp = doJSON(http.MethodPost, "/api/v1/tasks", `{"title":"Conflict Task","spec_id":"`+specA.ID+`","repo_id":"service-b"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("conflict task: got %d, want 422", resp.StatusCode)
	}

	// 5. Filter GET /api/v1/tasks?repo=service-a vs no repo filter.
	resp = doJSON(http.MethodGet, "/api/v1/tasks?repo=service-a", "")
	var listTasksA struct {
		Tasks []contracts.Task `json:"tasks"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listTasksA)
	resp.Body.Close()
	if len(listTasksA.Tasks) != 2 {
		t.Fatalf("GET /api/v1/tasks?repo=service-a: got %d tasks, want 2 (taskAB, taskA)", len(listTasksA.Tasks))
	}

	resp = doJSON(http.MethodGet, "/api/v1/tasks", "")
	var listTasksAll struct {
		Tasks []contracts.Task `json:"tasks"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listTasksAll)
	resp.Body.Close()
	if len(listTasksAll.Tasks) != 3 {
		t.Fatalf("GET /api/v1/tasks: got %d tasks, want 3", len(listTasksAll.Tasks))
	}

	// 6. Proposals: inheritance from spec_id, explicit repo_id, conflict -> 422, filtering ?repo=.
	resp = doJSON(http.MethodPost, "/api/v1/proposals", `{"kind":"note","title":"Prop A inherited","body":"body a","spec_id":"`+specA.ID+`"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create proposal inherited: got %d, want 200", resp.StatusCode)
	}
	var propA store.ProposalRecord
	_ = json.NewDecoder(resp.Body).Decode(&propA)
	resp.Body.Close()
	if propA.RepoName != "service-a" {
		t.Fatalf("expected inherited proposal repo_name=service-a, got %q", propA.RepoName)
	}

	resp = doJSON(http.MethodPost, "/api/v1/proposals", `{"kind":"note","title":"Prop B explicit","body":"body b","repo_id":"service-b"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create proposal B: got %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()

	// Conflict: proposal task_uuid=taskA (service-a) with repo_id=service-b -> 422.
	resp = doJSON(http.MethodPost, "/api/v1/proposals", `{"kind":"note","title":"Prop Conflict","body":"body c","task_uuid":"`+taskA.ID+`","repo_id":"service-b"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("proposal conflict: got %d, want 422", resp.StatusCode)
	}

	resp = doJSON(http.MethodGet, "/api/v1/proposals?repo=service-a", "")
	var listPropsA struct {
		Proposals []store.ProposalRecord `json:"proposals"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listPropsA)
	resp.Body.Close()
	if len(listPropsA.Proposals) != 1 || listPropsA.Proposals[0].RepoName != "service-a" {
		t.Fatalf("GET /api/v1/proposals?repo=service-a: got %+v", listPropsA.Proposals)
	}

	// 7. Action Pages: inheritance from task_id, explicit repo_id, conflict -> 422, filtering ?repo=.
	resp = doJSON(http.MethodPost, "/api/v1/pages", `{"title":"Page A inherited","body_markdown":"hello","mode":"single","task_id":"`+taskA.ID+`","options":[{"id":"ok","label":"OK"}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create page A inherited: got %d, want 200", resp.StatusCode)
	}
	var pageAOut struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&pageAOut)
	resp.Body.Close()
	if pageAOut.Page.RepoName != "service-a" {
		t.Fatalf("expected inherited page repo_name=service-a, got %q", pageAOut.Page.RepoName)
	}

	resp = doJSON(http.MethodPost, "/api/v1/pages", `{"title":"Page B explicit","body_markdown":"hello b","mode":"single","repo_id":"service-b","options":[{"id":"ok","label":"OK"}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create page B: got %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()

	// Conflict: page task_id=taskA (service-a) with repo_id=service-b -> 422.
	resp = doJSON(http.MethodPost, "/api/v1/pages", `{"title":"Page Conflict","body_markdown":"conflict","mode":"single","task_id":"`+taskA.ID+`","repo_id":"service-b","options":[{"id":"ok","label":"OK"}]}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("page conflict: got %d, want 422", resp.StatusCode)
	}

	resp = doJSON(http.MethodGet, "/api/v1/pages?repo=service-a", "")
	var listPagesA struct {
		Pages []store.ActionPage `json:"pages"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listPagesA)
	resp.Body.Close()
	if len(listPagesA.Pages) != 1 || listPagesA.Pages[0].RepoName != "service-a" {
		t.Fatalf("GET /api/v1/pages?repo=service-a: got %+v", listPagesA.Pages)
	}
}
