package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func initTestGitWorktree(t *testing.T, dir string) {
	t.Helper()
	runGit := func(args ...string) {
		t.Helper()
		full := append([]string{"-c", "commit.gpgsign=false", "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)
		cmd := exec.Command("git", full...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "feat/live-journal")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "init")
}

func TestAgentLogNoteProposeAndProposalCreateCLI(t *testing.T) {
	taskID := uuid.NewString()
	msgID := uuid.NewString()
	propID := uuid.NewString()

	wt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wt, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ctxclient.SaveSessionBinding(wt, harness.SessionBinding{
		SessionID:           "sess-internal",
		AgentConversationID: "sess-log-1",
		WorktreeRoot:        wt,
		Phase:               contracts.PhaseImplement,
		TaskID:              taskID,
		SpecSlug:            "demo-spec",
	}); err != nil {
		t.Fatal(err)
	}

	var (
		mu             sync.Mutex
		lastMsgBody    map[string]any
		lastPropBody   map[string]any
		lastExecKind   string
		lastAgentKind  string
		lastSessionHdr string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastExecKind = r.Header.Get("X-Executor-Kind")
		lastAgentKind = r.Header.Get("X-Agent-Kind")
		lastSessionHdr = r.Header.Get("X-Agent-Session")
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/"+taskID+"/messages":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastMsgBody = body
			mu.Unlock()
			_, _ = w.Write([]byte(`{"message":{"id":"` + msgID + `","task_id":"` + taskID + `","kind":"status_note","audience":"team","body_markdown":"ok"},"thread_path":"/tasks/` + taskID + `","message_path":"/tasks/` + taskID + `#msg-` + msgID + `"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/proposals":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastPropBody = body
			mu.Unlock()
			kind, _ := body["kind"].(string)
			title, _ := body["title"].(string)
			_, _ = w.Write([]byte(`{"id":"` + propID + `","kind":"` + kind + `","status":"pending","blob_sha256":"abcdef1234567890","title":` + mustJSONString(t, title) + `}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Однострочный ctx agent log с автоподхватом task_id и SessionID из .ctx/session.json.
	var out, errOut bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "log", "--dir", wt, "Реализована фильтрация L0",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent log failed: %v\nstderr=%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "L0-заметка записана в задачу") {
		t.Fatalf("unexpected ctx agent log stdout: %q", out.String())
	}
	if lastMsgBody["kind"] != "status_note" || lastMsgBody["audience"] != "team" || lastMsgBody["body_markdown"] != "Реализована фильтрация L0" {
		t.Fatalf("unexpected status_note payload: %+v", lastMsgBody)
	}
	if lastExecKind != contracts.ExecutorAgent || lastSessionHdr != "sess-log-1" {
		t.Fatalf("expected agent ExecutorIdentity with sess-log-1, got exec=%q agent=%q sess=%q", lastExecKind, lastAgentKind, lastSessionHdr)
	}

	// 2. Алиас ctx agent note с --body-file, --ref, --version, --audience restricted, --idempotency-key и --json.
	noteFile := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(noteFile, []byte("Подробная заметка из файла\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "note",
		"--dir", wt,
		"--body-file", noteFile,
		"--ref", "R2",
		"--version", "v3",
		"--audience", "restricted",
		"--idempotency-key", "note-key-1",
		"--json",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent note --body-file failed: %v\nstderr=%s", err, errOut.String())
	}
	var msgJSON map[string]any
	if err := json.Unmarshal(out.Bytes(), &msgJSON); err != nil || msgJSON["id"] != msgID {
		t.Fatalf("expected JSON TaskMessage output, got %q (err=%v)", out.String(), err)
	}
	if lastMsgBody["body_markdown"] != "Подробная заметка из файла" || lastMsgBody["audience"] != "restricted" ||
		lastMsgBody["requirement_ref"] != "R2" || lastMsgBody["version_ref"] != "v3" ||
		lastMsgBody["idempotency_key"] != "note-key-1" {
		t.Fatalf("unexpected note payload: %+v", lastMsgBody)
	}

	// 2b. Ошибки валидации ctx agent log.
	if err := runCLI([]string{"--url", srv.URL, "agent", "log", "--dir", wt, "--audience", "public", "x"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for invalid --audience")
	}
	if err := runCLI([]string{"--url", srv.URL, "agent", "log", "--dir", wt}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for missing message/body")
	}
	emptyDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(emptyDir, ".git"), 0o755)
	if err := runCLI([]string{"--url", srv.URL, "agent", "log", "--dir", emptyDir, "x"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error when task_id cannot be resolved")
	}

	// 3. ctx agent propose с автоподхватом task_id и SessionID.
	if err := ctxclient.SaveSessionBinding(wt, harness.SessionBinding{
		SessionID:           "sess-internal",
		AgentConversationID: "sess-prop-1",
		WorktreeRoot:        wt,
		Phase:               contracts.PhaseImplement,
		TaskID:              taskID,
	}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "propose",
		"--dir", wt,
		"Инвариант L0-якоря",
		"--kind", "decision",
		"--body", "Всегда выбирать status_note при gate=L0",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent propose failed: %v\nstderr=%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), propID) || !strings.Contains(out.String(), "status=pending") || !strings.Contains(out.String(), "/proposals") {
		t.Fatalf("unexpected ctx agent propose output:\n%s", out.String())
	}
	if lastPropBody["task_uuid"] != taskID || lastPropBody["kind"] != "decision" ||
		lastPropBody["title"] != "Инвариант L0-якоря" || lastPropBody["body"] != "Всегда выбирать status_note при gate=L0" {
		t.Fatalf("unexpected propose payload: %+v", lastPropBody)
	}
	if lastExecKind != contracts.ExecutorAgent || lastSessionHdr != "sess-prop-1" {
		t.Fatalf("expected ExecutorIdentity with sess-prop-1, got exec=%q sess=%q", lastExecKind, lastSessionHdr)
	}

	// 3b. ctx agent propose с --kind неверным -> ошибка.
	if err := runCLI([]string{"--url", srv.URL, "agent", "propose", "--dir", wt, "Bad", "--kind", "invalid", "--body", "b"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for invalid --kind")
	}

	// 4. ProposalCreateCmd (ctx agent proposal create --dir --body-file) с автоподхватом task_uuid и SessionID.
	propFile := filepath.Join(t.TempDir(), "proposal.md")
	if err := os.WriteFile(propFile, []byte("## Находка\nИспользовать единый helper.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	lastPropBody = nil
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "proposal", "create",
		"--dir", wt,
		"--kind", "note",
		"--title", "  Единый helper  ",
		"--spec-id", "  spec-1  ",
		"--body-file", propFile,
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent proposal create --dir --body-file failed: %v\nstderr=%s", err, errOut.String())
	}
	if lastPropBody["task_uuid"] != taskID || lastPropBody["title"] != "Единый helper" || lastPropBody["spec_id"] != "spec-1" || lastPropBody["body"] != "## Находка\nИспользовать единый helper." {
		t.Fatalf("unexpected proposal create payload: %+v", lastPropBody)
	}
	if lastExecKind != contracts.ExecutorAgent || lastSessionHdr != "sess-prop-1" {
		t.Fatalf("expected ExecutorIdentity on proposal create, got exec=%q sess=%q", lastExecKind, lastSessionHdr)
	}

	// 4b. Валидация ProposalCreateCmd: пробельный --title и невалидный --task-uuid отклоняются до HTTP.
	lastPropBody = nil
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "proposal", "create",
		"--dir", wt,
		"--title", "   \t  ",
		"--body", "ok",
	}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for whitespace-only --title in ProposalCreateCmd")
	}
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "proposal", "create",
		"--dir", wt,
		"--title", "Valid",
		"--task-uuid", "not-a-uuid",
		"--body", "ok",
	}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for invalid --task-uuid in ProposalCreateCmd")
	}
	if lastPropBody != nil {
		t.Fatalf("invalid ProposalCreateCmd should fail before making HTTP request, got %+v", lastPropBody)
	}

	// 5. Ограниченное чтение --body-file: превышение 512 KiB, каталог и "-" отклоняются.
	bigFile := filepath.Join(t.TempDir(), "oversized.md")
	if err := os.WriteFile(bigFile, bytes.Repeat([]byte("a"), int(maxBodyFileBytes)+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "log", "--dir", wt, "--body-file", bigFile}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected size-limit error for oversized --body-file in ctx agent log")
	}
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "propose", "--dir", wt, "Big", "--body-file", bigFile}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected size-limit error for oversized --body-file in ctx agent propose")
	}
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "log", "--dir", wt, "--body-file", "-"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for --body-file -")
	}
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "log", "--dir", wt, "--body-file", t.TempDir()}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for directory --body-file")
	}
}

func TestAgentCheckAndPhaseLifecycleL0PulseAndNoLog(t *testing.T) {
	taskID := uuid.NewString()
	wt := t.TempDir()
	initTestGitWorktree(t, wt)

	if err := os.MkdirAll(filepath.Join(wt, ".harness"), 0o755); err != nil {
		t.Fatal(err)
	}
	checksJSON := `{"steps":[{"name":"echo-ok","command":["sh","-c","echo SECRET_LEAK_TOKEN_12345"]}]}`
	if err := os.WriteFile(filepath.Join(wt, ".harness", "checks.json"), []byte(checksJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ctxclient.SaveSessionBinding(wt, harness.SessionBinding{
		SessionID:           "sess-chk",
		AgentConversationID: "sess-chk-conv",
		WorktreeRoot:        wt,
		Phase:               contracts.PhaseImplement,
		TaskID:              taskID,
		SpecSlug:            "live-journal",
		SpecApproved:        true,
		SpecSHA256:          "abc123",
	}); err != nil {
		t.Fatal(err)
	}

	var (
		mu       sync.Mutex
		posted   []map[string]any
		sessions []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/"+taskID+"/messages":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			posted = append(posted, body)
			sessions = append(sessions, r.Header.Get("X-Agent-Session"))
			mu.Unlock()
			_, _ = w.Write([]byte(`{"message":{"id":"` + uuid.NewString() + `","task_id":"` + taskID + `","kind":"status_note"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/"+taskID:
			_, _ = w.Write([]byte(`{"task":{"id":"` + taskID + `","revision":1,"status":"in_progress","phase":"implement"}}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/tasks/"+taskID:
			_, _ = w.Write([]byte(`{"id":"` + taskID + `","revision":2,"status":"in_review","phase":"review"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	// 1. ctx agent check (онлайн): отправляет метаданно-чистый status_note без утечки stdout.
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "check", "--dir", wt}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent check failed: %v\nstderr=%s", err, errOut.String())
	}
	mu.Lock()
	if len(posted) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 L0 status_note from ctx agent check, got %d", len(posted))
	}
	checkBody, _ := posted[0]["body_markdown"].(string)
	checkKind, _ := posted[0]["kind"].(string)
	checkSess := sessions[0]
	mu.Unlock()
	if checkKind != "status_note" || !strings.Contains(checkBody, "PASS") || !strings.Contains(checkBody, "`echo-ok`=PASS") {
		t.Fatalf("unexpected check status_note: kind=%q body=%q", checkKind, checkBody)
	}
	if strings.Contains(checkBody, "SECRET_LEAK_TOKEN_12345") {
		t.Fatalf("check status_note leaked raw stdout: %q", checkBody)
	}
	if checkSess != "sess-chk-conv" {
		t.Fatalf("expected X-Agent-Session=sess-chk-conv, got %q", checkSess)
	}

	// 2. ctx agent check --no-log: сетевой отправки L0-заметки не выполняется.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "check", "--dir", wt, "--no-log"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent check --no-log failed: %v", err)
	}
	mu.Lock()
	countAfterNoLog := len(posted)
	mu.Unlock()
	if countAfterNoLog != 1 {
		t.Fatalf("expected no additional status_note with --no-log, got %d total", countAfterNoLog)
	}

	// 3. ctx agent phase review: отправляет L0-заметку о смене фазы; повтор с --no-log не шлет.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "phase", "review", "--dir", wt}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent phase review failed: %v\nstderr=%s", err, errOut.String())
	}
	mu.Lock()
	if len(posted) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 total status_notes after phase review, got %d", len(posted))
	}
	phaseBody, _ := posted[1]["body_markdown"].(string)
	mu.Unlock()
	if !strings.Contains(phaseBody, "review") || !strings.Contains(phaseBody, "feat/live-journal") {
		t.Fatalf("unexpected phase status_note: %q", phaseBody)
	}

	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "phase", "spec", "--dir", wt, "--no-log"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent phase spec --no-log failed: %v", err)
	}
	mu.Lock()
	countAfterPhaseNoLog := len(posted)
	mu.Unlock()
	if countAfterPhaseNoLog != 2 {
		t.Fatalf("expected no additional status_note with phase --no-log, got %d total", countAfterPhaseNoLog)
	}

	// 3b. Повторный check и повторный phase review получают уникальные idempotency_key (не дедуплицируются и не конфликтуют 409).
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "check", "--dir", wt}, nil, &out, &errOut); err != nil {
		t.Fatalf("second ctx agent check failed: %v", err)
	}
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "phase", "review", "--dir", wt}, nil, &out, &errOut); err != nil {
		t.Fatalf("second ctx agent phase review failed: %v", err)
	}
	mu.Lock()
	if len(posted) != 4 {
		mu.Unlock()
		t.Fatalf("expected 4 total status_notes after repeated check and phase, got %d", len(posted))
	}
	checkKey1, _ := posted[0]["idempotency_key"].(string)
	phaseKey1, _ := posted[1]["idempotency_key"].(string)
	checkKey2, _ := posted[2]["idempotency_key"].(string)
	phaseKey2, _ := posted[3]["idempotency_key"].(string)
	mu.Unlock()
	if checkKey1 == "" || checkKey2 == "" || checkKey1 == checkKey2 {
		t.Fatalf("expected distinct idempotency_key on repeated check runs, got %q and %q", checkKey1, checkKey2)
	}
	if phaseKey1 == "" || phaseKey2 == "" || phaseKey1 == phaseKey2 {
		t.Fatalf("expected distinct idempotency_key on repeated phase transitions, got %q and %q", phaseKey1, phaseKey2)
	}

	// 4. Недоступный control-plane -> fail-open: ctx agent check завершается успешно по локальным проверкам.
	offlineURL := srv.URL
	srv.Close()
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", offlineURL, "--token", "tok", "agent", "check", "--dir", wt}, nil, &out, &errOut); err != nil {
		t.Fatalf("expected fail-open success for ctx agent check when server offline, got: %v", err)
	}
}

func TestStartAndFinishLifecycleL0PulseAndNoLog(t *testing.T) {
	taskID1 := uuid.NewString()
	taskID2 := uuid.NewString()

	repo := t.TempDir()
	initTestGitWorktree(t, repo)

	var (
		mu          sync.Mutex
		postedNotes []map[string]any
		createCount int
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
			createCount++
			id := taskID1
			if createCount > 1 {
				id = taskID2
			}
			mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"` + id + `","revision":1,"status":"in_progress","phase":"spec"}`))
		case r.Method == http.MethodGet && (r.URL.Path == "/api/v1/tasks/"+taskID1 || r.URL.Path == "/api/v1/tasks/"+taskID2):
			id := strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/")
			_, _ = w.Write([]byte(`{"task":{"id":"` + id + `","revision":1,"status":"in_progress","phase":"implement"}}`))
		case r.Method == http.MethodPatch && (r.URL.Path == "/api/v1/tasks/"+taskID1 || r.URL.Path == "/api/v1/tasks/"+taskID2):
			id := strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/")
			_, _ = w.Write([]byte(`{"id":"` + id + `","revision":2,"status":"in_review","phase":"review"}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/tasks/") && strings.HasSuffix(r.URL.Path, "/messages"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			postedNotes = append(postedNotes, body)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"message":{"id":"` + uuid.NewString() + `","kind":"status_note"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. ctx agent start (по умолчанию) -> отправляет L0-заметку о создании worktree.
	var out, errOut bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "start", "alpha-log",
		"--repo", repo,
		"--why", "Проверка L0-пульса start",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent start failed: %v\nstderr=%s", err, errOut.String())
	}
	mu.Lock()
	if len(postedNotes) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 start L0 note, got %d", len(postedNotes))
	}
	startBody, _ := postedNotes[0]["body_markdown"].(string)
	startKey, _ := postedNotes[0]["idempotency_key"].(string)
	mu.Unlock()
	wantStartKey := "lifecycle:start:" + ctxclient.LifecycleKeyHash(taskID1, "alpha-log")
	if !strings.Contains(startBody, "feat/alpha-log") || !strings.Contains(startBody, "alpha-log") || startKey != wantStartKey {
		t.Fatalf("unexpected start L0 note: key=%q (want %q) body=%q", startKey, wantStartKey, startBody)
	}

	// 2. ctx agent start --no-log -> не отправляет L0-заметку.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "start", "beta-nolog",
		"--why", "проверка флага --no-log",
		"--repo", repo,
		"--no-log",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent start --no-log failed: %v\nstderr=%s", err, errOut.String())
	}
	mu.Lock()
	afterNoLogStart := len(postedNotes)
	mu.Unlock()
	if afterNoLogStart != 1 {
		t.Fatalf("expected no L0 note for start --no-log, got %d total", afterNoLogStart)
	}

	// 3. ctx agent finish --no-sync (архивация) -> отправляет L0-заметку о финализации.
	wtAlpha := filepath.Join(repo, ".worktrees", "feat-alpha-log")
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "finish", "alpha-log",
		"--dir", wtAlpha,
		"--no-sync",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent finish failed: %v\nstderr=%s", err, errOut.String())
	}
	mu.Lock()
	if len(postedNotes) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 total L0 notes after finish, got %d", len(postedNotes))
	}
	finishBody, _ := postedNotes[1]["body_markdown"].(string)
	mu.Unlock()
	if !strings.Contains(finishBody, "Финализация alpha-log") || !strings.Contains(finishBody, "archived=true") {
		t.Fatalf("unexpected finish L0 note: %q", finishBody)
	}

	// 4. ctx agent finish --no-sync --no-log -> не отправляет L0-заметку.
	wtBeta := filepath.Join(repo, ".worktrees", "feat-beta-nolog")
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "finish", "beta-nolog",
		"--dir", wtBeta,
		"--no-sync",
		"--no-log",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent finish --no-log failed: %v\nstderr=%s", err, errOut.String())
	}
	mu.Lock()
	afterNoLogFinish := len(postedNotes)
	mu.Unlock()
	if afterNoLogFinish != 2 {
		t.Fatalf("expected no L0 note for finish --no-log, got %d total", afterNoLogFinish)
	}
}

func mustJSONString(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
