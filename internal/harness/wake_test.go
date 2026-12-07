package harness_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestWakeRouterAgyHTTPZeroPIIDedupAndRateLimit(t *testing.T) {
	var mu sync.Mutex
	var received []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		received = append(received, body)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Не-loopback URL отклоняется по умолчанию.
	if _, err := harness.NewAgyHTTPWakeDriver("https://example.com/wake", "", false); err == nil {
		t.Fatalf("expected non-loopback agy wake URL to be rejected")
	}

	drv, err := harness.NewAgyHTTPWakeDriver(srv.URL, "secret-tok", false)
	if err != nil {
		t.Fatalf("NewAgyHTTPWakeDriver: %v", err)
	}
	router := harness.NewWakeRouter([]harness.WakeDriver{drv}, 50*time.Millisecond, 2*time.Second, nil)

	stateDir := t.TempDir()
	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath: filepath.Join(stateDir, "h.sock"),
		StateDir:   stateDir,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.SetWakeRouter(router)

	wtDir := t.TempDir()
	d.Engine().RegisterSession(harness.SessionBinding{
		SessionID:    "s-1",
		ActorID:      "dev-1",
		WorktreeRoot: wtDir,
		Phase:        contracts.PhaseSpec,
		TaskID:       "task-1",
	})
	// Регистрируем живого agy-клиента через BeforeTurn.
	d.Engine().Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "conv-agy-123",
		CWD:       wtDir,
		Prompt:    "hello",
	})

	ev := contracts.Event{
		Seq:      42,
		Kind:     contracts.EventActionPageResponded,
		EntityID: "page-abc",
		Summary:  "answered",
		Payload: map[string]any{
			"created_by":   "dev-1",
			"task_id":      "task-1",
			"selected_ids": []any{"A"},
		},
	}
	if err := d.ApplyEventEffectsDurably(context.Background(), ev); err != nil {
		t.Fatalf("ApplyEventEffectsDurably: %v", err)
	}
	// Повтор того же seq=42 не должен будить второй раз (дедуп).
	if err := d.ApplyEventEffectsDurably(context.Background(), ev); err != nil {
		t.Fatalf("ApplyEventEffectsDurably replay: %v", err)
	}
	// Новое событие seq=43 в пределах rate-limit (50ms) тоже схлопывается.
	ev43 := ev
	ev43.Seq = 43
	_ = d.ApplyEventEffectsDurably(context.Background(), ev43)

	router.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 1 {
		t.Fatalf("expected exactly 1 wake call after dedup+rate-limit, got %d: %+v", len(received), received)
	}
	if received[0]["conversation_id"] != "conv-agy-123" || received[0]["entity_id"] != "page-abc" {
		t.Fatalf("unexpected wake payload: %+v", received[0])
	}
	raw, _ := json.Marshal(received[0])
	if strings.Contains(string(raw), "secret-tok") {
		t.Fatalf("token leaked into wake body: %s", string(raw))
	}
}

func TestCodexResumeWakeDriverSkipsBusyAndRunsIdle(t *testing.T) {
	drv := harness.NewCodexResumeWakeDriver("codex")
	idleTarget := harness.WakeTarget{
		WorktreeRoot: t.TempDir(),
		AgentKind:    hookwire.AgentCodex,
		SessionID:    "codex-sess-7",
		IsBusy:       false,
	}
	busyTarget := idleTarget
	busyTarget.IsBusy = true

	if !drv.Supports(idleTarget) {
		t.Fatalf("expected CodexResumeWakeDriver to support idle codex target")
	}
	if drv.Supports(busyTarget) {
		t.Fatalf("expected CodexResumeWakeDriver to skip busy codex target")
	}
}

type failingSlowDriver struct {
	calls atomic.Int32
}

func (f *failingSlowDriver) Name() string                   { return "failing" }
func (f *failingSlowDriver) Supports(harness.WakeTarget) bool { return true }
func (f *failingSlowDriver) Wake(ctx context.Context, _ harness.WakeTarget, _ harness.WakeSignal) error {
	f.calls.Add(1)
	time.Sleep(15 * time.Millisecond)
	return context.DeadlineExceeded
}

func TestDaemonEvictsDeletedWorktreesAndIsolatesCrossAgentNestedWorktree(t *testing.T) {
	// 1. Удаленный worktree под .worktrees/ вычищается через EvictSession и не воскрешает .ctx/ на EventContextUpdated.
	stateDir := t.TempDir()
	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath: filepath.Join(stateDir, "h.sock"),
		StateDir:   stateDir,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	slow := &failingSlowDriver{}
	d.SetWakeRouter(harness.NewWakeRouter([]harness.WakeDriver{slow}, time.Millisecond, 50*time.Millisecond, nil))

	repoRoot := t.TempDir()
	deletedWT := filepath.Join(repoRoot, ".worktrees", "feat-deleted-old")
	d.Engine().RegisterSession(harness.SessionBinding{
		SessionID:    "old-sess",
		ActorID:      "dev-1",
		WorktreeRoot: deletedWT,
		Phase:        contracts.PhaseSpec,
	})
	// Каталог удален (или остался пустой без .git и .ctx/session.json) -> SSE EventContextUpdated НЕ должен создавать .ctx/.
	if err := d.ApplyEventEffectsDurably(context.Background(), contracts.Event{
		Seq:     10,
		Kind:    contracts.EventContextUpdated,
		Summary: "sync",
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably: %v", err)
	}
	if _, err := os.Stat(filepath.Join(deletedWT, ".ctx")); !os.IsNotExist(err) {
		t.Fatalf("expected deleted worktree NOT to be resurrected with .ctx/, stat err=%v", err)
	}

	// 2. Изоляция владельца вложенного worktree между параллельными агентами (agy vs codex).
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	wtActive := filepath.Join(repoRoot, ".worktrees", "feat-active-wave")
	if err := os.MkdirAll(filepath.Join(wtActive, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	b := harness.SessionBinding{
		SessionID:    "wt-sess",
		ActorID:      "dev-1",
		WorktreeRoot: wtActive,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "active-wave",
		SpecSHA256:   "abc123",
		SpecApproved: true,
	}
	raw, _ := json.Marshal(b)
	if err := os.WriteFile(filepath.Join(wtActive, ".ctx", "session.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	// Первый агент (agy) открывает корень и авто-привязывается к feat-active-wave.
	r1 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "agy-conv-1",
		CWD:       repoRoot,
		Prompt:    "работаю в волне",
	})
	if !strings.Contains(r1.InjectContext, "feat-active-wave") || !strings.Contains(r1.InjectContext, "phase=implement") {
		t.Fatalf("expected first agy agent to attach to nested worktree, got:\n%s", r1.InjectContext)
	}

	// Второй параллельный агент (codex) открывает тот же корень -> НЕ перехватывает чужой worktree!
	r2 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "codex-sess-2",
		CWD:       repoRoot,
		Prompt:    "новая задача",
	})
	if strings.Contains(r2.InjectContext, "phase=implement, worktree="+wtActive) {
		t.Fatalf("parallel codex agent must NOT hijack agy's active nested worktree, got:\n%s", r2.InjectContext)
	}
}

func TestWakeDriversSecurityEnvSanitizationFlagInjectionAndTargetFiltering(t *testing.T) {
	// 1. CodexResumeWakeDriver: отклоняет ведущий "-" (flag injection) и вычищает секретные env при запуске.
	t.Setenv("CONTROL_PLANE_TOKEN", "super-secret-cp-token")
	t.Setenv("SDD_WAKE_AGY_TOKEN", "super-secret-agy-token")
	t.Setenv("CONFLUENCE_PAT", "super-secret-pat")
	t.Setenv("CUSTOM_API_KEY", "super-secret-api-key")

	wt := t.TempDir()
	outFile := filepath.Join(wt, "captured.txt")
	fakeBin := filepath.Join(wt, "fake-wake.sh")
	script := "#!/bin/sh\nprintf 'ARGS:%s\\n' \"$*\" > \"" + outFile + "\"\nenv >> \"" + outFile + "\"\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	codexDrv := harness.NewCodexResumeWakeDriver(fakeBin)
	badTarget := harness.WakeTarget{
		WorktreeRoot: wt,
		AgentKind:    hookwire.AgentCodex,
		SessionID:    "--model=evil",
		IsBusy:       false,
	}
	if codexDrv.Supports(badTarget) {
		t.Fatalf("expected CodexResumeWakeDriver to reject flag-like session id")
	}
	if err := codexDrv.Wake(context.Background(), badTarget, harness.WakeSignal{Hint: "check"}); err == nil {
		t.Fatalf("expected CodexResumeWakeDriver.Wake to error on flag-like session id")
	}

	goodTarget := harness.WakeTarget{
		WorktreeRoot: wt,
		AgentKind:    hookwire.AgentCodex,
		SessionID:    "codex_sess-42",
		IsBusy:       false,
	}
	if err := codexDrv.Wake(context.Background(), goodTarget, harness.WakeSignal{EventSeq: 7, Hint: "check mail"}); err != nil {
		t.Fatalf("CodexResumeWakeDriver.Wake: %v", err)
	}
	rawCodex, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	capturedCodex := string(rawCodex)
	if !strings.Contains(capturedCodex, "ARGS:exec resume codex_sess-42 check mail") {
		t.Fatalf("unexpected codex args: %s", capturedCodex)
	}
	for _, secret := range []string{"super-secret-cp-token", "super-secret-agy-token", "super-secret-pat", "super-secret-api-key"} {
		if strings.Contains(capturedCodex, secret) {
			t.Fatalf("secret %q leaked into codex child env", secret)
		}
	}

	// 2. CommandWakeDriver: передает метаданные SDD_WAKE_* и вычищает секреты.
	cmdOut := filepath.Join(wt, "cmd-captured.txt")
	cmdBin := filepath.Join(wt, "fake-cmd.sh")
	cmdScript := "#!/bin/sh\nenv > \"" + cmdOut + "\"\n"
	if err := os.WriteFile(cmdBin, []byte(cmdScript), 0o755); err != nil {
		t.Fatal(err)
	}
	cmdDrv := harness.NewCommandWakeDriver(cmdBin)
	if err := cmdDrv.Wake(context.Background(), goodTarget, harness.WakeSignal{
		EventSeq:  9,
		EventKind: contracts.EventTaskMessagePosted,
		EntityID:  "msg-1",
		TaskID:    "task-9",
		Hint:      "new mail",
	}); err != nil {
		t.Fatalf("CommandWakeDriver.Wake: %v", err)
	}
	rawCmd, err := os.ReadFile(cmdOut)
	if err != nil {
		t.Fatal(err)
	}
	capturedCmd := string(rawCmd)
	if !strings.Contains(capturedCmd, "SDD_WAKE_EVENT_SEQ=9") || !strings.Contains(capturedCmd, "SDD_WAKE_TASK_ID=task-9") {
		t.Fatalf("expected SDD_WAKE_* env vars, got:\n%s", capturedCmd)
	}
	for _, secret := range []string{"super-secret-cp-token", "super-secret-agy-token", "super-secret-pat", "super-secret-api-key"} {
		if strings.Contains(capturedCmd, secret) {
			t.Fatalf("secret %q leaked into command wake child env", secret)
		}
	}

	// 3. FindWakeTargets: вычищает zombie .worktrees/<name> без .git (даже при наличии .ctx/session.json),
	// не будит сессию другой задачи и выводит AgentAgy из AgentConversationOwner после рестарта.
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	zombieWT := filepath.Join(repo, ".worktrees", "feat-zombie")
	if err := os.MkdirAll(filepath.Join(zombieWT, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(zombieWT, ".ctx", "session.json"), []byte(`{"session_id":"z","actor_id":"dev-1"}`), 0o644)
	eng.RegisterSession(harness.SessionBinding{
		SessionID:         "z",
		ActorID:           "dev-1",
		WorktreeRoot:      zombieWT,
		TaskID:            "task-target",
		LastAgentKind:     hookwire.AgentAgy,
		LastHookSessionID: "conv-zombie",
	})

	otherTaskWT := filepath.Join(repo, ".worktrees", "feat-other-task")
	_ = os.MkdirAll(otherTaskWT, 0o755)
	_ = os.WriteFile(filepath.Join(otherTaskWT, ".git"), []byte("gitdir: .."), 0o644)
	eng.RegisterSession(harness.SessionBinding{
		SessionID:         "other",
		ActorID:           "dev-1",
		WorktreeRoot:      otherTaskWT,
		TaskID:            "task-DIFFERENT",
		LastAgentKind:     hookwire.AgentAgy,
		LastHookSessionID: "conv-other",
	})

	restartedWT := filepath.Join(repo, ".worktrees", "feat-restarted")
	_ = os.MkdirAll(restartedWT, 0o755)
	_ = os.WriteFile(filepath.Join(restartedWT, ".git"), []byte("gitdir: .."), 0o644)
	eng.RegisterSession(harness.SessionBinding{
		SessionID:              "restarted-sdd-id",
		ActorID:                "dev-1",
		WorktreeRoot:           restartedWT,
		TaskID:                 "task-target",
		AgentConversationOwner: "agy",
		AgentConversationID:    "conv-restarted-agy",
	})

	targets := eng.FindWakeTargets([]string{"dev-1"}, "", "task-target")
	if len(targets) != 1 || targets[0].ConversationID != "conv-restarted-agy" || targets[0].AgentKind != hookwire.AgentAgy {
		t.Fatalf("expected only restarted agy target for task-target (zombie evicted, other task skipped), got %+v", targets)
	}

	// 4. PreTool от другого агента НЕ перехватывает владельца worktree.
	eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "conv-restarted-agy",
		CWD:       restartedWT,
		Prompt:    "working",
	})
	eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "codex-reader",
		CWD:       restartedWT,
		ToolName:  "read_file",
		ToolArgs:  map[string]any{"path": "README.md"},
	})
	afterTargets := eng.FindWakeTargets([]string{"dev-1"}, "", "task-target")
	if len(afterTargets) != 1 || afterTargets[0].AgentKind != hookwire.AgentAgy || afterTargets[0].ConversationID != "conv-restarted-agy" {
		t.Fatalf("PreTool from codex hijacked agy session owner: %+v", afterTargets)
	}
}
