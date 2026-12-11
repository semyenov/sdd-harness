package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/service"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type stubOVPublisher struct {
	puts int
}

func (s *stubOVPublisher) Health(context.Context) error { return nil }
func (s *stubOVPublisher) PutResource(context.Context, string, string, string, map[string]any) error {
	s.puts++
	return nil
}

func doJSONRequest(t *testing.T, method, url, token string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do %s %s: %v", method, url, err)
	}
	return resp
}

func TestTaskTraceabilityEndToEndWalkthroughAndRBAC(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, nil)
	ctx := context.Background()

	// Seed two repositories sharing the exact same spec slug "cross-project-links".
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org/repo-alpha", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org/repo-beta", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	mAlpha, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "alpha:cross-project-links", Zone: contracts.ZoneConfirmed,
		VikingURI: "viking://resources/repos/org/repo-alpha/specs/cross-project-links/spec.md",
		Title:     "Cross-Project Links Alpha", BodyText: "# Alpha v1", SourceVersion: "v1",
	})
	sAlpha, _, _ := repo.UpsertSpecForRepo(ctx, "org/repo-alpha", "cross-project-links", "Cross-Project Links Alpha", mAlpha.ID, mAlpha.BlobSHA256, "internal")

	mBeta, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "beta:cross-project-links", Zone: contracts.ZoneConfirmed,
		VikingURI: "viking://resources/repos/org/repo-beta/specs/cross-project-links/spec.md",
		Title:     "Cross-Project Links Beta", BodyText: "# Beta v1", SourceVersion: "v1",
	})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "org/repo-beta", "cross-project-links", "Cross-Project Links Beta", mBeta.ID, mBeta.BlobSHA256, "internal")

	// 1. Create task without spec_id -> atomically creates meaningful draft spec + link, idempotent via idempotency_key.
	respDraft1 := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/tasks", "tok-dev", map[string]any{
		"title":            "Auto draft spec task",
		"goal":             "Prove atomic draft creation",
		"expected_outcome": "Draft spec exists and links to task",
		"idempotency_key":  "idem-draft-1",
	})
	defer func() { _ = respDraft1.Body.Close() }()
	if respDraft1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 creating task without spec_id, got %d", respDraft1.StatusCode)
	}
	var draftTask1 contracts.Task
	if err := json.NewDecoder(respDraft1.Body).Decode(&draftTask1); err != nil {
		t.Fatal(err)
	}
	if draftTask1.SpecID == "" || draftTask1.Revision != 1 {
		t.Fatalf("expected draft spec bound at revision 1, got %+v", draftTask1)
	}

	respDraft2 := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/tasks", "tok-dev", map[string]any{
		"title":            "Auto draft spec task",
		"goal":             "Prove atomic draft creation",
		"expected_outcome": "Draft spec exists and links to task",
		"idempotency_key":  "idem-draft-1",
	})
	defer func() { _ = respDraft2.Body.Close() }()
	var draftTask2 contracts.Task
	_ = json.NewDecoder(respDraft2.Body).Decode(&draftTask2)
	if draftTask2.ID != draftTask1.ID || draftTask2.SpecID != draftTask1.SpecID {
		t.Fatalf("expected idempotent (task, draft spec) pair, got %+v vs %+v", draftTask2, draftTask1)
	}

	// Secret in goal -> fail-closed 422.
	respSecret := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/tasks", "tok-dev", map[string]any{
		"title": "Blocked draft",
		"goal":  "api_key=supersecretvalue123456",
	})
	_ = respSecret.Body.Close()
	if respSecret.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for secret in draft spec goal, got %d", respSecret.StatusCode)
	}

	// 2. Acceptance walkthrough (a96229cf): link T1 & T2 to sAlpha, record evidence and task admission.
	respT1 := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/tasks", "tok-dev", map[string]any{
		"title":            "Open link from another project",
		"spec_id":          sAlpha.ID,
		"repo_id":          "org/repo-alpha",
		"requirement_refs": []string{"REQ-LINKS-1"},
		"scenario_ids":     []string{"links/same-slug-isolation"},
	})
	defer func() { _ = respT1.Body.Close() }()
	if respT1.StatusCode != http.StatusOK {
		t.Fatalf("create T1 failed: %d", respT1.StatusCode)
	}
	var t1 contracts.Task
	_ = json.NewDecoder(respT1.Body).Decode(&t1)

	respT2 := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/tasks", "tok-dev", map[string]any{
		"title":            "Follow-up task on same spec",
		"spec_id":          sAlpha.ID,
		"repo_id":          "org/repo-alpha",
		"requirement_refs": []string{"REQ-LINKS-1"},
		"scenario_ids":     []string{"links/same-slug-isolation"},
	})
	defer func() { _ = respT2.Body.Close() }()
	var t2 contracts.Task
	_ = json.NewDecoder(respT2.Body).Decode(&t2)

	adm, err := repo.RecordAdmission(ctx, contracts.Admission{
		TaskID:       t1.ID,
		SessionID:    "sess-alpha",
		ActorID:      "dev-1",
		RepoName:     "org/repo-alpha",
		BranchName:   "feat/links",
		CommitSHA:    "c0ffee123456",
		SpecID:       sAlpha.ID,
		SpecSHA256:   sAlpha.CurrentSHA256,
		ChecksPassed: true,
	})
	if err != nil {
		t.Fatalf("RecordAdmission: %v", err)
	}

	// Viewer cannot write links or evidence, but can read traceability.
	respViewerPost := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/tasks/"+t1.ID+"/spec-links", "tok-viewer", map[string]any{
		"spec_id": sAlpha.ID,
	})
	_ = respViewerPost.Body.Close()
	if respViewerPost.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer POST spec-links, got %d", respViewerPost.StatusCode)
	}

	respEv := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/tasks/"+t1.ID+"/scenario-evidence", "tok-dev", map[string]any{
		"spec_id":         sAlpha.ID,
		"scenario_id":     "links/same-slug-isolation",
		"requirement_ref": "REQ-LINKS-1",
		"status":          "passing",
		"evidence_hash":   "evhash-rev1",
		"spec_revision":   sAlpha.Revision,
		"spec_sha256":     sAlpha.CurrentSHA256,
		"commit_sha":      "c0ffee123456",
		"admission_id":    adm.ID,
	})
	defer func() { _ = respEv.Body.Close() }()
	if respEv.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 recording scenario evidence, got %d", respEv.StatusCode)
	}

	// Forward projection from T1 as viewer.
	respFwd := doJSONRequest(t, http.MethodGet, ts.URL+"/api/v1/tasks/"+t1.ID+"/traceability", "tok-viewer", nil)
	defer func() { _ = respFwd.Body.Close() }()
	if respFwd.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 GET task traceability, got %d", respFwd.StatusCode)
	}
	var fwd service.TaskTraceability
	_ = json.NewDecoder(respFwd.Body).Decode(&fwd)
	if fwd.MissingSpecLink || len(fwd.SpecLinks) != 1 || fwd.SpecLinks[0].Spec.RepoName != "org/repo-alpha" || len(fwd.Admissions) != 1 || fwd.Admissions[0].Admission.CommitSHA != "c0ffee123456" {
		t.Fatalf("unexpected forward traceability: %+v", fwd)
	}

	// Ambiguous reverse projection without ?repo= returns 409 Conflict.
	respAmb := doJSONRequest(t, http.MethodGet, ts.URL+"/api/v1/specs/cross-project-links/traceability", "tok-viewer", nil)
	_ = respAmb.Body.Close()
	if respAmb.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for ambiguous slug without repo, got %d", respAmb.StatusCode)
	}

	// Scoped reverse projection with ?repo=org/repo-alpha returns T1 and T2, passing scenario, and commit.
	respRev := doJSONRequest(t, http.MethodGet, ts.URL+"/api/v1/specs/cross-project-links/traceability?repo=org/repo-alpha", "tok-viewer", nil)
	defer func() { _ = respRev.Body.Close() }()
	if respRev.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 GET spec traceability, got %d", respRev.StatusCode)
	}
	var rev service.SpecTraceability
	_ = json.NewDecoder(respRev.Body).Decode(&rev)
	if len(rev.Tasks) != 2 || len(rev.Scenarios) != 1 || rev.Scenarios[0].CurrentStatus != service.ScenarioTraceStatusPassing || len(rev.UnverifiedScenarios) != 0 {
		t.Fatalf("unexpected reverse traceability rev 1: %+v", rev)
	}

	// Release rev 2 of sAlpha -> old check stays in history and current revision is stale (not passing).
	mAlpha2, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "alpha:cross-project-links", Zone: contracts.ZoneConfirmed,
		VikingURI: "viking://resources/repos/org/repo-alpha/specs/cross-project-links/spec.md",
		Title:     "Cross-Project Links Alpha", BodyText: "# Alpha v2 changed", SourceVersion: "v2",
	})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "org/repo-alpha", "cross-project-links", "Cross-Project Links Alpha", mAlpha2.ID, mAlpha2.BlobSHA256, "internal")

	respRev2 := doJSONRequest(t, http.MethodGet, ts.URL+"/api/v1/specs/cross-project-links/traceability?repo=org/repo-alpha", "tok-viewer", nil)
	defer func() { _ = respRev2.Body.Close() }()
	var rev2 service.SpecTraceability
	_ = json.NewDecoder(respRev2.Body).Decode(&rev2)
	if len(rev2.Scenarios) != 1 || rev2.Scenarios[0].CurrentStatus != service.ScenarioTraceStatusStale || len(rev2.Scenarios[0].HistoricalEvidence) != 1 || len(rev2.UnverifiedScenarios) != 1 {
		t.Fatalf("expected stale scenario with rev1 history on rev 2, got %+v", rev2)
	}

	// 3. Legacy task created directly in store without spec_id -> missing_spec_link=true + non-binding suggestions -> manual bind clears gap.
	legacy, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Cross Project Links Legacy",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask legacy: %v", err)
	}
	respLeg := doJSONRequest(t, http.MethodGet, ts.URL+"/api/v1/tasks/"+legacy.ID+"/spec-links", "tok-dev", nil)
	defer func() { _ = respLeg.Body.Close() }()
	var legView service.TaskSpecLinksView
	_ = json.NewDecoder(respLeg.Body).Decode(&legView)
	if !legView.MissingSpecLink || len(legView.Links) != 0 || len(legView.Suggestions) == 0 {
		t.Fatalf("expected missing_spec_link=true and title suggestions, got %+v", legView)
	}

	respBind := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/tasks/"+legacy.ID+"/spec-links", "tok-dev", map[string]any{
		"spec_id":      sAlpha.ID,
		"scenario_ids": []string{"links/same-slug-isolation"},
	})
	_ = respBind.Body.Close()
	if respBind.StatusCode != http.StatusOK {
		t.Fatalf("manual bind failed: %d", respBind.StatusCode)
	}
	respLegAfter := doJSONRequest(t, http.MethodGet, ts.URL+"/api/v1/tasks/"+legacy.ID+"/spec-links", "tok-dev", nil)
	defer func() { _ = respLegAfter.Body.Close() }()
	var legAfter service.TaskSpecLinksView
	_ = json.NewDecoder(respLegAfter.Body).Decode(&legAfter)
	if legAfter.MissingSpecLink || len(legAfter.Links) != 1 {
		t.Fatalf("expected legacy gap resolved after manual bind, got %+v", legAfter)
	}

	// Delete link works for member.
	respDel := doJSONRequest(t, http.MethodDelete, ts.URL+"/api/v1/tasks/"+legacy.ID+"/spec-links/"+sAlpha.ID, "tok-dev", nil)
	_ = respDel.Body.Close()
	if respDel.StatusCode != http.StatusOK {
		t.Fatalf("delete link failed: %d", respDel.StatusCode)
	}
}

func TestProposalApproveIdempotentTaskAndDraftSpecPair(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, func(d *Dependencies) {
		d.OV = &stubOVPublisher{}
	})
	ctx := context.Background()

	pr, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "Link every task to spec revision", "Ensure every approved decision produces a task and draft spec pair.")
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}

	// First approve creates exactly 1 task + 1 draft spec + 1 task_spec_link.
	resp1 := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/approve", "tok-admin", map[string]any{
		"expected_sha256": pr.BlobSHA256,
	})
	defer func() { _ = resp1.Body.Close() }()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("first approve failed: %d", resp1.StatusCode)
	}
	var approved1 store.ProposalRecord
	_ = json.NewDecoder(resp1.Body).Decode(&approved1)
	if approved1.TaskUUID == "" {
		t.Fatalf("expected task_uuid populated on approved proposal, got %+v", approved1)
	}

	// Second approve with identical expected_sha256 is idempotent and creates zero duplicate tasks or specs.
	resp2 := doJSONRequest(t, http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/approve", "tok-admin", map[string]any{
		"expected_sha256": pr.BlobSHA256,
	})
	defer func() { _ = resp2.Body.Close() }()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("second approve failed: %d", resp2.StatusCode)
	}
	var approved2 store.ProposalRecord
	_ = json.NewDecoder(resp2.Body).Decode(&approved2)
	if approved2.TaskUUID != approved1.TaskUUID {
		t.Fatalf("expected same task_uuid on repeat approve, got %q vs %q", approved2.TaskUUID, approved1.TaskUUID)
	}

	links, err := repo.ListTaskSpecLinks(ctx, approved1.TaskUUID)
	if err != nil || len(links) != 1 {
		t.Fatalf("expected exactly 1 task_spec_link for proposal task, got %d (err=%v)", len(links), err)
	}
	specs, err := repo.ListAllSpecs(ctx)
	if err != nil || len(specs) != 1 || specs[0].Status != contracts.SpecDraft {
		t.Fatalf("expected exactly 1 draft spec, got %+v (err=%v)", specs, err)
	}
	tasks, err := repo.ListTasks(ctx, store.TaskFilter{Limit: 10})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("expected exactly 1 task, got %d (err=%v)", len(tasks), err)
	}
}
