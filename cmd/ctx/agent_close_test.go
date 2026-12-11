package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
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

func TestAgentCloseCmd_WithChangePromotesAndArchivesOpenSpec(t *testing.T) {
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

	// Existing baseline spec to verify merge without duplicating H1.
	existingSpecDir := filepath.Join(repoDir, "openspec", "specs", "demo-cap")
	if err := os.MkdirAll(existingSpecDir, 0o755); err != nil {
		t.Fatalf("mkdir existing spec: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatalf("write openspec/config.yaml: %v", err)
	}
	existingSpec := "# demo-cap Specification\n\n## Requirements\n\n### Requirement: Existing feature\nThe system SHALL keep existing behavior.\n\n#### Scenario: Existing works\n- **GIVEN** existing state\n- **WHEN** invoked\n- **THEN** it works\n"
	if err := os.WriteFile(filepath.Join(existingSpecDir, "spec.md"), []byte(existingSpec), 0o644); err != nil {
		t.Fatalf("write existing spec: %v", err)
	}

	// Pre-create today's archive dir to verify -2 deduplication.
	const slug = "demo-change"
	today := time.Now().UTC().Format("2006-01-02")
	preExistingArchive := filepath.Join(repoDir, "openspec", "changes", "archive", today+"-"+slug)
	if err := os.MkdirAll(preExistingArchive, 0o755); err != nil {
		t.Fatalf("mkdir pre-existing archive: %v", err)
	}

	changeDir := filepath.Join(repoDir, "openspec", "changes", slug)
	deltaDir := filepath.Join(changeDir, "specs", "demo-cap")
	if err := os.MkdirAll(deltaDir, 0o755); err != nil {
		t.Fatalf("mkdir delta dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Proposal\n\nDemo change.\n"), 0o644); err != nil {
		t.Fatalf("write proposal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "design.md"), []byte("# Design\n\nDemo design.\n"), 0o644); err != nil {
		t.Fatalf("write design: %v", err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("# Tasks\n\n- [x] Done\n"), 0o644); err != nil {
		t.Fatalf("write tasks: %v", err)
	}
	deltaSpec := "# demo-cap Delta\n\n## ADDED Requirements\n\n### Requirement: New feature\nThe system SHALL support new behavior.\n\n#### Scenario: New works\n- **GIVEN** new input\n- **WHEN** closed with --change\n- **THEN** spec is promoted\n"
	if err := os.WriteFile(filepath.Join(deltaDir, "spec.md"), []byte(deltaSpec), 0o644); err != nil {
		t.Fatalf("write delta spec: %v", err)
	}

	const taskID = "22222222-2222-2222-2222-222222222222"
	patched := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tasks": []contracts.Task{{
					ID:         taskID,
					TicketKey:  "SDD-99",
					ChangeSlug: slug,
					Title:      "Demo change",
					Status:     contracts.TaskStatusInProgress,
					Revision:   1,
				}},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/tasks/"+taskID:
			patched = true
			_ = json.NewEncoder(w).Encode(contracts.Task{
				ID:        taskID,
				TicketKey: "SDD-99",
				Status:    contracts.TaskStatusDone,
				Revision:  2,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var stdout bytes.Buffer
	cli := &CLI{URL: srv.URL, Token: "test-token", out: &stdout}
	cmd := &AgentCloseCmd{
		Task:    "SDD-99",
		Commit:  "HEAD",
		Summary: "Promoted and archived demo-change",
		Repo:    repoDir,
		Change:  slug,
	}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("AgentCloseCmd.Run with --change: %v", err)
	}

	if !patched {
		t.Fatalf("expected PATCH /api/v1/tasks/%s to be called", taskID)
	}
	if _, err := os.Stat(changeDir); !os.IsNotExist(err) {
		t.Fatalf("expected active change dir %s to be moved", changeDir)
	}
	dedupArchive := filepath.Join(repoDir, "openspec", "changes", "archive", today+"-"+slug+"-2")
	if info, err := os.Stat(dedupArchive); err != nil || !info.IsDir() {
		t.Fatalf("expected deduplicated archive dir %s, err=%v", dedupArchive, err)
	}
	promotedRaw, err := os.ReadFile(filepath.Join(existingSpecDir, "spec.md"))
	if err != nil {
		t.Fatalf("read promoted spec: %v", err)
	}
	promoted := string(promotedRaw)
	if !strings.Contains(promoted, "### Requirement: Existing feature") || !strings.Contains(promoted, "### Requirement: New feature") {
		t.Fatalf("expected both existing and new requirements in promoted spec:\n%s", promoted)
	}
	if strings.Count(promoted, "# demo-cap") != 1 {
		t.Fatalf("expected single H1 heading in promoted spec:\n%s", promoted)
	}
	if issues := openspec.ValidateAllActive(repoDir); len(issues) > 0 {
		t.Fatalf("expected ValidateAllActive to pass, got %v", issues)
	}
}

func TestAgentCloseCmd_SubdirChangeAndRootMergeCommitReport(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	repoDir := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "init.txt"), []byte("root\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "init.txt")
	runGit("commit", "-m", "root commit")
	rootSHA := runGit("rev-parse", "HEAD")

	// 1. collectGitCommitReport must list files for root commit.
	gotRootSHA, rootFiles, err := collectGitCommitReport(context.Background(), repoDir, rootSHA)
	if err != nil {
		t.Fatalf("collectGitCommitReport(root): %v", err)
	}
	if gotRootSHA != rootSHA || !slices.Equal(rootFiles, []string{"init.txt"}) {
		t.Fatalf("expected root commit files [init.txt], got sha=%s files=%v", gotRootSHA, rootFiles)
	}

	// 2. collectGitCommitReport must list files for a --no-ff merge commit.
	runGit("checkout", "-b", "feat/merge-test")
	if err := os.WriteFile(filepath.Join(repoDir, "feature.go"), []byte("package feat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "feature.go")
	runGit("commit", "-m", "add feature.go")
	runGit("checkout", "main")
	runGit("merge", "--no-ff", "feat/merge-test", "-m", "merge feat/merge-test")
	mergeSHA := runGit("rev-parse", "HEAD")

	gotMergeSHA, mergeFiles, err := collectGitCommitReport(context.Background(), repoDir, mergeSHA)
	if err != nil {
		t.Fatalf("collectGitCommitReport(merge): %v", err)
	}
	if gotMergeSHA != mergeSHA || !slices.Equal(mergeFiles, []string{"feature.go"}) {
		t.Fatalf("expected merge commit files [feature.go], got sha=%s files=%v", gotMergeSHA, mergeFiles)
	}

	// 3. AgentCloseCmd --change run from a subdirectory must resolve repo root via rev-parse --show-toplevel.
	subDir := filepath.Join(repoDir, "sub", "nested")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const slug = "subdir-change"
	changeDir := filepath.Join(repoDir, "openspec", "changes", slug)
	deltaDir := filepath.Join(changeDir, "specs", "ctx-cli-and-home")
	if err := os.MkdirAll(deltaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Proposal\n\nSubdir close.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("# Tasks\n\n- [x] Done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	delta := "# Capability: ctx-cli-and-home\n\n## ADDED Requirements\n\n### Requirement: Subdir close\nThe system SHALL archive from subdirs.\n\n#### Scenario: Subdir works\n- **GIVEN** a subdir\n- **WHEN** closed\n- **THEN** archived\n"
	if err := os.WriteFile(filepath.Join(deltaDir, "spec.md"), []byte(delta), 0o644); err != nil {
		t.Fatal(err)
	}

	const taskID = "33333333-3333-3333-3333-333333333333"
	var gotFiles []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/"+taskID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"task": contracts.Task{
					ID:        taskID,
					TicketKey: "SDD-101",
					Status:    contracts.TaskStatusInProgress,
					Revision:  1,
				},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/tasks/"+taskID:
			var body struct {
				ExecutionReport contracts.ExecutionReport `json:"execution_report"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotFiles = body.ExecutionReport.FilesChanged
			_ = json.NewEncoder(w).Encode(contracts.Task{
				ID:        taskID,
				TicketKey: "SDD-101",
				Status:    contracts.TaskStatusDone,
				Revision:  2,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var stdout bytes.Buffer
	cli := &CLI{URL: srv.URL, Token: "test-token", out: &stdout}
	cmd := &AgentCloseCmd{
		Task:    taskID,
		Commit:  "HEAD",
		Summary: "Closed from subdir",
		Repo:    subDir,
		Change:  slug,
	}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("AgentCloseCmd.Run from subdir failed: %v", err)
	}
	if _, err := os.Stat(changeDir); !os.IsNotExist(err) {
		t.Fatalf("expected active change dir %s to be archived from subdir", changeDir)
	}
	if !slices.Equal(gotFiles, []string{"feature.go"}) {
		t.Fatalf("expected merge commit files [feature.go] in PATCH report, got %v", gotFiles)
	}
}

func TestAgentCloseCmd_PrintsThreeCompletionFactsAndContinuity(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "initial")

	const taskID = "22222222-2222-4222-8222-222222222222"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/"+taskID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"task": contracts.Task{ID: taskID, TicketKey: "SDD-200", Status: contracts.TaskStatusInReview, Revision: 1},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/tasks/"+taskID:
			_ = json.NewEncoder(w).Encode(contracts.Task{ID: taskID, TicketKey: "SDD-200", Status: contracts.TaskStatusDone, Revision: 2})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/"+taskID+"/continuity":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"task_id":     taskID,
				"ticket_key":  "SDD-200",
				"task_status": "done",
				"state":       "completed",
				"final_commit": map[string]any{
					"commit_sha": "abc123456789",
					"short_sha":  "abc123456789",
					"source":     "execution_report",
				},
				"completion_facts": map[string]any{
					"acceptance_status":   "accepted",
					"search_availability": "queued",
					"retryable":           true,
					"git_commit": map[string]any{
						"status":    "confirmed",
						"repo_id":   "acme/payments",
						"short_sha": "abc123456789",
						"source":    "execution_report",
					},
					"hub_spec_publication": map[string]any{
						"status":    "confirmed",
						"repo_id":   "acme/payments",
						"spec_slug": "payments-api",
						"revision":  2,
						"short_sha": "sha222222222",
						"source":    "spec_revisions",
					},
					"search_index": map[string]any{
						"status":        "queued",
						"repo_id":       "acme/payments",
						"target_sha256": "sha222222222",
						"source":        "publication_intent",
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var stdout bytes.Buffer
	cli := &CLI{URL: srv.URL, Token: "test-token", out: &stdout}
	cmd := &AgentCloseCmd{Task: taskID, Commit: "HEAD", Summary: "Done", Repo: repoDir}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("AgentCloseCmd.Run: %v", err)
	}
	got := stdout.String()
	for _, want := range []string{
		"Completion facts: acceptance=accepted search=queued",
		"1) git_commit: confirmed",
		"2) hub_spec_publication: confirmed",
		"3) search_index: queued",
		"Final commit: abc123456789",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("close output missing %q:\n%s", want, got)
		}
	}
}
