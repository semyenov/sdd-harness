package inlinehelper

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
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
	var openedURL string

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

	m := New(Config{
		WorkDir:         repo,
		DefaultAgent:    "pigo",
		ControlPlaneURL: srv.URL,
		Client:          ctxclient.New(srv.URL, "dev-token"),
		OpenBrowser: func(u string) error {
			openedURL = u
			return nil
		},
	})

	// 1. Первичная загрузка снимка (Init -> snapshotMsg).
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("expected Init cmd")
	}
	_, _ = m.Update(cmd())

	v := m.View()
	if v.AltScreen {
		t.Fatalf("expected inline helper AltScreen=false, got true")
	}
	if !strings.Contains(v.Content, "control-plane: OK") || !strings.Contains(v.Content, "Запустить агента [pigo]") {
		t.Fatalf("unexpected initial inline view:\n%s", v.Content)
	}

	// 2. Tab переключает агента pigo -> codex -> agy.
	_, _ = m.Update(specialKey(tea.KeyTab))
	if m.agent != "codex" {
		t.Fatalf("expected agent=codex after Tab, got %q", m.agent)
	}

	// 3. Быстрое действие: Утвердить предложение -> возврат в меню (не выход!).
	_, _ = m.executeMenuAction("approve")
	if m.mode != modeApproveList {
		t.Fatalf("expected modeApproveList, got %v", m.mode)
	}
	_, _ = m.Update(specialKey(tea.KeyEnter))
	if m.mode != modeApproveDetail {
		t.Fatalf("expected modeApproveDetail, got %v", m.mode)
	}
	_, approveCmd := m.Update(keyMsg('a'))
	if approveCmd == nil {
		t.Fatal("expected approve cmd")
	}
	_, refreshCmd := m.Update(approveCmd())
	if approvedSHA != "sha-inline-1" {
		t.Fatalf("expected approved expected_sha256=sha-inline-1, got %q", approvedSHA)
	}
	if m.quitting || m.mode != modeMenu {
		t.Fatalf("expected inline helper to stay open in modeMenu after approve, quitting=%v mode=%v", m.quitting, m.mode)
	}
	if refreshCmd != nil {
		_, _ = m.Update(refreshCmd())
	}

	// 4. Быстрое действие: Sync -> остается в меню.
	_, syncCmd := m.executeMenuAction("sync")
	if syncCmd == nil {
		t.Fatal("expected sync cmd")
	}
	_, refreshAfterSync := m.Update(syncCmd())
	if syncCalls != 1 {
		t.Fatalf("expected 1 sync call, got %d", syncCalls)
	}
	if m.quitting || m.mode != modeMenu {
		t.Fatalf("expected helper to remain in menu after sync, quitting=%v mode=%v", m.quitting, m.mode)
	}
	if refreshAfterSync != nil {
		_, _ = m.Update(refreshAfterSync())
	}

	// 5. Быстрое действие: Web Portal -> остается в меню и вызывает opener.
	_, _ = m.executeMenuAction("web")
	if openedURL != srv.URL+"/" || m.quitting {
		t.Fatalf("expected Web Portal opened (%q) while staying in menu, got %q quitting=%v", srv.URL+"/", openedURL, m.quitting)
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
