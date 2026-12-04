package ctxclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func initTestGitRepo(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.com")

	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "initial")
}

func TestNormalizeSlugCyrillicTransliteration(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Привязка к задаче", "privyazka-k-zadache"},
		{"Исправить TUI для RISKINT-168", "ispravit-tui-dlya-riskint-168"},
		{"Ёлка и щука (объект)", "yolka-i-shchuka-obekt"},
		{"  Auth_OAuth / Flow  ", "auth-oauth-flow"},
		{"!!!", ""},
	}
	for _, tc := range cases {
		if got := NormalizeSlug(tc.in); got != tc.want {
			t.Errorf("NormalizeSlug(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestManagedReposUserAndWorkspaceConfig(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "sdd-harness", "config.json")
	t.Setenv("SDD_CONFIG_PATH", cfgPath)

	codeDir := t.TempDir()
	analyticsDir := t.TempDir()
	archDir := t.TempDir()

	if err := SaveUserConfig(UserConfig{
		DefaultAgent: "codex",
		ManagedRepos: []ManagedRepo{
			{Name: "analytics", Path: analyticsDir, Role: RepoRoleAnalytics},
		},
	}); err != nil {
		t.Fatalf("SaveUserConfig: %v", err)
	}
	if err := SaveWorkspaceConfig(codeDir, WorkspaceConfig{
		ManagedRepos: []ManagedRepo{
			{Name: "rint-docs", Path: archDir, Role: RepoRoleArchitecture},
		},
	}); err != nil {
		t.Fatalf("SaveWorkspaceConfig: %v", err)
	}

	loaded, err := LoadUserConfig()
	if err != nil {
		t.Fatalf("LoadUserConfig: %v", err)
	}
	resolved := ResolveManagedRepos(codeDir, loaded)
	if len(resolved) != 3 {
		t.Fatalf("expected 3 resolved managed repos (code + analytics + architecture), got %d: %+v", len(resolved), resolved)
	}
	roles := map[string]string{}
	for _, r := range resolved {
		roles[r.Role] = r.Name
	}
	if roles[RepoRoleAnalytics] != "analytics" || roles[RepoRoleArchitecture] != "rint-docs" || roles[RepoRoleCode] == "" {
		t.Fatalf("unexpected resolved roles: %+v", roles)
	}
}

func TestAddTaskItemAndToggle(t *testing.T) {
	tasksPath := filepath.Join(t.TempDir(), "openspec", "changes", "demo", "tasks.md")
	items, err := AddTaskItem(tasksPath, "Implement Cyrillic slugging")
	if err != nil {
		t.Fatalf("AddTaskItem 1: %v", err)
	}
	if len(items) != 1 || items[0].Checked || items[0].Text != "Implement Cyrillic slugging" {
		t.Fatalf("unexpected items after first add: %+v", items)
	}
	items, err = AddTaskItem(tasksPath, "- [ ] Add unit tests")
	if err != nil {
		t.Fatalf("AddTaskItem 2: %v", err)
	}
	if len(items) != 2 || items[1].Text != "Add unit tests" {
		t.Fatalf("unexpected items after second add: %+v", items)
	}
	toggled, err := ToggleTaskFile(tasksPath, 1)
	if err != nil {
		t.Fatalf("ToggleTaskFile: %v", err)
	}
	if !toggled[1].Checked || toggled[0].Checked {
		t.Fatalf("unexpected toggle state: %+v", toggled)
	}
}

func TestCreateRepoTaskDiscoverAndTransitionAnalyticsToCode(t *testing.T) {
	ctx := context.Background()
	analyticsDir := t.TempDir()
	archDir := t.TempDir()
	codeDir := t.TempDir()
	initTestGitRepo(t, analyticsDir)
	initTestGitRepo(t, archDir)
	initTestGitRepo(t, codeDir)

	analyticsRepo := ManagedRepo{Name: "analytics", Path: analyticsDir, Role: RepoRoleAnalytics}
	archRepo := ManagedRepo{Name: "rint-docs", Path: archDir, Role: RepoRoleArchitecture}
	codeRepo := ManagedRepo{Name: "service-api", Path: codeDir, Role: RepoRoleCode, DefaultBaseRef: "main"}

	// Создаем задачу в репозитории аналитики с кириллическим названием и внешним ключом тикета.
	created, err := CreateRepoTask(ctx, nil, CreateRepoTaskOptions{
		Repo:           analyticsRepo,
		Title:          "Привязка к задаче",
		TaskKey:        "RISKINT-168",
		Why:            "Описать требования для связки задач между репозиториями.",
		TaskURI:        "viking://resources/analytics/RISKINT-168.md",
		TargetRepoPath: codeDir,
		Actor:          "analyst-1",
	})
	if err != nil {
		t.Fatalf("CreateRepoTask analytics: %v", err)
	}
	if created.Slug != "privyazka-k-zadache" {
		t.Fatalf("expected transliterated slug privyazka-k-zadache, got %q", created.Slug)
	}
	if issues := openspec.ValidateChange(analyticsDir, created.Slug); len(issues) > 0 {
		t.Fatalf("expected valid analytics openspec change, got issues: %v", issues)
	}

	// Проверяем поля привязки в session.json репозитория аналитики.
	aSess, err := LoadSessionBinding(analyticsDir)
	if err != nil {
		t.Fatalf("LoadSessionBinding analytics: %v", err)
	}
	if aSess.TaskKey != "RISKINT-168" || aSess.TaskRepoRole != RepoRoleAnalytics || aSess.TaskRepoName != "analytics" || !strings.HasSuffix(aSess.TaskDocPath, "proposal.md") {
		t.Fatalf("unexpected analytics session linkage: %+v", aSess)
	}

	// Создаем задачу также в репозитории архитектуры.
	if _, err := CreateRepoTask(ctx, nil, CreateRepoTaskOptions{
		Repo:    archRepo,
		Title:   "Схема взаимодействия",
		TaskKey: "ARCH-42",
	}); err != nil {
		t.Fatalf("CreateRepoTask architecture: %v", err)
	}

	// DiscoverManagedTasks перечисляет все репозитории и их описывающие задачи.
	discovered := DiscoverManagedTasks(ctx, []ManagedRepo{analyticsRepo, archRepo, codeRepo}, "")
	foundAnalytics, foundArch, foundCode := false, false, false
	for _, it := range discovered {
		if it.RepoRole == RepoRoleAnalytics && it.TaskKey == "RISKINT-168" && it.Slug == "privyazka-k-zadache" {
			foundAnalytics = true
		}
		if it.RepoRole == RepoRoleArchitecture && it.TaskKey == "ARCH-42" {
			foundArch = true
		}
		if it.RepoRole == RepoRoleCode && it.RepoName == "service-api" {
			foundCode = true
		}
	}
	if !foundAnalytics || !foundArch || !foundCode {
		t.Fatalf("expected analytics, architecture, and code tasks discovered, got: %+v", discovered)
	}

	// Переводим задачу аналитики в реализацию кода.
	wtParent := filepath.Join(t.TempDir(), "wts")
	trans, err := TransitionTaskToImplement(ctx, nil, TransitionTaskOptions{
		SourceDir:     analyticsDir,
		ChangeName:    created.Slug,
		TargetRepo:    codeRepo,
		TargetPhase:   contracts.PhaseImplement,
		ParentDir:     wtParent,
		ValidateFirst: true,
	})
	if err != nil {
		t.Fatalf("TransitionTaskToImplement analytics->code: %v", err)
	}
	if trans.Phase != contracts.PhaseImplement || trans.Branch != "feat/privyazka-k-zadache" {
		t.Fatalf("unexpected transition result: %+v", trans)
	}
	origin, e := SharedTaskID(filepath.Join(analyticsDir, "openspec", "changes", created.Slug), false)
	if e != nil {
		t.Fatal(e)
	}
	copied, e := SharedTaskID(filepath.Join(trans.WorktreeDir, "openspec", "changes", created.Slug), false)
	if e != nil || origin != copied {
		t.Fatalf("shared task identity: %v %v", copied, e)
	}
	if trans.MaterializedDocs == 0 {
		t.Fatalf("expected linked task docs materialized into .context/materials/, got 0")
	}

	// Проверяем, что сессия worktree кода сохраняет метаданные привязки и .context/materials/ содержит связанный документ.
	cSess, err := LoadSessionBinding(trans.WorktreeDir)
	if err != nil {
		t.Fatalf("LoadSessionBinding code worktree: %v", err)
	}
	if cSess.Phase != contracts.PhaseImplement || cSess.TaskKey != "RISKINT-168" || cSess.TaskRepoRole != RepoRoleAnalytics || cSess.TaskURI != "viking://resources/analytics/RISKINT-168.md" {
		t.Fatalf("code worktree session did not preserve task linkage: %+v", cSess)
	}
	matEntries, err := os.ReadDir(filepath.Join(trans.WorktreeDir, ".context", "materials"))
	if err != nil || len(matEntries) == 0 {
		t.Fatalf("expected materialized files in .context/materials/, got entries=%v err=%v", matEntries, err)
	}
	briefRaw, err := os.ReadFile(filepath.Join(trans.WorktreeDir, ".context", "brief.md"))
	if err != nil || !strings.Contains(string(briefRaw), "RISKINT-168") {
		t.Fatalf("expected RISKINT-168 in code worktree brief.md, got: %s", string(briefRaw))
	}
}

func TestTransitionCodeSpecToImplementValidatesOpenSpec(t *testing.T) {
	ctx := context.Background()
	codeDir := t.TempDir()
	initTestGitRepo(t, codeDir)

	codeRepo := ManagedRepo{Name: "my-service", Path: codeDir, Role: RepoRoleCode}
	wtParent := filepath.Join(t.TempDir(), "wts")
	created, err := CreateRepoTask(ctx, nil, CreateRepoTaskOptions{
		Repo:      codeRepo,
		Title:     "Validate Gate",
		TaskKey:   "RISKINT-200",
		ParentDir: wtParent,
	})
	if err != nil {
		t.Fatalf("CreateRepoTask code: %v", err)
	}

	// Повреждаем spec.md, чтобы убедиться, что валидация блокирует переход с понятными замечаниями.
	specFile := filepath.Join(created.ChangeDir, "specs", created.Slug, "spec.md")
	validSpec, err := os.ReadFile(specFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specFile, []byte("# Broken spec without requirements\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	blocked, err := TransitionTaskToImplement(ctx, nil, TransitionTaskOptions{
		SourceDir:     created.WorkDir,
		ChangeName:    created.Slug,
		TargetPhase:   contracts.PhaseImplement,
		ValidateFirst: true,
	})
	if err == nil || blocked == nil || len(blocked.ValidationIssues) == 0 {
		t.Fatalf("expected invalid OpenSpec to block transition with issues, got res=%+v err=%v", blocked, err)
	}
	sessAfterBlock, _ := LoadSessionBinding(created.WorkDir)
	if sessAfterBlock.Phase != contracts.PhaseSpec {
		t.Fatalf("expected phase to remain spec when blocked, got %s", sessAfterBlock.Phase)
	}

	// Восстанавливаем валидную спецификацию и проверяем успешный переход.
	if err := os.WriteFile(specFile, validSpec, 0o644); err != nil {
		t.Fatal(err)
	}
	okRes, err := TransitionTaskToImplement(ctx, nil, TransitionTaskOptions{
		SourceDir:     created.WorkDir,
		ChangeName:    created.Slug,
		TargetPhase:   contracts.PhaseImplement,
		ValidateFirst: true,
	})
	if err != nil || okRes.Phase != contracts.PhaseImplement {
		t.Fatalf("expected valid OpenSpec transition to succeed, got res=%+v err=%v", okRes, err)
	}
	sessAfterOK, _ := LoadSessionBinding(created.WorkDir)
	if sessAfterOK.Phase != contracts.PhaseImplement || sessAfterOK.TaskKey != "RISKINT-200" {
		t.Fatalf("expected phase=implement and preserved TaskKey, got %+v", sessAfterOK)
	}
}
