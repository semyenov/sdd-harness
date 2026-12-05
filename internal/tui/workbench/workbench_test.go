package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := CanonicalPath(t.TempDir())
	runGitTest(t, dir, "init", "-b", "main")
	runGitTest(t, dir, "config", "user.email", "test@example.com")
	runGitTest(t, dir, "config", "user.name", "Test User")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", ".")
	runGitTest(t, dir, "commit", "-m", "initial")
	return dir
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func createTestTask(t *testing.T, repoDir, title string) *ctxclient.CreateRepoTaskResult {
	t.Helper()
	res, err := ctxclient.CreateRepoTask(context.Background(), nil, ctxclient.CreateRepoTaskOptions{
		Repo:  ctxclient.ManagedRepo{Path: repoDir, Name: filepath.Base(repoDir), Role: ctxclient.RepoRoleCode},
		Title: title,
		Actor: "dev",
	})
	if err != nil {
		t.Fatalf("CreateRepoTask(%q): %v", title, err)
	}
	res.WorkDir = CanonicalPath(res.WorkDir)
	return res
}

func drainCmd(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	queue := []tea.Cmd{cmd}
	steps := 0
	for len(queue) > 0 && steps < 40 {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil {
			continue
		}
		steps++
		msg := cur()
		if msg == nil {
			continue
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		_, next := m.Update(msg)
		if next != nil {
			queue = append(queue, next)
		}
	}
}

func pressKey(t *testing.T, m *Model, k tea.KeyPressMsg) {
	t.Helper()
	_, cmd := m.Update(k)
	drainCmd(t, m, cmd)
}

func strippedView(m *Model) string {
	screen, _ := m.RenderScreen()
	return ansi.Strip(screen)
}

func writeChecksPlan(t *testing.T, workDir string, steps []contracts.CheckStep) {
	t.Helper()
	harnessDir := filepath.Join(workDir, ".harness")
	if err := os.MkdirAll(harnessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(contracts.ChecksPlan{Steps: steps}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(harnessDir, "checks.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunRequiresTTYUnlessHeadless(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	if err := Run(Config{RepoDir: t.TempDir(), DisableSSE: true}, r, w, false); !errors.Is(err, ErrNoTTY) {
		t.Fatalf("expected ErrNoTTY on non-TTY pipe, got %v", err)
	}
}

func TestHomePreviewVsEnterAndTaskFollowThroughWithLateChecksAndTeamSystem(t *testing.T) {
	repo := initTestRepo(t)
	taskA := createTestTask(t, repo, "Alpha Task")
	taskB := createTestTask(t, repo, "Beta Task")

	writeChecksPlan(t, taskA.WorkDir, []contracts.CheckStep{
		{Name: "pass-step", Command: []string{"true"}},
	})

	m := New(Config{
		RepoDir:      repo,
		DisableSSE:   true,
		NoAutoDaemon: true,
	})
	defer m.Close()
	drainCmd(t, m, m.discover(nil))

	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("expected ScreenHome, got %s", m.CurrentScreen())
	}
	if len(m.tasks) < 2 {
		t.Fatalf("expected at least 2 tasks, got %d", len(m.tasks))
	}

	// Перемещение фокуса на главном экране показывает предпросмотр без открытия ScreenTask.
	firstPreview := m.previewTaskID
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("moving focus on Home should only preview, got screen %s", m.CurrentScreen())
	}
	if m.previewTaskID == firstPreview {
		t.Fatalf("expected previewTaskID to move to another task")
	}

	// Находим taskA и явно открываем ее по Enter.
	var taskAID string
	for _, it := range m.tasks {
		if it.WorkDir == taskA.WorkDir {
			taskAID = it.ID
		}
	}
	if taskAID == "" {
		t.Fatalf("taskA not discovered")
	}
	m.top().FocusID = "task:" + taskAID
	m.previewTaskID = taskAID
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.CurrentScreen() != ScreenTask {
		t.Fatalf("expected ScreenTask after Enter, got %s", m.CurrentScreen())
	}

	originA, ok := m.ActiveTaskOrigin()
	if !ok || originA.WorkDir != taskA.WorkDir {
		t.Fatalf("unexpected active origin: %+v", originA)
	}
	// Проверяем 6-этапный конвейер и отсутствие встроенного чата в представлении.
	v := strippedView(m)
	if !strings.Contains(v, "[Спецификация] -> Утверждение -> Реализация -> Проверка -> Ревью -> Архив") {
		t.Fatalf("expected 6-step pipeline in task detail:\n%s", v)
	}
	if strings.Contains(strings.ToLower(v), "message the agent") || strings.Contains(v, "[Send]") || strings.Contains(strings.ToLower(v), "сообщение агенту") || strings.Contains(v, "[Отправить]") {
		t.Fatalf("rebuilt Go workbench must not contain embedded chat composer:\n%s", v)
	}

	// Переходим в "Команда" и "Система" без изменения привязки задачи; Esc восстанавливает исходный фокус.
	m.top().FocusID = "tab:spec"
	drainCmd(t, m, m.openTeam(TeamSpecs))
	if m.CurrentScreen() != ScreenTeam {
		t.Fatalf("expected ScreenTeam")
	}
	if !strings.Contains(strippedView(m), "[ОФЛАЙН]") {
		t.Fatalf("expected explicit offline reason on Team screen")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.CurrentScreen() != ScreenTask || m.top().FocusID != "tab:spec" {
		t.Fatalf("Back did not restore originating task focus: screen=%s focus=%s", m.CurrentScreen(), m.top().FocusID)
	}

	drainCmd(t, m, m.openSystem(SystemWorktrees))
	if m.CurrentScreen() != ScreenSystem {
		t.Fatalf("expected ScreenSystem")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.CurrentScreen() != ScreenTask {
		t.Fatalf("expected return to ScreenTask from System")
	}

	// Запускаем проверки для taskA, возвращаемся на главный экран и переводим фокус на taskB ДО завершения проверок.
	checkCmd := m.runChecks(originA, -1)
	if checkCmd == nil {
		t.Fatalf("expected non-nil check command for taskA")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("expected ScreenHome after Back")
	}
	for _, it := range m.tasks {
		if it.WorkDir == taskB.WorkDir {
			m.previewTaskID = it.ID
			m.top().FocusID = "task:" + it.ID
		}
	}

	// Доставляем отложенный результат проверок сейчас.
	drainCmd(t, m, checkCmd)

	entryA := m.entries[taskAID]
	if entryA.Checks == nil || !entryA.Checks.Passed {
		t.Fatalf("expected late checks result to attach to originating taskA, got %+v", entryA.Checks)
	}
	for _, it := range m.tasks {
		if it.WorkDir == taskB.WorkDir {
			if m.entries[it.ID].Checks != nil {
				t.Fatalf("late checks from taskA leaked into taskB")
			}
		}
	}
}

func TestPreflightBlocksUnsafeDiscoveryFallbackMissingBinAndPigoCallbacks(t *testing.T) {
	repo := initTestRepo(t)
	task := createTestTask(t, repo, "Safe Handoff")
	origin := TaskOrigin{
		TaskID:     task.WorkDir + "::" + task.Slug,
		RepoPath:   repo,
		RepoName:   filepath.Base(repo),
		RepoRole:   ctxclient.RepoRoleCode,
		WorkDir:    task.WorkDir,
		ChangeName: task.Slug,
		Branch:     task.Branch,
	}

	// 1. Отсутствие session.json (автообнаружение без явной привязки) ОБЯЗАНО блокировать запуск.
	_ = os.Remove(filepath.Join(task.WorkDir, ".ctx", "session.json"))
	_ = os.Remove(filepath.Join(task.WorkDir, ".context", "session.json"))
	fakeLookPath := func(name string) (string, error) {
		switch name {
		case "codex":
			return "/usr/local/bin/codex", nil
		case "pi-go":
			return "/usr/local/bin/pi-go", nil
		default:
			return "", exec.ErrNotFound
		}
	}
	rep := PreflightLocalClients(origin, PreflightOptions{
		RequireContextCallbacks: true,
		LookPath:                fakeLookPath,
	})
	if rep.SessionOK {
		t.Fatalf("expected missing session.json to block launch")
	}
	for _, c := range rep.Clients {
		if c.Eligible {
			t.Fatalf("client %s should not be eligible without explicit session binding", c.Client)
		}
	}

	// 2. Неоднозначный или несовпадающий spec_slug в session.json ОБЯЗАН блокировать запуск.
	if err := ctxclient.SaveSessionBinding(task.WorkDir, harness.SessionBinding{
		SessionID:    "sess-1",
		WorktreeRoot: task.WorkDir,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "different-change",
	}); err != nil {
		t.Fatal(err)
	}
	rep = PreflightLocalClients(origin, PreflightOptions{
		RequireContextCallbacks: true,
		LookPath:                fakeLookPath,
	})
	if rep.SessionOK || !strings.Contains(rep.SessionReason, "different-change") {
		t.Fatalf("expected mismatched spec_slug to block launch, got: %+v", rep)
	}

	// 3. Корректная явная привязка + свежий brief:
	//    - codex установлен + коллбэки подтверждены => Eligible
	//    - бинарный файл agy отсутствует => NOT eligible (причина отсутствия файла)
	//    - pigo установлен => NOT eligible (нет подтвержденных коллбэков SessionStart/BeforeTurn)
	if err := ctxclient.SaveSessionBinding(task.WorkDir, harness.SessionBinding{
		SessionID:              "sess-1",
		WorktreeRoot:           task.WorkDir,
		Phase:                  contracts.PhaseImplement,
		SpecSlug:               task.Slug,
		AgentConversationID:    "legacy-secret-ref",
		AgentConversationOwner: "", // устаревшая ссылка без владельца должна остаться нетронутой
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(task.WorkDir, ".ctx", "brief.md"), []byte("# Brief\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep = PreflightLocalClients(origin, PreflightOptions{
		RequireContextCallbacks: true,
		LookPath:                fakeLookPath,
	})
	if !rep.SessionOK || !rep.ContextFresh {
		t.Fatalf("expected valid session and fresh context, got %+v", rep)
	}
	byClient := make(map[string]ClientStatus)
	for _, c := range rep.Clients {
		byClient[c.Client] = c
	}
	if !byClient["codex"].Eligible {
		t.Fatalf("expected codex to be eligible: %+v", byClient["codex"])
	}
	if byClient["agy"].Eligible || byClient["agy"].Installed {
		t.Fatalf("expected missing agy binary to be blocked: %+v", byClient["agy"])
	}
	if byClient["pigo"].Eligible || !strings.Contains(byClient["pigo"].Reason, "SessionStart") {
		t.Fatalf("expected pigo to be blocked due to missing SessionStart/BeforeTurn callbacks: %+v", byClient["pigo"])
	}

	// Проверяем, что устаревшая ссылка без владельца в .context/session.json НЕ была изменена или удалена.
	sessAfter, err := ctxclient.LoadSessionBinding(task.WorkDir)
	if err != nil || sessAfter.AgentConversationID != "legacy-secret-ref" || sessAfter.AgentConversationOwner != "" {
		t.Fatalf("legacy session reference was modified: %+v err=%v", sessAfter, err)
	}
}

func TestLocalClientHandoffTerminalRestoreAndOriginRefreshOnExitAndFailure(t *testing.T) {
	repo := initTestRepo(t)
	taskA := createTestTask(t, repo, "Handoff A")
	taskB := createTestTask(t, repo, "Handoff B")

	// Подготавливаем явную привязку сессии, свежий brief и устаревшую ссылку без владельца на taskA.
	if err := ctxclient.SaveSessionBinding(taskA.WorkDir, harness.SessionBinding{
		SessionID:              "sess-a",
		WorktreeRoot:           taskA.WorkDir,
		Phase:                  contracts.PhaseImplement,
		SpecSlug:               taskA.Slug,
		AgentConversationID:    "keep-me-intact",
		AgentConversationOwner: "",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taskA.WorkDir, ".ctx", "brief.md"), []byte("# Brief A\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var execCalls atomic.Int32
	var execExitErr error
	var lastCmdDir string
	var lastCmdArgs []string

	m := New(Config{
		RepoDir:      repo,
		DisableSSE:   true,
		NoAutoDaemon: true,
		LookPath: func(name string) (string, error) {
			if name == "codex" {
				return "/fake/bin/codex", nil
			}
			return "", exec.ErrNotFound
		},
		BuildCommand: func(opts ctxclient.AgentLaunchOptions) (*exec.Cmd, error) {
			cmd := exec.Command("/fake/bin/" + opts.Agent)
			cmd.Dir = opts.WorkDir
			return cmd, nil
		},
		ExecProcess: func(cmd *exec.Cmd, cb tea.ExecCallback) tea.Cmd {
			execCalls.Add(1)
			lastCmdDir = cmd.Dir
			lastCmdArgs = append([]string(nil), cmd.Args...)
			return func() tea.Msg { return cb(execExitErr) }
		},
	})
	defer m.Close()
	drainCmd(t, m, m.discover(nil))

	var taskAID, taskBID string
	for _, it := range m.tasks {
		if it.WorkDir == taskA.WorkDir {
			taskAID = it.ID
		}
		if it.WorkDir == taskB.WorkDir {
			taskBID = it.ID
		}
	}
	originA := OriginFromItem(m.entries[taskAID].Item)

	// Открываем окно выбора для taskA и пробуем заблокированный agy: ExecProcess НЕ должен вызываться.
	drainCmd(t, m, m.openChooser(originA))
	drainCmd(t, m, m.launchSelectedClient(originA, "agy"))
	if execCalls.Load() != 0 {
		t.Fatalf("unavailable client agy must not launch")
	}

	// Запускаем доступный codex с ненулевым кодом выхода; проверяем восстановление терминала, отсутствие автоповтора, отсутствие аргументов промпта и обновление originA.
	execExitErr = errors.New("exit status 2")
	drainCmd(t, m, m.launchSelectedClient(originA, "codex"))
	if execCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 launch (no auto-retry), got %d", execCalls.Load())
	}
	if lastCmdDir != taskA.WorkDir {
		t.Fatalf("expected launch cwd %s, got %s", taskA.WorkDir, lastCmdDir)
	}
	if len(lastCmdArgs) != 1 {
		t.Fatalf("must not pass prompt/secret arguments to child process, got args=%v", lastCmdArgs)
	}
	if !strings.Contains(m.entries[taskAID].StatusNote, "завершился с ошибкой") {
		t.Fatalf("expected failure outcome attached to taskA, got %q", m.entries[taskAID].StatusNote)
	}
	if m.entries[taskBID].StatusNote != "" {
		t.Fatalf("failure outcome leaked into taskB: %q", m.entries[taskBID].StatusNote)
	}

	// Запускаем повторно со штатным завершением; проверяем, что ссылка сессии осталась нетронутой.
	execExitErr = nil
	drainCmd(t, m, m.launchSelectedClient(originA, "codex"))
	if execCalls.Load() != 2 {
		t.Fatalf("expected second explicit launch, got %d", execCalls.Load())
	}
	if !strings.Contains(m.entries[taskAID].StatusNote, "завершился штатно") {
		t.Fatalf("expected clean exit note on taskA, got %q", m.entries[taskAID].StatusNote)
	}
	sessAfter, err := ctxclient.LoadSessionBinding(taskA.WorkDir)
	if err != nil || sessAfter.AgentConversationID != "keep-me-intact" {
		t.Fatalf("session conversation reference changed during handoff: %+v err=%v", sessAfter, err)
	}
}

func TestGovernanceRolesStaleHashConflictSecretScanDraftAndSSEDedup(t *testing.T) {
	var approveCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "postgres_ok": true, "openviking_ok": true})
		case r.URL.Path == "/api/v1/me":
			role := "member"
			if r.Header.Get("Authorization") == "Bearer admin-tok" {
				role = "admin"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "u1", "name": "User", "role": role})
		case r.URL.Path == "/api/v1/specs" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"specs": []store.SpecRecord{
					{ID: "s1", Slug: "auth", Title: "Auth Spec", Status: contracts.SpecDraft, Revision: 2, CurrentSHA256: "abc1234567890000", BodyText: "# Auth"},
				},
			})
		case r.URL.Path == "/api/v1/specs/auth/approve" && r.Method == http.MethodPost:
			approveCalls.Add(1)
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"detail": "stale revision"})
		case r.URL.Path == "/api/v1/proposals" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"detail": "secret detected in proposal body"})
		case r.URL.Path == "/api/v1/proposals" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"proposals": []store.ProposalRecord{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	repo := initTestRepo(t)
	task := createTestTask(t, repo, "Gov Task")

	// Участник с ролью member не может утверждать спецификации.
	memberModel := New(Config{
		RepoDir:         repo,
		ControlPlaneURL: srv.URL,
		Token:           "member-tok",
		DisableSSE:      true,
		NoAutoDaemon:    true,
	})
	defer memberModel.Close()
	drainCmd(t, memberModel, memberModel.refreshHealth())
	drainCmd(t, memberModel, memberModel.openTeam(TeamSpecs))
	specs := memberModel.SpecsCache()
	if len(specs) != 1 {
		t.Fatalf("expected 1 remote spec, got %d", len(specs))
	}
	drainCmd(t, memberModel, memberModel.approveRemoteSpec(specs[0]))
	if approveCalls.Load() != 0 {
		t.Fatalf("member must not be allowed to approve specs")
	}
	if !strings.Contains(memberModel.activeNotice(), "роль admin") {
		t.Fatalf("expected admin role denial notice, got %q", memberModel.activeNotice())
	}

	// Администратор получает конфликт устаревшего хеша HTTP 409 -> обновляет спецификации и сообщает о конфликте.
	adminModel := New(Config{
		RepoDir:         repo,
		ControlPlaneURL: srv.URL,
		Token:           "admin-tok",
		DisableSSE:      true,
		NoAutoDaemon:    true,
	})
	defer adminModel.Close()
	drainCmd(t, adminModel, adminModel.discover(nil))
	drainCmd(t, adminModel, adminModel.refreshHealth())
	drainCmd(t, adminModel, adminModel.openTeam(TeamSpecs))
	drainCmd(t, adminModel, adminModel.approveRemoteSpec(specs[0]))
	// Отправляем форму подтверждения.
	if adminModel.CurrentScreen() != ScreenForm {
		t.Fatalf("expected confirmation form, got %s", adminModel.CurrentScreen())
	}
	drainCmd(t, adminModel, adminModel.top().Form.Submit(adminModel.top().Form.Values()))
	if approveCalls.Load() != 1 {
		t.Fatalf("expected 1 approve attempt, got %d", approveCalls.Load())
	}
	if !strings.Contains(adminModel.activeNotice(), "409") {
		t.Fatalf("expected 409 conflict message, got %q", adminModel.activeNotice())
	}
	// Закрываем форму подтверждения после ошибки, чтобы проверить сохранение черновика предложения.
	pressKey(t, adminModel, tea.KeyPressMsg{Code: tea.KeyEscape})

	// Черновик предложения сохраняется при отклонении сканером секретов.
	drainCmd(t, adminModel, adminModel.openCreateProposalForm())
	form := adminModel.top().Form
	form.Fields[0].Input.SetValue("Important ADR")
	form.Fields[3].Area.SetValue("Draft body with accidental token")
	drainCmd(t, adminModel, form.Submit(form.Values()))
	if adminModel.CurrentScreen() != ScreenForm {
		t.Fatalf("expected proposal form to remain open on secret-scan failure")
	}
	if adminModel.top().Form.Fields[0].Value() != "Important ADR" || !strings.Contains(adminModel.top().Form.Fields[3].Value(), "Draft body") {
		t.Fatalf("proposal draft was lost after secret-scan rejection")
	}

	// События SSE дедуплицируются по Seq и НЕ перехватывают фокус задачи.
	pressKey(t, adminModel, tea.KeyPressMsg{Code: tea.KeyEscape})
	pressKey(t, adminModel, tea.KeyPressMsg{Code: tea.KeyEscape})
	var taskID string
	for _, it := range adminModel.tasks {
		if it.WorkDir == task.WorkDir {
			taskID = it.ID
		}
	}
	drainCmd(t, adminModel, adminModel.openTaskScreen(taskID, TabSpec))
	ev := contracts.Event{Seq: 42, Kind: contracts.EventSpecUpdated, EntityID: "auth", Summary: "approved", CreatedAt: time.Now().UTC()}
	_, _ = adminModel.Update(sseEventMsg{event: ev})
	_, _ = adminModel.Update(sseEventMsg{event: ev}) // дубликат
	if len(adminModel.events) != 1 {
		t.Fatalf("expected SSE deduplication to keep 1 event, got %d", len(adminModel.events))
	}
	if adminModel.CurrentScreen() != ScreenTask || adminModel.top().TaskID != taskID {
		t.Fatalf("SSE event stole task focus")
	}
}

func TestResponsiveLightDarkControlsFormOwnershipMainWorktreeGuardAndNativeSelection(t *testing.T) {
	repo := initTestRepo(t)
	task := createTestTask(t, repo, "Responsive Task")

	m := New(Config{
		RepoDir:      repo,
		DisableSSE:   true,
		NoAutoDaemon: true,
	})
	defer m.Close()
	drainCmd(t, m, m.discover(nil))

	// Проверяем широкий (120) и узкий (60) режимы в темной и светлой темах с не зависящими от цвета индикаторами.
	for _, dark := range []bool{true, false} {
		m.dark = dark
		for _, w := range []int{120, 60} {
			_, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 22})
			screen, hits := m.RenderScreen()
			plain := ansi.Strip(screen)
			if !strings.Contains(plain, "[ОФЛАЙН]") || !strings.Contains(plain, "[Команды Ctrl+K]") {
				t.Fatalf("missing non-color toolbar cues at width=%d dark=%t:\n%s", w, dark, plain)
			}
			if !strings.Contains(plain, "> ") {
				t.Fatalf("missing non-color focus pointer '> ' at width=%d dark=%t:\n%s", w, dark, plain)
			}
			if len(hits) == 0 {
				t.Fatalf("expected mouse hit targets at width=%d", w)
			}
		}
	}

	// Переключатель нативного выделения текста (F9) корректно меняет View().MouseMode.
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected MouseModeCellMotion by default")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyF9})
	if !m.NativeSelectEnabled() || m.View().MouseMode != tea.MouseModeNone {
		t.Fatalf("expected F9 to enable native text selection (MouseModeNone)")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyF9})
	if m.NativeSelectEnabled() || m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected second F9 to restore mouse capture")
	}

	// Палитра команд возвращает фокус на исходный элемент по Esc; форма владеет буквальным вводом 'q', 'c', 'j', 'k'.
	m.top().FocusID = "new-task"
	pressKey(t, m, tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if m.CurrentScreen() != ScreenPalette {
		t.Fatalf("expected Ctrl+K to open palette")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.CurrentScreen() != ScreenHome || m.top().FocusID != "new-task" {
		t.Fatalf("expected Esc from palette to restore Home focus 'new-task', got %s/%s", m.CurrentScreen(), m.top().FocusID)
	}

	drainCmd(t, m, m.openNewTaskForm())
	for _, r := range []rune{'q', 'c', 'j', 'k'} {
		pressKey(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if m.CurrentScreen() != ScreenForm {
		t.Fatalf("literal keys in form should not quit or navigate away")
	}
	if got := m.top().Form.Fields[0].Value(); got != "qcjk" {
		t.Fatalf("expected literal form input 'qcjk', got %q", got)
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})

	// Удаление основного worktree заблокировано.
	var mainItem ctxclient.WorkspaceTaskItem
	for _, it := range m.tasks {
		if it.IsMain {
			mainItem = it
		}
	}
	mainItem.IsMain = true
	drainCmd(t, m, m.openRemoveWorktreeForm(mainItem))
	if m.CurrentScreen() == ScreenForm || !strings.Contains(m.activeNotice(), "Нельзя удалить основной git worktree") {
		t.Fatalf("main worktree removal must be blocked, got screen=%s notice=%q", m.CurrentScreen(), m.activeNotice())
	}

	// Удаление связанного worktree требует явного подтверждения перед удалением.
	var linkedItem ctxclient.WorkspaceTaskItem
	for _, it := range m.tasks {
		if it.WorkDir == task.WorkDir {
			linkedItem = it
		}
	}
	drainCmd(t, m, m.openRemoveWorktreeForm(linkedItem))
	if m.CurrentScreen() != ScreenForm {
		t.Fatalf("linked worktree removal must open explicit confirmation form")
	}
	if _, err := os.Stat(task.WorkDir); err != nil {
		t.Fatalf("worktree removed before confirmation: %v", err)
	}
}

// TestRussianLocalizationChromeAndDialogs проверяет сценарий OpenSpec operator-tui:
// русскоязычный интерфейс Go Task Workbench при сохранении технических идентификаторов,
// git-команд, путей файлов и горячих клавиш.
func TestRussianLocalizationChromeAndDialogs(t *testing.T) {
	repo := initTestRepo(t)
	task := createTestTask(t, repo, "Локализация стенда")

	m := New(Config{
		RepoDir:      repo,
		DisableSSE:   true,
		NoAutoDaemon: true,
	})
	defer m.Close()
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	drainCmd(t, m, m.discover(nil))

	var taskID string
	for _, it := range m.tasks {
		if it.WorkDir == task.WorkDir {
			taskID = it.ID
			break
		}
	}
	if taskID == "" {
		t.Fatal("тестовая задача не обнаружена")
	}

	// 1. Домашний экран: русские заголовки, кнопки, предпросмотр и сохраненные горячие клавиши.
	homeView := strippedView(m)
	for _, want := range []string{
		"[ОФЛАЙН]",
		"[Команда]",
		"[Система]",
		"[Команды Ctrl+K]",
		"Задачи (",
		"[Новая задача]",
		"Предпросмотр:",
		"Репозиторий:",
		"Ветка:",
		"Up/Down предпросмотр",
		"F9 выделение",
	} {
		if !strings.Contains(homeView, want) {
			t.Fatalf("домашний экран не содержит %q:\n%s", want, homeView)
		}
	}

	// 2. Карточка задачи (вкладка "Спецификация и задачи" и вкладка "Файлы и проверки").
	drainCmd(t, m, m.openTaskScreen(taskID, TabSpec))
	specView := strippedView(m)
	for _, want := range []string{
		"[Назад Esc]",
		"[Спецификация] -> Утверждение -> Реализация -> Проверка -> Ревью -> Архив",
		"[Спецификация и задачи]",
		"Файлы и проверки",
		"Документы:",
		"[Проверить изменение]",
		"[Сменить фазу]",
		"[Архивировать изменение]",
		"Чек-лист (",
	} {
		if !strings.Contains(specView, want) {
			t.Fatalf("карточка задачи (Спецификация и задачи) не содержит %q:\n%s", want, specView)
		}
	}

	drainCmd(t, m, m.openTaskScreen(taskID, TabFiles))
	filesView := strippedView(m)
	for _, want := range []string{
		"[Файлы и проверки]",
		"[Полный diff]",
		"[Зафиксировать изменения]",
		"[Предпросмотр слияния]",
		"Git status (файлов:",
		"Проверки и верификация:",
		".harness/checks.json",
	} {
		if !strings.Contains(filesView, want) {
			t.Fatalf("карточка задачи (Файлы и проверки) не содержит %q:\n%s", want, filesView)
		}
	}

	// 3. Палитра команд: русские названия команд и поиск по ключевым словам.
	pressKey(t, m, tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	paletteView := strippedView(m)
	for _, want := range []string{
		"Палитра команд",
		"Новая задача",
		"Команда: Спецификации",
		"Система: Состояние",
		"Ввод фильтр",
		"Esc назад",
	} {
		if !strings.Contains(paletteView, want) {
			t.Fatalf("палитра команд не содержит %q:\n%s", want, paletteView)
		}
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})

	// 4. Диалог подтверждения архивации и окно выбора локального клиента.
	origin := OriginFromItem(m.entries[taskID].Item)
	drainCmd(t, m, m.openArchiveConfirm(origin))
	confirmView := strippedView(m)
	for _, want := range []string{
		"Архивация изменения OpenSpec",
		"openspec/specs/",
		"[Архивировать изменение]",
		"Enter отправить",
		"Esc отмена",
	} {
		if !strings.Contains(confirmView, want) {
			t.Fatalf("диалог подтверждения архивации не содержит %q:\n%s", want, confirmView)
		}
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})

	drainCmd(t, m, m.openChooser(origin))
	chooserView := strippedView(m)
	for _, want := range []string{
		"Запуск локального интерактивного клиента",
		"Поддерживаемые локальные клиенты:",
		"Codex",
		"Antigravity (agy)",
		"Pi Go (pi-go)",
		"Up/Down клиент",
	} {
		if !strings.Contains(chooserView, want) {
			t.Fatalf("окно выбора клиента не содержит %q:\n%s", want, chooserView)
		}
	}
}
