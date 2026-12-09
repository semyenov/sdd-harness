package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestWave4MaintainersHandoffAndDraftAnswerCLI(t *testing.T) {
	t.Setenv("SDD_AGENT_KIND", "")
	t.Setenv("SDD_SESSION_ID", "")

	taskID := uuid.NewString()
	handoffID := uuid.NewString()
	pageID := uuid.NewString()

	var lastMaintExecHeader string
	var lastResolveExecHeader string
	var lastHandoffCreate map[string]any
	var lastDraftPayload map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/maintainers/action-pages":
			lastMaintExecHeader = r.Header.Get("X-Executor-Kind")
			_, _ = w.Write([]byte(`{"capability":"action-pages","reviewer_actor_id":"dev-2"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/maintainers":
			_, _ = w.Write([]byte(`{"maintainers":[{"capability":"action-pages","reviewer_actor_id":"dev-2","reviewer_name":"Dev 2"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/maintainers/resolve":
			lastResolveExecHeader = r.Header.Get("X-Executor-Kind")
			_, _ = w.Write([]byte(`{"capability":"action-pages","reviewer_actor_id":"dev-2","source":"maintainer"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/maintainers/action-pages":
			_, _ = w.Write([]byte(`{"capability":"action-pages","deleted":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/"+taskID+"/handoffs":
			_ = json.NewDecoder(r.Body).Decode(&lastHandoffCreate)
			_, _ = w.Write([]byte(`{"handoff":{"id":"` + handoffID + `","task_id":"` + taskID + `","to_actor_id":"dev-2","status":"open"},"thread_path":"/tasks/` + taskID + `#handoff-` + handoffID + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/handoffs":
			_, _ = w.Write([]byte(`{"handoffs":[{"id":"` + handoffID + `","task_id":"` + taskID + `","status":"open"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/handoffs/"+handoffID+"/accept":
			_, _ = w.Write([]byte(`{"handoff":{"id":"` + handoffID + `","status":"accepted"},"task":{"id":"` + taskID + `","assignee_actor_id":"dev-2"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/"+taskID+"/messages":
			_ = json.NewDecoder(r.Body).Decode(&lastDraftPayload)
			_, _ = w.Write([]byte(`{"message":{"id":"m1","kind":"draft_answer","action_page_id":"` + pageID + `"},"thread_path":"/tasks/` + taskID + `","message_path":"/tasks/` + taskID + `#msg-m1","action_page_id":"` + pageID + `","action_page_url":"/pages/` + pageID + `"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Human `ctx maintainers set` does not send agent executor header.
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "maintainers", "set", "action-pages", "--reviewer", "dev-2"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx maintainers set: %v (%s)", err, errOut.String())
	}
	if lastMaintExecHeader == "agent" {
		t.Fatalf("human ctx maintainers set must not send agent executor header, got %q", lastMaintExecHeader)
	}

	// 2. Agent `ctx agent maintainers resolve` sends agent executor header.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "maintainers", "resolve", "--capability", "action-pages"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent maintainers resolve: %v (%s)", err, errOut.String())
	}
	if lastResolveExecHeader != "agent" {
		t.Fatalf("expected X-Executor-Kind=agent on ctx agent maintainers resolve, got %q", lastResolveExecHeader)
	}
	if !strings.Contains(out.String(), `"dev-2"`) {
		t.Fatalf("unexpected resolve output: %s", out.String())
	}

	// 3. Agent `ctx agent handoff create` & `accept`.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "handoff", "create",
		"--task", taskID,
		"--capability", "action-pages",
		"--worktree", "repo/feat-wave4",
		"--summary", "Take over review",
		"--transfer-lease",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent handoff create: %v (%s)", err, errOut.String())
	}
	if lastHandoffCreate["capability"] != "action-pages" || lastHandoffCreate["transfer_lease"] != true {
		t.Fatalf("unexpected handoff create payload: %+v", lastHandoffCreate)
	}
	// --transfer-lease without --worktree must fail client-side validation.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "handoff", "create",
		"--task", taskID,
		"--to", "dev-2",
		"--summary", "Missing worktree",
		"--transfer-lease",
	}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for --transfer-lease without --worktree")
	}
	// Invalid --task UUID on handoff list must fail.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "handoff", "list", "--task", "not-a-uuid"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for invalid --task UUID on handoff list")
	}
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "handoff", "accept", "--id", handoffID}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent handoff accept: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), `"accepted"`) {
		t.Fatalf("unexpected accept output: %s", out.String())
	}

	// 4. Agent `ctx agent mail draft-answer` returns action_page_id & action_page_url.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "mail", "draft-answer",
		"--task", taskID,
		"--capability", "action-pages",
		"--body", "Draft response awaiting maintainer signoff",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent mail draft-answer: %v (%s)", err, errOut.String())
	}
	if lastDraftPayload["kind"] != "draft_answer" {
		t.Fatalf("expected kind=draft_answer, got %+v", lastDraftPayload)
	}
	if !strings.Contains(out.String(), pageID) || !strings.Contains(out.String(), "/pages/"+pageID) {
		t.Fatalf("expected action_page_id and URL in draft-answer output: %s", out.String())
	}
}
