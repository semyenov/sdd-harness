package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/adapters/agy"
	"github.com/sdd-harness/sdd-harness/internal/adapters/codex"
	"github.com/sdd-harness/sdd-harness/internal/adapters/pigo"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAuditSpoolSurvivesRestartAndRejectsInvalidAcknowledgements(t *testing.T) {
	stateDir := t.TempDir()
	producerID := "11111111-1111-4111-8111-111111111111"

	spool, err := harness.OpenAuditSpool(stateDir, producerID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := spool.EnqueueEvent(contracts.AuditEvent{
		OccurredAt: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		ActorID:    "dev-1", AgentKind: "agy", SessionID: "s1", Phase: contracts.PhaseImplement,
		HookEvent: "pre_tool", ToolName: "read_file", Decision: "allow", DurationMS: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if spool.PendingCount() != 1 {
		t.Fatalf("expected 1 pending event, got %d", spool.PendingCount())
	}

	// Смоделировать обычный ответ 200 (устаревший сервер), некорректный JSON, неверный batch_id и отсутствующее событие -> ДОЛЖНО сохраняться в буфере.
	var mode atomic.Int32
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch mode.Load() {
		case 0:
			_, _ = w.Write([]byte(`{"accepted":1}`))
		case 1:
			_, _ = w.Write([]byte(`{not-json`))
		case 2:
			_, _ = w.Write([]byte(`{"version":"audit.v1","producer_id":"11111111-1111-4111-8111-111111111111","batch_id":"99999999-9999-4999-8999-999999999999","events":[]}`))
		}
	}))
	defer badSrv.Close()

	for m := int32(0); m <= 2; m++ {
		mode.Store(m)
		if _, err := spool.FlushOnce(context.Background(), badSrv.Client(), badSrv.URL, "tok", 10); err == nil {
			t.Fatalf("mode %d must fail ack validation", m)
		}
		if spool.PendingCount() != 1 {
			t.Fatalf("mode %d must retain spooled event", m)
		}
	}

	// Перезапуск демона/буфера на том же stateDir -> тот же producer_id и ожидающая запись сохраняются, затем успешно отправляются на реальный сервер audit.v1.
	restarted, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if restarted.ProducerID() != producerID || restarted.PendingCount() != 1 {
		t.Fatalf("spool lost state across restart: prod=%s pending=%d", restarted.ProducerID(), restarted.PendingCount())
	}

	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(context.Background(), store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("tok"), Active: true})
	_ = repo.ProvisionAuditProducer(context.Background(), producerID, "dev-1", true)
	router, _ := api.NewRouter(api.Dependencies{Repo: repo})
	goodSrv := httptest.NewServer(router)
	defer goodSrv.Close()

	n, err := restarted.FlushOnce(context.Background(), goodSrv.Client(), goodSrv.URL, "tok", 10)
	if err != nil || n != 1 || restarted.PendingCount() != 0 {
		t.Fatalf("expected exact ack to clear spool: n=%d pending=%d err=%v", n, restarted.PendingCount(), err)
	}
}

func TestPrePostActionMarkersCrashFailClosedAndAdapterFormatting(t *testing.T) {
	stateDir := t.TempDir()
	workDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	eng, err := harness.NewEngine(harness.EngineCallbacks{AuditSpool: spool})
	if err != nil {
		t.Fatal(err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-marker",
		ActorID:      "dev-1",
		WorktreeRoot: workDir,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "auth",
		SpecSHA256:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SpecApproved: true,
	})

	// 1. Pre-action разрешает действие и записывает надежный маркер; смоделировать падение ДО post-action хука.
	preResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:      hookwire.AgentAgy,
		Event:      hookwire.EventPreTool,
		SessionID:  "sess-marker",
		CWD:        workDir,
		ToolName:   "write_file",
		ToolCallID: "call-1",
		ToolArgs:   map[string]any{"path": filepath.Join(workDir, "a.go"), "content": "package a\n"},
	})
	if preResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected pre_tool allow, got %+v", preResp)
	}

	// Перезапуск буфера и движка -> сканирование маркеров при запуске блокирует sess-marker в режиме fail-closed.
	restartedSpool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	restartedEng, err := harness.NewEngine(harness.EngineCallbacks{AuditSpool: restartedSpool})
	if err != nil {
		t.Fatal(err)
	}
	restartedEng.RegisterSession(harness.SessionBinding{
		SessionID: "sess-marker", ActorID: "dev-1", WorktreeRoot: workDir,
		Phase: contracts.PhaseImplement, SpecSlug: "auth", SpecSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", SpecApproved: true,
	})
	blockedResp := restartedEng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentAgy, Event: hookwire.EventPreTool, SessionID: "sess-marker", CWD: workDir, ToolName: "read_file",
	})
	if blockedResp.Decision != hookwire.DecisionDeny || blockedResp.Status != "audit_unavailable" {
		t.Fatalf("expected unresolved marker to block session after restart, got %+v", blockedResp)
	}

	// Оператор согласовывает пробел аудита -> сессия разблокируется.
	if err := restartedSpool.ReconcileAuditGap("sess-marker", "admin", "verified completed read"); err != nil {
		t.Fatal(err)
	}
	unblockedResp := restartedEng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentAgy, Event: hookwire.EventPreTool, SessionID: "sess-marker", CWD: workDir, ToolName: "write_file", ToolCallID: "call-2",
		ToolArgs: map[string]any{"path": filepath.Join(workDir, "a.go"), "content": "package a\n"},
	})
	if unblockedResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected reconciled session to allow, got %+v", unblockedResp)
	}

	// 2. Сделать каталог events доступным только для чтения, чтобы смоделировать сбой записи пост-аудита -> должно вернуться audit_unavailable
	//    без утверждения, что действие было предотвращено, и заблокировать последующие контролируемые действия.
	eventsDir := filepath.Join(stateDir, "audit_spool", "events")
	if err := os.Chmod(eventsDir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(eventsDir, 0o700) }()

	postResp := restartedEng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentCodex, Event: hookwire.EventPostTool, SessionID: "sess-marker", CWD: workDir, ToolName: "write_file", ToolCallID: "call-2",
	})
	if postResp.Decision != hookwire.DecisionAuditUnavailable || !strings.Contains(postResp.Reason, "not undone") {
		t.Fatalf("expected distinct post-action audit_unavailable without claiming undo, got %+v", postResp)
	}

	// Проверить корректное форматирование ответа в адаптерах agy, codex и pigo.
	agyOut, _, _ := agy.FormatResponse(hookwire.EventPostTool, postResp)
	if !strings.Contains(string(agyOut), `"audit_unavailable"`) {
		t.Fatalf("agy post_tool formatting missing audit_unavailable: %s", agyOut)
	}
	_, codexErr, codexCode := codex.FormatResponse(hookwire.EventPostTool, postResp)
	if codexCode != 2 || !strings.Contains(codexErr, "audit_unavailable") {
		t.Fatalf("codex post_tool formatting unexpected: code=%d err=%q", codexCode, codexErr)
	}
	_, pigoErr, pigoCode := pigo.FormatResponse(postResp)
	if pigoCode != 2 || !strings.Contains(pigoErr, "audit_unavailable") {
		t.Fatalf("pigo post_tool formatting unexpected: code=%d err=%q", pigoCode, pigoErr)
	}
}

func TestDaemonDurableSSECursorCrashIdempotencyAndRecoveryInstall(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("tok"), Active: true})
	_, _ = repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "seed-1",
		Material:      store.UpsertMaterialInput{SourceID: "s1", ExternalKey: "a", Zone: contracts.ZoneConfirmed, VikingURI: "viking://resources/a.md", Title: "A", BodyText: "v1"},
		EventSummary:  "a updated",
	})
	_, _ = repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "seed-2",
		Material:      store.UpsertMaterialInput{SourceID: "s1", ExternalKey: "b", Zone: contracts.ZoneConfirmed, VikingURI: "viking://resources/b.md", Title: "B", BodyText: "v2"},
		EventSummary:  "b updated",
	})

	router, _ := api.NewRouter(api.Dependencies{Repo: repo, RecoveryPageSize: 1})
	ts := httptest.NewServer(router)
	defer ts.Close()

	stateDir := t.TempDir()
	workDir := t.TempDir()
	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath:      filepath.Join(stateDir, "d.sock"),
		StateDir:        stateDir,
		ControlPlaneURL: ts.URL,
		Token:           "tok",
		ActorID:         "dev-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.Engine().RegisterSession(harness.SessionBinding{SessionID: "s1", WorktreeRoot: workDir, Phase: contracts.PhaseImplement})

	// 1. Падение между надежными эффектами и контрольной точкой курсора -> курсор остается 0, повторное воспроизведение идемпотентно и корректно продвигает курсор.
	d.SetFaultHooks(nil, func(contracts.Event) error { return errors.New("simulated crash before checkpoint") }, nil, nil)
	if err := d.ConsumeSSEOnce(ctx, ts.URL+"/api/v1/events?once=true"); err == nil {
		t.Fatal("expected simulated checkpoint failure")
	}
	if d.Cursor().Cursor != 0 {
		t.Fatalf("cursor must not advance when checkpoint fails, got %d", d.Cursor().Cursor)
	}
	if _, err := os.Stat(filepath.Join(workDir, ".ctx", "brief.md")); err != nil {
		t.Fatalf("expected idempotent effect (.ctx/brief.md) to be materialized before checkpoint: %v", err)
	}

	// Сбросить хук сбоя и повторить воспроизведение -> курсор продвигается до 2.
	d.SetFaultHooks(nil, nil, nil, nil)
	if err := d.ConsumeSSEOnce(ctx, ts.URL+"/api/v1/events?once=true"); err != nil {
		t.Fatalf("clean replay failed: %v", err)
	}
	if d.Cursor().Cursor != 2 || d.Cursor().Epoch != "e1" {
		t.Fatalf("expected cursor=2 epoch=e1, got %+v", d.Cursor())
	}

	// 2. Сервер обрезает историю за пределами курсора -> HTTP 409 replay_gap останавливает инкрементальную обработку.
	_, _ = repo.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "c", Summary: "c"})
	_, _ = repo.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "d", Summary: "d"})
	_, _ = repo.PruneEvents(ctx, 3)

	err = d.ConsumeSSEOnce(ctx, ts.URL+"/api/v1/events?once=true")
	var recErr *harness.RecoveryError
	if !errors.As(err, &recErr) || recErr.Code != "replay_gap" {
		t.Fatalf("expected 409 replay_gap, got %v", err)
	}

	// 3. Инъекция падения до атомарной установки снимка -> старый курсор (2) не изменен, частичный снимок не выставлен.
	d.SetFaultHooks(nil, nil, func() error { return errors.New("crash before atomic install") }, nil)
	if err := d.RunRecoverySnapshot(ctx); err == nil {
		t.Fatal("expected injected crash before install")
	}
	if d.Cursor().Cursor != 2 {
		t.Fatalf("old cursor mutated on failed install: %+v", d.Cursor())
	}

	// 4. Полное восстановление успешно: устанавливает полный замещающий снимок (cursor=4) и завершает handoff с арендой.
	d.SetFaultHooks(nil, nil, nil, nil)
	if err := d.RunRecoverySnapshot(ctx); err != nil {
		t.Fatalf("recovery snapshot failed: %v", err)
	}
	snap, err := d.LoadInstalledSnapshot()
	if err != nil || snap.Cursor != 4 || len(snap.Items) != 2 {
		t.Fatalf("unexpected installed snapshot: %+v err=%v", snap, err)
	}
	if d.Cursor().Cursor != 4 || d.Cursor().RecoveryPending {
		t.Fatalf("expected completed handoff at cursor=4, got %+v", d.Cursor())
	}

	// 5. Обычный SSE-ответ 200 без заголовков recovery.v1 отклоняется без продвижения курсора.
	legacySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("id: 99\ndata: {\"seq\":99}\n\n"))
	}))
	defer legacySrv.Close()
	if err := d.ConsumeSSEOnce(ctx, legacySrv.URL); err == nil {
		t.Fatal("expected generic non-recovery.v1 SSE response to be rejected")
	}
	if d.Cursor().Cursor != 4 {
		t.Fatalf("cursor advanced on incompatible server: %+v", d.Cursor())
	}

	// Убедиться, что импорт json остается используемым.
	_ = json.Valid
}

func TestParallelToolCallsWithoutCallIDResolveAllMarkersAndLiveReconcile(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	worktree := initTempGitRepo(t)

	spool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	eng, err := harness.NewEngine(harness.EngineCallbacks{AuditSpool: spool})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-parallel",
		ActorID:      "dev",
		WorktreeRoot: worktree,
		Phase:        contracts.PhaseSpec,
	})

	// 3 параллельных мутирующих pre_tool без ToolCallID (как в pi-go).
	for i := 0; i < 3; i++ {
		resp := eng.Handle(ctx, hookwire.Request{
			Agent:    hookwire.AgentPiGo,
			Event:    hookwire.EventPreTool,
			CWD:      worktree,
			ToolName: "write_file",
			ToolArgs: map[string]any{"path": filepath.Join(worktree, "openspec", "changes", "demo", "notes.md"), "content": "note"},
		})
		if resp.Decision != hookwire.DecisionAllow {
			t.Fatalf("pre_tool %d denied: %+v", i, resp)
		}
	}
	markers, err := spool.UnresolvedMarkers()
	if err != nil || len(markers) != 3 {
		t.Fatalf("expected 3 pending markers before post_tool, got %d err=%v", len(markers), err)
	}

	// 3 соответствующих post_tool без ToolCallID должны закрыть все 3 маркера по FIFO.
	for i := 0; i < 3; i++ {
		resp := eng.Handle(ctx, hookwire.Request{
			Agent:    hookwire.AgentPiGo,
			Event:    hookwire.EventPostTool,
			CWD:      worktree,
			ToolName: "write_file",
		})
		if resp.Decision != hookwire.DecisionAllow {
			t.Fatalf("post_tool %d failed: %+v", i, resp)
		}
	}
	markers, err = spool.UnresolvedMarkers()
	if err != nil || len(markers) != 0 {
		t.Fatalf("expected 0 unresolved markers after 3 parallel post_tool calls, got %d err=%v", len(markers), err)
	}

	// Перезапуск AuditSpool не должен блокировать сессию.
	reopened, err := harness.OpenAuditSpool(stateDir, spool.ProducerID())
	if err != nil {
		t.Fatalf("reopen spool: %v", err)
	}
	if blocked, reason := reopened.CheckGateBlocked("sess-parallel"); blocked {
		t.Fatalf("expected unblocked session after parallel tool cleanup, got %q", reason)
	}

	// Проверка живого снятия блокировки через внешний вызов ReconcileAuditGap (как из ctx audit reconcile).
	if err := reopened.WritePendingMarker(harness.PendingActionMarker{
		SessionID:    "sess-live-rec",
		WorktreeRoot: worktree,
		ActorID:      "dev",
		AgentKind:    "pigo",
		Phase:        contracts.PhaseSpec,
		ToolName:     "bash",
		HookEvent:    "pre_tool",
	}); err != nil {
		t.Fatalf("WritePendingMarker: %v", err)
	}
	daemonSpool, err := harness.OpenAuditSpool(stateDir, spool.ProducerID())
	if err != nil {
		t.Fatalf("OpenAuditSpool daemon: %v", err)
	}
	if blocked, _ := daemonSpool.CheckGateBlocked("sess-live-rec"); !blocked {
		t.Fatal("expected daemonSpool to block sess-live-rec on startup marker")
	}

	cliSpool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool cli: %v", err)
	}
	if err := cliSpool.ReconcileAuditGap("sess-live-rec", "operator-1", "verified"); err != nil {
		t.Fatalf("ReconcileAuditGap: %v", err)
	}
	if blocked, reason := daemonSpool.CheckGateBlocked("sess-live-rec"); blocked {
		t.Fatalf("expected running daemonSpool to lift block after external ReconcileAuditGap, got %q", reason)
	}
}

func TestSubagentOrchestrationSkipsMarkerAndRestartRecoversPostTool(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	worktree := initTempGitRepo(t)

	spool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	eng, err := harness.NewEngine(harness.EngineCallbacks{AuditSpool: spool})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-subagent",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: worktree,
		Phase:        contracts.PhaseSpec,
	})

	// 1. Оркестрационный инструмент subagent пишется в аудит, но не создает блокирующий маркер.
	subResp := eng.Handle(ctx, hookwire.Request{
		Agent:    hookwire.AgentPiGo,
		Event:    hookwire.EventPreTool,
		CWD:      worktree,
		ToolName: "subagent",
		ToolArgs: map[string]any{"role": "reviewer"},
	})
	if subResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected subagent pre_tool allow, got %+v", subResp)
	}
	if spool.PendingCount() == 0 {
		t.Fatal("expected subagent audit event to be spooled")
	}
	markers, err := spool.UnresolvedMarkers()
	if err != nil || len(markers) != 0 {
		t.Fatalf("expected 0 unresolved markers for subagent, got %d (err=%v)", len(markers), err)
	}

	// 2. Ин-флайт мутирующий write_file записывает маркер, переживает перезапуск harnessd, блокирует PreToolUse до PostToolUse,
	//    а затем закрывается и снимает стартовую блокировку при поступлении PostToolUse.
	preCmd := eng.Handle(ctx, hookwire.Request{
		Agent:      hookwire.AgentAgy,
		Event:      hookwire.EventPreTool,
		CWD:        worktree,
		ToolName:   "write_file",
		ToolCallID: "call-42",
		ToolArgs:   map[string]any{"path": filepath.Join(worktree, "openspec", "changes", "demo", "notes.md"), "content": "note"},
	})
	if preCmd.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected run_command allow, got %+v", preCmd)
	}

	// Имитируем перезапуск harnessd (пустые in-memory карты).
	restartedSpool, err := harness.OpenAuditSpool(stateDir, spool.ProducerID())
	if err != nil {
		t.Fatalf("reopen spool: %v", err)
	}
	restartedEng, err := harness.NewEngine(harness.EngineCallbacks{AuditSpool: restartedSpool})
	if err != nil {
		t.Fatalf("NewEngine restarted: %v", err)
	}
	restartedEng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-subagent",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: worktree,
		Phase:        contracts.PhaseSpec,
	})

	// До прихода PostToolUse новый PreToolUse блокируется fail-closed.
	blocked := restartedEng.Handle(ctx, hookwire.Request{
		Agent:    hookwire.AgentAgy,
		Event:    hookwire.EventPreTool,
		CWD:      worktree,
		ToolName: "read_file",
	})
	if blocked.Decision != hookwire.DecisionDeny || blocked.Status != "audit_unavailable" {
		t.Fatalf("expected fail-closed block while in-flight marker unresolved, got %+v", blocked)
	}

	// PostToolUse с тем же ToolCallID закрывает маркер с диска и автоматически снимает стартовую блокировку.
	postCmd := restartedEng.Handle(ctx, hookwire.Request{
		Agent:      hookwire.AgentAgy,
		Event:      hookwire.EventPostTool,
		CWD:        worktree,
		ToolName:   "write_file",
		ToolCallID: "call-42",
	})
	if postCmd.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected post_tool allow after restart recovery, got %+v", postCmd)
	}
	markers, err = restartedSpool.UnresolvedMarkers()
	if err != nil || len(markers) != 0 {
		t.Fatalf("expected 0 unresolved markers after PostToolUse recovery, got %d (err=%v)", len(markers), err)
	}
	afterRecovery := restartedEng.Handle(ctx, hookwire.Request{
		Agent:    hookwire.AgentAgy,
		Event:    hookwire.EventPreTool,
		CWD:      worktree,
		ToolName: "read_file",
	})
	if afterRecovery.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected session unblocked after PostToolUse closed startup marker, got %+v", afterRecovery)
	}
}
