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
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func initCLITestRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("SDD_DEFAULT_AGENT", "")
	t.Setenv("SDD_WORKTREE_PARENT_DIR", "")

	dir := t.TempDir()
	runGit := func(args ...string) {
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
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "initial")
	return dir
}

func TestCLINoArgsNonTTYPrintsConciseUsageAndUnifiedDefaultPort(t *testing.T) {
	_ = initCLITestRepo(t)

	// URL control-plane по умолчанию унифицирован на http://127.0.0.1:8799.
	var cli CLI
	if got := cli.effectiveURL(); got != "http://127.0.0.1:8799" {
		t.Fatalf("expected unified default URL http://127.0.0.1:8799, got %q", got)
	}

	// Вызов без аргументов в неинтерактивном режиме выводит краткую русскоязычную справку без зависания.
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer rPipe.Close()
	defer wPipe.Close()

	var stdout, stderr bytes.Buffer
	if err := runCLI(nil, rPipe, &stdout, &stderr); err != nil {
		t.Fatalf("runCLI(no args non-TTY) returned error: %v", err)
	}
	out := stdout.String()
	for _, want := range []string{
		"CLI разработчика CTX",
		"Быстрый старт:",
		"ctx go [agy|codex|pigo]",
		"ctx start <slug>",
		"ctx status",
		"ctx next",
		"ctx done",
		"ctx inbox",
		"ctx open",
		"ctx approve",
		"ctx apply [--dry-run]",
		"ctx sync",
		"ctx search",
		"ctx doctor",
		"ctx auth login|whoami|switch|logout",
		"ctx wave plan|status|up|merge",
		"ctx agent --help",
		"локальный .ctx/",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in non-TTY concise usage:\n%s", want, out)
		}
	}
	for _, forbidden := range []string{"ctx web", "ctx tui", ".context/", "ctx apply <page-id>"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("expected %q absent from concise usage:\n%s", forbidden, out)
		}
	}
}

func TestCLIHelpShowsRussianDescriptionsWithEnglishSubcommands(t *testing.T) {
	_ = initCLITestRepo(t)

	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"--help"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx --help returned error: %v", err)
	}
	out := stdout.String()
	for _, want := range []string{
		"CLI разработчика CTX",
		"Повседневные команды:",
		"Утверждение и поиск:",
		"Для ИИ-агентов:",
		"  go ",
		"  start ",
		"  status ",
		"  next ",
		"  done (finish)",
		"  approve ",
		"  reject ",
		"  sync ",
		"  search ",
		"  agent ",
		"Базовый URL CTX Hub",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in ctx --help output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\n  web ") {
		t.Fatalf("expected web command removed from ctx --help:\n%s", out)
	}
	// Служебные plumbing-команды и подкоманды agent скрыты из основного вывода ctx --help.
	for _, hidden := range []string{"\n  worktree ", "\n  pack ", "\n  audit ", "\n  agent brief"} {
		if strings.Contains(out, hidden) {
			t.Fatalf("expected %q to be hidden from ctx --help:\n%s", strings.TrimSpace(hidden), out)
		}
	}
}

func TestCLIStartNextJSONAndRunAdvance(t *testing.T) {
	repo := initCLITestRepo(t)

	// 1. ctx start simplify-ux --why "Reduce workflow friction"
	var stdout, stderr bytes.Buffer
	err := runCLI([]string{"start", "simplify-ux", "--why", "Reduce workflow friction", "--repo", repo}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx start failed: %v\nstderr=%s", err, stderr.String())
	}
	wtDir := filepath.Join(repo, ".worktrees", "feat-simplify-ux")
	if !strings.Contains(stdout.String(), "feat-simplify-ux") || !strings.Contains(stdout.String(), "openspec/changes/simplify-ux") || !strings.Contains(stdout.String(), "Далее:") {
		t.Fatalf("unexpected ctx start output:\n%s", stdout.String())
	}
	if issues := openspec.ValidateChange(wtDir, "simplify-ux"); len(issues) > 0 {
		t.Fatalf("ctx start produced invalid OpenSpec: %v", issues)
	}

	// 2a. ctx next без --json выводит русскоязычные метки и описания при неизменной CLI-команде.
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{"next", "--dir", wtDir}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx next failed: %v", err)
	}
	humanOut := stdout.String()
	for _, want := range []string{
		"Фаза:",
		"Изменение: simplify-ux",
		"Следующий: Открыть агента для написания спецификации (write_spec)",
		"Причина:",
		"Команда:   ctx go",
	} {
		if !strings.Contains(humanOut, want) {
			t.Fatalf("expected %q in human-readable ctx next output:\n%s", want, humanOut)
		}
	}

	// 2b. ctx next --json выводит валидный JSON NextStep с прежней схемой полей и стабильным id.
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{"next", "--dir", wtDir, "--json"}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx next --json failed: %v", err)
	}
	var rawMap map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rawMap); err != nil {
		t.Fatalf("invalid raw JSON from ctx next --json: %v\nraw=%s", err, stdout.String())
	}
	for _, key := range []string{"id", "title", "reason", "phase", "change_name", "cli_command"} {
		if _, ok := rawMap[key]; !ok {
			t.Fatalf("expected JSON key %q in ctx next --json output: %v", key, rawMap)
		}
	}
	var step ctxclient.NextStep
	if err := json.Unmarshal(stdout.Bytes(), &step); err != nil {
		t.Fatalf("invalid JSON from ctx next --json: %v\nraw=%s", err, stdout.String())
	}
	if step.ID != ctxclient.NextStepWriteSpec || step.ChangeName != "simplify-ux" || step.Phase != "spec" || step.CLICommand != "ctx go" {
		t.Fatalf("unexpected NextStep JSON: %+v", step)
	}
	if !strings.Contains(step.Title, "спецификации") {
		t.Fatalf("expected Russian NextStep title in JSON, got %q", step.Title)
	}

	// 3. Заполняем design.md, затем ctx next --run переводит фазу spec -> implement.
	if err := os.WriteFile(filepath.Join(wtDir, "openspec", "changes", "simplify-ux", "design.md"), []byte("# Design: Simplify UX\n\nAuthored content.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{"next", "--dir", wtDir, "--run"}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx next --run failed: %v\nstderr=%s", err, stderr.String())
	}
	sess, err := ctxclient.LoadSessionBinding(wtDir)
	if err != nil || sess.Phase != contracts.PhaseImplement {
		t.Fatalf("expected phase=implement after ctx next --run, got %+v err=%v", sess, err)
	}

	// 4. Существующие подкоманды продолжают работать (spec validate, worktree phase, маршрутизация go).
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"spec", "validate", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("legacy ctx spec validate failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "openspec validation OK") {
		t.Fatalf("unexpected spec validate output: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"worktree", "phase", "review", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("legacy ctx worktree phase failed: %v", err)
	}
	sess2, _ := ctxclient.LoadSessionBinding(wtDir)
	if sess2 == nil || sess2.Phase != contracts.PhaseReview {
		t.Fatalf("expected review phase, got %+v", sess2)
	}

	// Проверяем, что ctx go маршрутизируется в ChatCmd (корректно отклоняет невалидного агента).
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{"go", "--dir", wtDir, "--agent", "invalid-agent", "--no-auto-d"}, nil, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "unsupported agent") {
		t.Fatalf("expected ctx go to validate agent via ChatCmd, got err=%v", err)
	}
}

func TestCLISpecArchiveClearsSessionAndWorktreePhaseSpecFlag(t *testing.T) {
	repo := initCLITestRepo(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(repo, "alpha", "alpha", "Alpha", "Первое изменение"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange alpha: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"worktree", "phase", "implement", "--dir", repo, "--spec", "alpha"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx worktree phase --spec alpha failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "spec=alpha, approved=true") {
		t.Fatalf("expected approved=true output, got:\n%s", stdout.String())
	}

	// Архивация alpha очищает привязку в .context/session.json и сбрасывает phase=spec.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"spec", "archive", "alpha", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx spec archive alpha failed: %v\nstderr=%s", err, stderr.String())
	}
	sess, err := ctxclient.LoadSessionBinding(repo)
	if err != nil {
		t.Fatalf("LoadSessionBinding after archive: %v", err)
	}
	if sess.Phase != contracts.PhaseSpec || sess.SpecSlug != "" || sess.SpecApproved {
		t.Fatalf("expected archive to clear binding and reset to spec, got %+v", sess)
	}

	// При двух активных изменениях phase implement без --spec должен вернуть ошибку, а с --spec -- привязать выбранное.
	if _, err := ctxclient.ScaffoldOpenSpecChange(repo, "beta", "beta", "Beta", "Второе изменение"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange beta: %v", err)
	}
	if _, err := ctxclient.ScaffoldOpenSpecChange(repo, "gamma", "gamma", "Gamma", "Третье изменение"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange gamma: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"worktree", "phase", "implement", "--dir", repo}, nil, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--spec") {
		t.Fatalf("expected ambiguity error mentioning --spec, got err=%v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"worktree", "phase", "implement", "--dir", repo, "--spec", "gamma"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx worktree phase --spec gamma failed: %v", err)
	}
	sess, err = ctxclient.LoadSessionBinding(repo)
	if err != nil || sess.Phase != contracts.PhaseImplement || sess.SpecSlug != "gamma" || !sess.SpecApproved {
		t.Fatalf("expected approved gamma binding, got %+v err=%v", sess, err)
	}
}

func TestCLIAuditStatusAndReconcile(t *testing.T) {
	stateDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	if err := spool.WritePendingMarker(harness.PendingActionMarker{
		ActionID:     "act-1",
		SessionID:    "sess-cli-rec",
		WorktreeRoot: stateDir,
		ActorID:      "dev",
		AgentKind:    "pigo",
		Phase:        contracts.PhaseSpec,
		ToolName:     "bash",
		HookEvent:    "pre_tool",
	}); err != nil {
		t.Fatalf("WritePendingMarker: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"audit", "status", "--state-dir", stateDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx audit status failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Неразрешенных маркеров: 1") || !strings.Contains(stdout.String(), "act-1") {
		t.Fatalf("unexpected audit status output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"audit", "reconcile", "--session", "sess-cli-rec", "--reason", "verified", "--state-dir", stateDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx audit reconcile failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "session=sess-cli-rec") {
		t.Fatalf("unexpected audit reconcile output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"audit", "status", "--state-dir", stateDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx audit status after reconcile failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "Неразрешенных маркеров: 0") {
		t.Fatalf("expected 0 unresolved markers after reconcile, got:\n%s", stdout.String())
	}

	// Проверяем упрощенную человеческую команду ctx unlock -y без --reason.
	if err := spool.WritePendingMarker(harness.PendingActionMarker{
		ActionID:     "act-unlock-1",
		SessionID:    "sess-unlock",
		WorktreeRoot: stateDir,
		ActorID:      "dev",
		AgentKind:    "codex",
		Phase:        contracts.PhaseSpec,
		ToolName:     "apply_patch",
		HookEvent:    "pre_tool",
	}); err != nil {
		t.Fatalf("WritePendingMarker act-unlock-1: %v", err)
	}
	// Локальный агент сохраняет черновик пояснения (маркер НЕ снимается!), затем человек подтверждает `ctx unlock -y`.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "audit", "explain", "Проверил git status, побочных правок нет", "--state-dir", stateDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent audit explain failed: %v\nstderr=%s", err, stderr.String())
	}
	if markers, err := spool.UnresolvedMarkers(); err != nil || len(markers) != 1 {
		t.Fatalf("expected agent explain not to unlock markers, got %d err=%v", len(markers), err)
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "audit", "--state-dir", stateDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent audit default status failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Неразрешенных маркеров: 1") {
		t.Fatalf("expected 1 unresolved marker in ctx agent audit, got:\n%s", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"unlock", "--state-dir", stateDir, "-y"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx unlock -y failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Пояснение агента: Проверил git status, побочных правок нет") || !strings.Contains(stdout.String(), "Блокировка аудита снята") {
		t.Fatalf("unexpected ctx unlock output:\n%s", stdout.String())
	}
	if markers, err := spool.UnresolvedMarkers(); err != nil || len(markers) != 0 {
		t.Fatalf("expected 0 unresolved markers after ctx unlock, got %d err=%v", len(markers), err)
	}
	if spool.LoadUnlockNote() != nil {
		t.Fatalf("expected unlock note cleared after ctx unlock")
	}
}

func TestCLISpecRepinArchiveSyncAndWorktreeSync(t *testing.T) {
	repo := initCLITestRepo(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(repo, "alpha", "alpha", "Alpha", "Первое изменение"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange alpha: %v", err)
	}
	// Сохраняем материализованный файл, чтобы проверить его сохранность при repin и archive.
	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: repo,
		SessionID:    "sess-repin",
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "alpha",
		Materials: []harness.ContextMaterial{{
			Ref:   "m1",
			Title: "Team Guide",
			Body:  "guide body",
		}},
	}); err != nil {
		t.Fatalf("MaterializeContext: %v", err)
	}
	if err := ctxclient.SaveSessionBinding(repo, harness.SessionBinding{
		SessionID:    "sess-repin",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repo,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "alpha",
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"worktree", "phase", "implement", "--dir", repo, "--spec", "alpha"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("phase implement: %v\nstderr=%s", err, stderr.String())
	}
	beforeSess, err := ctxclient.LoadSessionBinding(repo)
	if err != nil {
		t.Fatalf("LoadSessionBinding before repin: %v", err)
	}

	// Меняем локальную спецификацию вслед за реализацией.
	specFile := filepath.Join(repo, "openspec", "changes", "alpha", "specs", "alpha", "spec.md")
	updatedSpec := "# Capability: alpha\n\n## ADDED Requirements\n\n### Requirement: Alpha updated\nThe system SHALL support updated alpha.\n\n#### Scenario: Updated\n- **GIVEN** updated code\n- **WHEN** executed\n- **THEN** matches updated spec\n"
	if err := os.WriteFile(specFile, []byte(updatedSpec), 0o644); err != nil {
		t.Fatal(err)
	}

	// ctx next должен предложить repin_spec.
	step, _, err := ctxclient.InspectNextStep(context.Background(), repo, false)
	if err != nil || step.ID != ctxclient.NextStepRepinSpec {
		t.Fatalf("expected NextStepRepinSpec, got %+v err=%v", step, err)
	}

	// Выполняем ctx spec repin и проверяем обновление SHA-256 и сохранность материалов.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"spec", "repin", "alpha", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx spec repin failed: %v\nstderr=%s", err, stderr.String())
	}
	afterSess, err := ctxclient.LoadSessionBinding(repo)
	if err != nil {
		t.Fatalf("LoadSessionBinding after repin: %v", err)
	}
	if afterSess.SpecSHA256 == beforeSess.SpecSHA256 || !afterSess.SpecApproved {
		t.Fatalf("expected new approved SpecSHA256 after repin, before=%q after=%+v", beforeSess.SpecSHA256, afterSess)
	}
	if _, err := os.Stat(filepath.Join(repo, ".ctx", "materials", "01-team-guide.md")); err != nil {
		t.Fatalf("expected materials preserved after repin: %v", err)
	}

	// Поднимаем mock control-plane для проверки синхронизации на archive и worktree sync.
	var syncCalls, packCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/sources/sync":
			syncCalls++
			_, _ = w.Write([]byte(`{"queued":true}`))
		case "/api/v1/context/pack":
			packCalls++
			_, _ = w.Write([]byte(`{"materials":[{"material_id":"m2","title":"Synced Note","zone":"team","reason":"fts","viking_uri":"viking://resources/team/note.md","blob_sha256":"deadbeef","body_text":"fresh note"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// ctx spec archive должен очистить привязку, сохранить материалы и вызвать /api/v1/sources/sync.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "spec", "archive", "alpha", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx spec archive failed: %v\nstderr=%s", err, stderr.String())
	}
	if syncCalls != 1 {
		t.Fatalf("expected 1 POST /api/v1/sources/sync call on archive, got %d", syncCalls)
	}
	if _, err := os.Stat(filepath.Join(repo, ".ctx", "materials", "01-team-guide.md")); err != nil {
		t.Fatalf("expected materials preserved after archive: %v", err)
	}

	// ctx worktree sync должен обновить .ctx/materials/ из control-plane.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "worktree", "sync", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx worktree sync failed: %v\nstderr=%s", err, stderr.String())
	}
	if packCalls != 1 {
		t.Fatalf("expected 1 POST /api/v1/context/pack call on worktree sync, got %d", packCalls)
	}
	if _, err := os.Stat(filepath.Join(repo, ".ctx", "materials", "01-synced-note.md")); err != nil {
		t.Fatalf("expected synced note materialized by ctx worktree sync: %v", err)
	}
}

func TestCLISingleAgentInterfaceBriefPackSpecGetProposalCreateAndCheck(t *testing.T) {
	repo := initCLITestRepo(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(repo, "web-ui", "web-ui", "Web UI", "Командный web-интерфейс"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange: %v", err)
	}
	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: repo,
		SessionID:    "sess-brief",
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "web-ui",
		Materials: []harness.ContextMaterial{{
			Ref:   "m1",
			Title: "Team Rules",
			Body:  "rules body",
		}},
	}); err != nil {
		t.Fatalf("MaterializeContext: %v", err)
	}
	if err := ctxclient.SaveSessionBinding(repo, harness.SessionBinding{
		SessionID:    "sess-brief",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repo,
		Phase:        contracts.PhaseSpec,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".ctx", "checks.json"), []byte(`{"steps":[{"name":"echo-ok","command":["sh","-c","echo ok"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"status":"ok","postgres_ok":true,"openviking_ok":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/context/pack":
			_, _ = w.Write([]byte(`{"total_bytes":42,"semantic_used":true,"materials":[{"material_id":"m1","title":"Arch Guide","zone":"confirmed","reason":"fts","viking_uri":"viking://resources/arch.md","blob_sha256":"abc123","body_text":"architecture details"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/specs/web-ui":
			_, _ = w.Write([]byte(`{"id":"sp1","slug":"web-ui","title":"Web UI Spec","status":"approved","revision":2,"current_sha256":"1122334455667788","body_text":"# Web UI"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/proposals":
			_, _ = w.Write([]byte(`{"id":"prop-1","kind":"decision","title":"Use Go templates","status":"pending","blob_sha256":"998877665544"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. ctx brief --json
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"--url", srv.URL, "brief", "--dir", repo, "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx brief --json failed: %v\nstderr=%s", err, stderr.String())
	}
	var brief ctxclient.BriefSummary
	if err := json.Unmarshal(stdout.Bytes(), &brief); err != nil {
		t.Fatalf("unmarshal brief json: %v\nraw=%s", err, stdout.String())
	}
	if !brief.ControlPlane.Reachable || !brief.ControlPlane.PostgresOK || !brief.ControlPlane.OpenVikingOK {
		t.Fatalf("expected healthy control_plane in brief, got %+v", brief.ControlPlane)
	}
	if brief.SkillStep != "step-02-spec.md" || len(brief.ActiveChanges) != 1 || len(brief.Materials) != 1 {
		t.Fatalf("unexpected brief summary: %+v", brief)
	}

	// 2. ctx pack
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "pack", "web-ui", "--full"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx pack failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Arch Guide") || !strings.Contains(stdout.String(), "architecture details") {
		t.Fatalf("unexpected ctx pack output:\n%s", stdout.String())
	}

	// 3. ctx spec get
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "spec", "get", "web-ui"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx spec get failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Web UI Spec") || !strings.Contains(stdout.String(), "# Web UI") {
		t.Fatalf("unexpected ctx spec get output:\n%s", stdout.String())
	}

	// 4. ctx proposal create
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "proposal", "create", "--kind", "decision", "--title", "Use Go templates", "--body", "Simple SSR"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx proposal create failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "prop-1") || !strings.Contains(stdout.String(), "Use Go templates") {
		t.Fatalf("unexpected ctx proposal create output:\n%s", stdout.String())
	}

	// 5. ctx check
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"check", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx check failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "[PASS] echo-ok") {
		t.Fatalf("unexpected ctx check output:\n%s", stdout.String())
	}
}

func TestCLIAgentNamespaceTasksDiffCompactReadsAndFinishMergeCleanup(t *testing.T) {
	repo := initCLITestRepo(t)
	var syncCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"status":"ok","postgres_ok":true,"openviking_ok":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/search":
			_, _ = w.Write([]byte(`{"hits":[{"material_id":"m1","title":"Compact Hit","zone":"confirmed","viking_uri":"viking://resources/hit.md","snippet":"short snippet"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/specs":
			_, _ = w.Write([]byte(`{"specs":[{"slug":"demo","title":"Demo Spec","status":"approved","revision":1,"current_sha256":"abcdef1234567890"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/proposals":
			_, _ = w.Write([]byte(`{"proposals":[{"id":"p1","kind":"decision","title":"Use ctx agent","status":"approved","blob_sha256":"1234567890abcdef"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sources/sync":
			syncCalls++
			_, _ = w.Write([]byte(`{"queued":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/context/pack":
			_, _ = w.Write([]byte(`{"materials":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. ctx agent start создает связанный worktree feat/agent-demo.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"--url", srv.URL, "agent", "start", "agent-demo", "--why", "Тест ctx agent", "--repo", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent start failed: %v\nstderr=%s", err, stderr.String())
	}
	wtDir := filepath.Join(repo, ".worktrees", "feat-agent-demo")

	// 2. ctx agent task list / done.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "task", "list", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent task list failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "1. [ ]") {
		t.Fatalf("expected unchecked task #1, got:\n%s", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "task", "done", "1", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent task done 1 failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "(1/2)") {
		t.Fatalf("expected 1/2 tasks done, got:\n%s", stdout.String())
	}

	// 3. Компактные чтения без $schema: search, spec list, proposal list.
	for _, args := range [][]string{
		{"--url", srv.URL, "agent", "search", "Compact"},
		{"--url", srv.URL, "agent", "spec", "list"},
		{"--url", srv.URL, "agent", "proposal", "list"},
	} {
		stdout.Reset()
		stderr.Reset()
		if err := runCLI(args, nil, &stdout, &stderr); err != nil {
			t.Fatalf("%v failed: %v\nstderr=%s", args, err, stderr.String())
		}
		if strings.Contains(stdout.String(), "$schema") {
			t.Fatalf("expected compact output without $schema for %v, got:\n%s", args, stdout.String())
		}
	}

	// 4. ctx agent diff исключает .context/.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent diff failed: %v\nstderr=%s", err, stderr.String())
	}
	if strings.Contains(stdout.String(), ".context/") {
		t.Fatalf("expected .context/ excluded from ctx agent diff, got:\n%s", stdout.String())
	}

	// 5. ctx agent phase implement + проверка блокировки ctx agent finish при LOCAL SPEC CHANGED.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "phase", "implement", "--dir", wtDir, "--spec", "agent-demo"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent phase implement failed: %v\nstderr=%s", err, stderr.String())
	}
	specFile := filepath.Join(wtDir, "openspec", "changes", "agent-demo", "specs", "agent-demo", "spec.md")
	_ = os.WriteFile(specFile, []byte("# Capability: agent-demo\n\n## ADDED Requirements\n\n### Requirement: Changed\nThe system SHALL reflect change.\n\n#### Scenario: Works\n- **WHEN** called\n- **THEN** works\n"), 0o644)

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "agent", "finish", "agent-demo", "--dir", wtDir}, nil, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "ctx agent spec repin") {
		t.Fatalf("expected finish blocked on LOCAL SPEC CHANGED with repin hint, got err=%v", err)
	}

	// После repin обновляем снимок ревью -> finish (архивация -> phase=spec) -> diff -> finish --commit --merge --cleanup.
	if err := runCLI([]string{"agent", "spec", "repin", "agent-demo", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent spec repin failed: %v\nstderr=%s", err, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent diff after repin failed: %v\nstderr=%s", err, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "agent", "finish", "agent-demo", "--dir", wtDir, "--no-sync"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent finish archive failed: %v\nstderr=%s", err, stderr.String())
	}
	// После архивации фиксируем снимок ревью текущего diff, затем ctx agent finish --commit --merge --cleanup фиксирует файлы и завершает слияние.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent diff after archive failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "# Review snapshot:") {
		t.Fatalf("expected # Review snapshot footer in ctx agent diff output:\n%s", stdout.String())
	}
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.com")
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "agent", "finish", "agent-demo", "--dir", wtDir, "--commit", "feat: archive agent-demo", "--merge", "--cleanup"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent finish --commit --merge --cleanup failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Создан коммит ") {
		t.Fatalf("expected commit output from ctx agent finish --commit, got:\n%s", stdout.String())
	}
	if syncCalls != 1 {
		t.Fatalf("expected 1 control-plane sync after merge, got %d", syncCalls)
	}
	if _, err := os.Stat(wtDir); !os.IsNotExist(err) {
		t.Fatalf("expected linked worktree %s removed after --cleanup", wtDir)
	}
}

func TestCLIHumanSimplifiedVerbsGoStatusApproveRejectSyncSearchWebAndDone(t *testing.T) {
	repo := initCLITestRepo(t)
	var approvedProposalSHA, rejectedProposalSHA, approvedSpecSHA string
	var syncCalls int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"status":"ok","postgres_ok":true,"openviking_ok":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/proposals":
			_, _ = w.Write([]byte(`{"proposals":[{"id":"aaaa1111-2222-3333-4444-555566667777","kind":"decision","title":"Use simple ctx","status":"pending","blob_sha256":"sha-prop-1","body_text":"Keep human CLI minimal."},{"id":"bbbb1111-2222-3333-4444-555566667777","kind":"note","title":"Reject me","status":"pending","blob_sha256":"sha-prop-2","body_text":"Outdated note."}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/proposals/aaaa1111-2222-3333-4444-555566667777/approve":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			approvedProposalSHA, _ = body["expected_sha256"].(string)
			_, _ = w.Write([]byte(`{"id":"aaaa1111-2222-3333-4444-555566667777","kind":"decision","title":"Use simple ctx","status":"approved","blob_sha256":"sha-prop-1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/proposals/bbbb1111-2222-3333-4444-555566667777/reject":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			rejectedProposalSHA, _ = body["expected_sha256"].(string)
			_, _ = w.Write([]byte(`{"id":"bbbb1111-2222-3333-4444-555566667777","kind":"note","title":"Reject me","status":"rejected","blob_sha256":"sha-prop-2"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/specs":
			_, _ = w.Write([]byte(`{"specs":[{"id":"sp1","slug":"draft-spec","title":"Draft Spec","status":"draft","revision":3,"current_sha256":"sha-spec-3"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/specs/draft-spec":
			_, _ = w.Write([]byte(`{"id":"sp1","slug":"draft-spec","title":"Draft Spec","status":"draft","revision":3,"current_sha256":"sha-spec-3","body_text":"# Draft Spec body"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/specs/draft-spec/approve":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			approvedSpecSHA, _ = body["expected_sha256"].(string)
			_, _ = w.Write([]byte(`{"id":"sp1","slug":"draft-spec","title":"Draft Spec","status":"approved","revision":4,"current_sha256":"sha-spec-3"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/search":
			_, _ = w.Write([]byte(`{"hits":[{"zone":"confirmed","title":"Документация","viking_uri":"viking://resources/git/demo/README.md","snippet":"Привет мир кириллица для проверки компактного поиска"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sources/sync":
			syncCalls++
			_, _ = w.Write([]byte(`{"queued":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/context/pack":
			_, _ = w.Write([]byte(`{"materials":[],"total_bytes":0}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer

	// 1. ctx go <invalid> принимает позиционный аргумент агента без --agent.
	err := runCLI([]string{"go", "bad-agent", "--dir", repo, "--no-auto-d"}, nil, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "unsupported agent") {
		t.Fatalf("expected positional ctx go <agent> validation, got err=%v", err)
	}

	// 2. ctx status выводит человекочитаемую сводку и число pending-предложений без Web Portal.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "status", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx status failed: %v\nstderr=%s", err, stderr.String())
	}
	for _, want := range []string{"Worktree:", "На утверждении: 2 предл."} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("expected %q in ctx status output:\n%s", want, stdout.String())
		}
	}
	if strings.Contains(stdout.String(), "Web Portal:") {
		t.Fatalf("expected Web Portal removed from ctx status output:\n%s", stdout.String())
	}

	// 3. ctx approve (без аргументов) показывает список ожидающих предложений и черновиков.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "approve"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx approve list failed: %v\nstderr=%s", err, stderr.String())
	}
	for _, want := range []string{"aaaa1111", "Use simple ctx", "draft-spec"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("expected %q in ctx approve list:\n%s", want, stdout.String())
		}
	}

	// 5. ctx approve <prefix> -y утверждает предложение без ручного SHA.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "approve", "aaaa1111", "-y"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx approve proposal failed: %v\nstderr=%s", err, stderr.String())
	}
	if approvedProposalSHA != "sha-prop-1" {
		t.Fatalf("expected expected_sha256=sha-prop-1, got %q", approvedProposalSHA)
	}

	// 6. ctx approve <spec-slug> -y утверждает черновик спецификации без ручного SHA и rev.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "approve", "draft-spec", "-y"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx approve spec failed: %v\nstderr=%s", err, stderr.String())
	}
	if approvedSpecSHA != "sha-spec-3" {
		t.Fatalf("expected expected_sha256=sha-spec-3, got %q", approvedSpecSHA)
	}

	// 7. ctx reject <prefix> <reason> -y отклоняет предложение с точным SHA.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "reject", "bbbb1111", "Устарело", "-y"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx reject failed: %v\nstderr=%s", err, stderr.String())
	}
	if rejectedProposalSHA != "sha-prop-2" {
		t.Fatalf("expected rejected expected_sha256=sha-prop-2, got %q", rejectedProposalSHA)
	}

	// 8. ctx search печатает компактный текст без $schema.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "search", "Документация"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx search failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "Результаты поиска (1):") || strings.Contains(stdout.String(), "$schema") {
		t.Fatalf("unexpected ctx search output:\n%s", stdout.String())
	}

	// 9. ctx sync запускает sync на control-plane и обновляет локальный .context/.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "sync", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx sync failed: %v\nstderr=%s", err, stderr.String())
	}
	if syncCalls != 1 || !strings.Contains(stdout.String(), "Локальный .ctx/ обновлен") {
		t.Fatalf("expected unified sync + local refresh, syncCalls=%d out=%s", syncCalls, stdout.String())
	}

	// 10. ctx done без аргумента change автоматически определяет активное изменение и архивирует его.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "start", "human-demo", "--why", "Тест ctx done", "--repo", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx start failed: %v", err)
	}
	wtDir := filepath.Join(repo, ".worktrees", "feat-human-demo")
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "done", "--dir", wtDir, "--no-sync"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx done auto-detect failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Изменение архивировано в:") {
		t.Fatalf("expected archive confirmation from ctx done, got:\n%s", stdout.String())
	}

	// 11. ctx done --commit --path не разбивает путь с запятой (Kong sep:"none") и выводит JSON коммита.
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.com")
	commaFile := filepath.Join(wtDir, "docs", "a,b.md")
	if err := os.MkdirAll(filepath.Dir(commaFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(commaFile, []byte("# Comma\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent diff before done --commit failed: %v\nstderr=%s", err, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "done", "--dir", wtDir, "--commit", "docs: add comma path", "--path", "docs/a,b.md", "--no-sync", "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx done --commit --path comma failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"committed": true`) || !strings.Contains(stdout.String(), `"docs/a,b.md"`) {
		t.Fatalf("expected committed JSON with docs/a,b.md, got:\n%s", stdout.String())
	}
}

func TestCLIAgentFinishSnapshotAndHonestSyncReporting(t *testing.T) {
	repo := initCLITestRepo(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sources/sync":
			_, _ = w.Write([]byte(`{"queued":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/context/pack":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"pack failed"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"--url", srv.URL, "agent", "start", "sync-honesty", "--why", "Проверка честного отчета sync", "--repo", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent start failed: %v\nstderr=%s", err, stderr.String())
	}
	wtDir := filepath.Join(repo, ".worktrees", "feat-sync-honesty")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtDir, contracts.PhaseImplement, "sync-honesty"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, "hello.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtDir, contracts.PhaseReview, "sync-honesty"); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent diff failed: %v\nstderr=%s", err, stderr.String())
	}
	snap, err := ctxclient.LoadReviewSnapshot(wtDir)
	if err != nil {
		t.Fatalf("LoadReviewSnapshot: %v", err)
	}

	// Неверный --snapshot отклоняется до архивации и при --json выводит структурированный JSON с полем error.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "agent", "finish", "sync-honesty", "--dir", wtDir, "--snapshot", "deadbeef", "--commit", "feat: bad snap", "--json"}, nil, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--snapshot") {
		t.Fatalf("expected --snapshot mismatch error, got err=%v", err)
	}
	var errPayload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &errPayload); err != nil || errPayload["error"] == "" {
		t.Fatalf("expected valid JSON error payload on --json preflight failure, raw=%s err=%v", stdout.String(), err)
	}

	// Совпадающий --snapshot проходит; при сбое /api/v1/context/pack не печатается ложное сообщение об обновлении .ctx/,
	// а удаление worktree откладывается для возможности повтора.
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.com")
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "agent", "finish", "sync-honesty", "--dir", wtDir, "--snapshot", snap.SnapshotSHA256[:12], "--commit", "feat: honest sync", "--merge", "--cleanup"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent finish failed: %v\nstderr=%s", err, stderr.String())
	}
	if strings.Contains(stdout.String(), "и обновлен .ctx/") {
		t.Fatalf("must not claim .ctx/ updated when /context/pack failed, stdout:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "удалены") {
		t.Fatalf("must not claim worktree removed when sync failed, stdout:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "локальный .ctx/ не обновлен") || !strings.Contains(stderr.String(), "отложено из-за сбоя синхронизации") {
		t.Fatalf("expected local sync + deferred cleanup warnings in stderr, got:\n%s", stderr.String())
	}
	if _, statErr := os.Stat(wtDir); statErr != nil {
		t.Fatalf("expected worktree %s preserved after sync failure: %v", wtDir, statErr)
	}
}

func TestCLIAgentSearchForwardsSemanticFlags(t *testing.T) {
	var seenQueries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/search" {
			http.NotFound(w, r)
			return
		}
		seenQueries = append(seenQueries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hits":[]}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL, "agent", "search", "openviking",
		"--mode", "semantic",
		"--target-uri", "viking://resources/specs/",
		"--min-score", "0.5",
		"--limit", "5",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent search semantic flags failed: %v\nstderr=%s", err, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "agent", "search", "openviking"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent search default failed: %v\nstderr=%s", err, stderr.String())
	}

	if len(seenQueries) != 2 {
		t.Fatalf("expected 2 /api/v1/search requests, got %d", len(seenQueries))
	}
	for _, want := range []string{"q=openviking", "mode=semantic", "target_uri=viking%3A%2F%2Fresources%2Fspecs%2F", "score_threshold=0.500", "limit=5"} {
		if !strings.Contains(seenQueries[0], want) {
			t.Fatalf("semantic query missing %q: %s", want, seenQueries[0])
		}
	}
	if !strings.Contains(seenQueries[1], "mode=hybrid") {
		t.Fatalf("default query missing mode=hybrid: %s", seenQueries[1])
	}
	if strings.Contains(seenQueries[1], "target_uri=") || strings.Contains(seenQueries[1], "score_threshold=") {
		t.Fatalf("default query must not send target_uri/score_threshold: %s", seenQueries[1])
	}
}

func TestCLIPhaseImplementRejectsUnapprovedSpecAtomically(t *testing.T) {
	repo := initCLITestRepo(t)
	if err := ctxclient.SaveSessionBinding(repo, harness.SessionBinding{
		SessionID:    "sess-unapproved",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repo,
		Phase:        contracts.PhaseSpec,
		TaskID:       "task-123",
		SpecApproved: false,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	var hubRequests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hubRequests = append(hubRequests, r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	for _, cmdArgs := range [][]string{
		{"--url", srv.URL, "--token", "tok", "agent", "phase", "implement", "--dir", repo},
		{"--url", srv.URL, "--token", "tok", "worktree", "phase", "implement", "--dir", repo},
	} {
		var stdout, stderr bytes.Buffer
		err := runCLI(cmdArgs, nil, &stdout, &stderr)
		if err == nil {
			t.Fatalf("expected %v to fail without approved spec, stdout=%s stderr=%s", cmdArgs, stdout.String(), stderr.String())
		}
		if !strings.Contains(err.Error(), "--spec") && !strings.Contains(err.Error(), "ctx worktree prepare") {
			t.Fatalf("expected remediation hint in error for %v, got: %v", cmdArgs, err)
		}
		if strings.Contains(stdout.String(), "Обновлена фаза SDD worktree") {
			t.Fatalf("must not print success status on rejected phase implement, stdout=%s", stdout.String())
		}
		sess, loadErr := ctxclient.LoadSessionBinding(repo)
		if loadErr != nil {
			t.Fatalf("LoadSessionBinding: %v", loadErr)
		}
		if sess.Phase != contracts.PhaseSpec || sess.SpecApproved {
			t.Fatalf("expected .ctx/session.json to remain unchanged in phase=spec, got %+v", sess)
		}
	}
	if len(hubRequests) != 0 {
		t.Fatalf("expected zero CTX Hub side-effect requests on rejected phase implement, got: %v", hubRequests)
	}
}

func TestCLIPhaseImplementAcceptsValidLocalSpec(t *testing.T) {
	repo := initCLITestRepo(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(repo, "valid-change", "valid-change", "Valid Change", "Test"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange: %v", err)
	}
	if err := ctxclient.SaveSessionBinding(repo, harness.SessionBinding{
		SessionID:    "sess-valid-local",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repo,
		Phase:        contracts.PhaseSpec,
		SpecApproved: false,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"agent", "phase", "implement", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("expected auto-bind of single valid local spec to succeed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "spec=valid-change, approved=true") {
		t.Fatalf("unexpected stdout:\n%s", stdout.String())
	}
	sess, err := ctxclient.LoadSessionBinding(repo)
	if err != nil {
		t.Fatalf("LoadSessionBinding: %v", err)
	}
	if sess.Phase != contracts.PhaseImplement || sess.SpecSlug != "valid-change" || !sess.SpecApproved || sess.SpecSHA256 == "" {
		t.Fatalf("unexpected bound session: %+v", sess)
	}
}

func TestCLIPhaseSpecAndReviewAllowUnapprovedSpec(t *testing.T) {
	repo := initCLITestRepo(t)
	if err := ctxclient.SaveSessionBinding(repo, harness.SessionBinding{
		SessionID:    "sess-non-impl",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repo,
		Phase:        contracts.PhaseSpec,
		SpecApproved: false,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"agent", "phase", "review", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent phase review without spec failed: %v\nstderr=%s", err, stderr.String())
	}
	sess, err := ctxclient.LoadSessionBinding(repo)
	if err != nil || sess.Phase != contracts.PhaseReview {
		t.Fatalf("expected phase=review, got %+v err=%v", sess, err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "phase", "spec", "--dir", repo}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent phase spec without spec failed: %v\nstderr=%s", err, stderr.String())
	}
	sess, err = ctxclient.LoadSessionBinding(repo)
	if err != nil || sess.Phase != contracts.PhaseSpec {
		t.Fatalf("expected phase=spec, got %+v err=%v", sess, err)
	}
}
