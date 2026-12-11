package inlinehelper

import (
	"encoding/json"
	"errors"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	dir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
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

func keyMsg(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: code, Text: string(code)})
}

func specialKey(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: code})
}

func TestInlineHelperNoAltScreenQuickActionsAndNativeHandoff(t *testing.T) {
	repo := initTestRepo(t)
	var approvedSHA string
	var syncCalls int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"status":"ok","postgres_ok":true,"openviking_ok":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/proposals":
			if approvedSHA != "" {
				_, _ = w.Write([]byte(`{"proposals":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"proposals":[{"id":"p1111111-2222-3333-4444-555566667777","kind":"decision","title":"Inline helper decision","status":"pending","blob_sha256":"sha-inline-1","body_text":"Use inline helper"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/proposals/p1111111-2222-3333-4444-555566667777/approve":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			approvedSHA, _ = body["expected_sha256"].(string)
			_, _ = w.Write([]byte(`{"id":"p1111111-2222-3333-4444-555566667777","kind":"decision","title":"Inline helper decision","status":"approved","blob_sha256":"sha-inline-1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/specs":
			_, _ = w.Write([]byte(`{"specs":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sources/sync":
			syncCalls++
			_, _ = w.Write([]byte(`{"queued":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/context/pack":
			_, _ = w.Write([]byte(`{"materials":[],"total_bytes":0}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/search":
			_, _ = w.Write([]byte(`{"hits":[{"zone":"confirmed","title":"Guide","viking_uri":"viking://resources/git/demo/README.md","snippet":"Compact inline hit"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	stateDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	if err := spool.WritePendingMarker(harness.PendingActionMarker{
		ActionID:     "act-inline-unlock",
		SessionID:    "sess-inline-unlock",
		WorktreeRoot: repo,
		ActorID:      "dev",
		AgentKind:    "codex",
		Phase:        contracts.PhaseSpec,
		ToolName:     "apply_patch",
		HookEvent:    "pre_tool",
	}); err != nil {
		t.Fatalf("WritePendingMarker: %v", err)
	}
	if _, err := spool.SaveUnlockNote("Агент проверил worktree: git чистый", "codex"); err != nil {
		t.Fatalf("SaveUnlockNote: %v", err)
	}

	m := New(Config{
		WorkDir:         repo,
		DefaultAgent:    "pigo",
		ControlPlaneURL: srv.URL,
		StateDir:        stateDir,
		Client:          ctxclient.New(srv.URL, "dev-token"),
	})

	// 1. В состоянии загрузки виджет отдает AltScreen=true, ProgressBarIndeterminate и ProgramStateWorking.
	busyView := m.View()
	if !busyView.AltScreen {
		t.Fatalf("expected AltScreen=true while busy")
	}
	if busyView.ProgressBar == nil || busyView.ProgressBar.State != tea.ProgressBarIndeterminate {
		t.Fatalf("expected ProgressBarIndeterminate while busy, got %+v", busyView.ProgressBar)
	}
	if busyView.ProgramStatus == nil || busyView.ProgramStatus.State != tea.ProgramStateWorking {
		t.Fatalf("expected ProgramStateWorking while busy, got %+v", busyView.ProgramStatus)
	}

	// Загружаем снимок состояния напрямую и проверяем реакцию на BackgroundColorMsg (светлый фон).
	_, _ = m.Update(m.loadSnapshotCmd()())
	_, _ = m.Update(tea.BackgroundColorMsg{Color: color.White})
	if m.hasDark || m.theme.HasDark {
		t.Fatalf("expected light theme after white BackgroundColorMsg, got hasDark=%v", m.hasDark)
	}

	v := m.View()
	if !v.AltScreen {
		t.Fatalf("expected full-screen AltScreen=true, got false")
	}
	if v.ProgramStatus == nil || v.ProgramStatus.State != tea.ProgramStateIdle {
		t.Fatalf("expected ProgramStateIdle when waiting, got %+v", v.ProgramStatus)
	}
	if !strings.Contains(v.Content, "Hub: OK") || !strings.Contains(v.Content, "Запустить агента [pigo]") || !strings.Contains(v.Content, "Снять блокировку аудита (1)") {
		t.Fatalf("unexpected initial inline view:\n%s", v.Content)
	}

	// Снятие блокировки аудита прямо из inline helper (с отображением пояснения агента).
	_, _ = m.executeMenuAction("unlock")
	if m.mode != modeUnlock {
		t.Fatalf("expected modeUnlock, got %v", m.mode)
	}
	unlockView := m.View()
	if !strings.Contains(unlockView.Content, "Пояснение агента:") || !strings.Contains(unlockView.Content, "git чистый") {
		t.Fatalf("expected agent unlock note in modeUnlock view:\n%s", unlockView.Content)
	}
	_, unlockBatch := m.Update(keyMsg('u'))
	if unlockBatch == nil {
		t.Fatal("expected unlock cmd")
	}
	// Выполняем reconcile напрямую и обновляем снимок.
	if err := spool.ReconcileAuditGap("", "dev", "test unlock"); err != nil {
		t.Fatalf("ReconcileAuditGap: %v", err)
	}
	m.busy = false
	m.mode = modeMenu
	_, _ = m.Update(m.loadSnapshotCmd()())
	if len(m.unresolvedMarkers) != 0 {
		t.Fatalf("expected 0 unresolved markers after unlock, got %d", len(m.unresolvedMarkers))
	}

	// Переключение полной справки по '?'.
	_, _ = m.Update(keyMsg('?'))
	if !m.help.ShowAll {
		t.Fatalf("expected help.ShowAll=true after '?'")
	}
	_, _ = m.Update(keyMsg('?'))

	// Нативный курсор v.Cursor выставляется в режиме ввода (modeStart / modeSearch).
	_, _ = m.executeMenuAction("search")
	searchView := m.View()
	if searchView.Cursor == nil {
		t.Fatalf("expected real native View.Cursor in modeSearch, got nil")
	}
	_, _ = m.Update(specialKey(tea.KeyEsc))

	// 2. Tab переключает агента pigo -> codex -> agy.
	_, _ = m.Update(specialKey(tea.KeyTab))
	if m.agent != "codex" {
		t.Fatalf("expected agent=codex after Tab, got %q", m.agent)
	}

	// 3. Быстрое действие: Утвердить предложение (glamour + viewport) -> возврат в меню (не выход!).
	_, _ = m.executeMenuAction("approve")
	if m.mode != modeApproveList {
		t.Fatalf("expected modeApproveList, got %v", m.mode)
	}
	_, _ = m.Update(specialKey(tea.KeyEnter))
	if m.mode != modeApproveDetail {
		t.Fatalf("expected modeApproveDetail, got %v", m.mode)
	}
	detailView := m.View()
	if !strings.Contains(detailView.Content, "прокрутка") {
		t.Fatalf("expected viewport scroll indicator in approve detail view:\n%s", detailView.Content)
	}
	_, _ = m.Update(specialKey(tea.KeyDown))
	_, approveBatchCmd := m.Update(keyMsg('a'))
	if approveBatchCmd == nil {
		t.Fatal("expected approve cmd")
	}
	_, followCmd := m.Update(m.approveItemCmd(reviewItem{ID: "p1111111-2222-3333-4444-555566667777", SHA: "sha-inline-1"})())
	if approvedSHA != "sha-inline-1" {
		t.Fatalf("expected approved expected_sha256=sha-inline-1, got %q", approvedSHA)
	}
	if m.quitting || m.mode != modeMenu {
		t.Fatalf("expected inline helper to stay open in modeMenu after approve, quitting=%v mode=%v", m.quitting, m.mode)
	}
	if followCmd == nil {
		t.Fatalf("expected follow-up batch cmd (tea.Println + refresh)")
	}
	_, _ = m.Update(m.loadSnapshotCmd()())

	// 4. Быстрое действие: Sync -> остается в меню и возвращает команду scrollback/refresh.
	_, syncBatch := m.executeMenuAction("sync")
	if syncBatch == nil {
		t.Fatal("expected sync cmd")
	}
	_, afterSyncCmd := m.Update(m.syncCmd()())
	if syncCalls != 1 {
		t.Fatalf("expected 1 sync call, got %d", syncCalls)
	}
	if m.quitting || m.mode != modeMenu || afterSyncCmd == nil {
		t.Fatalf("expected helper to remain in menu after sync with tea.Println+refresh, quitting=%v mode=%v", m.quitting, m.mode)
	}
	_, _ = m.Update(m.loadSnapshotCmd()())

	// 5. Пункт "web" удален из inline-помощника (взамен используются прямые ссылки на action-pages).
	for _, a := range m.menuActions() {
		if a.ID == "web" {
			t.Fatalf("expected legacy web menu item removed, got %+v", a)
		}
	}

	// 6. Запуск агента -> чистый выход с Result.LaunchAgent=true и правильным агентом/workDir.
	_, quitCmd := m.executeMenuAction("launch")
	if quitCmd == nil || !m.quitting {
		t.Fatalf("expected quit on agent launch")
	}
	res := m.Result()
	if !res.LaunchAgent || res.Agent != "codex" || res.WorkDir != m.workDir {
		t.Fatalf("unexpected launch result: %+v", res)
	}
	exitView := m.View()
	if exitView.AltScreen || !strings.Contains(exitView.Content, "Запуск codex") {
		t.Fatalf("unexpected exit handoff view: alt=%v content=%q", exitView.AltScreen, exitView.Content)
	}
	if exitView.ProgramStatus == nil || exitView.ProgramStatus.State != tea.ProgramStateDone {
		t.Fatalf("expected ProgramStateDone on exit, got %+v", exitView.ProgramStatus)
	}
}

func TestInlineHelperNonTTYReturnsErrNoTTY(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	_, err = Run(Config{WorkDir: t.TempDir()}, r, w)
	if !errors.Is(err, ErrNoTTY) {
		t.Fatalf("expected ErrNoTTY on non-TTY pipes, got %v", err)
	}
}

func TestInlineHelperDoctorActionHintsAndWaveHeader(t *testing.T) {
	repo := initTestRepo(t)
	const secretToken = "inline-doctor-secret-token-xyz"
	t.Setenv("CONTROL_PLANE_TOKEN", secretToken)
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))

	// Добавляем два активных изменения с пересечением owned_paths, чтобы проверить индикатор волн в шапке.
	for _, spec := range []struct {
		slug string
		path string
	}{
		{slug: "wave-alpha", path: "cmd/ctx/main.go"},
		{slug: "wave-beta", path: "cmd/ctx/main.go"},
	} {
		chDir := filepath.Join(repo, "openspec", "changes", spec.slug)
		if err := os.MkdirAll(chDir, 0o755); err != nil {
			t.Fatal(err)
		}
		prop := "---\nwave: 1\ndepends_on: []\nowned_paths:\n  - " + spec.path + "\n---\n\n# " + spec.slug + "\n"
		if err := os.WriteFile(filepath.Join(chDir, "proposal.md"), []byte(prop), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"status":"ok","postgres_ok":true,"openviking_ok":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			if r.Header.Get("Authorization") != "Bearer "+secretToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"id":"dev-1","name":"Developer 1","role":"member"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/proposals":
			_, _ = w.Write([]byte(`{"proposals":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/specs":
			_, _ = w.Write([]byte(`{"specs":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	stateDir := t.TempDir()
	m := New(Config{
		WorkDir:         repo,
		DefaultAgent:    "agy",
		ControlPlaneURL: srv.URL,
		SockPath:        filepath.Join(t.TempDir(), "missing.sock"),
		StateDir:        stateDir,
		Client:          ctxclient.New(srv.URL, secretToken),
	})

	_, _ = m.Update(m.loadSnapshotCmd()())
	v := m.View()
	for _, want := range []string{
		"Диагностика среды",
		"ctx doctor",
		"волн: 2",
		"конфликтов путей: 1",
	} {
		if !strings.Contains(v.Content, want) {
			t.Fatalf("expected %q in inline menu view:\n%s", want, v.Content)
		}
	}
	if strings.Contains(v.Content, "Команды: ctx open") {
		t.Fatalf("expected duplicate static command line removed from inline menu view:\n%s", v.Content)
	}
	if strings.Contains(v.Content, secretToken) {
		t.Fatalf("raw token leaked into inline menu view")
	}
	for _, a := range m.menuActions() {
		if a.ID == "web" {
			t.Fatalf("legacy web menu item must not exist")
		}
	}

	// Запускаем действие doctor и проверяем read-only сводку без утечки токена и без создания audit_spool/.
	_, docBatch := m.executeMenuAction("doctor")
	if docBatch == nil {
		t.Fatal("expected doctor batch cmd")
	}
	msg := m.doctorCmd()()
	done, ok := msg.(actionDoneMsg)
	if !ok {
		t.Fatalf("expected actionDoneMsg from doctorCmd, got %T", msg)
	}
	joined := done.notice + "\n" + strings.Join(done.detail, "\n")
	for _, want := range []string{"control_plane", "auth", "env:CONTROL_PLANE_TOKEN", "audit_spool"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in doctor output:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, secretToken) {
		t.Fatalf("raw token leaked into doctor output:\n%s", joined)
	}
	_, follow := m.Update(done)
	if m.quitting || m.mode != modeMenu || follow == nil {
		t.Fatalf("expected inline helper to remain in modeMenu after doctor, quitting=%v mode=%v follow=%v", m.quitting, m.mode, follow != nil)
	}
	// Повторная загрузка снимка после doctor не должна создавать каталог audit_spool/ на диске.
	_, _ = m.Update(m.loadSnapshotCmd()())
	if _, err := os.Stat(filepath.Join(stateDir, "audit_spool")); !os.IsNotExist(err) {
		t.Fatalf("expected strictly read-only snapshot/doctor without creating audit_spool/, stat err=%v", err)
	}

	// Проверяем передачу ExplicitToken (--token) в doctorCmd() с источником flag без утечки токена.
	const flagToken = "inline-explicit-flag-token-999"
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	flagSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"status":"ok","postgres_ok":true,"openviking_ok":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			if r.Header.Get("Authorization") != "Bearer "+flagToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"id":"admin-1","name":"Admin","role":"admin"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer flagSrv.Close()
	mFlag := New(Config{
		WorkDir:         repo,
		DefaultAgent:    "agy",
		ControlPlaneURL: flagSrv.URL,
		ExplicitToken:   flagToken,
		SockPath:        filepath.Join(t.TempDir(), "missing.sock"),
		StateDir:        t.TempDir(),
		Client:          ctxclient.New(flagSrv.URL, flagToken),
	})
	flagDone, ok := mFlag.doctorCmd()().(actionDoneMsg)
	if !ok {
		t.Fatalf("expected actionDoneMsg from explicit-token doctorCmd")
	}
	flagJoined := flagDone.notice + "\n" + strings.Join(flagDone.detail, "\n")
	if !strings.Contains(flagJoined, "источник токена: flag") || !strings.Contains(flagJoined, "role=admin") {
		t.Fatalf("expected flag token source and admin role in doctor output:\n%s", flagJoined)
	}
	if strings.Contains(flagJoined, flagToken) {
		t.Fatalf("explicit flag token leaked into doctor output:\n%s", flagJoined)
	}

	// Проверяем отображение циклов WavePlan и отсутствие недостижимого префикса "10." при 10 пунктах меню.
	m10 := New(Config{WorkDir: repo, DefaultAgent: "agy"})
	m10.busy = false
	m10.width = 64
	m10.unresolvedMarkers = []harness.PendingActionMarker{{ActionID: "mk-1"}}
	m10.reviewItems = []reviewItem{{ID: "p-1", ShortID: "p-1", Title: "Proposal"}}
	m10.brief = &ctxclient.BriefSummary{
		Branch:          "feat/demo",
		Phase:           "implement",
		ActiveChanges:   []ctxclient.BriefChangeSummary{{Name: "demo", TotalTasks: 2, DoneTasks: 1}},
		LinkedWorktrees: []ctxclient.BriefWorktreeSummary{{Branch: "feat/other", Phase: "spec"}},
		NextStep:        ctxclient.NextStep{ID: ctxclient.NextStepRunChecks, Title: "Проверить", CLICommand: "ctx check", ChangeName: "demo"},
		ControlPlane:    ctxclient.BriefControlPlaneSummary{Reachable: true},
		WavePlan: &openspec.WavePlanReport{
			Waves:  []openspec.WaveNodeReport{{Change: "a"}, {Change: "b"}},
			Cycles: [][]string{{"a", "b", "a"}},
		},
	}
	if got := len(m10.menuActions()); got != 9 {
		t.Fatalf("expected at most 9 menu actions when all conditional items are active, got %d", got)
	}
	v10 := m10.View()
	if !strings.Contains(v10.Content, "циклов: 1") {
		t.Fatalf("expected WavePlan cycles warning in header:\n%s", v10.Content)
	}
	if strings.Contains(v10.Content, "10. ") {
		t.Fatalf("expected no unreachable '10.' shortcut prefix in menu:\n%s", v10.Content)
	}
}

func TestThemeFiveColorSemanticPalette(t *testing.T) {
	light := NewTheme(false)
	dark := NewTheme(true)
	if light.HasDark || !dark.HasDark {
		t.Fatalf("unexpected HasDark flags: light=%v dark=%v", light.HasDark, dark.HasDark)
	}
	if light.Brand.GetForeground() == dark.Brand.GetForeground() {
		t.Fatalf("expected distinct Brand foreground for light and dark themes")
	}
	if light.Brand.GetForeground() != light.Cursor.GetForeground() || light.Brand.GetForeground() != light.Spinner.GetForeground() {
		t.Fatalf("expected Brand, Cursor, and Spinner to share Terracotta accent in light theme")
	}
	if dark.Brand.GetForeground() != dark.Cursor.GetForeground() || dark.Brand.GetForeground() != dark.Spinner.GetForeground() {
		t.Fatalf("expected Brand, Cursor, and Spinner to share Terracotta accent in dark theme")
	}
	if light.OK.GetForeground() == light.Warn.GetForeground() || light.Warn.GetForeground() == light.Err.GetForeground() {
		t.Fatalf("expected distinct semantic colors for OK, Warn, and Err")
	}
}

func TestRussianLayoutHotkeysAndInputPreservation(t *testing.T) {
	cases := map[string]string{
		"й": "q", "о": "j", "л": "k", "к": "r",
		"а": "f", "ф": "a", "н": "y", "ч": "x",
		"г": "u", "щ": "o", ",": "?",
	}
	for ru, want := range cases {
		if got := normalizeNavKey(ru); got != want {
			t.Fatalf("normalizeNavKey(%q) = %q, want %q", ru, got, want)
		}
	}

	m := New(Config{WorkDir: t.TempDir(), DefaultAgent: "pigo"})
	m.busy = false
	m.brief = &ctxclient.BriefSummary{Branch: "main", Phase: "spec"}

	// Навигация русской раскладкой в modeMenu: 'о' (j) вниз, 'л' (k) вверх, ',' (?) справка.
	_, _ = m.Update(keyMsg('о'))
	if m.cursor != 1 {
		t.Fatalf("expected cursor=1 after Russian 'о' (j), got %d", m.cursor)
	}
	_, _ = m.Update(keyMsg('л'))
	if m.cursor != 0 {
		t.Fatalf("expected cursor=0 after Russian 'л' (k), got %d", m.cursor)
	}
	_, _ = m.Update(keyMsg(','))
	if !m.help.ShowAll {
		t.Fatalf("expected help.ShowAll=true after Russian ',' (?)")
	}

	// В режиме ввода (modeSearch) русские символы НЕ должны подменяться.
	_, _ = m.executeMenuAction("search")
	_, _ = m.Update(keyMsg('о'))
	_, _ = m.Update(keyMsg('й'))
	if got := m.searchInput.Value(); got != "ой" {
		t.Fatalf("expected Russian text preserved in modeSearch, got %q", got)
	}
	_, _ = m.Update(specialKey(tea.KeyEsc))

	// В modeStart русские символы также не должны подменяться.
	_, _ = m.executeMenuAction("start")
	_, _ = m.Update(keyMsg('ф'))
	_, _ = m.Update(keyMsg('к'))
	if got := m.slugInput.Value(); got != "фк" {
		t.Fatalf("expected Russian text preserved in modeStart, got %q", got)
	}
}

func TestFastTriageAndCanonicalLinks(t *testing.T) {
	var approvedID, rejectedID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/proposals/prop-1/approve":
			approvedID = "prop-1"
			_, _ = w.Write([]byte(`{"id":"prop-1","kind":"decision","title":"First","status":"approved","blob_sha256":"sha-1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/proposals/prop-2/reject":
			rejectedID = "prop-2"
			_, _ = w.Write([]byte(`{"id":"prop-2","kind":"decision","title":"Second","status":"rejected","blob_sha256":"sha-2"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	m := New(Config{
		WorkDir:         t.TempDir(),
		ControlPlaneURL: srv.URL,
		Client:          ctxclient.New(srv.URL, "tok"),
	})
	m.busy = false
	m.mode = modeApproveList
	m.reviewItems = []reviewItem{
		{ID: "prop-1", ShortID: "prop-1", Kind: "decision", Title: "First", SHA: "sha-1"},
		{ID: "prop-2", ShortID: "prop-2", Kind: "decision", Title: "Second", SHA: "sha-2"},
	}

	// Проверяем канонические URL.
	for _, path := range []string{"/proposals/prop-1", "/specs/demo-spec", "/tasks/t-1", "/pages/pg-1", "/timeline"} {
		if got := m.canonicalURL(path); got != srv.URL+path {
			t.Fatalf("canonicalURL(%q) = %q, want %q", path, got, srv.URL+path)
		}
	}

	// Быстрый approve ('ф' -> 'a') прямо из modeApproveList -> фокус остается в modeApproveList (остался prop-2).
	_, cmd := m.Update(keyMsg('ф'))
	if cmd == nil {
		t.Fatal("expected approve cmd from modeApproveList")
	}
	msg1 := m.approveItemCmd(m.reviewItems[0])()
	done1, ok := msg1.(actionDoneMsg)
	if !ok {
		t.Fatalf("expected actionDoneMsg, got %T", msg1)
	}
	if !strings.Contains(strings.Join(done1.detail, "\n"), srv.URL+"/proposals/prop-1") {
		t.Fatalf("expected canonical proposal URL in approve detail, got %v", done1.detail)
	}
	_, _ = m.Update(done1)
	if approvedID != "prop-1" {
		t.Fatalf("expected prop-1 approved, got %q", approvedID)
	}
	if m.mode != modeApproveList || len(m.reviewItems) != 1 || m.reviewItems[0].ID != "prop-2" {
		t.Fatalf("expected focus to remain in modeApproveList with prop-2, mode=%v items=%+v", m.mode, m.reviewItems)
	}

	// Быстрый reject ('к' -> 'r') для последнего элемента -> возврат в modeMenu.
	m.busy = false
	_, rCmd := m.Update(keyMsg('к'))
	if rCmd == nil {
		t.Fatal("expected reject cmd from modeApproveList")
	}
	msg2 := m.rejectProposalCmd(m.reviewItems[0])()
	_, _ = m.Update(msg2)
	if rejectedID != "prop-2" {
		t.Fatalf("expected prop-2 rejected, got %q", rejectedID)
	}
	if m.mode != modeMenu || len(m.reviewItems) != 0 {
		t.Fatalf("expected return to modeMenu after last item triaged, mode=%v items=%d", m.mode, len(m.reviewItems))
	}
}

func TestHeaderDiscoveryAgentsAndCheckpoints(t *testing.T) {
	m := New(Config{WorkDir: t.TempDir()})
	m.busy = false
	m.brief = &ctxclient.BriefSummary{
		Branch:         "feat/demo",
		Phase:          "implement",
		ControlPlane:   ctxclient.BriefControlPlaneSummary{Reachable: true, OpenInboxCount: 2},
		DiscoveryState: &openspec.DiscoveryState{Status: openspec.DiscoveryStatusNeedsDiscovery},
		ActiveLeases: []ctxclient.BriefLeaseSummary{
			{WorktreeKey: "repo/feat/a", ActorID: "dev", AgentKind: "codex", WaitingPageID: "pg-1"},
			{WorktreeKey: "repo/feat/b", ActorID: "dev", AgentKind: "pigo"},
		},
	}
	v := m.View()
	for _, want := range []string{"анализ репо: требуется", "агентов: 2", "чекпоинтов: 2"} {
		if !strings.Contains(v.Content, want) {
			t.Fatalf("expected %q in header:\n%s", want, v.Content)
		}
	}

	m.brief.DiscoveryState = &openspec.DiscoveryState{Status: openspec.DiscoveryStatusPartial}
	v2 := m.View()
	if !strings.Contains(v2.Content, "анализ репо: частично") {
		t.Fatalf("expected partial discovery indicator in header:\n%s", v2.Content)
	}
}

func TestGuidedRolloutStagesAndZeroNoiseWhenReady(t *testing.T) {
	// Этап 1: Hub не подключен -> активен Hub, подсказка ctx setup / ctx doctor.
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	uninitDir := t.TempDir()
	gitInit := exec.Command("git", "init", "-b", "main")
	gitInit.Dir = uninitDir
	gitInit.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := gitInit.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, string(out))
	}
	m := New(Config{WorkDir: uninitDir})
	m.busy = false
	m.brief = &ctxclient.BriefSummary{
		Branch:       "main",
		Phase:        "specify",
		ControlPlane: ctxclient.BriefControlPlaneSummary{Reachable: false},
	}
	if got := m.rolloutState().Stage; got != rolloutNeedHub {
		t.Fatalf("expected rolloutNeedHub, got %v", got)
	}
	v1 := m.View().Content
	for _, want := range []string{"Внедрение:", "[→] Hub", "[ ] Init", "[ ] Discovery", "ctx setup --url ... --token-stdin"} {
		if !strings.Contains(v1, want) {
			t.Fatalf("stage 1 view missing %q:\n%s", want, v1)
		}
	}
	actions1 := m.menuActions()
	if len(actions1) == 0 || actions1[0].ID != "rollout_hub" {
		t.Fatalf("expected first action rollout_hub, got %+v", actions1)
	}
	if len(actions1) > 9 {
		t.Fatalf("expected at most 9 actions, got %d", len(actions1))
	}

	// Этап 2: Hub подключен, но репозиторий не инициализирован -> активен Init, первый пункт ctx init.
	m.brief.ControlPlane.Reachable = true
	if got := m.rolloutState().Stage; got != rolloutNeedInit {
		t.Fatalf("expected rolloutNeedInit, got %v", got)
	}
	v2 := m.View().Content
	for _, want := range []string{"Внедрение:", "[✓] Hub", "[→] Init", "[ ] Discovery", "Инициализировать репозиторий (ctx init)"} {
		if !strings.Contains(v2, want) {
			t.Fatalf("stage 2 view missing %q:\n%s", want, v2)
		}
	}
	actions2 := m.menuActions()
	if len(actions2) == 0 || actions2[0].ID != "rollout_init" {
		t.Fatalf("expected first action rollout_init, got %+v", actions2)
	}

	// Выполнение ctx init прямо из TUI создает .agents/hooks.json и .codex/hooks.json.
	initMsg := m.initRepoCmd()()
	doneInit, ok := initMsg.(actionDoneMsg)
	if !ok || doneInit.isErr {
		t.Fatalf("expected successful initRepoCmd, got %+v", initMsg)
	}
	if _, err := os.Stat(filepath.Join(uninitDir, ".agents", "hooks.json")); err != nil {
		t.Fatalf("expected .agents/hooks.json to be created: %v", err)
	}

	// Этап 3: Репозиторий инициализирован, но требуется Brownfield Discovery.
	if err := os.WriteFile(filepath.Join(uninitDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.brief.DiscoveryState = &openspec.DiscoveryState{
		Status:           openspec.DiscoveryStatusNeedsDiscovery,
		MissingArtifacts: []string{"AGENTS.md", "docs/architecture.yaml"},
	}
	if got := m.rolloutState().Stage; got != rolloutNeedDiscovery {
		t.Fatalf("expected rolloutNeedDiscovery, got %v", got)
	}
	v3 := m.View().Content
	for _, want := range []string{"Внедрение:", "[✓] Hub", "[✓] Init", "[→] Discovery", "Проанализировать репозиторий (ctx agent discover)"} {
		if !strings.Contains(v3, want) {
			t.Fatalf("stage 3 view missing %q:\n%s", want, v3)
		}
	}
	actions3 := m.menuActions()
	if len(actions3) == 0 || actions3[0].ID != "rollout_discover" {
		t.Fatalf("expected first action rollout_discover, got %+v", actions3)
	}

	// Выполнение Brownfield Discovery прямо из TUI возвращает компактный отчет.
	discMsg := m.discoverRepoCmd()()
	doneDisc, ok := discMsg.(actionDoneMsg)
	if !ok || doneDisc.isErr {
		t.Fatalf("expected successful discoverRepoCmd, got %+v", discMsg)
	}
	if !strings.Contains(doneDisc.notice, "Brownfield Discovery:") {
		t.Fatalf("expected discovery summary notice, got %q", doneDisc.notice)
	}

	// Также проверяем partial как незавершенный Discovery.
	m.brief.DiscoveryState.Status = openspec.DiscoveryStatusPartial
	if got := m.rolloutState().Stage; got != rolloutNeedDiscovery {
		t.Fatalf("expected rolloutNeedDiscovery for partial, got %v", got)
	}

	// Этап 4: Все 3 шага пройдены -> баннер внедрения скрыт (zero noise).
	m.brief.DiscoveryState.Status = openspec.DiscoveryStatusComplete
	if got := m.rolloutState().Stage; got != rolloutReady {
		t.Fatalf("expected rolloutReady, got %v", got)
	}
	v4 := m.View().Content
	if strings.Contains(v4, "Внедрение:") {
		t.Fatalf("expected rollout indicator to be hidden when ready (zero noise), got:\n%s", v4)
	}
	for _, act := range m.menuActions() {
		if strings.HasPrefix(act.ID, "rollout_") {
			t.Fatalf("expected no rollout menu actions when ready, got %+v", act)
		}
	}
}

func TestAltScreenDynamicHeightAndCleanMarkdown(t *testing.T) {
	m := New(Config{WorkDir: t.TempDir()})
	m.busy = false
	m.brief = &ctxclient.BriefSummary{
		Branch: "main",
		Phase:  "spec",
		ControlPlane: ctxclient.BriefControlPlaneSummary{
			Reachable: true,
		},
	}

	var bodyLines []string
	bodyLines = append(bodyLines, "## Раздел архитектуры", "", "### Подраздел деталей", "")
	for i := 1; i <= 30; i++ {
		bodyLines = append(bodyLines, "Строка описания спецификации для проверки динамической высоты viewport и прокрутки.")
	}
	mdBody := strings.Join(bodyLines, "\n")

	m.reviewItems = []reviewItem{
		{
			ID:      "p-12345678",
			ShortID: "p-123456",
			Kind:    "decision",
			Title:   "Полноэкранный просмотр",
			SHA:     "abcdef1234567890",
			Body:    mdBody,
		},
	}

	// 1. Ресайз до 120x42 в режиме меню: AltScreen=true, высота View ровно 42 строки.
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 42})
	vMenu := m.View()
	if !vMenu.AltScreen {
		t.Fatalf("expected AltScreen=true")
	}
	if got := countRenderedLines(vMenu.Content); got != 42 {
		t.Fatalf("expected menu view height 42, got %d", got)
	}

	// 2. Открываем modeApproveDetail и проверяем, что viewport растянулся на всю доступную высоту (> 25 строк).
	m.mode = modeApproveDetail
	m.selectedRev = &m.reviewItems[0]
	m.refreshPreviewViewport()

	if m.previewVP.Height() <= 25 {
		t.Fatalf("expected dynamic preview viewport height > 25 on 42-line terminal, got %d", m.previewVP.Height())
	}
	vDetail := m.View()
	if !vDetail.AltScreen {
		t.Fatalf("expected AltScreen=true in detail view")
	}
	if got := countRenderedLines(vDetail.Content); got != 42 {
		t.Fatalf("expected detail view height 42, got %d", got)
	}

	// 3. Ресайз до 100x28: viewport пересчитывается и View снова ровно 28 строк.
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 28})
	if got := countRenderedLines(m.View().Content); got != 28 {
		t.Fatalf("expected detail view height 28 after resize, got %d", got)
	}
	if m.previewVP.Height() >= 25 || m.previewVP.Height() < 15 {
		t.Fatalf("expected resized viewport height between 15 and 24, got %d", m.previewVP.Height())
	}

	// 4. Проверяем RenderMarkdown: нет сырых маркеров ## / ###, но текст заголовков сохранен.
	rendered := RenderMarkdown("## Раздел архитектуры\n\n### Подраздел деталей\n\nОбычный текст.", 80, true)
	if strings.Contains(rendered, "##") || strings.Contains(rendered, "###") {
		t.Fatalf("expected RenderMarkdown to strip raw ## / ### markers, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "Раздел") || !strings.Contains(rendered, "Подраздел") {
		t.Fatalf("expected RenderMarkdown to keep heading text, got:\n%s", rendered)
	}
}

func TestSDD101Wave3_TUICanonicalURLsAndLegacyFallback(t *testing.T) {
	m := Model{
		cfg: Config{
			ControlPlaneURL: "https://ctx.internal/",
		},
	}

	cases := []struct {
		name string
		item reviewItem
		want string
	}{
		{
			name: "api web_url takes precedence",
			item: reviewItem{
				IsSpec: true,
				ID:     "checkout-api",
				WebURL: "/payments/ledger/specs/checkout-api",
			},
			want: "https://ctx.internal/payments/ledger/specs/checkout-api",
		},
		{
			name: "repo spec derived via contracts",
			item: reviewItem{
				IsSpec:    true,
				ID:        "checkout-api",
				ProjectID: "payments",
				RepoName:  "payments/ledger",
			},
			want: "https://ctx.internal/payments/ledger/specs/checkout-api",
		},
		{
			name: "project proposal derived via contracts",
			item: reviewItem{
				Kind:      "proposal",
				ID:        "prop-123",
				ProjectID: "payments",
			},
			want: "https://ctx.internal/payments/proposals/prop-123",
		},
		{
			name: "legacy proposal without project uses safe fallback",
			item: reviewItem{
				Kind: "proposal",
				ID:   "prop-legacy",
			},
			want: "https://ctx.internal/proposals/prop-legacy",
		},
		{
			name: "legacy global spec without repo uses safe fallback",
			item: reviewItem{
				IsSpec: true,
				ID:     "global-spec",
			},
			want: "https://ctx.internal/specs/global-spec",
		},
		{
			name: "unsafe api web_url falls back to contracts",
			item: reviewItem{
				Kind:      "proposal",
				ID:        "prop-99",
				ProjectID: "payments",
				WebURL:    "javascript:alert(1)",
			},
			want: "https://ctx.internal/payments/proposals/prop-99",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := m.canonicalReviewURL(tc.item)
			if got != tc.want {
				t.Fatalf("canonicalReviewURL(%+v) = %q, want %q", tc.item, got, tc.want)
			}
			if strings.Contains(strings.TrimPrefix(got, "https://"), "//") {
				t.Fatalf("canonicalReviewURL(%+v) produced double slash: %q", tc.item, got)
			}
		})
	}
}
