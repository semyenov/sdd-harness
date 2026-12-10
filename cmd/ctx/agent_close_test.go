package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestAgentCloseCmd_CollectsCommitFilesAndPatchesTask(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	repoDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	if err := os.WriteFile(filepath.Join(repoDir, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatalf("write a.go: %v", err)
	}
	runGit("add", "a.go")
	runGit("commit", "-m", "initial")

	if err := os.WriteFile(filepath.Join(repoDir, "b.go"), []byte("package b\n"), 0o644); err != nil {
		t.Fatalf("write b.go: %v", err)
	}
	runGit("add", "b.go")
	runGit("commit", "-m", "add b.go")

	const taskID = "11111111-1111-1111-1111-111111111111"
	var gotPatch struct {
		ExpectedRevision int64                     `json:"expected_revision"`
		Status           contracts.TaskStatus      `json:"status"`
		ExecutionReport  contracts.ExecutionReport `json:"execution_report"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tasks": []contracts.Task{{
					ID:        taskID,
					TicketKey: "SDD-42",
					Title:     "Close test",
					Status:    contracts.TaskStatusInProgress,
					Revision:  3,
				}},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/tasks/"+taskID:
			if err := json.NewDecoder(r.Body).Decode(&gotPatch); err != nil {
				t.Errorf("decode PATCH: %v", err)
			}
			_ = json.NewEncoder(w).Encode(contracts.Task{
				ID:        taskID,
				TicketKey: "SDD-42",
				Title:     "Close test",
				Status:    contracts.TaskStatusDone,
				Revision:  4,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var stdout bytes.Buffer
	cli := &CLI{
		URL:   srv.URL,
		Token: "test-token",
		out:   &stdout,
	}
	cmd := &AgentCloseCmd{
		Task:    "SDD-42",
		Commit:  "HEAD",
		Summary: "Implemented b.go",
		Checks:  "go test -race, arch check",
		Repo:    repoDir,
	}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("AgentCloseCmd.Run: %v", err)
	}

	if gotPatch.ExpectedRevision != 3 {
		t.Fatalf("expected expected_revision=3, got %d", gotPatch.ExpectedRevision)
	}
	if gotPatch.Status != contracts.TaskStatusDone {
		t.Fatalf("expected status=done, got %q", gotPatch.Status)
	}
	if gotPatch.ExecutionReport.CommitSHA == "" {
		t.Fatalf("expected non-empty commit_sha")
	}
	if gotPatch.ExecutionReport.Summary != "Implemented b.go" {
		t.Fatalf("unexpected summary: %q", gotPatch.ExecutionReport.Summary)
	}
	if len(gotPatch.ExecutionReport.FilesChanged) != 1 || gotPatch.ExecutionReport.FilesChanged[0] != "b.go" {
		t.Fatalf("expected files_changed=[b.go], got %v", gotPatch.ExecutionReport.FilesChanged)
	}
	if len(gotPatch.ExecutionReport.ChecksPassed) != 2 || gotPatch.ExecutionReport.ChecksPassed[0] != "go test -race" || gotPatch.ExecutionReport.ChecksPassed[1] != "arch check" {
		t.Fatalf("unexpected checks_passed: %v", gotPatch.ExecutionReport.ChecksPassed)
	}
	if !strings.Contains(stdout.String(), "Task closed:") {
		t.Fatalf("expected confirmation output, got %q", stdout.String())
	}
}
