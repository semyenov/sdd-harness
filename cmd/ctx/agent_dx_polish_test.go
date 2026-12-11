package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAgentPageWaitCompactDefaultAndFullFlag(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, Scanner: scanner})
	srv := httptest.NewServer(router)
	defer srv.Close()

	largeBody := "# Full Spec\n\n" + strings.Repeat("Detailed OpenSpec paragraph.\n", 80)
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL,
		"--token", "dev-tok",
		"agent", "page", "create",
		"--title", "Большой чекпоинт",
		"--body", largeBody,
		"--mode", "confirm",
		"--option", "yes:Принять:primary",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("create page: %v (%s)", err, stderr.String())
	}
	var created struct {
		ID            string `json:"id"`
		ContentSHA256 string `json:"content_sha256"`
		PageURL       string `json:"page_url"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}

	// Отвечаем на страницу через браузерный endpoint.
	loginBody, _ := json.Marshal(map[string]string{"token": "admin-tok"})
	loginResp, err := http.Post(srv.URL+"/api/v1/auth/session", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	var loginOut struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(loginResp.Body).Decode(&loginOut)
	loginResp.Body.Close()
	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == api.SessionCookieName {
			sessCookie = c
		}
	}
	form := url.Values{
		"_csrf":       {loginOut.CSRFToken},
		"page_sha256": {created.ContentSHA256},
		"option_id":   {"yes"},
		"comment":     {"Ок, принято"},
	}
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest(http.MethodPost, created.PageURL+"/respond", strings.NewReader(form.Encode()))
	req.AddCookie(sessCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatalf("respond: %v", err)
	}
	resp.Body.Close()

	// 1. По умолчанию (без --full) body_markdown очищен, а response и page_url сохранены.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL,
		"--token", "dev-tok",
		"agent", "page", "wait",
		"--id", created.ID,
		"--timeout", "2s",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("page wait default: %v (%s)", err, stderr.String())
	}
	var compact struct {
		Page    store.ActionPage `json:"page"`
		PageURL string           `json:"page_url"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &compact); err != nil {
		t.Fatalf("decode compact wait: %v", err)
	}
	if compact.Page.BodyMarkdown != "" {
		t.Fatalf("expected empty body_markdown by default, got %d bytes", len(compact.Page.BodyMarkdown))
	}
	if compact.Page.Status != store.ActionPageStatusAnswered || compact.Page.Response == nil ||
		compact.Page.Response.SelectedIDs[0] != "yes" || compact.Page.Response.Comment != "Ок, принято" ||
		compact.PageURL != created.PageURL {
		t.Fatalf("unexpected compact wait output: %+v", compact)
	}

	// 2. С --full возвращается полный body_markdown.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL,
		"--token", "dev-tok",
		"agent", "page", "wait",
		"--id", created.ID,
		"--timeout", "2s",
		"--full",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("page wait --full: %v (%s)", err, stderr.String())
	}
	var fullOut struct {
		Page store.ActionPage `json:"page"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &fullOut); err != nil {
		t.Fatalf("decode full wait: %v", err)
	}
	if fullOut.Page.BodyMarkdown != largeBody {
		t.Fatalf("expected full body_markdown preserved with --full, got len=%d want=%d", len(fullOut.Page.BodyMarkdown), len(largeBody))
	}
}

func TestAgentBriefHintsAndWorktreePriority(t *testing.T) {
	t.Parallel()

	if got := formatBriefCLICommand("ctx start <slug>", true); got != `ctx agent start <slug> --why "..."` {
		t.Fatalf("agent start hint = %q", got)
	}
	if got := formatBriefCLICommand("ctx start <slug>", false); got != "ctx start <slug>" {
		t.Fatalf("human start hint = %q", got)
	}
	if got := formatBriefCLICommand("ctx worktree sync", true); got != "ctx agent sync" {
		t.Fatalf("agent sync hint = %q", got)
	}
	if got := formatBriefCLICommand("ctx spec repin my-slug", true); got != "ctx agent spec repin my-slug" {
		t.Fatalf("agent spec repin hint = %q", got)
	}

	wts := []ctxclient.BriefWorktreeSummary{
		{Branch: "subagent-old-1", DirtyCount: 0},
		{Branch: "feat/active-task", ChangeName: "active-task", DirtyCount: 2},
		{Branch: "subagent-dirty", DirtyCount: 5},
	}
	ordered := prioritizeBriefWorktrees(wts)
	if ordered[0].Branch != "feat/active-task" || ordered[1].Branch != "subagent-dirty" {
		t.Fatalf("unexpected priority order: %+v", ordered)
	}
}

func TestAgentStartExplicitCapabilityFlag(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CTX_HOME", filepath.Join(tmp, "ctx-home"))
	t.Setenv("HOME", tmp)

	repoDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(filepath.Join(repoDir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "schema: spec-driven\ncanonical_capabilities:\n  - ctx-cli-and-home\n  - context-pack\n"
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	runGit("config", "commit.gpgsign", "false")
	runGit("add", "openspec/config.yaml")
	runGit("commit", "-m", "init")

	var stdout, stderr bytes.Buffer
	err := runCLI([]string{
		"agent", "start", "my-pack-fix",
		"--why", "Fix pack decision noise",
		"--capability", "context-pack",
		"--repo", repoDir,
		"--no-log",
	}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx agent start --capability failed: %v\nstderr=%s", err, stderr.String())
	}

	wtDir := filepath.Join(repoDir, ".worktrees", "feat-my-pack-fix")
	wantSpec := filepath.Join(wtDir, "openspec", "changes", "my-pack-fix", "specs", "context-pack", "spec.md")
	if _, err := os.Stat(wantSpec); err != nil {
		t.Fatalf("expected spec at %s: %v", wantSpec, err)
	}
	unwantedSpec := filepath.Join(wtDir, "openspec", "changes", "my-pack-fix", "specs", "ctx-cli-and-home", "spec.md")
	if _, err := os.Stat(unwantedSpec); !os.IsNotExist(err) {
		t.Fatalf("did not expect fallback placeholder spec at %s", unwantedSpec)
	}
}

func TestAgentMaintainersListTextAndCleanJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/maintainers":
			_, _ = w.Write([]byte(`{"$schema":"http://example/schema.json","maintainers":[{"capability":"action-pages","reviewer_actor_id":"alice","reviewer_name":"Alice","updated_at":"2026-12-11T10:00:00Z"}]}`))
		case "/api/v1/maintainers/resolve":
			_, _ = w.Write([]byte(`{"$schema":"http://example/schema.json","capability":"action-pages","reviewer_actor_id":"alice","source":"maintainer"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Default text output (no --json).
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "maintainers", "list"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("maintainers list text: %v (%s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "action-pages -> Alice (alice") || strings.Contains(stdout.String(), "$schema") {
		t.Fatalf("expected compact text without $schema, got: %s", stdout.String())
	}

	// 2. --json strips $schema.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "maintainers", "list", "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("maintainers list --json: %v (%s)", err, stderr.String())
	}
	if strings.Contains(stdout.String(), "$schema") || !strings.Contains(stdout.String(), `"action-pages"`) {
		t.Fatalf("expected clean JSON without $schema, got: %s", stdout.String())
	}

	// 3. resolve strips $schema while keeping JSON compatibility.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "maintainers", "resolve", "--capability", "action-pages"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("maintainers resolve: %v (%s)", err, stderr.String())
	}
	if strings.Contains(stdout.String(), "$schema") || !strings.Contains(stdout.String(), `"alice"`) {
		t.Fatalf("expected clean JSON resolve without $schema, got: %s", stdout.String())
	}
}

func TestAgentTaskFlagAliases(t *testing.T) {
	t.Chdir(t.TempDir())
	taskID := uuid.NewString()
	var capturedTaskID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/pages" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			capturedTaskID, _ = body["task_id"].(string)
			id := uuid.NewString()
			_, _ = w.Write([]byte(`{"page":{"id":"` + id + `","status":"open","content_sha256":"abc"},"page_path":"/pages/` + id + `"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	err := runCLI([]string{
		"--url", srv.URL,
		"--token", "tok",
		"agent", "page", "create",
		"--task", taskID,
		"--title", "Alias test",
		"--body", "Body",
		"--option", "a:Option A",
	}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("page create with --task alias failed: %v (%s)", err, stderr.String())
	}
	if capturedTaskID != taskID {
		t.Fatalf("expected task_id=%s, got %q", taskID, capturedTaskID)
	}
}
