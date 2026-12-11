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
	"strings"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func runGitFixture(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestBriefMergeTreeConflictRadarAndAgentLeaseCLI(t *testing.T) {
	repo := t.TempDir()
	runGitFixture(t, repo, "init", "-b", "main")
	runGitFixture(t, repo, "config", "user.name", "Test")
	runGitFixture(t, repo, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repo, "shared.go"), []byte("package demo\nconst V = 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitFixture(t, repo, "add", "shared.go")
	runGitFixture(t, repo, "commit", "-m", "init")

	wtA := filepath.Join(repo, ".worktrees", "feat-a")
	wtB := filepath.Join(repo, ".worktrees", "feat-b")
	runGitFixture(t, repo, "worktree", "add", "-b", "feat/a", wtA, "main")
	runGitFixture(t, repo, "worktree", "add", "-b", "feat/b", wtB, "main")

	// Создаем .ctx/session.json в wtA и подкаталог внутри wtA для проверки takeover/release и поиска корня.
	if err := ctxclient.SaveSessionBinding(wtA, harness.SessionBinding{
		SessionID:              "sess-file-a",
		ActorID:                "dev-1",
		RepoName:               "demo",
		WorktreeRoot:           wtA,
		Phase:                  contracts.PhaseImplement,
		SpecSlug:               "a",
		AgentConversationID:    "old-sess-1",
		AgentConversationOwner: "agy",
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}
	subDir := filepath.Join(wtA, "internal", "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	_ = os.WriteFile(filepath.Join(wtA, "shared.go"), []byte("package demo\nconst V = 1\n"), 0o644)
	runGitFixture(t, wtA, "add", "shared.go")
	runGitFixture(t, wtA, "commit", "-m", "feat a edits shared.go")

	_ = os.WriteFile(filepath.Join(wtB, "shared.go"), []byte("package demo\nconst V = 2\n"), 0o644)
	runGitFixture(t, wtB, "add", "shared.go")
	runGitFixture(t, wtB, "commit", "-m", "feat b edits shared.go")

	// 1. GitMergeTreeCheckRefs парсит точный список ConflictFiles.
	mt, err := ctxclient.GitMergeTreeCheckRefs(context.Background(), repo, "feat/a", "feat/b")
	if err != nil {
		t.Fatalf("GitMergeTreeCheckRefs: %v", err)
	}
	if mt.Clean || len(mt.ConflictFiles) != 1 || mt.ConflictFiles[0] != "shared.go" {
		t.Fatalf("expected conflict on shared.go, got %+v", mt)
	}

	// 2. Мок control-plane для brief / status / lease CLI.
	var mu sync.Mutex
	var lastAction string
	var lastKey string
	var lastQuery string
	denyNextRelease := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		lastQuery = r.URL.RawQuery
		denyRelease := denyNextRelease
		mu.Unlock()
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok","postgres_ok":true,"openviking_ok":true}`))
		case "/api/v1/proposals":
			_, _ = w.Write([]byte(`{"proposals":[]}`))
		case "/api/v1/inbox":
			_, _ = w.Write([]byte(`{"items":[]}`))
		case "/api/v1/leases":
			_, _ = w.Write([]byte(`{"leases":[{"worktree_key":"demo/feat/a","actor_id":"dev-1","agent_kind":"agy","session_id":"s1","phase":"implement","state":"working","conflict_summary":"feat/b: shared.go"}]}`))
		case "/api/v1/leases/takeover":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastAction = "takeover"
			lastKey, _ = body["worktree_key"].(string)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"lease":{"worktree_key":"demo/feat/a","actor_id":"dev-1","agent_kind":"codex","session_id":"s2","phase":"implement","state":"working"}}`))
		case "/api/v1/leases/release":
			if denyRelease {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"detail":"only lease owner or admin can release a lease"}`))
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastAction = "release"
			lastKey, _ = body["worktree_key"].(string)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"lease":{"worktree_key":"demo/feat/a","state":"released"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 3. CLI ctx agent lease list --all --json, takeover (из подкаталога!), release + проверка .ctx/session.json.
	t.Setenv("SDD_AGENT_KIND", "codex")
	t.Setenv("SDD_SESSION_ID", "s2")
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "lease", "list", "--dir", wtA, "--all", "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("lease list --all --json: %v (stderr=%s)", err, errOut.String())
	}
	mu.Lock()
	gotQuery := lastQuery
	mu.Unlock()
	if gotQuery != "active_only=false" || !strings.Contains(out.String(), `"worktree_key": "demo/feat/a"`) {
		t.Fatalf("unexpected lease list --all --json query=%q out=%s", gotQuery, out.String())
	}

	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "lease", "takeover", "--dir", subDir, "--reason", "manual"}, nil, &out, &errOut); err != nil {
		t.Fatalf("lease takeover from subdir: %v (stderr=%s)", err, errOut.String())
	}
	mu.Lock()
	gotAction, gotKey := lastAction, lastKey
	mu.Unlock()
	if gotAction != "takeover" || gotKey != "demo/feat/a" || !strings.Contains(out.String(), "перехвачен") {
		t.Fatalf("unexpected takeover result action=%q key=%q out=%s", gotAction, gotKey, out.String())
	}
	reloaded, err := ctxclient.LoadSessionBinding(wtA)
	if err != nil || reloaded.AgentConversationID != "s2" || reloaded.AgentConversationOwner != "codex" {
		t.Fatalf("expected takeover to update wtA/.ctx/session.json, got err=%v sess=%+v", err, reloaded)
	}

	// Ошибка 403 при release возвращает ненулевую ошибку CLI.
	mu.Lock()
	denyNextRelease = true
	mu.Unlock()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "lease", "release", "--dir", wtA}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error on 403 release")
	}
	mu.Lock()
	denyNextRelease = false
	mu.Unlock()

	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "lease", "release", "--dir", subDir}, nil, &out, &errOut); err != nil {
		t.Fatalf("lease release: %v (stderr=%s)", err, errOut.String())
	}
	mu.Lock()
	gotAction, gotKey = lastAction, lastKey
	mu.Unlock()
	if gotAction != "release" || gotKey != "demo/feat/a" || !strings.Contains(out.String(), "освобожден") {
		t.Fatalf("unexpected release result action=%q key=%q out=%s", gotAction, gotKey, out.String())
	}
	cleared, err := ctxclient.LoadSessionBinding(wtA)
	if err != nil || cleared.AgentConversationID != "" || cleared.AgentConversationOwner != "" {
		t.Fatalf("expected release to clear local owner in .ctx/session.json, got err=%v sess=%+v", err, cleared)
	}

	// 4. ctx status (text & --json) выводит конфликты merge-tree, активные leases и ConflictSummary.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "status", "--dir", repo}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx status text: %v (stderr=%s)", err, errOut.String())
	}
	statusTxt := out.String()
	for _, want := range []string{"Активные агенты (1):", "demo/feat/a", "КОНФЛИКТ: feat/b: shared.go", "shared.go"} {
		if !strings.Contains(statusTxt, want) {
			t.Fatalf("expected %q in ctx status output, got:\n%s", want, statusTxt)
		}
	}

	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "status", "--dir", repo, "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx status --json: %v", err)
	}
	var parsed ctxclient.BriefSummary
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("parse status json: %v", err)
	}
	if len(parsed.ActiveLeases) != 1 || parsed.ActiveLeases[0].WorktreeKey != "demo/feat/a" {
		t.Fatalf("expected active_leases in status json, got %+v", parsed.ActiveLeases)
	}
}

func TestAgentLeaseTakeoverNoSyntheticCLISession(t *testing.T) {
	repo := t.TempDir()
	runGitFixture(t, repo, "init", "-b", "main")
	runGitFixture(t, repo, "config", "user.name", "Test")
	runGitFixture(t, repo, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitFixture(t, repo, "add", "app.go")
	runGitFixture(t, repo, "commit", "-m", "init")

	wt := filepath.Join(repo, ".worktrees", "feat-takeover")
	runGitFixture(t, repo, "worktree", "add", "-b", "feat/takeover", wt, "main")

	writeSess := func(owner, convID string) {
		if err := ctxclient.SaveSessionBinding(wt, harness.SessionBinding{
			SessionID:              "sdd-takeover",
			ActorID:                "dev-1",
			RepoName:               "demo",
			WorktreeRoot:           wt,
			Phase:                  contracts.PhaseImplement,
			SpecSlug:               "takeover",
			AgentConversationID:    convID,
			AgentConversationOwner: owner,
		}); err != nil {
			t.Fatalf("SaveSessionBinding: %v", err)
		}
	}

	var lastPath string
	var lastSessionID string
	releaseStatus := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		lastPath = r.URL.Path
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		lastSessionID, _ = body["session_id"].(string)
		switch r.URL.Path {
		case "/api/v1/leases/release":
			w.WriteHeader(releaseStatus)
			if releaseStatus == http.StatusForbidden {
				_, _ = w.Write([]byte(`{"detail":"forbidden"}`))
				return
			}
			if releaseStatus == http.StatusNotFound {
				_, _ = w.Write([]byte(`{"detail":"not found"}`))
				return
			}
			_, _ = w.Write([]byte(`{"lease":{"worktree_key":"demo/feat/takeover","state":"released"}}`))
		case "/api/v1/leases/takeover":
			_, _ = w.Write([]byte(`{"lease":{"worktree_key":"demo/feat/takeover","actor_id":"dev-1","agent_kind":"agy","session_id":"` + lastSessionID + `","phase":"implement","state":"working"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Очищаем все переменные окружения агентских сессий.
	for _, env := range []string{"SDD_SESSION_ID", "AGY_CONVERSATION_ID", "CODEX_SESSION_ID", "PI_SESSION_ID"} {
		t.Setenv(env, "")
	}

	// 1. Без --session-id и без env: вызывает /api/v1/leases/release, очищает .ctx/session.json и НЕ пишет cli-*.
	writeSess("agy", "stale-sess-1")
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "lease", "takeover", "--dir", wt}, nil, &out, &errOut); err != nil {
		t.Fatalf("claim-ready takeover failed: %v (stderr=%s)", err, errOut.String())
	}
	if lastPath != "/api/v1/leases/release" {
		t.Fatalf("expected /api/v1/leases/release, got %q", lastPath)
	}
	reloaded, err := ctxclient.LoadSessionBinding(wt)
	if err != nil {
		t.Fatalf("LoadSessionBinding: %v", err)
	}
	if reloaded.AgentConversationID != "" || reloaded.AgentConversationOwner != "" {
		t.Fatalf("expected cleared local owner without cli-*, got %+v", reloaded)
	}

	// 2. 404 Not Found на release при изначально пустом владельце также допускается и выставляет LeaseReleasedAt.
	writeSess("", "")
	releaseStatus = http.StatusNotFound
	out.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "lease", "takeover", "--dir", wt}, nil, &out, &errOut); err != nil {
		t.Fatalf("claim-ready takeover on 404 failed: %v", err)
	}
	reloaded, _ = ctxclient.LoadSessionBinding(wt)
	if reloaded.AgentConversationID != "" || reloaded.AgentConversationOwner != "" || reloaded.LeaseReleasedAt == "" {
		t.Fatalf("expected cleared local owner with non-empty LeaseReleasedAt on 404, got %+v", reloaded)
	}

	// 3. 403 Forbidden на release завершается ошибкой fail-closed и НЕ очищает .ctx/session.json.
	writeSess("codex", "other-actor-sess")
	releaseStatus = http.StatusForbidden
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "lease", "takeover", "--dir", wt}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected fail-closed error on 403")
	}
	reloaded, _ = ctxclient.LoadSessionBinding(wt)
	if reloaded.AgentConversationID != "other-actor-sess" || reloaded.AgentConversationOwner != "codex" {
		t.Fatalf("expected .ctx/session.json preserved on 403, got %+v", reloaded)
	}

	// 4. При наличии AGY_CONVERSATION_ID передает lease на этот реальный session_id.
	releaseStatus = http.StatusOK
	t.Setenv("AGY_CONVERSATION_ID", "agy-real-conv-42")
	out.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "lease", "takeover", "--dir", wt}, nil, &out, &errOut); err != nil {
		t.Fatalf("takeover with AGY_CONVERSATION_ID failed: %v", err)
	}
	if lastPath != "/api/v1/leases/takeover" || lastSessionID != "agy-real-conv-42" {
		t.Fatalf("expected takeover with agy-real-conv-42, got path=%q session=%q", lastPath, lastSessionID)
	}
	reloaded, _ = ctxclient.LoadSessionBinding(wt)
	if reloaded.AgentConversationID != "agy-real-conv-42" {
		t.Fatalf("expected .ctx/session.json updated to agy-real-conv-42, got %+v", reloaded)
	}
}

func TestAgentLeaseRegisterAndRelease(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("SDD_SESSION_ID", "")
	t.Setenv("AGY_CONVERSATION_ID", "")
	t.Setenv("CODEX_SESSION_ID", "")
	t.Setenv("PI_SESSION_ID", "")

	var gotHeartbeat map[string]any
	var gotRelease map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/leases/heartbeat":
			if r.Method != http.MethodPost {
				t.Errorf("expected POST heartbeat, got %s", r.Method)
			}
			_ = json.NewDecoder(r.Body).Decode(&gotHeartbeat)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/v1/leases/release":
			if r.Method != http.MethodPost {
				t.Errorf("expected POST release, got %s", r.Method)
			}
			_ = json.NewDecoder(r.Body).Decode(&gotRelease)
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	workDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL,
		"--token", "test-token",
		"agent", "lease", "register",
		"--task", "SDD-28",
		"--role", "worker",
		"--dir", workDir,
		"--session-id", "subagent-test-1",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent lease register failed: %v (stderr=%s)", err, stderr.String())
	}
	if gotHeartbeat == nil {
		t.Fatalf("expected heartbeat request to be sent")
	}
	if gotHeartbeat["state"] != "working" {
		t.Fatalf("expected state=working, got %v", gotHeartbeat["state"])
	}
	if gotHeartbeat["task_id"] != "SDD-28" {
		t.Fatalf("expected task_id=SDD-28, got %v", gotHeartbeat["task_id"])
	}
	if gotHeartbeat["session_id"] != "subagent-test-1" {
		t.Fatalf("expected session_id=subagent-test-1, got %v", gotHeartbeat["session_id"])
	}
	if !strings.Contains(stdout.String(), "subagent-test-1") {
		t.Fatalf("expected output to contain session_id, got %q", stdout.String())
	}

	binding, err := ctxclient.LoadSessionBinding(workDir)
	if err != nil {
		t.Fatalf("LoadSessionBinding after register: %v", err)
	}
	if binding.AgentConversationID != "subagent-test-1" {
		t.Fatalf("expected saved session_id=subagent-test-1, got %q", binding.AgentConversationID)
	}
	if binding.TaskID != "SDD-28" {
		t.Fatalf("expected saved task_id=SDD-28, got %q", binding.TaskID)
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL,
		"--token", "test-token",
		"agent", "lease", "release",
		"--dir", workDir,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent lease release failed: %v (stderr=%s)", err, stderr.String())
	}
	if gotRelease == nil {
		t.Fatalf("expected release request to be sent")
	}
	if gotRelease["worktree_key"] != gotHeartbeat["worktree_key"] {
		t.Fatalf("expected release worktree_key=%v, got %v", gotHeartbeat["worktree_key"], gotRelease["worktree_key"])
	}
	bindingAfter, err := ctxclient.LoadSessionBinding(workDir)
	if err != nil {
		t.Fatalf("LoadSessionBinding after release: %v", err)
	}
	if bindingAfter.AgentConversationID != "" {
		t.Fatalf("expected AgentConversationID cleared after release, got %q", bindingAfter.AgentConversationID)
	}
}
