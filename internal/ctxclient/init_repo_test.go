package ctxclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initOneCmdTestRepo(t *testing.T, branch string, withCommit bool) string {
	t.Helper()
	dir := t.TempDir()
	runGitTest(t, dir, "init", "-b", branch)
	runGitTest(t, dir, "config", "user.email", "test@example.com")
	runGitTest(t, dir, "config", "user.name", "Test User")
	if withCommit {
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Demo Repo\n\nHello world.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, dir, "add", "README.md")
		runGitTest(t, dir, "commit", "-m", "initial commit")
	}
	return dir
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func stepStatus(t *testing.T, res *InitRepoResult, name string) InitStepStatus {
	t.Helper()
	for _, st := range res.Steps {
		if st.Name == name {
			return st.Status
		}
	}
	t.Fatalf("step %q not found in %+v", name, res.Steps)
	return ""
}

func TestInitRepoOneCommandBootstrapAndIdempotency(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)

	// 1. Первичная инициализация обычного Git-репозитория одной командой.
	res1, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo})
	if err != nil {
		t.Fatalf("first InitRepoHooks: %v", err)
	}
	if res1.BaseBranch != "main" {
		t.Fatalf("expected base_branch=main, got %q", res1.BaseBranch)
	}
	if stepStatus(t, res1, "openspec_config") != InitStepCreated {
		t.Fatalf("expected openspec_config created, got %s", stepStatus(t, res1, "openspec_config"))
	}
	if stepStatus(t, res1, "architecture_c4") != InitStepCreated {
		t.Fatalf("expected architecture_c4 created, got %s", stepStatus(t, res1, "architecture_c4"))
	}
	if stepStatus(t, res1, "agent_hooks") != InitStepCreated {
		t.Fatalf("expected agent_hooks created, got %s", stepStatus(t, res1, "agent_hooks"))
	}
	if stepStatus(t, res1, "gitignore_hygiene") != InitStepCreated {
		t.Fatalf("expected gitignore_hygiene created, got %s", stepStatus(t, res1, "gitignore_hygiene"))
	}
	if stepStatus(t, res1, "agents_md_bootstrap") != InitStepCreated {
		t.Fatalf("expected agents_md_bootstrap created, got %s", stepStatus(t, res1, "agents_md_bootstrap"))
	}
	if res1.Brownfield == nil {
		t.Fatalf("expected BrownfieldReport in result")
	}
	if res1.IndexPreview == nil || res1.IndexPreview.Summary.IncludedCount < 1 {
		t.Fatalf("expected IndexPreview with README.md, got %+v", res1.IndexPreview)
	}

	cfgRaw, err := os.ReadFile(filepath.Join(repo, "openspec", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfgRaw), "schema: spec-driven") || !strings.Contains(string(cfgRaw), "base_branch: main") {
		t.Fatalf("unexpected openspec/config.yaml:\n%s", string(cfgRaw))
	}
	for _, dir := range []string{"openspec/specs", "openspec/changes"} {
		info, err := os.Stat(filepath.Join(repo, dir))
		if err != nil || !info.IsDir() {
			t.Fatalf("expected directory %s to exist", dir)
		}
	}
	giRaw, err := os.ReadFile(filepath.Join(repo, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(giRaw), ".env") || !strings.Contains(string(giRaw), ".worktrees/") {
		t.Fatalf("unexpected .gitignore:\n%s", string(giRaw))
	}

	// 2. Повторный запуск должен быть строго идемпотентным.
	res2, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo})
	if err != nil {
		t.Fatalf("second InitRepoHooks: %v", err)
	}
	for _, name := range []string{"openspec_config", "architecture_c4", "agent_hooks", "gitignore_hygiene", "agents_md_bootstrap"} {
		if got := stepStatus(t, res2, name); got != InitStepUnchanged {
			t.Fatalf("second run step %s expected unchanged, got %s", name, got)
		}
	}
}

func TestInitRepoFailsOutsideGitRepo(t *testing.T) {
	nonGit := t.TempDir()
	_, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: nonGit})
	if err == nil {
		t.Fatalf("expected error for non-git directory")
	}
	entries, _ := os.ReadDir(nonGit)
	if len(entries) != 0 {
		t.Fatalf("expected no files created in non-git dir, got %d", len(entries))
	}
}

func TestInitRepoExplicitBaseAndForce(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)
	runGitTest(t, repo, "checkout", "-b", "develop")
	runGitTest(t, repo, "checkout", "main")

	res, err := InitRepoHooks(context.Background(), InitRepoOptions{
		RepoDir:    repo,
		BaseBranch: "develop",
	})
	if err != nil {
		t.Fatalf("InitRepoHooks(--base develop): %v", err)
	}
	if res.BaseBranch != "develop" {
		t.Fatalf("expected base_branch=develop, got %q", res.BaseBranch)
	}

	// Без --force существующий config.yaml не перезаписывается.
	if err := os.WriteFile(filepath.Join(repo, "openspec", "config.yaml"), []byte("schema: spec-driven\nbase_branch: develop\n# custom\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resNoForce, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo, BaseBranch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if stepStatus(t, resNoForce, "openspec_config") != InitStepUnchanged {
		t.Fatalf("expected unchanged without --force")
	}

	// С --force config.yaml и architecture.yaml обновляются.
	resForce, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo, BaseBranch: "main", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if stepStatus(t, resForce, "openspec_config") != InitStepUpdated {
		t.Fatalf("expected updated with --force, got %s", stepStatus(t, resForce, "openspec_config"))
	}
	if stepStatus(t, resForce, "architecture_c4") != InitStepUpdated {
		t.Fatalf("expected architecture_c4 updated with --force, got %s", stepStatus(t, resForce, "architecture_c4"))
	}
}

func TestInitRepoEmptyUnbornHead(t *testing.T) {
	repo := initOneCmdTestRepo(t, "trunk", false)
	res, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo})
	if err != nil {
		t.Fatalf("InitRepoHooks on empty repo: %v", err)
	}
	if res.BaseBranch != "trunk" {
		t.Fatalf("expected base_branch=trunk, got %q", res.BaseBranch)
	}
	if stepStatus(t, res, "index_preview") != InitStepSkipped {
		t.Fatalf("expected index_preview skipped on unborn HEAD, got %s", stepStatus(t, res, "index_preview"))
	}
}

func TestInitRepoLocalModePreservesGitignore(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)
	origGI := "dist/\n"
	giPath := filepath.Join(repo, ".gitignore")
	if err := os.WriteFile(giPath, []byte(origGI), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := InitRepoHooks(context.Background(), InitRepoOptions{
		RepoDir:   repo,
		LocalOnly: true,
	})
	if err != nil {
		t.Fatalf("InitRepoHooks(--local): %v", err)
	}
	afterGI, _ := os.ReadFile(giPath)
	if string(afterGI) != origGI {
		t.Fatalf(".gitignore must remain untouched in --local mode, got %q", string(afterGI))
	}
	exRaw, err := os.ReadFile(res.ExcludePath)
	if err != nil {
		t.Fatalf("read exclude file: %v", err)
	}
	exText := string(exRaw)
	for _, pat := range []string{".agents/hooks.json", ".codex/hooks.json", ".worktrees/"} {
		if !strings.Contains(exText, pat) {
			t.Fatalf("expected %q in .git/info/exclude:\n%s", pat, exText)
		}
	}
}

func TestInitRepoDryRunDoesNotWriteFiles(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)

	res, err := InitRepoHooks(context.Background(), InitRepoOptions{
		RepoDir:  repo,
		DryRun:   true,
		Register: true,
	})
	if err != nil {
		t.Fatalf("InitRepoHooks(--dry-run): %v", err)
	}
	if !res.DryRun {
		t.Fatalf("expected DryRun=true")
	}
	for _, name := range []string{"openspec_config", "architecture_c4", "agent_hooks", "gitignore_hygiene", "agents_md_bootstrap", "hub_register"} {
		if got := stepStatus(t, res, name); got != InitStepPlanned {
			t.Fatalf("dry-run step %s expected planned, got %s", name, got)
		}
	}
	if res.IndexPreview == nil || res.Brownfield == nil {
		t.Fatalf("expected IndexPreview and Brownfield in dry-run")
	}
	for _, rel := range []string{"openspec/config.yaml", "openspec/architecture.yaml", ".agents/hooks.json", ".codex/hooks.json", ".gitignore", "AGENTS.md"} {
		if _, err := os.Stat(filepath.Join(repo, rel)); !os.IsNotExist(err) {
			t.Fatalf("dry-run must not create %s", rel)
		}
	}
}

func TestInitRepoRegisterAndFailClosedSecrets(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)

	var gotReq UpsertSourceRequest
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/sources" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"src-123","name":"demo-repo","kind":"git","enabled":true}`))
	}))
	defer ts.Close()

	client := New(ts.URL, "test-token")
	res, err := InitRepoHooks(context.Background(), InitRepoOptions{
		RepoDir:    repo,
		Register:   true,
		SourceName: "demo-repo",
		Client:     client,
	})
	if err != nil {
		t.Fatalf("InitRepoHooks(--register): %v", err)
	}
	if !res.SourceRegistered || res.SourceID != "src-123" || res.SourceName != "demo-repo" {
		t.Fatalf("unexpected register result: %+v", res)
	}
	if gotReq.Kind != "git" || gotReq.Name != "demo-repo" {
		t.Fatalf("unexpected UpsertSourceRequest: %+v", gotReq)
	}

	// Fail-closed при обнаружении секрета с --register --sync-now.
	secretValue := "ghp_1234567890abcdef1234567890abcdef1234"
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Secret\ntoken = "+secretValue+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, repo, "add", "README.md")
	runGitTest(t, repo, "commit", "-m", "add secret")

	called := false
	tsFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer tsFail.Close()

	_, err = InitRepoHooks(context.Background(), InitRepoOptions{
		RepoDir:  repo,
		Register: true,
		SyncNow:  true,
		Client:   New(tsFail.URL, "test-token"),
	})
	if err == nil {
		t.Fatalf("expected fail-closed error when secret detected with --sync-now")
	}
	if called {
		t.Fatalf("HTTP API must not be called when fail-closed secret check fails")
	}
	if !strings.Contains(err.Error(), "README.md") {
		t.Fatalf("error should mention blocked file path, got: %v", err)
	}
	if strings.Contains(err.Error(), secretValue) {
		t.Fatalf("error must NEVER leak raw secret value")
	}
}

func TestInitRepoAgentsMDBootstrap(t *testing.T) {
	// 1. Существующий AGENTS.md без упоминания скилла -> блок добавляется в начало.
	repo := initOneCmdTestRepo(t, "main", true)
	agentsPath := filepath.Join(repo, "AGENTS.md")
	orig := "# Правила проекта\n\nСобственные правила.\n"
	if err := os.WriteFile(agentsPath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	dryRes, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo, DryRun: true})
	if err != nil {
		t.Fatalf("dry-run InitRepoHooks: %v", err)
	}
	if got := stepStatus(t, dryRes, "agents_md_bootstrap"); got != InitStepPlanned {
		t.Fatalf("expected agents_md_bootstrap planned in dry-run, got %s", got)
	}
	afterDry, _ := os.ReadFile(agentsPath)
	if string(afterDry) != orig {
		t.Fatalf("dry-run must not modify AGENTS.md, got:\n%s", string(afterDry))
	}

	res1, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo})
	if err != nil {
		t.Fatalf("InitRepoHooks: %v", err)
	}
	if got := stepStatus(t, res1, "agents_md_bootstrap"); got != InitStepUpdated {
		t.Fatalf("expected agents_md_bootstrap updated, got %s", got)
	}
	updatedRaw, err := os.ReadFile(agentsPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := string(updatedRaw)
	if !strings.HasPrefix(updated, "## Старт интерактивной сессии\n\n") {
		t.Fatalf("expected bootstrap block at start of AGENTS.md, got:\n%s", updated)
	}
	if !strings.Contains(updated, orig) {
		t.Fatalf("expected original AGENTS.md content preserved, got:\n%s", updated)
	}

	// Повторный запуск -> unchanged, содержимое не дублируется.
	res2, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo})
	if err != nil {
		t.Fatalf("second InitRepoHooks: %v", err)
	}
	if got := stepStatus(t, res2, "agents_md_bootstrap"); got != InitStepUnchanged {
		t.Fatalf("expected agents_md_bootstrap unchanged on second run, got %s", got)
	}
	afterSecond, _ := os.ReadFile(agentsPath)
	if string(afterSecond) != updated {
		t.Fatalf("second run must not modify AGENTS.md")
	}

	// 2. Существующий AGENTS.md с упоминанием skills/ctx/SKILL.md -> unchanged.
	repoExisting := initOneCmdTestRepo(t, "main", true)
	existingPath := filepath.Join(repoExisting, "AGENTS.md")
	existingContent := "# Custom\n\nПрочитайте `.agents/skills/ctx/SKILL.md`.\n"
	if err := os.WriteFile(existingPath, []byte(existingContent), 0o644); err != nil {
		t.Fatal(err)
	}
	resExisting, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repoExisting})
	if err != nil {
		t.Fatalf("InitRepoHooks on repo with existing SKILL.md mention: %v", err)
	}
	if got := stepStatus(t, resExisting, "agents_md_bootstrap"); got != InitStepUnchanged {
		t.Fatalf("expected agents_md_bootstrap unchanged when skills/ctx/SKILL.md already mentioned, got %s", got)
	}
	afterExisting, _ := os.ReadFile(existingPath)
	if string(afterExisting) != existingContent {
		t.Fatalf("AGENTS.md with existing skills/ctx/SKILL.md mention must remain untouched")
	}
}

func validateAgyHookHandler(event string, idx int, raw any) error {
	h, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("%s[%d]: handler must be JSON object", event, idx)
	}
	if _, hasMatcher := h["matcher"]; hasMatcher {
		return fmt.Errorf("%s[%d]: flat handler must not have matcher wrapper", event, idx)
	}
	if _, hasHooks := h["hooks"]; hasHooks {
		return fmt.Errorf("%s[%d]: flat handler must not have hooks wrapper", event, idx)
	}
	if typ, _ := h["type"].(string); typ != "command" {
		return fmt.Errorf("%s[%d]: expected type=command, got %q", event, idx, typ)
	}
	if cmd, _ := h["command"].(string); strings.TrimSpace(cmd) == "" {
		return fmt.Errorf("%s[%d]: command must be non-empty", event, idx)
	}
	timeout, ok := h["timeout"].(float64)
	if !ok || timeout <= 0 {
		return fmt.Errorf("%s[%d]: timeout must be positive number, got %v", event, idx, h["timeout"])
	}
	return nil
}

// validateAgyHooksSchema проверяет соответствие .agents/hooks.json официальной
// спецификации Antigravity CLI (Grouped для PreToolUse/PostToolUse, Flat для
// SessionStart/PreInvocation/PostInvocation/Stop).
func validateAgyHooksSchema(raw []byte) error {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	hookCfg, ok := doc["sdd-harness"].(map[string]any)
	if !ok {
		return errors.New("missing top-level sdd-harness object")
	}
	enabled, ok := hookCfg["enabled"].(bool)
	if !ok || !enabled {
		return errors.New("sdd-harness.enabled must be true")
	}

	groupedEvents := []string{"PreToolUse", "PostToolUse"}
	for _, ev := range groupedEvents {
		entries, ok := hookCfg[ev].([]any)
		if !ok || len(entries) == 0 {
			return fmt.Errorf("%s: must be non-empty array", ev)
		}
		for i, entry := range entries {
			m, ok := entry.(map[string]any)
			if !ok {
				return fmt.Errorf("%s[%d]: grouped entry must be JSON object", ev, i)
			}
			matcher, _ := m["matcher"].(string)
			if strings.TrimSpace(matcher) == "" {
				return fmt.Errorf("%s[%d]: grouped entry must have non-empty matcher", ev, i)
			}
			hooks, ok := m["hooks"].([]any)
			if !ok || len(hooks) == 0 {
				return fmt.Errorf("%s[%d]: grouped entry must have non-empty hooks array", ev, i)
			}
			for j, h := range hooks {
				if err := validateAgyHookHandler(fmt.Sprintf("%s[%d].hooks", ev, i), j, h); err != nil {
					return err
				}
			}
		}
	}

	requiredFlatEvents := []string{"SessionStart", "PreInvocation", "Stop"}
	for _, ev := range requiredFlatEvents {
		entries, ok := hookCfg[ev].([]any)
		if !ok || len(entries) == 0 {
			return fmt.Errorf("%s: must be non-empty array", ev)
		}
		for i, entry := range entries {
			if err := validateAgyHookHandler(ev, i, entry); err != nil {
				return err
			}
		}
	}

	if postInv, present := hookCfg["PostInvocation"]; present {
		entries, ok := postInv.([]any)
		if !ok || len(entries) == 0 {
			return errors.New("PostInvocation: must be non-empty array when present")
		}
		for i, entry := range entries {
			if err := validateAgyHookHandler("PostInvocation", i, entry); err != nil {
				return err
			}
		}
	}

	return nil
}

func TestInitRepoAgyHooksSchema(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)

	if _, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo}); err != nil {
		t.Fatalf("InitRepoHooks: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(repo, ".agents", "hooks.json"))
	if err != nil {
		t.Fatalf("read .agents/hooks.json: %v", err)
	}
	if err := validateAgyHooksSchema(raw); err != nil {
		t.Fatalf("generated .agents/hooks.json failed Antigravity CLI schema check: %v\n%s", err, string(raw))
	}
}

func TestInitRepoMigratesLegacyAgyHooksSchema(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)
	agyPath := filepath.Join(repo, ".agents", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(agyPath), 0o755); err != nil {
		t.Fatal(err)
	}

	// Устаревший невалидный формат: SessionStart/PreInvocation/Stop обернуты в matcher/hooks.
	legacy := `{
  "sdd-harness": {
    "enabled": true,
    "SessionStart": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook --agent=agy --event=session_start", "timeout": 15}]}],
    "PreInvocation": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook --agent=agy --event=before_turn", "timeout": 15}]}],
    "PreToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook --agent=agy --event=pre_tool", "timeout": 15}]}],
    "PostToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook --agent=agy --event=post_tool", "timeout": 15}]}],
    "Stop": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook --agent=agy --event=stop", "timeout": 120}]}]
  }
}
`
	if err := os.WriteFile(agyPath, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	res1, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo})
	if err != nil {
		t.Fatalf("InitRepoHooks migration: %v", err)
	}
	if got := stepStatus(t, res1, "agent_hooks"); got != InitStepUpdated {
		t.Fatalf("expected agent_hooks updated on legacy schema migration, got %s", got)
	}
	raw, err := os.ReadFile(agyPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateAgyHooksSchema(raw); err != nil {
		t.Fatalf("migrated .agents/hooks.json invalid: %v\n%s", err, string(raw))
	}

	res2, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo})
	if err != nil {
		t.Fatalf("second InitRepoHooks: %v", err)
	}
	if got := stepStatus(t, res2, "agent_hooks"); got != InitStepUnchanged {
		t.Fatalf("expected agent_hooks unchanged after migration, got %s", got)
	}
}

func TestValidateAgyHooksSchemaRejectsInvalidFormats(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		wantErr string
	}{
		{
			name: "wrapped SessionStart rejected",
			payload: `{
  "sdd-harness": {
    "enabled": true,
    "SessionStart": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook", "timeout": 15}]}],
    "PreInvocation": [{"type": "command", "command": "ctx hook", "timeout": 15}],
    "PreToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook", "timeout": 15}]}],
    "PostToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook", "timeout": 15}]}],
    "Stop": [{"type": "command", "command": "ctx hook", "timeout": 120}]
  }
}`,
			wantErr: "SessionStart",
		},
		{
			name: "wrapped PostInvocation rejected",
			payload: `{
  "sdd-harness": {
    "enabled": true,
    "SessionStart": [{"type": "command", "command": "ctx hook", "timeout": 15}],
    "PreInvocation": [{"type": "command", "command": "ctx hook", "timeout": 15}],
    "PostInvocation": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook", "timeout": 15}]}],
    "PreToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook", "timeout": 15}]}],
    "PostToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook", "timeout": 15}]}],
    "Stop": [{"type": "command", "command": "ctx hook", "timeout": 120}]
  }
}`,
			wantErr: "PostInvocation",
		},
		{
			name: "flat PreToolUse rejected",
			payload: `{
  "sdd-harness": {
    "enabled": true,
    "SessionStart": [{"type": "command", "command": "ctx hook", "timeout": 15}],
    "PreInvocation": [{"type": "command", "command": "ctx hook", "timeout": 15}],
    "PreToolUse": [{"type": "command", "command": "ctx hook", "timeout": 15}],
    "PostToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": "ctx hook", "timeout": 15}]}],
    "Stop": [{"type": "command", "command": "ctx hook", "timeout": 120}]
  }
}`,
			wantErr: "PreToolUse",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAgyHooksSchema([]byte(tc.payload))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}
