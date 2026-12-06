package store

import "testing"

func TestLegacyWorkflowCoverage(t *testing.T) {
	raw := []byte(`{"approved":"v","draft":"v","ready":true,"versions":{"v":{"requirements":{"R1":"Contract"}}},"assignments":{"a":{"id":"a","requirements":["R1"],"version":"v","status":"accepted","result":"old-artifact"}},"events":[{"operation":"accept","evidence":"old-artifact"}]}`)
	w, err := decodeWorkflow(raw)
	if err != nil {
		t.Fatal(err)
	}
	a := w.Assignments["a"]
	if a.Revisit["R1"] != "unknown_coverage" || a.Result != "old-artifact" || len(w.Submissions) != 0 || w.Events[0].Evidence != "old-artifact" || w.Ready {
		t.Fatalf("legacy evidence or coverage: %+v", w)
	}
	next, _, err := updateWorkflow(raw, "admin", WorkflowCommand{Action: "assign", Key: "clarify", AssignmentID: "a", Version: "v", Requirements: []string{"R1"}, Assignee: "dev", Criterion: "checked", Outcome: "contract"}, false)
	if err != nil {
		t.Fatal(err)
	}
	w, err = decodeWorkflow(next)
	if err != nil || w.Assignments["a"].Coverage["R1"] != 1 || w.Events[0].Evidence != "old-artifact" {
		t.Fatalf("clarification: %+v %v", w, err)
	}
}
