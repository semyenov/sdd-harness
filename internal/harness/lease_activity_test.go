package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestFormatSafeActivitySummary(t *testing.T) {
	wt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wt, "internal", "api"), 0o755); err != nil {
		t.Fatal(err)
	}

	// File tool inside worktree -> tool + relative POSIX path.
	if got := formatSafeActivitySummary(wt, "edit_file", map[string]any{
		"path": filepath.Join(wt, "internal", "api", "agent_leases.go"),
	}); got != "edit_file internal/api/agent_leases.go" {
		t.Fatalf("expected relative path inside worktree, got %q", got)
	}

	// File tool outside worktree -> tool name only, no host path leak.
	if got := formatSafeActivitySummary(wt, "read_file", map[string]any{
		"path": "/etc/passwd",
	}); got != "read_file" {
		t.Fatalf("expected host path omitted, got %q", got)
	}

	// Shell tool with flags and secrets -> tool + binary + safe subcommand only.
	if got := formatSafeActivitySummary(wt, "run_command", map[string]any{
		"command": "go test -v -run TestFoo ./internal/api --flag=redacted-value",
	}); got != "run_command go test" {
		t.Fatalf("expected safe shell prefix, got %q", got)
	}

	// Shell tool with relative binary path -> basename + safe subcommand.
	if got := formatSafeActivitySummary(wt, "bash", map[string]any{
		"command": "./bin/ctx agent task list --dir /Users/secret/repo",
	}); got != "bash ctx agent" {
		t.Fatalf("expected basename + subcommand, got %q", got)
	}

	// Shell tool with env assignment / unsafe prefix -> tool name only.
	if got := formatSafeActivitySummary(wt, "run_command", map[string]any{
		"command": "API_TOKEN=supersecret curl https://example.com",
	}); got != "run_command" {
		t.Fatalf("expected unsafe shell command stripped, got %q", got)
	}

	// Non-allowlisted binaries (echo, cat, ssh) must never include 2nd token arguments/secrets.
	for _, tc := range []struct {
		tool string
		cmd  string
		want string
	}{
		{"run_command", "echo ghp_1234567890abcdefghijklmnopqrstuv1234", "run_command echo"},
		{"run_command", "echo AKIAIOSFODNN7EXAMPLE", "run_command echo"},
		{"run_command", "cat secret_file", "run_command cat"},
		{"run_command", "ssh prod_db", "run_command ssh"},
		{"Bash", "go test ./...", "Bash go test"},
	} {
		if got := formatSafeActivitySummary(wt, tc.tool, map[string]any{"command": tc.cmd}); got != tc.want {
			t.Fatalf("formatSafeActivitySummary(%q, %q) = %q, want %q", tc.tool, tc.cmd, got, tc.want)
		}
	}

	// Non-file, non-shell tool -> tool name only.
	if got := formatSafeActivitySummary(wt, "search_web", map[string]any{
		"query": "secret query string",
	}); got != "search_web" {
		t.Fatalf("expected tool name only for non-file/shell tool, got %q", got)
	}

	// Control characters stripped and length capped at 160 runes.
	longRel := strings.Repeat("dir/", 45) + "file.go"
	got := formatSafeActivitySummary(wt, "edit_file\x00\n", map[string]any{
		"path": filepath.Join(wt, longRel),
	})
	if len([]rune(got)) > 160 || strings.ContainsAny(got, "\x00\n\r\t") {
		t.Fatalf("expected sanitized summary <= 160 runes, got len=%d val=%q", len([]rune(got)), got)
	}
}

func TestEngineRecordsLastActivitySummaryOnAllowedHooks(t *testing.T) {
	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	wt := filepath.Join(repo, ".worktrees", "feat-agent-live-activity-ui")
	if err := os.MkdirAll(filepath.Join(wt, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wt, "internal", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: .."), 0o644)
	raw, _ := json.Marshal(SessionBinding{
		SessionID:    "sdd-act",
		ActorID:      "dev-1",
		RepoName:     "sdd-harness",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "agent-live-activity-ui",
		SpecSHA256:   "abc123",
		SpecApproved: true,
	})
	if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	getSummary := func() string {
		for _, s := range eng.SessionsSnapshot() {
			if s.SessionID == "sdd-act" {
				return s.LastActivitySummary
			}
		}
		return ""
	}

	// 1. Allowed edit_file inside worktree.
	resp := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-1",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "internal", "api", "agent_leases.go")},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected edit_file allow, got %+v", resp)
	}
	if got := getSummary(); got != "edit_file internal/api/agent_leases.go" {
		t.Fatalf("expected edit_file summary, got %q", got)
	}

	// 2. Allowed read_file outside worktree (EventPostTool) -> omits host path.
	_ = eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPostTool,
		SessionID: "sess-1",
		CWD:       wt,
		ToolName:  "read_file",
		ToolArgs:  map[string]any{"path": "/etc/passwd"},
	})
	if got := getSummary(); got != "read_file" {
		t.Fatalf("expected read_file without host path, got %q", got)
	}

	// 3. Allowed run_command -> safe binary + subcommand only.
	resp = eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-1",
		CWD:       wt,
		ToolName:  "run_command",
		ToolArgs:  map[string]any{"command": "go test -v -run TestFoo ./internal/api --flag=redacted-value"},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected run_command allow, got %+v", resp)
	}
	if got := getSummary(); got != "run_command go test" {
		t.Fatalf("expected run_command go test, got %q", got)
	}
}

func TestSyncLeasesOnceSendsActivitySummaryAndTaskProgress(t *testing.T) {
	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	wt := filepath.Join(repo, ".worktrees", "feat-demo")
	if err := os.MkdirAll(filepath.Join(wt, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wt, "openspec", "changes", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: .."), 0o644)
	tasksMD := "# Tasks: demo\n- [x] Task 1\n- [x] Task 2\n- [ ] Task 3\n- [ ] Task 4\n- [ ] Task 5\n- [ ] Task 6\n"
	if err := os.WriteFile(filepath.Join(wt, "openspec", "changes", "demo", "tasks.md"), []byte(tasksMD), 0o644); err != nil {
		t.Fatal(err)
	}

	eng.mu.Lock()
	eng.sessions[canonicalDir(wt)] = &SessionBinding{
		SessionID:           "sdd-demo",
		ActorID:             "dev-1",
		RepoName:            "sdd-harness",
		WorktreeRoot:        wt,
		Branch:              "feat/demo",
		Phase:               contracts.PhaseImplement,
		SpecSlug:            "demo",
		SpecApproved:        true,
		LastAgentKind:       hookwire.AgentAgy,
		LastHookSessionID:   "sess-demo",
		LastActivitySummary: "edit_file internal/api/server.go",
		IsBusy:              true,
	}
	eng.mu.Unlock()

	var (
		mu       sync.Mutex
		gotBody  map[string]any
		hbCalled bool
	)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/leases/heartbeat":
			mu.Lock()
			hbCalled = true
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"lease":{"worktree_key":"sdd-harness/feat/demo"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/leases":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"leases":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	d := &Daemon{
		cfg: DaemonConfig{
			ControlPlaneURL: ts.URL,
			Token:           "tok-1",
		},
		engine: eng,
		http:   ts.Client(),
	}
	d.syncLeasesOnce(context.Background())

	mu.Lock()
	defer mu.Unlock()
	if !hbCalled {
		t.Fatalf("expected heartbeat POST to be called")
	}
	if gotBody["activity_summary"] != "edit_file internal/api/server.go" {
		t.Fatalf("expected activity_summary='edit_file internal/api/server.go', got %#v", gotBody["activity_summary"])
	}
	if gotBody["task_progress"] != "2/6" {
		t.Fatalf("expected task_progress='2/6', got %#v", gotBody["task_progress"])
	}
}
