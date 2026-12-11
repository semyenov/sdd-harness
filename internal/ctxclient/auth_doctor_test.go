package ctxclient_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func TestCredentialsStorePermissionsAndCRUD(t *testing.T) {
	baseDir := t.TempDir()
	credsDir := filepath.Join(baseDir, "sdd-creds")
	credsPath := filepath.Join(credsDir, "credentials.json")
	t.Setenv("SDD_CREDENTIALS_PATH", credsPath)

	gotPath, err := ctxclient.CredentialsPath()
	if err != nil {
		t.Fatalf("CredentialsPath: %v", err)
	}
	if gotPath != credsPath {
		t.Fatalf("expected %q, got %q", credsPath, gotPath)
	}

	// Отсутствующий файл возвращает пустое хранилище без ошибки.
	empty, err := ctxclient.LoadCredentials()
	if err != nil {
		t.Fatalf("LoadCredentials missing file: %v", err)
	}
	if empty.ActiveProfile != "" || len(empty.Profiles) != 0 {
		t.Fatalf("expected empty store, got %+v", empty)
	}

	// Валидация имен профилей.
	for _, valid := range []string{"default", "admin", "dev.local_1-ok", strings.Repeat("a", 64)} {
		if err := ctxclient.ValidateProfileName(valid); err != nil {
			t.Fatalf("expected valid profile name %q, got error: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "bad space", "bad/slash", "bad:colon", strings.Repeat("a", 65)} {
		if err := ctxclient.ValidateProfileName(invalid); err == nil {
			t.Fatalf("expected invalid profile name %q to fail", invalid)
		}
	}

	// Сохранение профилей, права 0700/0600, переключение и удаление.
	if err := empty.SetProfile(ctxclient.AuthProfile{
		Name:        "admin",
		URL:         "HTTP://127.0.0.1:8799/",
		Token:       "tok-admin-secret-1",
		ActorID:     "u-admin",
		DisplayName: "Admin",
		Role:        string(contracts.RoleAdmin),
	}, true); err != nil {
		t.Fatalf("SetProfile admin: %v", err)
	}
	if err := empty.SetProfile(ctxclient.AuthProfile{
		Name:        "dev",
		URL:         "https://CP.Example.COM:443/portal/",
		Token:       "tok-dev-secret-2",
		ActorID:     "u-dev",
		DisplayName: "Developer",
		Role:        string(contracts.RoleMember),
	}, true); err != nil {
		t.Fatalf("SetProfile dev: %v", err)
	}
	if err := ctxclient.SaveCredentials(empty); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}

	dirInfo, err := os.Stat(credsDir)
	if err != nil {
		t.Fatalf("stat credsDir: %v", err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("expected credentials dir mode 0700, got %04o", dirInfo.Mode().Perm())
	}
	fileInfo, err := os.Stat(credsPath)
	if err != nil {
		t.Fatalf("stat credsPath: %v", err)
	}
	if fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("expected credentials file mode 0600, got %04o", fileInfo.Mode().Perm())
	}

	loaded, err := ctxclient.LoadCredentials()
	if err != nil {
		t.Fatalf("LoadCredentials: %v", err)
	}
	if loaded.ActiveProfile != "dev" {
		t.Fatalf("expected active profile dev, got %q", loaded.ActiveProfile)
	}
	active, ok := loaded.ActiveAuthProfile()
	if !ok || active.URL != "https://cp.example.com/portal" || active.Token != "tok-dev-secret-2" {
		t.Fatalf("unexpected active profile: ok=%v profile=%+v", ok, active)
	}
	if got := ctxclient.ActiveProfileURL(); got != "https://cp.example.com/portal" {
		t.Fatalf("expected ActiveProfileURL https://cp.example.com/portal, got %q", got)
	}

	// SwitchProfile
	if _, err := loaded.SwitchProfile("missing"); err == nil {
		t.Fatal("expected SwitchProfile(missing) to fail")
	}
	switched, err := loaded.SwitchProfile("admin")
	if err != nil || switched.Name != "admin" || loaded.ActiveProfile != "admin" {
		t.Fatalf("SwitchProfile admin failed: err=%v switched=%+v active=%q", err, switched, loaded.ActiveProfile)
	}

	// DeleteProfile активного профиля очищает ActiveProfile, не переключаясь молча на другой профиль.
	removed, err := loaded.DeleteProfile("")
	if err != nil || !removed {
		t.Fatalf("DeleteProfile active failed: removed=%v err=%v", removed, err)
	}
	if loaded.ActiveProfile != "" {
		t.Fatalf("expected ActiveProfile cleared after deleting active profile, got %q", loaded.ActiveProfile)
	}
	if _, ok := loaded.Profiles["admin"]; ok {
		t.Fatal("expected admin profile deleted")
	}
}

func TestNormalizeOriginURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"http://127.0.0.1:8799", "http://127.0.0.1:8799"},
		{"HTTP://LOCALHOST:8799/api/v1/me?x=1", "http://localhost:8799"},
		{"https://CP.Example.com:443/portal/", "https://cp.example.com"},
		{"http://example.com:80/", "http://example.com"},
		{"http://[::1]:8799/sub", "http://[::1]:8799"},
		{"https://[::1]/", "https://[::1]"},
	}
	for _, tc := range cases {
		got, err := ctxclient.NormalizeOriginURL(tc.in)
		if err != nil {
			t.Fatalf("NormalizeOriginURL(%q) unexpected err: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeOriginURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "ftp://example.com", "http:///nohost", "javascript:alert(1)", "https://user:pass@cp.example.com"} {
		if got, err := ctxclient.NormalizeOriginURL(bad); err == nil {
			t.Fatalf("NormalizeOriginURL(%q) expected error, got %q", bad, got)
		}
	}
}

func TestResolveTokenWithSourcePrecedenceAndOriginMatching(t *testing.T) {
	credsPath := filepath.Join(t.TempDir(), "credentials.json")
	t.Setenv("SDD_CREDENTIALS_PATH", credsPath)
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	repo := t.TempDir()
	envDir := filepath.Join(repo, "deploy", "docker")
	if err := os.MkdirAll(envDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dotEnvPath := filepath.Join(envDir, ".env")
	if err := os.WriteFile(dotEnvPath, []byte("AGENT_CONTROL_PLANE_TOKEN=dotenv-tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Сохраняем профиль для http://127.0.0.1:8799.
	store := &ctxclient.CredentialsStore{Profiles: map[string]ctxclient.AuthProfile{}}
	if err := store.SetProfile(ctxclient.AuthProfile{
		Name:  "local-admin",
		URL:   "http://127.0.0.1:8799",
		Token: "profile-tok",
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := ctxclient.SaveCredentials(store); err != nil {
		t.Fatal(err)
	}

	// 1. flag > env > profile > dotenv
	t.Setenv("CONTROL_PLANE_TOKEN", "env-cp-tok")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "env-agent-tok")
	tok, src := ctxclient.ResolveTokenWithSource("http://127.0.0.1:8799", "flag-tok", repo)
	if tok != "flag-tok" || src != "flag" {
		t.Fatalf("expected flag precedence, got (%q, %q)", tok, src)
	}

	// 2. CONTROL_PLANE_TOKEN
	tok, src = ctxclient.ResolveTokenWithSource("http://127.0.0.1:8799", "", repo)
	if tok != "env-cp-tok" || src != "env:CONTROL_PLANE_TOKEN" {
		t.Fatalf("expected CONTROL_PLANE_TOKEN precedence, got (%q, %q)", tok, src)
	}

	// 3. AGENT_CONTROL_PLANE_TOKEN
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	tok, src = ctxclient.ResolveTokenWithSource("http://127.0.0.1:8799", "", repo)
	if tok != "env-agent-tok" || src != "env:AGENT_CONTROL_PLANE_TOKEN" {
		t.Fatalf("expected AGENT_CONTROL_PLANE_TOKEN precedence, got (%q, %q)", tok, src)
	}

	// 4. Active profile when origin matches (включая подпуть и регистр)
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")
	tok, src = ctxclient.ResolveTokenWithSource("HTTP://127.0.0.1:8799/portal/", "", repo)
	if tok != "profile-tok" || src != "profile:local-admin" {
		t.Fatalf("expected matching profile token, got (%q, %q)", tok, src)
	}

	// 4b. Cross-origin MUST NOT leak profile token!
	tok, src = ctxclient.ResolveTokenWithSource("https://other.example.com", "", repo)
	if tok != "" || src != "none" {
		t.Fatalf("expected no cross-origin leakage, got (%q, %q)", tok, src)
	}

	// 4c. Different loopback port does NOT match profile origin -> falls through to loopback .env.
	tok, src = ctxclient.ResolveTokenWithSource("http://127.0.0.1:9999", "", repo)
	if tok != "dotenv-tok" || !strings.HasPrefix(src, "dotenv:") {
		t.Fatalf("expected fallback to dotenv on different loopback port, got (%q, %q)", tok, src)
	}

	// 5. Empty baseURL uses active profile.
	tok, src = ctxclient.ResolveTokenWithSource("", "", repo)
	if tok != "profile-tok" || src != "profile:local-admin" {
		t.Fatalf("expected empty baseURL to use active profile, got (%q, %q)", tok, src)
	}

	// ResolveLocalToken сохраняет обратную совместимость.
	if got := ctxclient.ResolveLocalToken("http://127.0.0.1:8799", "", repo); got != "profile-tok" {
		t.Fatalf("ResolveLocalToken expected profile-tok, got %q", got)
	}
}

func TestRunDoctorChecksAndNoSecretLeakage(t *testing.T) {
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	const secretToken = "super-secret-doctor-token-987654"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":        "ok",
				"postgres_ok":   true,
				"openviking_ok": true,
			})
		case "/api/v1/me":
			if r.Header.Get("Authorization") != "Bearer "+secretToken {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{
				ID:   "u-dev",
				Name: "Dev User",
				Role: contracts.RoleAdmin,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Сохраняем профиль для тестового сервера.
	store := &ctxclient.CredentialsStore{Profiles: map[string]ctxclient.AuthProfile{}}
	if err := store.SetProfile(ctxclient.AuthProfile{
		Name:  "test-admin",
		URL:   srv.URL,
		Token: secretToken,
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := ctxclient.SaveCredentials(store); err != nil {
		t.Fatal(err)
	}

	// Готовим git-репозиторий исходников ctx с хуком .agents/hooks.json.
	repo := initDoctorCTXSourceRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".agents", "hooks.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Создаем временный Unix-сокет в /tmp/sdd-* (учитывая ограничение sun_path 104 байта на macOS).
	sockDir, err := os.MkdirTemp("/tmp", "sdd-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "h.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				buf := make([]byte, 4096)
				n, _ := c.Read(buf)
				if strings.Contains(string(buf[:n]), `"health"`) {
					_, _ = c.Write([]byte(`{"decision":"allow","status":"ok","health":{"version":"dev","pid":1,"started_at":"2026-01-01T00:00:00Z","uptime_seconds":1,"sse":{"state":"disabled","connected":false},"audit_spool":{"active_markers":0,"pending_events":0,"blocked":false},"wake":{}}}` + "\n"))
				} else {
					_, _ = c.Write([]byte(`{"decision":"allow","status":"dry_run_ok"}` + "\n"))
				}
			}(conn)
		}
	}()

	// Искусственный "устаревший" бинарник (mtime на час раньше HEAD).
	fakeBin := filepath.Join(t.TempDir(), "ctx")
	if err := os.WriteFile(fakeBin, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(fakeBin, past, past); err != nil {
		t.Fatal(err)
	}

	// AuditSpool с неразрешенным маркером -> должен дать audit_spool=fail и подсказку ctx unlock.
	stateDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := spool.WritePendingMarker(harness.PendingActionMarker{
		ActionID:  "act-1",
		SessionID: "sess-1",
		AgentKind: "agy",
		Phase:     contracts.PhaseImplement,
		ToolName:  "edit_file",
		HookEvent: "pre_tool",
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	rep := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            repo,
		BaseURL:        srv.URL,
		SockPath:       sockPath,
		StateDir:       stateDir,
		ExecutablePath: fakeBin,
	})

	rawJSON, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawJSON), secretToken) {
		t.Fatalf("doctor report leaked raw token: %s", string(rawJSON))
	}
	if rep.OK {
		t.Fatalf("expected rep.OK=false due to unresolved audit_spool marker, got report: %s", string(rawJSON))
	}
	if rep.TokenSource != "profile:test-admin" {
		t.Fatalf("expected token_source profile:test-admin, got %q", rep.TokenSource)
	}
	if rep.Actor == nil || rep.Actor.ID != "u-dev" || rep.Actor.Role != contracts.RoleAdmin {
		t.Fatalf("unexpected actor: %+v", rep.Actor)
	}

	checks := map[string]ctxclient.DoctorCheck{}
	for _, c := range rep.Checks {
		checks[c.Name] = c
	}
	if checks["control_plane"].Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected control_plane=ok, got %+v", checks["control_plane"])
	}
	if checks["auth"].Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected auth=ok, got %+v", checks["auth"])
	}
	if checks["harnessd"].Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected harnessd=ok, got %+v", checks["harnessd"])
	}
	if checks["binaries"].Status != ctxclient.DoctorStatusWarn || !strings.Contains(checks["binaries"].Hint, "make reload-cp && make install-local") {
		t.Fatalf("expected stale binaries warn with rebuild hint, got %+v", checks["binaries"])
	}
	if checks["hooks"].Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected hooks=ok, got %+v", checks["hooks"])
	}
	if checks["audit_spool"].Status != ctxclient.DoctorStatusFail || !strings.Contains(checks["audit_spool"].Hint, "ctx unlock") {
		t.Fatalf("expected audit_spool=fail with ctx unlock hint, got %+v", checks["audit_spool"])
	}

	// Теперь проверяем сценарий не-git каталога и чистого stateDir -> OK=true (при свежем бинарнике).
	freshNow := time.Now().Add(time.Minute)
	if err := os.Chtimes(fakeBin, freshNow, freshNow); err != nil {
		t.Fatal(err)
	}
	cleanState := t.TempDir()
	nonGitDir := t.TempDir()
	repClean := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            nonGitDir,
		BaseURL:        srv.URL,
		SockPath:       sockPath,
		StateDir:       cleanState,
		ExecutablePath: fakeBin,
	})
	if !repClean.OK {
		t.Fatalf("expected repClean.OK=true, got %+v", repClean)
	}
	// Read-only гарантия: RunDoctor не создает audit_spool в пустом stateDir.
	if _, err := os.Stat(filepath.Join(cleanState, "audit_spool")); !os.IsNotExist(err) {
		t.Fatalf("expected RunDoctor to remain read-only and not create audit_spool dir")
	}

	// Проверяем 401 auth -> fail с подсказкой ctx auth login и без утечки плохого токена.
	const badToken = "wrong-secret-token-0000"
	rep401 := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            nonGitDir,
		BaseURL:        srv.URL,
		ExplicitToken:  badToken,
		SockPath:       sockPath,
		StateDir:       cleanState,
		ExecutablePath: fakeBin,
	})
	raw401, _ := json.Marshal(rep401)
	if strings.Contains(string(raw401), badToken) {
		t.Fatalf("401 report leaked bad token: %s", string(raw401))
	}
	if rep401.OK {
		t.Fatalf("expected rep401.OK=false")
	}
	var authCh ctxclient.DoctorCheck
	for _, c := range rep401.Checks {
		if c.Name == "auth" {
			authCh = c
		}
	}
	if authCh.Status != ctxclient.DoctorStatusFail || !strings.Contains(authCh.Hint, "ctx auth login") {
		t.Fatalf("expected auth=fail with ctx auth login hint, got %+v", authCh)
	}
}

func initDoctorCTXSourceRepo(t *testing.T) string {
	t.Helper()
	return initDoctorGitRepoWithFiles(t, map[string]string{
		"README.md":       "# CTX Source Test\n",
		"go.mod":          "module github.com/sdd-harness/sdd-harness\n\ngo 1.26\n",
		"cmd/ctx/main.go": "package main\n\nfunc main() {}\n",
	}, true)
}

func initDoctorGitRepoWithFiles(t *testing.T, files map[string]string, commit bool) string {
	t.Helper()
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
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if commit {
		runGit("add", ".")
		runGit("-c", "commit.gpgsign=false", "commit", "-m", "initial")
	}
	return dir
}

func TestCredentialsHardeningSymlinksControlsAndDanglingActive(t *testing.T) {
	baseDir := t.TempDir()

	// 1. SaveCredentials отклоняет симлинк вместо каталога.
	realDir := filepath.Join(baseDir, "real-dir")
	if err := os.MkdirAll(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(baseDir, "link-dir")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(linkDir, "credentials.json"))
	if err := ctxclient.SaveCredentials(&ctxclient.CredentialsStore{Profiles: map[string]ctxclient.AuthProfile{}}); err == nil {
		t.Fatal("expected SaveCredentials to reject symlinked parent directory")
	}

	// 2. SaveCredentials и LoadCredentials отклоняют симлинк вместо файла credentials.json.
	safeDir := filepath.Join(baseDir, "ctx")
	if err := os.MkdirAll(safeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(baseDir, "outside.json")
	if err := os.WriteFile(targetFile, []byte(`{"profiles":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	linkFile := filepath.Join(safeDir, "credentials.json")
	if err := os.Symlink(targetFile, linkFile); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDD_CREDENTIALS_PATH", linkFile)
	if err := ctxclient.SaveCredentials(&ctxclient.CredentialsStore{Profiles: map[string]ctxclient.AuthProfile{}}); err == nil {
		t.Fatal("expected SaveCredentials to reject symlinked credentials.json")
	}
	if _, err := ctxclient.LoadCredentials(); err == nil {
		t.Fatal("expected LoadCredentials to reject symlinked credentials.json")
	}
	if err := os.Remove(linkFile); err != nil {
		t.Fatal(err)
	}

	// 3. Существующий каталог ctx с 0755 приводится к 0700 при SaveCredentials.
	if err := ctxclient.SaveCredentials(&ctxclient.CredentialsStore{Profiles: map[string]ctxclient.AuthProfile{}}); err != nil {
		t.Fatalf("SaveCredentials into existing ctx dir: %v", err)
	}
	dInfo, err := os.Stat(safeDir)
	if err != nil {
		t.Fatal(err)
	}
	if dInfo.Mode().Perm() != 0o700 {
		t.Fatalf("expected existing ctx dir tightened to 0700, got %04o", dInfo.Mode().Perm())
	}

	// 4. LoadCredentials отклоняет не-обычный файл (каталог вместо credentials.json).
	dirAsFile := filepath.Join(baseDir, "creds-as-dir")
	if err := os.MkdirAll(dirAsFile, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDD_CREDENTIALS_PATH", dirAsFile)
	if _, err := ctxclient.LoadCredentials(); err == nil {
		t.Fatal("expected LoadCredentials to reject directory path")
	}

	// 5. LoadCredentials нормализует пропущенное поле "name" из ключа map.
	handEditedPath := filepath.Join(safeDir, "hand-edited.json")
	if err := os.WriteFile(handEditedPath, []byte(`{
  "active_profile": "hand",
  "profiles": {
    "hand": {
      "url": "http://127.0.0.1:8799",
      "token": "hand-secret-tok"
    }
  }
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDD_CREDENTIALS_PATH", handEditedPath)
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")
	loaded, err := ctxclient.LoadCredentials()
	if err != nil {
		t.Fatalf("LoadCredentials hand-edited: %v", err)
	}
	if prof, ok := loaded.ActiveAuthProfile(); !ok || prof.Name != "hand" {
		t.Fatalf("expected normalized prof.Name='hand', got ok=%v prof=%+v", ok, prof)
	}
	if _, src := ctxclient.ResolveTokenWithSource("http://127.0.0.1:8799", "", t.TempDir()); src != "profile:hand" {
		t.Fatalf("expected profile:hand source for omitted name, got %q", src)
	}

	// 6. SetProfile отклоняет управляющие символы (\r, \n, \x00, 0x1f, 0x7f) без утечки секрета.
	for _, badTok := range []string{"tok\nline2", "tok\r", "tok\x00null", "tok\x1fctl", "tok\x7fdel"} {
		err := loaded.SetProfile(ctxclient.AuthProfile{
			Name:  "bad",
			URL:   "http://127.0.0.1:8799",
			Token: badTok,
		}, false)
		if err == nil {
			t.Fatalf("expected SetProfile to reject control-char token %q", badTok)
		}
		if strings.Contains(err.Error(), badTok) {
			t.Fatalf("SetProfile error leaked token: %v", err)
		}
	}

	// 7. DeleteProfile очищает висячий active_profile даже если ключа нет в Profiles.
	dangling := &ctxclient.CredentialsStore{
		ActiveProfile: "ghost",
		Profiles:      map[string]ctxclient.AuthProfile{},
	}
	removed, err := dangling.DeleteProfile("ghost")
	if err != nil || removed {
		t.Fatalf("expected removed=false err=nil for dangling active_profile, got removed=%v err=%v", removed, err)
	}
	if dangling.ActiveProfile != "" {
		t.Fatalf("expected dangling ActiveProfile cleared, got %q", dangling.ActiveProfile)
	}

	// 8. NormalizeOriginURL не раскрывает пароль из userinfo в сообщении об ошибке парсинга.
	for _, badURL := range []string{
		"https://alice:top-secret-pw@cp.example.com",
		"https://alice:top-secret-pw@bad host:8799",
	} {
		_, err := ctxclient.NormalizeOriginURL(badURL)
		if err == nil {
			t.Fatalf("expected NormalizeOriginURL(%q) error", badURL)
		}
		if strings.Contains(err.Error(), "top-secret-pw") {
			t.Fatalf("NormalizeOriginURL error leaked password: %v", err)
		}
	}
}

func TestResolveTokenLoopbackSchemeAndUserinfoGuard(t *testing.T) {
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	repo := t.TempDir()
	envDir := filepath.Join(repo, "deploy", "docker")
	if err := os.MkdirAll(envDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envDir, ".env"), []byte("AGENT_CONTROL_PLANE_TOKEN=dotenv-loopback-only\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, badURL := range []string{
		"ftp://localhost:8799",
		"file://localhost/etc/passwd",
		"http://user:pass@127.0.0.1:8799",
		"https://user@localhost:8799",
	} {
		tok, src := ctxclient.ResolveTokenWithSource(badURL, "", repo)
		if tok != "" || src != "none" {
			t.Fatalf("expected no dotenv resolution for %q, got (%q, %q)", badURL, tok, src)
		}
	}
}

func TestRunDoctorReadOnlyAuditSpoolSubdirHooksLookPathBinariesAndSecretHygiene(t *testing.T) {
	// 1. AuditSpool строго read-only: существующий пустой каталог audit_spool НЕ мутируется (не создаются producer_id/markers/events/reconciled).
	credsPath := filepath.Join(t.TempDir(), "credentials.json")
	t.Setenv("SDD_CREDENTIALS_PATH", credsPath)
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	const secretBodyMarker = "INTERNAL-SECRET-STACK-TRACE-500"
	var sawExecutorHeader string
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":        "ok",
				"postgres_ok":   true,
				"openviking_ok": true,
			})
		case "/api/v1/me":
			sawExecutorHeader = r.Header.Get("X-Executor-Kind")
			switch mode {
			case "500":
				http.Error(w, secretBodyMarker, http.StatusInternalServerError)
			case "empty_id":
				_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{ID: "", Name: "NoID", Role: contracts.RoleAdmin})
			default:
				if r.Header.Get("Authorization") != "Bearer valid-tok" {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{ID: "u-agent", Name: "Agent", Role: contracts.RoleAdmin})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Готовим git-репозиторий исходников ctx с хуком в корне и проверяем из вложенного подкаталога.
	repo := initDoctorCTXSourceRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".agents", "hooks.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(repo, "cmd", "nested")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Готовим свежий ctx и устаревший harnessd через PATH (симлинк -> реальный устаревший файл).
	binDir := t.TempDir()
	freshCtx := filepath.Join(binDir, "ctx")
	if err := os.WriteFile(freshCtx, []byte("ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Minute)
	if err := os.Chtimes(freshCtx, future, future); err != nil {
		t.Fatal(err)
	}
	pathDir := t.TempDir()
	realOldDaemon := filepath.Join(t.TempDir(), "harnessd-real")
	if err := os.WriteFile(realOldDaemon, []byte("daemon"), 0o755); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(realOldDaemon, past, past); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realOldDaemon, filepath.Join(pathDir, "harnessd")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", pathDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// Существующий пустой каталог audit_spool (без producer_id/markers/events).
	roStateDir := t.TempDir()
	roSpoolRoot := filepath.Join(roStateDir, "audit_spool")
	if err := os.MkdirAll(roSpoolRoot, 0o700); err != nil {
		t.Fatal(err)
	}

	rep := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            subDir,
		BaseURL:        srv.URL,
		ExplicitToken:  "valid-tok",
		ExecutorKind:   contracts.ExecutorAgent,
		SockPath:       filepath.Join(t.TempDir(), "missing.sock"),
		StateDir:       roStateDir,
		ExecutablePath: freshCtx,
	})
	// Проверяем, что audit_spool остался строго нетронутым!
	entries, err := os.ReadDir(roSpoolRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected checkAuditSpool to be strictly read-only, but found created entries: %v", entries)
	}
	if rep.ExecutorKind != contracts.ExecutorAgent || sawExecutorHeader != contracts.ExecutorAgent {
		t.Fatalf("expected executor_kind=agent propagated (report=%q, header=%q)", rep.ExecutorKind, sawExecutorHeader)
	}
	byName := map[string]ctxclient.DoctorCheck{}
	for _, c := range rep.Checks {
		byName[c.Name] = c
	}
	if byName["hooks"].Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected hooks=ok from nested subdir via git toplevel, got %+v", byName["hooks"])
	}
	if byName["binaries"].Status != ctxclient.DoctorStatusWarn || !strings.Contains(byName["binaries"].Summary, "harnessd") {
		t.Fatalf("expected stale harnessd detected via PATH symlink, got %+v", byName["binaries"])
	}
	if !strings.Contains(byName["auth"].Summary, "executor_kind=agent") {
		t.Fatalf("expected executor_kind in auth summary, got %+v", byName["auth"])
	}

	// 2. Поврежденный маркер и файл вместо каталога audit_spool -> fail.
	fileStateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(fileStateDir, "audit_spool"), []byte("not-a-dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	repFileSpool := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            t.TempDir(),
		BaseURL:        srv.URL,
		ExplicitToken:  "valid-tok",
		StateDir:       fileStateDir,
		ExecutablePath: freshCtx,
	})
	if repFileSpool.OK {
		t.Fatalf("expected fail when audit_spool is not a dir")
	}

	corruptSpoolState := t.TempDir()
	if err := os.MkdirAll(filepath.Join(corruptSpoolState, "audit_spool", "markers"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corruptSpoolState, "audit_spool", "markers", "bad.json"), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	repCorruptMarker := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            t.TempDir(),
		BaseURL:        srv.URL,
		ExplicitToken:  "valid-tok",
		StateDir:       corruptSpoolState,
		ExecutablePath: freshCtx,
	})
	if repCorruptMarker.OK {
		t.Fatalf("expected fail on corrupt audit_spool marker JSON")
	}

	// 3. HTTP 500 от /api/v1/me не раскрывает apiErr.Body.
	mode = "500"
	rep500 := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            t.TempDir(),
		BaseURL:        srv.URL,
		ExplicitToken:  "valid-tok",
		StateDir:       t.TempDir(),
		ExecutablePath: freshCtx,
	})
	raw500, _ := json.Marshal(rep500)
	if strings.Contains(string(raw500), secretBodyMarker) {
		t.Fatalf("doctor report leaked 500 response body: %s", string(raw500))
	}
	if rep500.OK {
		t.Fatalf("expected fail on 500 /api/v1/me")
	}

	// 4. Пустой actor.id от /api/v1/me -> fail.
	mode = "empty_id"
	repEmptyID := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            t.TempDir(),
		BaseURL:        srv.URL,
		ExplicitToken:  "valid-tok",
		StateDir:       t.TempDir(),
		ExecutablePath: freshCtx,
	})
	if repEmptyID.OK {
		t.Fatalf("expected fail when /api/v1/me returns empty actor.id")
	}

	// 5. Поврежденный credentials.json отображается в отчете (как при fail, так и при warn с fallback-токеном).
	mode = "ok"
	if err := os.WriteFile(credsPath, []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	repCorruptCreds := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            t.TempDir(),
		BaseURL:        srv.URL,
		StateDir:       t.TempDir(),
		ExecutablePath: freshCtx,
	})
	if repCorruptCreds.OK {
		t.Fatalf("expected fail on corrupt credentials.json with no valid fallback token")
	}
	var authCh ctxclient.DoctorCheck
	for _, c := range repCorruptCreds.Checks {
		if c.Name == "auth" {
			authCh = c
		}
	}
	if authCh.Status != ctxclient.DoctorStatusFail || !strings.Contains(authCh.Summary, "credentials.json") {
		t.Fatalf("expected corrupt credentials.json surfaced in auth fail summary, got %+v", authCh)
	}

	repCorruptWithFallback := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            t.TempDir(),
		BaseURL:        srv.URL,
		ExplicitToken:  "valid-tok",
		StateDir:       t.TempDir(),
		ExecutablePath: freshCtx,
	})
	var authFallbackCh ctxclient.DoctorCheck
	for _, c := range repCorruptWithFallback.Checks {
		if c.Name == "auth" {
			authFallbackCh = c
		}
	}
	if authFallbackCh.Status != ctxclient.DoctorStatusWarn || !strings.Contains(authFallbackCh.Summary, "credentials.json") {
		t.Fatalf("expected corrupt credentials.json surfaced as warn when fallback token works, got %+v", authFallbackCh)
	}

	// 6. Маскирование userinfo в BaseURL отчета и проверок.
	urlWithPass := strings.Replace(srv.URL, "http://", "http://alice:super-secret-url-pw@", 1)
	repRedacted := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            t.TempDir(),
		BaseURL:        urlWithPass,
		ExplicitToken:  "valid-tok",
		StateDir:       t.TempDir(),
		ExecutablePath: freshCtx,
	})
	rawRedacted, _ := json.Marshal(repRedacted)
	if strings.Contains(string(rawRedacted), "super-secret-url-pw") {
		t.Fatalf("doctor report leaked URL userinfo password: %s", string(rawRedacted))
	}
	if !strings.Contains(repRedacted.BaseURL, "xxxxx") {
		t.Fatalf("expected redacted BaseURL, got %q", repRedacted.BaseURL)
	}
}

func TestRunDoctorOpenVikingObserverStatuses(t *testing.T) {
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "postgres_ok": true, "openviking_ok": true})
		case "/api/v1/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "dev-1", "name": "Dev", "role": "member"})
		case "/api/v1/openviking/status":
			switch mode {
			case "ok":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"configured":         true,
					"observer_supported": true,
					"healthy":            true,
					"models_ok":          true,
					"vikingdb_ok":        true,
					"queue_pending":      0,
					"queue_errors":       0,
				})
			case "degraded":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"configured":         true,
					"observer_supported": true,
					"healthy":            false,
					"models_ok":          false,
					"vikingdb_ok":        true,
					"queue_pending":      3,
					"queue_errors":       1,
					"degraded_reason":    "models_unhealthy",
				})
			case "404":
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	findObserver := func(rep *ctxclient.DoctorReport) (ctxclient.DoctorCheck, bool) {
		for _, ch := range rep.Checks {
			if ch.Name == "openviking_observer" {
				return ch, true
			}
		}
		return ctxclient.DoctorCheck{}, false
	}

	// 1. Здоровый наблюдатель -> OK.
	repOK := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:           t.TempDir(),
		BaseURL:       srv.URL,
		ExplicitToken: "tok-1",
		StateDir:      t.TempDir(),
	})
	ch, found := findObserver(repOK)
	if !found || ch.Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected openviking_observer OK, got found=%v ch=%+v", found, ch)
	}

	// 2. Деградация моделей/очереди -> WARN с подсказкой.
	mode = "degraded"
	repDeg := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:           t.TempDir(),
		BaseURL:       srv.URL,
		ExplicitToken: "tok-1",
		StateDir:      t.TempDir(),
	})
	ch, found = findObserver(repDeg)
	if !found || ch.Status != ctxclient.DoctorStatusWarn || !strings.Contains(ch.Summary, "models_unhealthy") {
		t.Fatalf("expected openviking_observer WARN with models_unhealthy, got found=%v ch=%+v", found, ch)
	}

	// 2b. Даже когда /health возвращает openviking_ok=false (cpCheck=WARN), openviking_observer все равно запускается.
	srvDown := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "degraded", "postgres_ok": true, "openviking_ok": false})
		case "/api/v1/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "dev-1", "name": "Dev", "role": "member"})
		case "/api/v1/openviking/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"configured":         true,
				"observer_supported": true,
				"healthy":            false,
				"degraded_reason":    "openviking_unavailable",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srvDown.Close()
	repDown := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:           t.TempDir(),
		BaseURL:       srvDown.URL,
		ExplicitToken: "tok-1",
		StateDir:      t.TempDir(),
	})
	ch, found = findObserver(repDown)
	if !found || ch.Status != ctxclient.DoctorStatusWarn || !strings.Contains(ch.Summary, "openviking_unavailable") {
		t.Fatalf("expected openviking_observer WARN when /health has openviking_ok=false, got found=%v ch=%+v", found, ch)
	}

	// 3. Старый control-plane (404) -> мягкий пропуск без поломки doctor.
	mode = "404"
	rep404 := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:           t.TempDir(),
		BaseURL:       srv.URL,
		ExplicitToken: "tok-1",
		StateDir:      t.TempDir(),
	})
	if ch, found := findObserver(rep404); found {
		t.Fatalf("expected 404 fallback to omit openviking_observer, got %+v", ch)
	}
}

func TestRunDoctorFlagsLegacyMCPAliases(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))

	findMCP := func(rep *ctxclient.DoctorReport) (ctxclient.DoctorCheck, bool) {
		for _, ch := range rep.Checks {
			if ch.Name == "mcp_config" {
				return ch, true
			}
		}
		return ctxclient.DoctorCheck{}, false
	}

	// Clean HOME: no mcp_config warning.
	repClean := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:      t.TempDir(),
		BaseURL:  "http://127.0.0.1:1",
		StateDir: t.TempDir(),
	})
	if ch, found := findMCP(repClean); found {
		t.Fatalf("expected no mcp_config check on clean HOME, got %+v", ch)
	}

	// Legacy sdd-control-plane in agy mcp_config.json and codex config.toml -> WARN.
	agyPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(agyPath), 0o755); err != nil {
		t.Fatalf("mkdir agy: %v", err)
	}
	if err := os.WriteFile(agyPath, []byte(`{"mcpServers":{"sdd-control-plane":{"serverUrl":"http://127.0.0.1:8080/mcp"}}}`), 0o600); err != nil {
		t.Fatalf("write agy: %v", err)
	}
	codexPath := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
		t.Fatalf("mkdir codex: %v", err)
	}
	if err := os.WriteFile(codexPath, []byte("[mcp_servers.sdd_control_plane]\nurl = \"http://127.0.0.1:8080/mcp\"\n"), 0o600); err != nil {
		t.Fatalf("write codex: %v", err)
	}

	repLegacy := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:      t.TempDir(),
		BaseURL:  "http://127.0.0.1:1",
		StateDir: t.TempDir(),
	})
	ch, found := findMCP(repLegacy)
	if !found || ch.Status != ctxclient.DoctorStatusWarn {
		t.Fatalf("expected mcp_config WARN for legacy aliases, got found=%v ch=%+v", found, ch)
	}
	if !strings.Contains(ch.Summary, agyPath) || !strings.Contains(ch.Summary, codexPath) {
		t.Fatalf("expected both legacy paths in summary, got %q", ch.Summary)
	}
}

func startMockDoctorSocket(t *testing.T) string {
	t.Helper()
	sockDir, err := os.MkdirTemp("/tmp", "sdd-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "h.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				buf := make([]byte, 4096)
				n, _ := c.Read(buf)
				if strings.Contains(string(buf[:n]), `"health"`) {
					_, _ = c.Write([]byte(`{"decision":"allow","status":"ok","health":{"version":"dev","pid":1,"started_at":"2026-01-01T00:00:00Z","uptime_seconds":1,"sse":{"state":"disabled","connected":false},"audit_spool":{"active_markers":0,"pending_events":0,"blocked":false},"wake":{}}}` + "\n"))
				} else {
					_, _ = c.Write([]byte(`{"decision":"allow","status":"dry_run_ok"}` + "\n"))
				}
			}(conn)
		}
	}()
	return sockPath
}

func findDoctorCheckByName(t *testing.T, rep *ctxclient.DoctorReport, name string) (ctxclient.DoctorCheck, bool) {
	t.Helper()
	for _, ch := range rep.Checks {
		if ch.Name == name {
			return ch, true
		}
	}
	return ctxclient.DoctorCheck{}, false
}

func newTempBinaryWithAge(t *testing.T, name string, delta time.Duration) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(delta)
	if err := os.Chtimes(p, ts, ts); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunDoctorConsumerRepoSkipsBinaryFreshnessWarn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	staleBin := newTempBinaryWithAge(t, "ctx", -2*time.Hour)

	nonGoConsumer := initDoctorGitRepoWithFiles(t, map[string]string{
		"README.md": "# Riskint Consumer Repo\n",
	}, true)
	nestedSubdir := filepath.Join(nonGoConsumer, "services", "api")
	if err := os.MkdirAll(nestedSubdir, 0o755); err != nil {
		t.Fatal(err)
	}

	goConsumer := initDoctorGitRepoWithFiles(t, map[string]string{
		"go.mod":  "module example.internal/consumer-svc\n\ngo 1.26\n",
		"main.go": "package main\nfunc main() {}\n",
	}, true)

	for _, tc := range []struct {
		label string
		dir   string
	}{
		{label: "non-go root", dir: nonGoConsumer},
		{label: "non-go subdir", dir: nestedSubdir},
		{label: "go consumer root", dir: goConsumer},
	} {
		t.Run(tc.label, func(t *testing.T) {
			rep := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
				Dir:            tc.dir,
				BaseURL:        "http://127.0.0.1:1",
				SockPath:       filepath.Join(t.TempDir(), "missing.sock"),
				StateDir:       t.TempDir(),
				ExecutablePath: staleBin,
			})
			binCh, ok := findDoctorCheckByName(t, rep, "binaries")
			if !ok {
				t.Fatalf("missing binaries check in report: %+v", rep.Checks)
			}
			if binCh.Status != ctxclient.DoctorStatusOK {
				t.Fatalf("expected binaries=ok in consumer repo (%s), got %+v", tc.label, binCh)
			}
			if binCh.Hint != "" {
				t.Fatalf("expected empty hint in consumer repo (%s), got %+v", tc.label, binCh)
			}
			if strings.Contains(binCh.Summary, "make reload-cp") || !strings.Contains(binCh.Summary, "consumer") {
				t.Fatalf("expected consumer skip summary without make reload-cp, got %+v", binCh)
			}
		})
	}
}

func TestRunDoctorConsumerGoRepoRequiringSDDHarnessSkipsBinaryWarn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	repo := initDoctorGitRepoWithFiles(t, map[string]string{
		"go.mod": strings.Join([]string{
			"// module github.com/sdd-harness/sdd-harness",
			"module example.internal/riskint-service",
			"",
			"go 1.26",
			"",
			"require github.com/sdd-harness/sdd-harness v0.1.0",
			"",
		}, "\n"),
		"cmd/ctx/main.go": "package main\nfunc main() {}\n",
	}, true)
	staleBin := newTempBinaryWithAge(t, "ctx", -2*time.Hour)

	rep := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            repo,
		BaseURL:        "http://127.0.0.1:1",
		SockPath:       filepath.Join(t.TempDir(), "missing.sock"),
		StateDir:       t.TempDir(),
		ExecutablePath: staleBin,
	})
	binCh, ok := findDoctorCheckByName(t, rep, "binaries")
	if !ok {
		t.Fatalf("missing binaries check")
	}
	if binCh.Status != ctxclient.DoctorStatusOK || binCh.Hint != "" {
		t.Fatalf("expected binaries=ok with empty hint for Go repo requiring sdd-harness, got %+v", binCh)
	}
}

func TestRunDoctorCTXSourceRepoDetectsStaleBinaries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	repo := initDoctorCTXSourceRepo(t)
	nestedDir := filepath.Join(repo, "internal", "subpkg")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	staleBin := newTempBinaryWithAge(t, "ctx", -2*time.Hour)
	freshBin := newTempBinaryWithAge(t, "ctx", 2*time.Minute)
	// Кладем свежий harnessd рядом с freshBin, чтобы resolveHarnessdBinary не подхватил хостовый harnessd из PATH.
	freshDaemon := filepath.Join(filepath.Dir(freshBin), "harnessd")
	if err := os.WriteFile(freshDaemon, []byte("daemon"), 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Minute)
	if err := os.Chtimes(freshDaemon, future, future); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{repo, nestedDir} {
		repStale := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
			Dir:            dir,
			BaseURL:        "http://127.0.0.1:1",
			SockPath:       filepath.Join(t.TempDir(), "missing.sock"),
			StateDir:       t.TempDir(),
			ExecutablePath: staleBin,
		})
		binCh, ok := findDoctorCheckByName(t, repStale, "binaries")
		if !ok {
			t.Fatalf("missing binaries check")
		}
		if binCh.Status != ctxclient.DoctorStatusWarn || !strings.Contains(binCh.Hint, "make reload-cp && make install-local") {
			t.Fatalf("expected stale warn in ctx source repo (%s), got %+v", dir, binCh)
		}
	}

	repFresh := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            nestedDir,
		BaseURL:        "http://127.0.0.1:1",
		SockPath:       filepath.Join(t.TempDir(), "missing.sock"),
		StateDir:       t.TempDir(),
		ExecutablePath: freshBin,
	})
	binCh, ok := findDoctorCheckByName(t, repFresh, "binaries")
	if !ok || binCh.Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected fresh binaries=ok in ctx source repo, got ok=%v ch=%+v", ok, binCh)
	}
}

func TestRunDoctorNonGitAndEmptyCTXSourceRepoSkipBinaries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	staleBin := newTempBinaryWithAge(t, "ctx", -2*time.Hour)
	nonGitDir := t.TempDir()
	emptySourceRepo := initDoctorGitRepoWithFiles(t, map[string]string{
		"go.mod":          "module github.com/sdd-harness/sdd-harness\n\ngo 1.26\n",
		"cmd/ctx/main.go": "package main\nfunc main() {}\n",
	}, false)

	for _, tc := range []struct {
		label string
		dir   string
	}{
		{label: "non-git", dir: nonGitDir},
		{label: "empty ctx source repo", dir: emptySourceRepo},
	} {
		t.Run(tc.label, func(t *testing.T) {
			rep := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
				Dir:            tc.dir,
				BaseURL:        "http://127.0.0.1:1",
				SockPath:       filepath.Join(t.TempDir(), "missing.sock"),
				StateDir:       t.TempDir(),
				ExecutablePath: staleBin,
			})
			binCh, ok := findDoctorCheckByName(t, rep, "binaries")
			if !ok || binCh.Status != ctxclient.DoctorStatusOK || binCh.Hint != "" {
				t.Fatalf("expected binaries=ok with empty hint for %s, got ok=%v ch=%+v", tc.label, ok, binCh)
			}
		})
	}
}

func TestRunDoctorExecutesIndependentChecksConcurrently(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	const delay = 150 * time.Millisecond
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	trackOverlap := func() func() {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		return func() {
			inFlight.Add(-1)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			done := trackOverlap()
			defer done()
			time.Sleep(delay)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":        "ok",
				"postgres_ok":   true,
				"openviking_ok": true,
			})
		case "/api/v1/me":
			done := trackOverlap()
			defer done()
			time.Sleep(delay)
			_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{
				ID:   "u-parallel",
				Name: "Parallel",
				Role: contracts.RoleMember,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	sockPath := startMockDoctorSocket(t)
	start := time.Now()
	rep := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:            t.TempDir(),
		BaseURL:        srv.URL,
		ExplicitToken:  "parallel-test-token",
		SockPath:       sockPath,
		StateDir:       t.TempDir(),
		ExecutablePath: newTempBinaryWithAge(t, "ctx", time.Minute),
		HooksDryRunFn: func(ctx context.Context, sockPath, dir string) []ctxclient.HookDryRunResult {
			done := trackOverlap()
			defer done()
			time.Sleep(delay)
			return []ctxclient.HookDryRunResult{
				{Agent: "agy", OK: true, LatencyMs: 1.2},
				{Agent: "codex", OK: true, LatencyMs: 1.1},
				{Agent: "pigo", OK: true, LatencyMs: 1.0},
			}
		},
	})
	elapsed := time.Since(start)

	if !rep.OK {
		t.Fatalf("expected rep.OK=true, got %+v", rep)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected concurrent execution overlap >= 2, got %d", maxInFlight.Load())
	}
	if elapsed >= 380*time.Millisecond {
		t.Fatalf("expected parallel RunDoctor to finish in <380ms (sequential >=450ms), took %v", elapsed)
	}
}

func TestRunDoctorPreservesDeterministicCheckOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	// Создаем legacy MCP-алиас, чтобы проверка mcp_config тоже присутствовала в отчете.
	agyPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(agyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agyPath, []byte(`{"mcpServers":{"sdd-control-plane":{"serverUrl":"http://127.0.0.1:8080/mcp"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var healthDelay atomic.Int64
	var authDelay atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			time.Sleep(time.Duration(healthDelay.Load()))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":         "ok",
				"postgres_ok":    true,
				"openviking_ok":  true,
				"backup_enabled": true,
				"backup_status":  "ok",
			})
		case "/api/v1/me":
			time.Sleep(time.Duration(authDelay.Load()))
			_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{
				ID:   "u-order",
				Name: "Order",
				Role: contracts.RoleAdmin,
			})
		case "/api/v1/openviking/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"configured":         true,
				"observer_supported": true,
				"healthy":            true,
				"models_ok":          true,
				"vikingdb_ok":        true,
				"queue_pending":      0,
				"queue_errors":       0,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	sockPath := startMockDoctorSocket(t)
	wantOrder := []string{
		"control_plane",
		"postgres_backup",
		"auth",
		"openviking_observer",
		"harnessd",
		"binaries",
		"hooks",
		"hooks_ipc",
		"audit_spool",
		"mcp_config",
	}

	timings := []struct {
		health time.Duration
		auth   time.Duration
		hooks  time.Duration
	}{
		{health: 60 * time.Millisecond, auth: 10 * time.Millisecond, hooks: 5 * time.Millisecond},
		{health: 10 * time.Millisecond, auth: 60 * time.Millisecond, hooks: 80 * time.Millisecond},
		{health: 30 * time.Millisecond, auth: 30 * time.Millisecond, hooks: 15 * time.Millisecond},
	}

	for i, tm := range timings {
		healthDelay.Store(int64(tm.health))
		authDelay.Store(int64(tm.auth))
		hooksWait := tm.hooks
		rep := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
			Dir:            t.TempDir(),
			BaseURL:        srv.URL,
			ExplicitToken:  "order-test-token",
			SockPath:       sockPath,
			StateDir:       t.TempDir(),
			ExecutablePath: newTempBinaryWithAge(t, "ctx", time.Minute),
			HooksDryRunFn: func(ctx context.Context, sockPath, dir string) []ctxclient.HookDryRunResult {
				time.Sleep(hooksWait)
				return []ctxclient.HookDryRunResult{
					{Agent: "agy", OK: true, LatencyMs: 1.0},
				}
			},
		})
		gotOrder := make([]string, 0, len(rep.Checks))
		for _, ch := range rep.Checks {
			gotOrder = append(gotOrder, ch.Name)
		}
		if !slices.Equal(gotOrder, wantOrder) {
			t.Fatalf("iteration %d: unexpected check order:\ngot:  %v\nwant: %v", i, gotOrder, wantOrder)
		}
	}
}

func TestRunDoctorSkipsObserverOnControlPlaneOrAuthFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	const secretTok = "skip-observer-secret-token-401"
	var postgresOK atomic.Bool
	var authOK atomic.Bool
	var observerCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":        "ok",
				"postgres_ok":   postgresOK.Load(),
				"openviking_ok": true,
			})
		case "/api/v1/me":
			if !authOK.Load() {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{
				ID:   "u-skip",
				Name: "Skip",
				Role: contracts.RoleMember,
			})
		case "/api/v1/openviking/status":
			observerCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"configured":         true,
				"observer_supported": true,
				"healthy":            true,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cases := []struct {
		name   string
		pgOK   bool
		authOK bool
	}{
		{name: "postgres_ok=false", pgOK: false, authOK: true},
		{name: "auth HTTP 401", pgOK: true, authOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observerCalls.Store(0)
			postgresOK.Store(tc.pgOK)
			authOK.Store(tc.authOK)

			rep := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
				Dir:            t.TempDir(),
				BaseURL:        srv.URL,
				ExplicitToken:  secretTok,
				SockPath:       filepath.Join(t.TempDir(), "missing.sock"),
				StateDir:       t.TempDir(),
				ExecutablePath: newTempBinaryWithAge(t, "ctx", time.Minute),
			})
			if rep.OK {
				t.Fatalf("expected rep.OK=false for %s", tc.name)
			}
			if observerCalls.Load() != 0 {
				t.Fatalf("expected 0 calls to /api/v1/openviking/status for %s, got %d", tc.name, observerCalls.Load())
			}
			if ch, found := findDoctorCheckByName(t, rep, "openviking_observer"); found {
				t.Fatalf("expected openviking_observer omitted for %s, got %+v", tc.name, ch)
			}
			raw, err := json.Marshal(rep)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), secretTok) {
				t.Fatalf("report leaked raw token for %s", tc.name)
			}
		})
	}
}

func TestRunDoctorRespectsContextCancellationReadOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()

	stateDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()

	start := time.Now()
	rep := ctxclient.RunDoctor(ctx, ctxclient.DoctorOptions{
		Dir:            t.TempDir(),
		BaseURL:        srv.URL,
		ExplicitToken:  "cancel-test-token",
		SockPath:       filepath.Join(t.TempDir(), "missing.sock"),
		StateDir:       stateDir,
		ExecutablePath: newTempBinaryWithAge(t, "ctx", time.Minute),
	})
	elapsed := time.Since(start)

	if rep.OK {
		t.Fatalf("expected rep.OK=false on canceled context, got %+v", rep)
	}
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("expected RunDoctor to respect context cancellation promptly, took %v", elapsed)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "audit_spool")); !os.IsNotExist(err) {
		t.Fatalf("expected RunDoctor to stay strictly read-only and not create audit_spool")
	}
}
