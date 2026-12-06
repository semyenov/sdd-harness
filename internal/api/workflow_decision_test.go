package api_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestDecisionRequiresCurrentSnapshotAndTrustedReviewer(t *testing.T) {
	_, repo, ov, scanner := setupTestServer(t)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, OV: ov, Scanner: scanner, WorkflowReviewerKeys: map[string]string{"admin-1": base64.StdEncoding.EncodeToString(pub)}})
	server := httptest.NewServer(router)
	defer server.Close()
	member := ctxclient.New(server.URL, "tok-member")
	reviewer := ctxclient.New(server.URL, "tok-admin")
	ctx := t.Context()
	raw, err := member.DoJSON(ctx, "PUT", "/api/v1/projects/demo/tickets/TEAM-1", map[string]string{"title": "Contract"})
	if err != nil {
		t.Fatal(err)
	}
	var task api.ProjectTaskIdentity
	if err = json.Unmarshal(raw, &task); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/tasks/" + task.ID + "/workflow"
	write := func(client *ctxclient.Client, cmd store.WorkflowCommand) {
		t.Helper()
		if _, err := client.DoJSON(ctx, "POST", path, cmd); err != nil {
			t.Fatal(err)
		}
	}
	read := func() store.Workflow {
		t.Helper()
		raw, err := reviewer.DoJSON(ctx, "GET", path, nil)
		if err != nil {
			t.Fatal(err)
		}
		var w store.Workflow
		if err = json.Unmarshal(raw, &w); err != nil {
			t.Fatal(err)
		}
		return w
	}
	write(member, store.WorkflowCommand{Action: "draft", Key: "draft", Spec: &store.WorkflowVersion{Requirements: map[string]string{"R1": "Contract"}}})
	version := read().Draft
	request := func(key string, rev int64) {
		t.Helper()
		write(member, store.WorkflowCommand{Action: "request", Expected: rev, Key: key, Decision: &store.WorkflowDecision{Key: key, Reviewer: "admin-1", Action: "approve", Version: version}})
	}
	request("first", 1)
	issue := func() (string, string) {
		t.Helper()
		raw, err := member.DoJSON(ctx, "GET", path+"/decision", nil)
		if err != nil {
			t.Fatal(err)
		}
		var preview struct{ Text string }
		if err = json.Unmarshal(raw, &preview); err != nil {
			t.Fatal(err)
		}
		pr, err := member.CreateProposal(ctx, ctxclient.CreateProposalRequest{TaskUUID: task.ID, Kind: contracts.ProposalDecision, Title: "Contract decision", Body: preview.Text})
		if err != nil {
			t.Fatal(err)
		}
		_, err = reviewer.ApproveProposal(ctx, pr.ID, pr.BlobSHA256)
		if err != nil {
			t.Fatal(err)
		}
		return pr.ID, base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte("sdd-harness/workflow-decision/v1\n"+pr.ID+"\n"+preview.Text)))
	}
	apply := func(id, sig string) error {
		_, err := member.DoJSON(ctx, "POST", path+"/decision", map[string]string{"proposal": id, "signature": sig})
		return err
	}
	first, sig := issue()
	if err := apply(first, "forged"); err == nil {
		t.Fatal("accepted unsigned decision")
	}
	write(member, store.WorkflowCommand{Key: "cancel", Action: "cancel", Expected: 2})
	request("second", 3)
	if err := apply(first, sig); err == nil {
		t.Fatal("accepted stale decision")
	}
	second, sig := issue()
	if err := apply(second, sig); err != nil {
		t.Fatal(err)
	}
	if err := apply(second, sig); err != nil {
		t.Fatal(err)
	}
	w := read()
	if w.Approved != version || w.Revision != 5 {
		t.Fatalf("unexpected state %+v", w)
	}
	assign := store.WorkflowCommand{Action: "assign", Key: "assign", Expected: 5, Version: version, AssignmentID: "contract", Assignee: "dev-1", Requirements: []string{"R1"}, Criterion: "reviewed", Outcome: "contract"}
	write(reviewer, assign)
	dev, err := repo.GetActorByID(ctx, "dev-1")
	if err != nil {
		t.Fatal(err)
	}
	dev.Role = contracts.RoleViewer
	if err := repo.UpsertActor(ctx, *dev); err != nil {
		t.Fatal(err)
	}
	write(reviewer, assign) // Replaying the saved operation still works after a role change.
	another := assign
	another.Expected, another.Key, another.AssignmentID = 6, "second-plan", "additional"
	if _, err := reviewer.DoJSON(ctx, "POST", path, another); !ctxclient.IsStatus(err, 422) {
		t.Fatalf("new assignment to a read-only actor: %v", err)
	}
	dev.Role = contracts.RoleMember
	if err := repo.UpsertActor(ctx, *dev); err != nil {
		t.Fatal(err)
	}
	submit := func(key, result string) {
		t.Helper()
		write(member, store.WorkflowCommand{Action: "submit", Key: key, Expected: read().Revision, Version: version, AssignmentID: "contract", Result: result, Check: "passed"})
	}
	review := func(key string) {
		t.Helper()
		w := read()
		write(member, store.WorkflowCommand{Action: "request", Key: key, Expected: w.Revision, Decision: &store.WorkflowDecision{Key: key, Reviewer: "admin-1", Action: "accept", Assignment: "contract", Version: version, SubmissionID: w.Assignments["contract"].SubmissionID}})
	}
	submit("submit-a", "contract-v1")
	review("review-a")
	raw, err = reviewer.DoJSON(ctx, "GET", path+"/decision", nil)
	if err != nil {
		t.Fatal(err)
	}
	var before struct{ Text string }
	if err = json.Unmarshal(raw, &before); err != nil {
		t.Fatal(err)
	}
	oldSnapshot := store.HashBytes([]byte(before.Text))
	oldClientSignature := ed25519.Sign(priv, []byte("sdd-harness/chat-confirmation/v1\n"+task.ID+"\n"+oldSnapshot))
	old, oldSig := issue()
	submit("submit-b", "contract-v2")
	review("review-b")
	_, err = reviewer.DoJSON(ctx, "POST", path+"/decision/confirm", map[string]string{"snapshot": oldSnapshot, "signature": base64.StdEncoding.EncodeToString(oldClientSignature)})
	if !ctxclient.IsStatus(err, 409) {
		t.Fatalf("stale native review: %v", err)
	}
	if err := apply(old, oldSig); !ctxclient.IsStatus(err, 409) {
		t.Fatalf("replaced submission: %v", err)
	}
	// The native chat client needs only its reviewer's credential and one explicit signature.
	raw, err = reviewer.DoJSON(ctx, "GET", path+"/decision", nil)
	if err != nil {
		t.Fatal(err)
	}
	var shown struct{ Text string }
	if err = json.Unmarshal(raw, &shown); err != nil {
		t.Fatal(err)
	}
	sha := store.HashBytes([]byte(shown.Text))
	payload := map[string]string{"snapshot": sha, "signature": base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte("sdd-harness/chat-confirmation/v1\n"+task.ID+"\n"+sha)))}
	if _, err = member.DoJSON(ctx, "POST", path+"/decision/confirm", payload); !ctxclient.IsStatus(err, 403) {
		t.Fatalf("wrong reviewer: %v", err)
	}
	if _, err = reviewer.DoJSON(ctx, "POST", path+"/decision/confirm", map[string]string{"snapshot": sha, "signature": "aaaa"}); !ctxclient.IsStatus(err, 403) {
		t.Fatalf("missing client proof: %v", err)
	}
	current, currentSig := issue()
	firstReceipt, err := reviewer.DoJSON(ctx, "POST", path+"/decision/confirm", payload)
	if err != nil {
		t.Fatal(err)
	}
	retryReceipt, err := reviewer.DoJSON(ctx, "POST", path+"/decision/confirm", payload)
	if err != nil || string(firstReceipt) != string(retryReceipt) {
		t.Fatalf("signed retry %s / %s: %v", firstReceipt, retryReceipt, err)
	}
	if err := apply(current, currentSig); !ctxclient.IsStatus(err, 409) {
		t.Fatalf("duplicate decision through governance: %v", err)
	}
	w = read()
	last := w.Events[len(w.Events)-1]
	if !w.Ready || len(w.Submissions) != 2 || w.Submissions[last.SubmissionID].Result != "contract-v2" || w.Submissions[last.SubmissionID].Coverage["R1"] != 1 {
		t.Fatalf("decision lost submission or coverage: %+v", w)
	}
}
