package ctxclient_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func TestResolveActiveChangePriority(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dirA := filepath.Join(root, "openspec", "changes", "add-bubbletea-tui")
	dirB := filepath.Join(root, "openspec", "changes", "next")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	newTime := time.Now().Add(-1 * time.Minute)
	if err := os.Chtimes(dirA, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dirB, newTime, newTime); err != nil {
		t.Fatal(err)
	}

	changes := []ctxclient.OpenSpecChangeInfo{
		{Name: "add-bubbletea-tui", Dir: dirA},
		{Name: "next", Dir: dirB},
	}

	// 1. SpecSlug имеет наивысший приоритет.
	got := ctxclient.ResolveActiveChange(
		"/repo/.worktrees/feat-next",
		"feat/next",
		&harness.SessionBinding{SpecSlug: "add-bubbletea-tui"},
		changes,
	)
	if got == nil || got.Name != "add-bubbletea-tui" {
		t.Fatalf("expected SpecSlug match add-bubbletea-tui, got %+v", got)
	}

	// 2. Имя ветки/worktree используется, если SpecSlug пуст (без алфавитного отката).
	got = ctxclient.ResolveActiveChange(
		"/repo/.worktrees/feat-next",
		"feat/next",
		&harness.SessionBinding{SpecSlug: ""},
		changes,
	)
	if got == nil || got.Name != "next" {
		t.Fatalf("expected branch/worktree match next, got %+v", got)
	}

	// 3. Базовое имя каталога worktree совпадает даже при detached HEAD.
	got = ctxclient.ResolveActiveChange(
		"/repo/.worktrees/feat-next",
		"HEAD",
		nil,
		changes,
	)
	if got == nil || got.Name != "next" {
		t.Fatalf("expected worktree dir match next, got %+v", got)
	}

	// 4. Запасной вариант выбирает последнее измененное изменение, если ни SpecSlug, ни ветка не совпали.
	got = ctxclient.ResolveActiveChange(
		"/repo",
		"main",
		nil,
		changes,
	)
	if got == nil || got.Name != "next" {
		t.Fatalf("expected mtime fallback next, got %+v", got)
	}
}

func TestComputeNextStepAllBranches(t *testing.T) {
	t.Parallel()
	// Подготавливаем изменение-шаблон и заполненное изменение.
	repo := t.TempDir()
	scaffoldDir, err := ctxclient.ScaffoldOpenSpecChange(repo, "alpha", "alpha", "Alpha Feature", "Test scaffold")
	if err != nil {
		t.Fatal(err)
	}
	authoredDir, err := ctxclient.ScaffoldOpenSpecChange(repo, "beta", "beta", "Beta Feature", "Real change")
	if err != nil {
		t.Fatal(err)
	}
	// Заменяем заготовку в beta/design.md, чтобы изменение считалось заполненным.
	if err := os.WriteFile(filepath.Join(authoredDir, "design.md"), []byte("# Design: Beta\n\nCustom architecture.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	scaffoldChange := ctxclient.OpenSpecChangeInfo{Name: "alpha", Dir: scaffoldDir, TotalTasks: 2, DoneTasks: 0}
	authoredChange := ctxclient.OpenSpecChangeInfo{Name: "beta", Dir: authoredDir, TotalTasks: 2, DoneTasks: 0}
	invalidChange := ctxclient.OpenSpecChangeInfo{
		Name:   "broken",
		Dir:    authoredDir,
		Issues: []openspec.Issue{{Path: "proposal.md", Message: "missing ## Why"}},
	}

	assertLocalized := func(step ctxclient.NextStep, wantID ctxclient.NextStepID, wantCmd string, checkReasonCyrillic bool) {
		t.Helper()
		if step.ID != wantID {
			t.Fatalf("expected %s, got %+v", wantID, step)
		}
		if step.CLICommand != wantCmd {
			t.Fatalf("expected CLICommand %q for %s, got %q", wantCmd, wantID, step.CLICommand)
		}
		if !hasCyrillic(step.Title) {
			t.Fatalf("expected Russian Title for %s, got %q", wantID, step.Title)
		}
		if checkReasonCyrillic && !hasCyrillic(step.Reason) {
			t.Fatalf("expected Russian Reason for %s, got %q", wantID, step.Reason)
		}
	}

	// 1. Рассинхронизация спецификации всегда имеет высший приоритет.
	step := ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecDrifted: true},
		Changes: []ctxclient.OpenSpecChangeInfo{authoredChange},
	})
	assertLocalized(step, ctxclient.NextStepSyncDrift, "ctx next --run", true)

	// 2. Нет активного изменения -> start_feature.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseSpec},
	})
	assertLocalized(step, ctxclient.NextStepStartFeature, "ctx start <slug>", true)

	// 3. Невалидное изменение -> fix_spec.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseSpec},
		Changes: []ctxclient.OpenSpecChangeInfo{invalidChange},
	})
	assertLocalized(step, ctxclient.NextStepFixSpec, "ctx spec validate --change broken", false)

	// 4. Незаполненный шаблон в фазе spec -> write_spec.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseSpec, SpecSlug: "alpha"},
		Changes: []ctxclient.OpenSpecChangeInfo{scaffoldChange},
	})
	assertLocalized(step, ctxclient.NextStepWriteSpec, "ctx go", true)

	// 5. Заполненная валидная спецификация в фазе spec -> advance_implement.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseSpec, SpecSlug: "beta"},
		Changes: []ctxclient.OpenSpecChangeInfo{authoredChange},
	})
	assertLocalized(step, ctxclient.NextStepAdvanceImpl, "ctx worktree phase implement", true)

	// 6. Фаза implement с незавершенными задачами -> launch_agent.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecSlug: "beta"},
		Changes: []ctxclient.OpenSpecChangeInfo{authoredChange},
	})
	assertLocalized(step, ctxclient.NextStepLaunchAgent, "ctx go", true)

	// 7. Все задачи выполнены, проверки не пройдены -> run_checks.
	doneChange := authoredChange
	doneChange.DoneTasks = 2
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session:      &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecSlug: "beta"},
		Changes:      []ctxclient.OpenSpecChangeInfo{doneChange},
		GitFiles:     []ctxclient.GitFileStatus{{Code: " M", Path: "main.go"}},
		ChecksPassed: false,
	})
	assertLocalized(step, ctxclient.NextStepRunChecks, "ctx next --run", true)

	// 8. Проверки пройдены, в дереве git есть незакоммиченные правки -> commit_changes.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session:      &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecSlug: "beta"},
		Changes:      []ctxclient.OpenSpecChangeInfo{doneChange},
		GitFiles:     []ctxclient.GitFileStatus{{Code: " M", Path: "main.go"}},
		ChecksPassed: true,
	})
	assertLocalized(step, ctxclient.NextStepCommitChanges, "git status", true)

	// 9. Проверки пройдены и дерево git чистое -> archive_change.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session:      &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecSlug: "beta"},
		Changes:      []ctxclient.OpenSpecChangeInfo{doneChange},
		ChecksPassed: true,
	})
	assertLocalized(step, ctxclient.NextStepArchiveChange, "ctx spec archive beta", true)
}

func TestStartFeatureCreatesWorktreeAndValidOpenSpec(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repoDir := initTempGitRepo(t)
	if err := os.MkdirAll(filepath.Join(repoDir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Отклоняем path traversal и недопустимые имена.
	if _, err := ctxclient.StartFeature(ctx, nil, ctxclient.StartFeatureOptions{
		Repo: repoDir,
		Name: "../escape",
	}); err == nil {
		t.Fatalf("expected error for path-traversal feature name")
	}

	res, err := ctxclient.StartFeature(ctx, nil, ctxclient.StartFeatureOptions{
		Repo: repoDir,
		Name: "Simplify UX",
		Why:  "Reduce workflow friction",
	})
	if err != nil {
		t.Fatalf("StartFeature failed: %v", err)
	}

	if res.Slug != "simplify-ux" || res.Branch != "feat/simplify-ux" {
		t.Fatalf("unexpected slug/branch: %+v", res)
	}
	expectedSuffix := filepath.Join(".worktrees", "feat-simplify-ux")
	if filepath.Base(filepath.Dir(res.WorktreeDir)) != ".worktrees" || filepath.Base(res.WorktreeDir) != "feat-simplify-ux" {
		t.Fatalf("expected worktree ending in %s, got %s", expectedSuffix, res.WorktreeDir)
	}

	sess, err := ctxclient.LoadSessionBinding(res.WorktreeDir)
	if err != nil {
		t.Fatalf("LoadSessionBinding: %v", err)
	}
	if sess.Phase != contracts.PhaseSpec || sess.SpecSlug != "simplify-ux" {
		t.Fatalf("expected phase=spec and spec_slug=simplify-ux, got %+v", sess)
	}

	for _, rel := range []string{
		"openspec/changes/simplify-ux/proposal.md",
		"openspec/changes/simplify-ux/design.md",
		"openspec/changes/simplify-ux/tasks.md",
		"openspec/changes/simplify-ux/specs/simplify-ux/spec.md",
	} {
		if _, err := os.Stat(filepath.Join(res.WorktreeDir, rel)); err != nil {
			t.Fatalf("expected scaffolded file %s: %v", rel, err)
		}
	}

	if issues := openspec.ValidateChange(res.WorktreeDir, "simplify-ux"); len(issues) > 0 {
		t.Fatalf("scaffolded change failed validation: %v", issues)
	}

	// InspectNextStep внутри нового worktree рекомендует write_spec сразу после старта.
	step, active, err := ctxclient.InspectNextStep(ctx, res.WorktreeDir, false)
	if err != nil {
		t.Fatalf("InspectNextStep: %v", err)
	}
	if active == nil || active.Name != "simplify-ux" {
		t.Fatalf("expected active change simplify-ux, got %+v", active)
	}
	if step.ID != ctxclient.NextStepWriteSpec {
		t.Fatalf("expected write_spec right after StartFeature, got %+v", step)
	}
}

func TestScaffoldIncludesBoundariesAndAmendmentLogs(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	changeDir, err := ctxclient.ScaffoldOpenSpecChange(repo, "amend-demo", "amend-demo", "Amend Demo", "Test boundaries and logs")
	if err != nil {
		t.Fatalf("ScaffoldOpenSpecChange: %v", err)
	}
	proposalRaw, err := os.ReadFile(filepath.Join(changeDir, "proposal.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Boundaries & Constraints", "**Always:**", "**Ask First:**", "**Never:**"} {
		if !strings.Contains(string(proposalRaw), want) {
			t.Fatalf("expected %q in proposal.md, got:\n%s", want, string(proposalRaw))
		}
	}
	designRaw, err := os.ReadFile(filepath.Join(changeDir, "design.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Code Map", "## Spec Change Log", "## Review Triage Log"} {
		if !strings.Contains(string(designRaw), want) {
			t.Fatalf("expected %q in design.md, got:\n%s", want, string(designRaw))
		}
	}
	if issues := openspec.ValidateChange(repo, "amend-demo"); len(issues) > 0 {
		t.Fatalf("expected valid OpenSpec scaffold, got %+v", issues)
	}
	if !ctxclient.IsScaffoldPlaceholder(&ctxclient.OpenSpecChangeInfo{Name: "amend-demo", Dir: changeDir}) {
		t.Fatal("expected IsScaffoldPlaceholder=true for untouched scaffold")
	}
}

func TestStartFeatureCanonicalCapabilitiesAndBranchRollback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repoDir := initTempGitRepo(t)

	if err := os.MkdirAll(filepath.Join(repoDir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgYAML := "schema: spec-driven\ncanonical_capabilities:\n  - ctx-cli-and-home\n  - openspec-governance\n"
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "config.yaml"), []byte(cfgYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	// Commit openspec/config.yaml so new worktree sees canonical_capabilities.
	for _, args := range [][]string{
		{"add", "openspec/config.yaml"},
		{"commit", "-m", "add canonical capabilities config"},
	} {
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

	// 1. StartFeature with canonical_capabilities falls back to a canonical capability and passes validation.
	res, err := ctxclient.StartFeature(ctx, nil, ctxclient.StartFeatureOptions{
		Repo: repoDir,
		Name: "my-new-feature",
		Why:  "Verify canonical capability fallback",
	})
	if err != nil {
		t.Fatalf("StartFeature with canonical_capabilities failed: %v", err)
	}
	wantSpec := filepath.Join(res.WorktreeDir, "openspec", "changes", "my-new-feature", "specs", "ctx-cli-and-home", "spec.md")
	if _, err := os.Stat(wantSpec); err != nil {
		t.Fatalf("expected canonical capability delta at %s: %v", wantSpec, err)
	}
	if issues := openspec.ValidateChange(res.WorktreeDir, "my-new-feature"); len(issues) > 0 {
		t.Fatalf("expected valid change, got issues: %+v", issues)
	}

	// 2. Rollback removes both the worktree directory and the newly created feat/<slug> branch.
	dupDir := filepath.Join(repoDir, "openspec", "changes", "dup-slug")
	if err := os.MkdirAll(dupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dupDir, "proposal.md"), []byte("# Existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "openspec/changes/dup-slug/proposal.md"},
		{"commit", "-m", "pre-create dup-slug change"},
	} {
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

	if _, err := ctxclient.StartFeature(ctx, nil, ctxclient.StartFeatureOptions{
		Repo: repoDir,
		Name: "dup-slug",
	}); err == nil {
		t.Fatalf("expected StartFeature to fail when openspec/changes/dup-slug already exists")
	}
	wtDir := filepath.Join(repoDir, ".worktrees", "feat-dup-slug")
	if _, err := os.Stat(wtDir); !os.IsNotExist(err) {
		t.Fatalf("expected rolled-back worktree %s to be removed, stat err=%v", wtDir, err)
	}
	branchOut, err := exec.Command("git", "-C", repoDir, "branch", "--list", "feat/dup-slug").CombinedOutput()
	if err != nil {
		t.Fatalf("git branch --list: %v\n%s", err, string(branchOut))
	}
	if strings.TrimSpace(string(branchOut)) != "" {
		t.Fatalf("expected rolled-back branch feat/dup-slug to be deleted, still present: %q", string(branchOut))
	}
}

func assertStartRolledBack(t *testing.T, repoDir, slug string) {
	t.Helper()
	wtDir := filepath.Join(repoDir, ".worktrees", "feat-"+slug)
	if _, err := os.Stat(wtDir); !os.IsNotExist(err) {
		t.Fatalf("expected rolled-back worktree %s to be removed, stat err=%v", wtDir, err)
	}
	branchOut, err := exec.Command("git", "-C", repoDir, "branch", "--list", "feat/"+slug).CombinedOutput()
	if err != nil {
		t.Fatalf("git branch --list: %v\n%s", err, string(branchOut))
	}
	if strings.TrimSpace(string(branchOut)) != "" {
		t.Fatalf("expected rolled-back branch feat/%s to be deleted, still present: %q", slug, string(branchOut))
	}
}

func TestStartFeatureRollsBackOnCreateTaskError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repoDir := initTempGitRepo(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			_, _ = w.Write([]byte(`{"id":"dev-1","name":"Dev 1","role":"member"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks":
			_, _ = w.Write([]byte(`{"tasks":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"detail":"database write failed"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := ctxclient.New(srv.URL, "tok-test")
	_, err := ctxclient.StartFeature(ctx, cl, ctxclient.StartFeatureOptions{
		Repo: repoDir,
		Name: "fail-create",
		Why:  "Verify CreateTask fail-fast rollback",
	})
	if err == nil {
		t.Fatalf("expected StartFeature to fail when CreateTask returns 500")
	}
	if !strings.Contains(err.Error(), "CreateTask") {
		t.Fatalf("expected error to mention CreateTask, got: %v", err)
	}
	assertStartRolledBack(t, repoDir, "fail-create")
}

func TestStartFeatureRollsBackOnPatchTaskError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repoDir := initTempGitRepo(t)

	const taskID = "task-patch-fail-1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			_, _ = w.Write([]byte(`{"id":"dev-1","name":"Dev 1","role":"member"}`))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/projects/"):
			_, _ = w.Write([]byte(`{"id":"` + taskID + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/"+taskID:
			_, _ = w.Write([]byte(`{"task":{"id":"` + taskID + `","revision":3,"status":"todo","phase":"spec"}}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/tasks/"+taskID:
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"detail":"revision conflict"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := ctxclient.New(srv.URL, "tok-test")
	_, err := ctxclient.StartFeature(ctx, cl, ctxclient.StartFeatureOptions{
		Repo:    repoDir,
		Name:    "fail-patch",
		Why:     "Verify PatchTask fail-fast rollback",
		Ticket:  "SDD-77",
		Project: "demo",
	})
	if err == nil {
		t.Fatalf("expected StartFeature to fail when PatchTask returns 409")
	}
	if !strings.Contains(err.Error(), "PatchTask") || !strings.Contains(err.Error(), taskID) {
		t.Fatalf("expected error to mention PatchTask and taskID %s, got: %v", taskID, err)
	}
	assertStartRolledBack(t, repoDir, "fail-patch")
}

func TestStartFeatureRollsBackOnTicketResolveAndGetErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repoDir := initTempGitRepo(t)

	// 1. ResolveProjectTask fails -> fail-fast + rollback.
	srvResolve := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/projects/") {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"detail":"resolve failed"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"dev-1","name":"Dev 1","role":"member"}`))
	}))
	defer srvResolve.Close()

	_, err := ctxclient.StartFeature(ctx, ctxclient.New(srvResolve.URL, "tok-test"), ctxclient.StartFeatureOptions{
		Repo:    repoDir,
		Name:    "fail-resolve",
		Why:     "Verify ResolveProjectTask rollback",
		Ticket:  "SDD-88",
		Project: "demo",
	})
	if err == nil || !strings.Contains(err.Error(), "ResolveProjectTask") {
		t.Fatalf("expected ResolveProjectTask error, got: %v", err)
	}
	assertStartRolledBack(t, repoDir, "fail-resolve")

	// 2. GetTask fails -> fail-fast + rollback.
	const taskID = "task-get-fail-1"
	srvGet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/projects/"):
			_, _ = w.Write([]byte(`{"id":"` + taskID + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/"+taskID:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"detail":"get task failed"}`))
		default:
			_, _ = w.Write([]byte(`{"id":"dev-1","name":"Dev 1","role":"member"}`))
		}
	}))
	defer srvGet.Close()

	_, err = ctxclient.StartFeature(ctx, ctxclient.New(srvGet.URL, "tok-test"), ctxclient.StartFeatureOptions{
		Repo:    repoDir,
		Name:    "fail-get",
		Why:     "Verify GetTask rollback",
		Ticket:  "SDD-88",
		Project: "demo",
	})
	if err == nil || !strings.Contains(err.Error(), "GetTask") {
		t.Fatalf("expected GetTask error, got: %v", err)
	}
	assertStartRolledBack(t, repoDir, "fail-get")

	// 3. --ticket with nil client (no Hub URL) -> fail-fast + rollback.
	_, err = ctxclient.StartFeature(ctx, nil, ctxclient.StartFeatureOptions{
		Repo:    repoDir,
		Name:    "fail-no-hub",
		Why:     "Verify --ticket without Hub URL fails",
		Ticket:  "SDD-88",
		Project: "demo",
	})
	if err == nil || !strings.Contains(err.Error(), "SDD-88") {
		t.Fatalf("expected error mentioning ticket SDD-88 when Hub is unconfigured, got: %v", err)
	}
	assertStartRolledBack(t, repoDir, "fail-no-hub")
}
