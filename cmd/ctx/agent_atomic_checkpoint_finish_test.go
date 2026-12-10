package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func initAtomicTestGitRepo(t *testing.T, change string) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "init")
	runGit("checkout", "-b", "feat/"+change)

	changeDir := filepath.Join(dir, "openspec", "changes", change)
	specDir := filepath.Join(changeDir, "specs", "demo")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatalf("mkdir change: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatalf("write openspec/config.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Proposal\n\n## Why\nDemo.\n\n## What Changes\n- Demo.\n"), 0o644); err != nil {
		t.Fatalf("write proposal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "design.md"), []byte("# Design\n\nDemo design.\n"), 0o644); err != nil {
		t.Fatalf("write design: %v", err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("# Tasks\n\n- [x] 1. Done\n"), 0o644); err != nil {
		t.Fatalf("write tasks: %v", err)
	}
	specBody := "# Delta Spec: demo\n\n## ADDED Requirements\n\n### Requirement: Demo requirement\n\nSystem SHALL work.\n\n#### Scenario: Demo works\n- **GIVEN** demo\n- **WHEN** run\n- **THEN** ok\n"
	if err := os.WriteFile(filepath.Join(specDir, "spec.md"), []byte(specBody), 0o644); err != nil {
		t.Fatalf("write spec: %v", err)
	}
	runGit("add", "openspec")
	runGit("commit", "-m", "add openspec change")
	return dir
}

func TestAgentCheckpointCreateWaitTimeoutFlagAndSSE(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())

	// 1. Проверка парсинга Kong: дефолт 2h и алиас --wait-timeout.
	var cli CLI
	parser, err := kong.New(&cli, kong.Exit(func(int) {}))
	if err != nil {
		t.Fatalf("kong.New: %v", err)
	}
	if _, err := parser.Parse([]string{"agent", "checkpoint", "create", "--stage", "plan", "--wait"}); err != nil {
		t.Fatalf("parse default wait-timeout: %v", err)
	}
	if !cli.Agent.Checkpoint.Create.Wait || cli.Agent.Checkpoint.Create.Timeout != 2*time.Hour {
		t.Fatalf("unexpected defaults: wait=%v timeout=%v", cli.Agent.Checkpoint.Create.Wait, cli.Agent.Checkpoint.Create.Timeout)
	}

	cli = CLI{}
	parser, err = kong.New(&cli, kong.Exit(func(int) {}))
	if err != nil {
		t.Fatalf("kong.New: %v", err)
	}
	if _, err := parser.Parse([]string{"agent", "checkpoint", "create", "--stage", "review", "--wait", "--wait-timeout", "250ms"}); err != nil {
		t.Fatalf("parse --wait-timeout: %v", err)
	}
	if !cli.Agent.Checkpoint.Create.Wait || cli.Agent.Checkpoint.Create.Timeout != 250*time.Millisecond {
		t.Fatalf("unexpected parsed values: wait=%v timeout=%v", cli.Agent.Checkpoint.Create.Wait, cli.Agent.Checkpoint.Create.Timeout)
	}

	repoDir := initAtomicTestGitRepo(t, "atomic-cp")

	// 2. Таймаут через --wait-timeout.
	t.Run("wait-timeout expires", func(t *testing.T) {
		pageID := uuid.NewString()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/pages":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"page": store.ActionPage{
						ID:     pageID,
						Status: "open",
						Title:  "Checkpoint",
					},
					"page_url": "/pages/" + pageID,
				})
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/pages/"+pageID:
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"page": store.ActionPage{
						ID:     pageID,
						Status: "open",
						Title:  "Checkpoint",
					},
					"page_url": "/pages/" + pageID,
				})
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/events":
				w.Header().Set("Content-Type", "text/event-stream")
				<-r.Context().Done()
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/leases":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		err := runCLI([]string{
			"--url", srv.URL,
			"--token", "tok",
			"agent", "checkpoint", "create",
			"--stage", "plan",
			"--change", "atomic-cp",
			"--dir", repoDir,
			"--wait",
			"--wait-timeout", "150ms",
			"--json",
		}, nil, &stdout, &stderr)
		if err == nil || !strings.Contains(err.Error(), "таймаут") {
			t.Fatalf("expected timeout error, got %v", err)
		}
		var out map[string]any
		if jErr := json.Unmarshal(stdout.Bytes(), &out); jErr != nil {
			t.Fatalf("invalid json on timeout: %v (%s)", jErr, stdout.String())
		}
		if out["id"] != pageID {
			t.Fatalf("expected id=%s, got %v", pageID, out["id"])
		}
	})

	// 3. Успешный вердикт по SSE через --wait --wait-timeout.
	t.Run("wait-timeout receives SSE verdict", func(t *testing.T) {
		pageID := uuid.NewString()
		var (
			mu     sync.Mutex
			status = "open"
		)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/pages":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"page": store.ActionPage{
						ID:     pageID,
						Status: "open",
						Title:  "Checkpoint",
					},
					"page_url": "/pages/" + pageID,
				})
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/pages/"+pageID:
				mu.Lock()
				st := status
				mu.Unlock()
				rec := store.ActionPage{
					ID:     pageID,
					Status: st,
					Title:  "Checkpoint",
				}
				if st == "answered" {
					rec.Response = &store.ActionPageResponse{
						SelectedIDs: []string{"approve"},
						ActorID:     "reviewer-1",
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"page":     rec,
					"page_url": "/pages/" + pageID,
				})
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/events":
				w.Header().Set("Content-Type", "text/event-stream")
				fl, _ := w.(http.Flusher)
				mu.Lock()
				status = "answered"
				mu.Unlock()
				raw, _ := json.Marshal(contracts.Event{
					Kind:     contracts.EventActionPageResponded,
					EntityID: pageID,
				})
				fmt.Fprintf(w, "id: 1\nevent: message\ndata: %s\n\n", raw)
				if fl != nil {
					fl.Flush()
				}
				<-r.Context().Done()
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/leases":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		err := runCLI([]string{
			"--url", srv.URL,
			"--token", "tok",
			"agent", "checkpoint", "create",
			"--stage", "plan",
			"--change", "atomic-cp",
			"--dir", repoDir,
			"--wait",
			"--wait-timeout", "5s",
			"--json",
		}, nil, &stdout, &stderr)
		if err != nil {
			t.Fatalf("expected success on SSE verdict, got %v\nstderr=%s", err, stderr.String())
		}
		var out map[string]any
		if jErr := json.Unmarshal(stdout.Bytes(), &out); jErr != nil {
			t.Fatalf("invalid json: %v (%s)", jErr, stdout.String())
		}
		if out["status"] != "answered" {
			t.Fatalf("expected status=answered, got %v", out["status"])
		}
	})
}

func TestAgentFinishAutoSnapshot(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())

	t.Run("rejects conflict with --snapshot", func(t *testing.T) {
		repoDir := initAtomicTestGitRepo(t, "auto-snap-conflict")
		var stdout, stderr bytes.Buffer
		err := runCLI([]string{
			"--url", "http://127.0.0.1:1",
			"--token", "tok",
			"agent", "finish", "auto-snap-conflict",
			"--dir", repoDir,
			"--auto-snapshot",
			"--snapshot", "deadbeef",
		}, nil, &stdout, &stderr)
		if err == nil || !strings.Contains(err.Error(), "взаимоисключающие") {
			t.Fatalf("expected conflict error for --auto-snapshot + --snapshot, got %v", err)
		}
	})

	t.Run("computes snapshot and commits dirty worktree", func(t *testing.T) {
		repoDir := initAtomicTestGitRepo(t, "auto-snap-dirty")
		if err := os.WriteFile(filepath.Join(repoDir, "feature.txt"), []byte("hello\n"), 0o644); err != nil {
			t.Fatalf("write feature.txt: %v", err)
		}

		var stdout, stderr bytes.Buffer
		err := runCLI([]string{
			"--url", "http://127.0.0.1:1",
			"--token", "tok",
			"agent", "finish", "auto-snap-dirty",
			"--dir", repoDir,
			"--auto-snapshot",
			"--commit", "feat: auto snapshot finish",
			"--no-sync",
			"--no-log",
			"--json",
		}, nil, &stdout, &stderr)
		if err != nil {
			t.Fatalf("finish --auto-snapshot dirty failed: %v\nstdout=%s\nstderr=%s", err, stdout.String(), stderr.String())
		}
		var res map[string]any
		if jErr := json.Unmarshal(stdout.Bytes(), &res); jErr != nil {
			t.Fatalf("invalid json: %v (%s)", jErr, stdout.String())
		}
		if res["committed"] != true {
			t.Fatalf("expected committed=true, got %+v", res)
		}
		if sha, _ := res["snapshot_sha"].(string); len(sha) != 64 {
			t.Fatalf("expected 64-char snapshot_sha, got %q", sha)
		}
	})

	t.Run("succeeds on clean worktree", func(t *testing.T) {
		repoDir := initAtomicTestGitRepo(t, "auto-snap-clean")

		var stdout, stderr bytes.Buffer
		err := runCLI([]string{
			"--url", "http://127.0.0.1:1",
			"--token", "tok",
			"agent", "finish", "auto-snap-clean",
			"--dir", repoDir,
			"--auto-snapshot",
			"--no-sync",
			"--no-log",
			"--json",
		}, nil, &stdout, &stderr)
		if err != nil {
			t.Fatalf("finish --auto-snapshot clean failed: %v\nstdout=%s\nstderr=%s", err, stdout.String(), stderr.String())
		}
		var res map[string]any
		if jErr := json.Unmarshal(stdout.Bytes(), &res); jErr != nil {
			t.Fatalf("invalid json: %v (%s)", jErr, stdout.String())
		}
		if archDir, _ := res["archive_dir"].(string); archDir == "" {
			t.Fatalf("expected archive_dir to be set, got %+v", res)
		}
	})
}
