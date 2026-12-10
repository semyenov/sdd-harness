package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestResolveWorktreeTaskIDPriority(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	// Маркер .git чтобы поиск не уходил выше временного каталога.
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(root, "pkg", "nested")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	explicitID := uuid.NewString()
	sessionID := uuid.NewString()
	dotTaskID := uuid.NewString()

	// 1. Нет файлов -> пусто.
	if got := ResolveWorktreeTaskID(subDir, ""); got != "" {
		t.Fatalf("expected empty task_id, got %q", got)
	}

	// 2. Fallback на .ctx/.task-id.
	if err := os.MkdirAll(filepath.Join(root, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".ctx", ".task-id"), []byte(dotTaskID+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ResolveWorktreeTaskID(subDir, ""); got != dotTaskID {
		t.Fatalf("expected .ctx/.task-id %q, got %q", dotTaskID, got)
	}

	// 3. .ctx/session.json имеет приоритет над .ctx/.task-id.
	if err := SaveSessionBinding(root, harness.SessionBinding{
		SessionID:    "sess-1",
		WorktreeRoot: root,
		Phase:        contracts.PhaseImplement,
		TaskID:       sessionID,
	}); err != nil {
		t.Fatal(err)
	}
	if got := ResolveWorktreeTaskID(subDir, ""); got != sessionID {
		t.Fatalf("expected session.json task_id %q, got %q", sessionID, got)
	}

	// 4. Явный explicitTaskID имеет наивысший приоритет.
	if got := ResolveWorktreeTaskID(subDir, explicitID); got != explicitID {
		t.Fatalf("expected explicit task_id %q, got %q", explicitID, got)
	}
}

func TestPostLiveStatusNoteAndBestEffortFailOpen(t *testing.T) {
	t.Parallel()
	taskID := uuid.NewString()
	msgID := uuid.NewString()

	var requests atomic.Int32
	var lastPayload map[string]any
	var lastExecKind, lastAgentKind, lastSession string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/tasks/"+taskID+"/messages" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		lastExecKind = r.Header.Get("X-Executor-Kind")
		lastAgentKind = r.Header.Get("X-Agent-Kind")
		lastSession = r.Header.Get("X-Agent-Session")
		_ = json.NewDecoder(r.Body).Decode(&lastPayload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"id":"` + msgID + `","task_id":"` + taskID + `","kind":"status_note","audience":"team","body_markdown":"ok"}}`))
	}))
	defer srv.Close()

	cl := New(srv.URL, "tok")
	cl.ExecutorKind = contracts.ExecutorAgent
	cl.AgentKind = "codex"
	cl.SessionID = "sess-live-1"

	// 1. PostLiveStatusNote отправляет kind=status_note, audience=team, ref, version, idempotency_key и ExecutorIdentity.
	msg, err := PostLiveStatusNote(context.Background(), cl, LiveStatusNoteOptions{
		TaskID:         taskID,
		Body:           "Реализована фильтрация L0",
		RequirementRef: "R1",
		VersionRef:     "v2",
		IdempotencyKey: "lifecycle:test:1",
	})
	if err != nil {
		t.Fatalf("PostLiveStatusNote failed: %v", err)
	}
	if msg.ID != msgID || msg.Kind != store.TaskMessageKindStatusNote {
		t.Fatalf("unexpected msg: %+v", msg)
	}
	if lastPayload["kind"] != "status_note" || lastPayload["audience"] != "team" ||
		lastPayload["requirement_ref"] != "R1" || lastPayload["version_ref"] != "v2" ||
		lastPayload["idempotency_key"] != "lifecycle:test:1" {
		t.Fatalf("unexpected payload: %+v", lastPayload)
	}
	if lastExecKind != contracts.ExecutorAgent || lastAgentKind != "codex" || lastSession != "sess-live-1" {
		t.Fatalf("unexpected identity headers: exec=%q agent=%q sess=%q", lastExecKind, lastAgentKind, lastSession)
	}

	// 2. Длинный idempotency_key (>128 байт) безопасно сжимается до <=128 байт.
	longKey := "lifecycle:" + strings.Repeat("a", 200)
	if _, err := PostLiveStatusNote(context.Background(), cl, LiveStatusNoteOptions{
		TaskID:         taskID,
		Body:           "Длинный ключ",
		IdempotencyKey: longKey,
	}); err != nil {
		t.Fatalf("PostLiveStatusNote long key: %v", err)
	}
	gotKey, _ := lastPayload["idempotency_key"].(string)
	if len(gotKey) == 0 || len(gotKey) > maxIdempotencyKeyBytes {
		t.Fatalf("expected idempotency_key length 1..128, got %d (%q)", len(gotKey), gotKey)
	}

	// 3. EmitLifecycleStatusNoteBestEffort: успех с автоподхватом task_id из worktree.
	wt := t.TempDir()
	_ = os.MkdirAll(filepath.Join(wt, ".git"), 0o755)
	_ = SaveSessionBinding(wt, harness.SessionBinding{
		SessionID:    "sess-wt",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseImplement,
		TaskID:       taskID,
	})
	if ok := EmitLifecycleStatusNoteBestEffort(context.Background(), cl, wt, "", "lifecycle:check:ok", "Проверки пройдены"); !ok {
		t.Fatalf("expected EmitLifecycleStatusNoteBestEffort to succeed")
	}

	// 4. Fail-open: nil client, пустой task_id, пустой body, недоступный сервер.
	beforeReqs := requests.Load()
	if EmitLifecycleStatusNoteBestEffort(context.Background(), nil, wt, taskID, "k", "body") {
		t.Fatalf("expected false for nil client")
	}
	emptyWT := t.TempDir()
	_ = os.MkdirAll(filepath.Join(emptyWT, ".git"), 0o755)
	if EmitLifecycleStatusNoteBestEffort(context.Background(), cl, emptyWT, "", "k", "body") {
		t.Fatalf("expected false when task_id absent")
	}
	if EmitLifecycleStatusNoteBestEffort(context.Background(), cl, wt, taskID, "k", "   ") {
		t.Fatalf("expected false for blank body")
	}
	if requests.Load() != beforeReqs {
		t.Fatalf("expected no HTTP calls on missing client/task_id/body, got %d new calls", requests.Load()-beforeReqs)
	}

	// Сервер возвращает 500 -> fail-open возвращает false.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failSrv.Close()
	if EmitLifecycleStatusNoteBestEffort(context.Background(), New(failSrv.URL, "tok"), wt, taskID, "k", "body") {
		t.Fatalf("expected false on HTTP 500")
	}
}

func TestFormatChecksStatusNoteMetadataOnly(t *testing.T) {
	t.Parallel()
	results := []contracts.CheckResult{
		{Name: "go vet", Passed: true, ExitCode: 0, DurationMS: 42, Output: "SECRET_TOKEN=sk-should-never-appear"},
		{Name: "go `test`", Passed: false, ExitCode: 1, DurationMS: 158, Output: "FAIL: user@example.com raw stderr dump"},
	}
	note := FormatChecksStatusNote(results, false)
	for _, want := range []string{"FAIL", "1/2", "200 мс", "`go vet`=PASS (42 мс)", "`go 'test'`=FAIL (exit=1, 158 мс)"} {
		if !strings.Contains(note, want) {
			t.Fatalf("expected %q in checks note, got %q", want, note)
		}
	}
	for _, forbidden := range []string{"SECRET_TOKEN", "sk-should-never-appear", "user@example.com", "raw stderr dump"} {
		if strings.Contains(note, forbidden) {
			t.Fatalf("checks note leaked raw output %q: %q", forbidden, note)
		}
	}

	emptyNote := FormatChecksStatusNote(nil, true)
	if !strings.Contains(emptyNote, "PASS") || !strings.Contains(emptyNote, "0 шагов") {
		t.Fatalf("unexpected empty checks note: %q", emptyNote)
	}
}

func TestFormatChecksStatusNoteAlwaysShowsFailuresPastLimit(t *testing.T) {
	t.Parallel()
	results := make([]contracts.CheckResult, 13)
	for i := 0; i < 12; i++ {
		results[i] = contracts.CheckResult{
			Name:       fmt.Sprintf("check-%02d", i+1),
			Passed:     true,
			ExitCode:   0,
			DurationMS: 10,
		}
	}
	results[12] = contracts.CheckResult{
		Name:       "check-13-critical",
		Passed:     false,
		ExitCode:   2,
		DurationMS: 55,
	}
	note := FormatChecksStatusNote(results, false)
	if !strings.Contains(note, "`check-13-critical`=FAIL (exit=2, 55 мс)") {
		t.Fatalf("expected 13th failing check to be visible when truncating >12 checks, got %q", note)
	}
	if !strings.Contains(note, "12/13") || !strings.Contains(note, "+1.") {
		t.Fatalf("expected 12/13 summary and +1 omitted passing check, got %q", note)
	}

	// Если упало больше maxChecksListedInNote (например 14 из 15), все 14 падений должны попасть в сводку.
	manyFail := make([]contracts.CheckResult, 15)
	for i := 0; i < 14; i++ {
		manyFail[i] = contracts.CheckResult{
			Name:       fmt.Sprintf("fail-%02d", i+1),
			Passed:     false,
			ExitCode:   1,
			DurationMS: 5,
		}
	}
	manyFail[14] = contracts.CheckResult{Name: "pass-15", Passed: true, DurationMS: 5}
	manyNote := FormatChecksStatusNote(manyFail, false)
	if !strings.Contains(manyNote, "`fail-14`=FAIL (exit=1, 5 мс)") || !strings.Contains(manyNote, "+1.") {
		t.Fatalf("expected all 14 failing checks and +1 omitted passing check, got %q", manyNote)
	}
}

func TestNormalizeLifecycleIdempotencyKeyUTF8Boundary(t *testing.T) {
	t.Parallel()
	// 80 кириллических рун = 160 байт (>128 байт), срез по байтовому смещению 111 попадает в середину руны.
	cyrillicKey := "веха:" + strings.Repeat("Ж", 80)
	got := normalizeLifecycleIdempotencyKey(cyrillicKey)
	if !utf8.ValidString(got) {
		t.Fatalf("normalized Cyrillic idempotency key is invalid UTF-8: %q", got)
	}
	if len(got) == 0 || len(got) > maxIdempotencyKeyBytes {
		t.Fatalf("normalized key byte length out of range 1..128: len=%d (%q)", len(got), got)
	}
	if utf8.RuneCountInString(got) > maxIdempotencyKeyBytes {
		t.Fatalf("normalized key rune count >128: %d (%q)", utf8.RuneCountInString(got), got)
	}
	// Повторный вызов детерминирован.
	if again := normalizeLifecycleIdempotencyKey(cyrillicKey); again != got {
		t.Fatalf("expected deterministic normalized key, got %q vs %q", got, again)
	}
}

func TestStartFeatureHumanDoesNotSendAgentSessionHeaderAndScopesKeyByTaskID(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		full := append([]string{"-c", "commit.gpgsign=false", "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)
		cmd := exec.Command("git", full...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "init")

	taskID1 := uuid.NewString()
	taskID2 := uuid.NewString()

	type capturedPost struct {
		execKind   string
		agentKind  string
		sessionHdr string
		idemKey    string
	}
	var (
		mu      sync.Mutex
		posts   []capturedPost
		taskSeq int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			_, _ = w.Write([]byte(`{"id":"dev-1","name":"Dev 1","role":"member"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks":
			_, _ = w.Write([]byte(`{"tasks":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks":
			mu.Lock()
			taskSeq++
			id := taskID1
			if taskSeq > 1 {
				id = taskID2
			}
			mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"` + id + `","revision":1,"status":"in_progress","phase":"spec"}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/tasks/") && strings.HasSuffix(r.URL.Path, "/messages"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			key, _ := body["idempotency_key"].(string)
			mu.Lock()
			posts = append(posts, capturedPost{
				execKind:   r.Header.Get("X-Executor-Kind"),
				agentKind:  r.Header.Get("X-Agent-Kind"),
				sessionHdr: r.Header.Get("X-Agent-Session"),
				idemKey:    key,
			})
			mu.Unlock()
			_, _ = w.Write([]byte(`{"message":{"id":"` + uuid.NewString() + `","kind":"status_note"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Человеческий клиент (без ExecutorAgent / AgentKind) НЕ должен отправлять X-Agent-Session.
	humanClient := New(srv.URL, "tok")
	humanClient.ExecutorKind = contracts.ExecutorHuman
	if _, err := StartFeature(context.Background(), humanClient, StartFeatureOptions{
		Repo: repo,
		Name: "human-start-slug",
		Why:  "test human start",
	}); err != nil {
		t.Fatalf("human StartFeature failed: %v", err)
	}

	// 2. Агентский клиент (ExecutorAgent без предзаполненного SessionID) получает backfill X-Agent-Session из binding.
	agentClient := New(srv.URL, "tok")
	agentClient.ExecutorKind = contracts.ExecutorAgent
	agentClient.AgentKind = "codex"
	if _, err := StartFeature(context.Background(), agentClient, StartFeatureOptions{
		Repo: repo,
		Name: "agent-start-slug",
		Why:  "test agent start",
	}); err != nil {
		t.Fatalf("agent StartFeature failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(posts) != 2 {
		t.Fatalf("expected 2 start status_note posts, got %d", len(posts))
	}
	if posts[0].sessionHdr != "" {
		t.Fatalf("human StartFeature must NOT send X-Agent-Session, got %q", posts[0].sessionHdr)
	}
	if posts[0].execKind != contracts.ExecutorHuman {
		t.Fatalf("expected human X-Executor-Kind, got %q", posts[0].execKind)
	}
	if posts[0].idemKey != "lifecycle:start:"+LifecycleKeyHash(taskID1, "human-start-slug") {
		t.Fatalf("unexpected human start idempotency_key: %q", posts[0].idemKey)
	}
	if posts[1].sessionHdr == "" {
		t.Fatalf("agent StartFeature should backfill X-Agent-Session from binding")
	}
	if posts[1].idemKey != "lifecycle:start:"+LifecycleKeyHash(taskID2, "agent-start-slug") {
		t.Fatalf("unexpected agent start idempotency_key: %q", posts[1].idemKey)
	}
	// Ключи для одного и того же slug, но разных taskID не должны пересекаться.
	if LifecycleKeyHash(taskID1, "same-slug") == LifecycleKeyHash(taskID2, "same-slug") {
		t.Fatalf("expected distinct LifecycleKeyHash for different task IDs with same slug")
	}
}
