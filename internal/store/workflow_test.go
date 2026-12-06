package store

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func runTeamWorkflow(t *testing.T, repo Repository) {
	t.Helper()
	ctx := context.Background()
	project := uuid.NewString()
	key := ProjectTaskKey{Project: project, Ticket: "T-1"}
	local := uuid.NewString()
	id, err := repo.ResolveProjectTask(ctx, key, "Demo", "admin", local)
	if err != nil || id != local {
		t.Fatalf("first binding: %s %v", id, err)
	}
	id2, err := repo.ResolveProjectTask(ctx, ProjectTaskKey{project, "t-1"}, "Retry", "dev-1", "")
	if err != nil || id2 != id {
		t.Fatalf("second checkout: %s %v", id2, err)
	}
	task, err := repo.GetTask(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	renamed := "T-2"
	if _, err := repo.UpdateTask(ctx, id, UpdateTaskInput{ExpectedRevision: task.Revision, TicketKey: &renamed}); !errors.Is(err, ErrConflict) {
		t.Fatalf("bound ticket rename: %v", err)
	}
	if _, err = repo.ResolveProjectTask(ctx, key, "Conflict", "admin", uuid.NewString()); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting binding: %v", err)
	}
	other, err := repo.ResolveProjectTask(ctx, ProjectTaskKey{project + "-2", "T-1"}, "Other", "admin", "")
	if err != nil || other == id {
		t.Fatalf("project collision: %v", err)
	}
	legacy, err := repo.CreateTask(ctx, CreateTaskInput{ID: uuid.NewString(), TicketKey: "OLD-" + project, Title: "Existing", CreatedBy: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	oldKey := ProjectTaskKey{project, legacy.TicketKey}
	if _, err := repo.ResolveProjectTask(ctx, oldKey, "New", "admin", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("unbound legacy ticket: %v", err)
	}
	if got, err := repo.ResolveProjectTask(ctx, oldKey, "New", "admin", legacy.ID); err != nil || got != legacy.ID {
		t.Fatalf("legacy binding: %s %v", got, err)
	}
	rev := int64(0)
	write := func(actor string, c WorkflowCommand, human bool) {
		t.Helper()
		c.Expected = rev
		c.Key = uuid.NewString()
		v, err := repo.WriteWorkflow(ctx, id, actor, c, human)
		if err != nil || v.Revision != rev+1 {
			t.Fatalf("%s: %+v %v", c.Action, v, err)
		}
		retry, err := repo.WriteWorkflow(ctx, id, actor, c, human)
		if err != nil || retry != v {
			t.Fatalf("lost response: %+v %v", retry, err)
		}
		rev = v.Revision
	}
	spec := WorkflowVersion{Requirements: map[string]string{"R1": "Contract", "R2": "Reader"}}
	write("dev-1", WorkflowCommand{Action: "draft", Spec: &spec}, false)
	version := digest(spec)
	decision := WorkflowCommand{Action: "approve", Version: version, Expected: rev, Key: uuid.NewString()}
	if _, err := repo.WriteWorkflow(ctx, id, "admin", decision, false); !errors.Is(err, ErrWorkflowAuthority) {
		t.Fatalf("unverified confirmation: %v", err)
	}
	write("admin", decision, true)
	for _, key := range []string{"R1", "R2"} {
		write("admin", WorkflowCommand{Action: "assign", AssignmentID: key, Version: version, Requirements: []string{key}, Assignee: "dev-1", Outcome: key, Criterion: "Reviewed"}, false)
		submission := WorkflowCommand{Action: "submit", AssignmentID: key, Version: version, Result: "doc-v1", Check: "passed", Expected: rev, Key: uuid.NewString()}
		if _, err = repo.WriteWorkflow(ctx, id, "admin", submission, false); !errors.Is(err, ErrWorkflowAuthority) {
			t.Fatal(err)
		}
		write("dev-1", submission, false)
		inbox, err := repo.MyProjectAssignments(ctx, project, "dev-1")
		if err != nil || len(inbox) != 1 || inbox[0].TaskID != id || inbox[0].Assignment.Status != "review" {
			t.Fatalf("inbox %+v %v", inbox, err)
		}
		otherInbox, err := repo.MyProjectAssignments(ctx, project, "admin")
		if err != nil || len(otherInbox) != 0 {
			t.Fatalf("other inbox %+v %v", otherInbox, err)
		}
		subID := inbox[0].Assignment.SubmissionID
		if key == "R1" {
			write("admin", WorkflowCommand{Action: "return", SubmissionID: subID, AssignmentID: key, Version: version, Reason: "Missing sample"}, true)
			submission.Result = "doc-v2"
			write("dev-1", submission, false)
		}
		w, err := repo.ReadWorkflow(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		current := w.Assignments[key].SubmissionID
		if key == "R1" {
			if current == subID || w.Submissions[subID].Result != "doc-v1" {
				t.Fatal("lost original submission")
			}
			_, err = repo.WriteWorkflow(ctx, id, "admin", WorkflowCommand{Action: "accept", Key: "old-result", Expected: rev, SubmissionID: subID, AssignmentID: key, Version: version}, true)
			if !errors.Is(err, ErrConflict) {
				t.Fatalf("outdated acceptance: %v", err)
			}
		}
		write("admin", WorkflowCommand{Action: "accept", SubmissionID: current, AssignmentID: key, Version: version}, true)
		if key == "R1" {
			w, err := repo.ReadWorkflow(ctx, id)
			if err != nil || w.Ready {
				t.Fatalf("premature readiness: %v", err)
			}
		}
	}
	snapshot, err := repo.ReadWorkflow(ctx, id)
	if err != nil || !snapshot.Ready {
		t.Fatalf("ready: %+v %v", snapshot, err)
	}
	assign := WorkflowCommand{Action: "assign", AssignmentID: "both", Assignee: "dev-1", Version: version, Requirements: []string{"R1", "R2"}, Outcome: "Both samples", Criterion: "Both checked"}
	write("admin", assign, false)
	submitBoth := WorkflowCommand{Action: "submit", AssignmentID: "both", Version: version, Result: "samples-v1", Check: "pass"}
	write("dev-1", submitBoth, false)
	snapshot, err = repo.ReadWorkflow(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	firstID := snapshot.Assignments["both"].SubmissionID
	requestKey := uuid.NewString()
	_, err = repo.WriteWorkflow(ctx, id, "admin", WorkflowCommand{Action: "request", Key: requestKey, Expected: rev, Decision: &WorkflowDecision{Key: requestKey, Action: "accept", Reviewer: "admin", Assignment: "both", Version: version, SubmissionID: firstID}}, false)
	if err != nil {
		t.Fatal(err)
	}
	rev++
	submitBoth.Result = "samples-v2"
	write("dev-1", submitBoth, false)
	snapshot, err = repo.ReadWorkflow(ctx, id)
	if err != nil || snapshot.Pending != nil || snapshot.Submissions[firstID].Result != "samples-v1" {
		t.Fatalf("superseded review: %v", err)
	}
	secondID := snapshot.Assignments["both"].SubmissionID
	write("admin", WorkflowCommand{Action: "accept", SubmissionID: secondID, AssignmentID: "both", Version: version}, true)
	spec.Requirements["R1"] = "Contract."
	spec.Editorial = []string{"R1"}
	write("admin", WorkflowCommand{Action: "draft", Spec: &spec}, false)
	write("admin", WorkflowCommand{Action: "approve", Version: digest(spec)}, true)
	snapshot, err = repo.ReadWorkflow(ctx, id)
	if err != nil || !snapshot.Ready || snapshot.RequirementRevisions["R1"] != 1 {
		t.Fatalf("editorial review %+v %v", snapshot, err)
	}
	spec.Editorial = nil
	spec.Requirements["R1"] = "Changed contract"
	write("admin", WorkflowCommand{Action: "draft", Spec: &spec}, false)
	write("admin", WorkflowCommand{Action: "approve", Version: digest(spec)}, true)
	snapshot, err = repo.ReadWorkflow(ctx, id)
	if err != nil || snapshot.Ready || snapshot.Assignments["R1"].Status != "revisit" || snapshot.Assignments["R2"].Status != "accepted" || len(snapshot.Assignments["both"].Revisit) != 1 || snapshot.Assignments["both"].Revisit["R1"] != "changed" || snapshot.Submissions[secondID].Coverage["R1"] != 1 || len(snapshot.Versions) != 3 {
		t.Fatalf("impact: %+v %v", snapshot, err)
	}
	delete(spec.Requirements, "R2")
	spec.Questions = []WorkflowQuestion{{Text: "Who reviews?", Requirements: []string{"R1"}, Blocking: true}}
	spec.Sources = []SourceReference{{MaterialID: "fixture-adr", Version: "v1", Status: "на согласовании"}, {MaterialID: "fixture-note", Version: "v1", Status: "неизвестен"}}
	write("admin", WorkflowCommand{Action: "draft", Spec: &spec}, false)
	write("admin", WorkflowCommand{Action: "approve", Version: digest(spec)}, true)
	snapshot, err = repo.ReadWorkflow(ctx, id)
	if err != nil || snapshot.Ready || snapshot.Assignments["R2"].Status != "withdrawn" || snapshot.Versions[version].Requirements["R2"] != "Reader" || snapshot.Versions[snapshot.Approved].Sources[1].Status != "неизвестен" {
		t.Fatalf("removed requirement, prior version or sources: %v", err)
	}
	if snapshot.Assignments["both"].Revisit["R2"] != "removed" {
		t.Fatal("missing removal reason")
	}
	active, err := repo.MyProjectAssignments(ctx, project, snapshot.Assignments["R2"].Assignee)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range active {
		if item.Assignment.ID == "R2" {
			t.Fatal("withdrawn assignment is still active")
		}
	}
	if _, ok := snapshot.Submissions[snapshot.Assignments["R2"].SubmissionID]; !ok {
		t.Fatal("withdrawn assignment lost its submission")
	}
	spec.Requirements["R2"] = "Reader"
	write("admin", WorkflowCommand{Action: "draft", Spec: &spec}, false)
	write("admin", WorkflowCommand{Action: "approve", Version: digest(spec)}, true)
	snapshot, err = repo.ReadWorkflow(ctx, id)
	if err != nil || snapshot.RequirementRevisions["R2"] != 2 || snapshot.Submissions[secondID].Coverage["R2"] != 1 {
		t.Fatalf("restored key reused an old revision: %v", err)
	}
	assign.Version = snapshot.Approved
	write("admin", assign, false)
	submitBoth.Version = assign.Version
	write("dev-1", submitBoth, false)
	snapshot, err = repo.ReadWorkflow(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	oldID := snapshot.Assignments["both"].SubmissionID
	submitBoth.Expected, submitBoth.Key, submitBoth.Result = rev, "concurrent-submit", "samples-v3"
	accept := WorkflowCommand{Action: "accept", SubmissionID: oldID, AssignmentID: "both", Version: assign.Version, Key: "concurrent-review", Expected: rev}
	start := make(chan struct{})
	done := make(chan error, 2)
	go func() { <-start; _, err := repo.WriteWorkflow(ctx, id, "dev-1", submitBoth, false); done <- err }()
	go func() { <-start; _, err := repo.WriteWorkflow(ctx, id, "admin", accept, true); done <- err }()
	close(start)
	first, second := <-done, <-done
	if !((first == nil && errors.Is(second, ErrConflict)) || (second == nil && errors.Is(first, ErrConflict))) {
		t.Fatalf("competing review and submission: %v, %v", first, second)
	}
	snapshot, err = repo.ReadWorkflow(ctx, id)
	if err != nil || snapshot.Revision != rev+1 {
		t.Fatalf("concurrent revision: %v", err)
	}
	final := snapshot.Assignments["both"]
	if final.Status == "accepted" && final.SubmissionID != oldID || final.Status == "review" && final.SubmissionID == oldID {
		t.Fatal("review and evidence disagree")
	}
	if _, err = repo.WriteWorkflow(ctx, id, "dev-1", WorkflowCommand{Key: "stale", Expected: 1, Action: "submit"}, false); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	rev = snapshot.Revision
	empty := WorkflowVersion{Requirements: map[string]string{}}
	write("admin", WorkflowCommand{Action: "draft", Spec: &empty}, false)
	before, err := repo.ReadWorkflow(ctx, id)
	if err != nil || before.Assignments["both"].Status == "withdrawn" {
		t.Fatal("draft withdrew an active assignment", err)
	}
	write("admin", WorkflowCommand{Action: "approve", Version: digest(empty)}, true)
	after, err := repo.ReadWorkflow(ctx, id)
	if err != nil || !after.Ready || after.Assignments["both"].Status != "withdrawn" || len(after.Submissions) != len(before.Submissions) {
		t.Fatal("approved withdrawal failed to preserve history or release readiness", err)
	}
}
