package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func TestCLIAuthLoginWhoamiSwitchLogoutAndNoTokenLeak(t *testing.T) {
	credsPath := filepath.Join(t.TempDir(), "sdd-creds", "credentials.json")
	t.Setenv("SDD_CREDENTIALS_PATH", credsPath)
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	const (
		adminTok  = "secret-admin-tok-alpha-9001"
		memberTok = "secret-member-tok-beta-9002"
		badTok    = "secret-invalid-tok-gamma-9003"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/me" {
			http.NotFound(w, r)
			return
		}
		switch r.Header.Get("Authorization") {
		case "Bearer " + adminTok:
			_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{
				ID:   "u-admin",
				Name: "Lead Admin",
				Role: contracts.RoleAdmin,
			})
		case "Bearer " + memberTok:
			_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{
				ID:   "u-dev",
				Name: "Dev Member",
				Role: contracts.RoleMember,
			})
		default:
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	assertNoTokenLeak := func(label string, stdout, stderr bytes.Buffer) {
		t.Helper()
		combined := stdout.String() + "\n" + stderr.String()
		for _, tok := range []string{adminTok, memberTok, badTok} {
			if strings.Contains(combined, tok) {
				t.Fatalf("%s leaked raw token %q:\nstdout=%s\nstderr=%s", label, tok, stdout.String(), stderr.String())
			}
		}
	}

	// 1. Login admin via --token
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"auth", "login", "--profile", "admin", "--url", srv.URL, "--token", adminTok, "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth login admin failed: %v\nstderr=%s", err, stderr.String())
	}
	assertNoTokenLeak("auth login admin", stdout, stderr)

	info, err := os.Stat(credsPath)
	if err != nil {
		t.Fatalf("stat credentials.json: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected credentials.json mode 0600, got %04o", info.Mode().Perm())
	}

	// 2. Login dev via --token-stdin
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = wPipe.WriteString(memberTok + "\n")
	_ = wPipe.Close()
	defer rPipe.Close()

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "login", "--profile", "dev", "--url", srv.URL, "--token-stdin"}, rPipe, &stdout, &stderr); err != nil {
		t.Fatalf("auth login dev --token-stdin failed: %v\nstderr=%s", err, stderr.String())
	}
	assertNoTokenLeak("auth login dev", stdout, stderr)

	// 3. Invalid token is rejected and not leaked.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "login", "--profile", "broken", "--url", srv.URL, "--token", badTok}, nil, &stdout, &stderr); err == nil {
		t.Fatal("expected invalid token login to fail")
	} else if strings.Contains(err.Error(), badTok) {
		t.Fatalf("error message leaked raw token: %v", err)
	}
	assertNoTokenLeak("auth login invalid", stdout, stderr)

	// 4. ctx auth whoami --json (использует активный профиль dev и его URL автоматически)
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "whoami", "--dir", t.TempDir(), "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth whoami failed: %v\nstderr=%s", err, stderr.String())
	}
	assertNoTokenLeak("auth whoami dev", stdout, stderr)

	var who authWhoamiOutput
	if err := json.Unmarshal(stdout.Bytes(), &who); err != nil {
		t.Fatalf("unmarshal whoami json: %v\nraw=%s", err, stdout.String())
	}
	if who.TokenSource != "profile:dev" || !who.Authenticated || who.Actor == nil || who.Actor.Role != contracts.RoleMember {
		t.Fatalf("unexpected whoami for dev profile: %+v", who)
	}
	if len(who.Profiles) != 2 {
		t.Fatalf("expected 2 saved profiles, got %+v", who.Profiles)
	}

	// 5. ctx auth switch admin -> whoami показывает profile:admin и роль admin
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "switch", "admin"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth switch admin failed: %v", err)
	}
	assertNoTokenLeak("auth switch admin", stdout, stderr)

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "whoami", "--dir", t.TempDir(), "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth whoami after switch failed: %v", err)
	}
	assertNoTokenLeak("auth whoami admin", stdout, stderr)
	who = authWhoamiOutput{}
	if err := json.Unmarshal(stdout.Bytes(), &who); err != nil {
		t.Fatal(err)
	}
	if who.TokenSource != "profile:admin" || !who.Authenticated || who.Actor == nil || who.Actor.Role != contracts.RoleAdmin {
		t.Fatalf("unexpected whoami after switch to admin: %+v", who)
	}

	// 6. Профиль для другого хоста НЕ используется (защита от cross-origin утечки).
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", "https://other.example.com", "auth", "whoami", "--dir", t.TempDir(), "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth whoami cross-origin failed: %v", err)
	}
	assertNoTokenLeak("auth whoami cross-origin", stdout, stderr)
	who = authWhoamiOutput{}
	if err := json.Unmarshal(stdout.Bytes(), &who); err != nil {
		t.Fatal(err)
	}
	if who.TokenSource != "none" || who.Authenticated {
		t.Fatalf("expected no profile token for other origin, got %+v", who)
	}

	// 7. CONTROL_PLANE_TOKEN из env корректно отображается как env:CONTROL_PLANE_TOKEN (не "flag").
	t.Setenv("CONTROL_PLANE_TOKEN", memberTok)
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "whoami", "--dir", t.TempDir(), "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth whoami env failed: %v", err)
	}
	assertNoTokenLeak("auth whoami env", stdout, stderr)
	who = authWhoamiOutput{}
	if err := json.Unmarshal(stdout.Bytes(), &who); err != nil {
		t.Fatal(err)
	}
	if who.TokenSource != "env:CONTROL_PLANE_TOKEN" || !who.Authenticated || who.Actor == nil || who.Actor.Role != contracts.RoleMember {
		t.Fatalf("expected env:CONTROL_PLANE_TOKEN with member role, got %+v", who)
	}

	// 8. Явный --token побеждает CONTROL_PLANE_TOKEN и отображается как "flag".
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--token", adminTok, "auth", "whoami", "--dir", t.TempDir(), "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth whoami flag failed: %v", err)
	}
	assertNoTokenLeak("auth whoami flag", stdout, stderr)
	who = authWhoamiOutput{}
	if err := json.Unmarshal(stdout.Bytes(), &who); err != nil {
		t.Fatal(err)
	}
	if who.TokenSource != "flag" || !who.Authenticated || who.Actor == nil || who.Actor.Role != contracts.RoleAdmin {
		t.Fatalf("expected flag precedence with admin role, got %+v", who)
	}

	// 9. Logout: удаление указанного профиля, затем --all.
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "logout", "--profile", "dev"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth logout dev failed: %v", err)
	}
	assertNoTokenLeak("auth logout dev", stdout, stderr)

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "logout", "--all", "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth logout --all failed: %v", err)
	}
	assertNoTokenLeak("auth logout all", stdout, stderr)

	loaded, err := ctxclient.LoadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Profiles) != 0 || loaded.ActiveProfile != "" {
		t.Fatalf("expected empty credentials store after logout --all, got %+v", loaded)
	}
}

func TestCLIDoctorJSONAndExitBehavior(t *testing.T) {
	credsPath := filepath.Join(t.TempDir(), "credentials.json")
	t.Setenv("SDD_CREDENTIALS_PATH", credsPath)
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	const secretTok = "doctor-cli-secret-token-7788"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":        "ok",
				"postgres_ok":   true,
				"openviking_ok": true,
			})
		case "/api/v1/me":
			if r.Header.Get("Authorization") != "Bearer "+secretTok {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{
				ID:   "u-ops",
				Name: "Ops",
				Role: contracts.RoleAdmin,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Сохраняем профиль через auth login.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"auth", "login", "--profile", "ops", "--url", srv.URL, "--token", secretTok}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth login failed: %v", err)
	}

	// Готовим git worktree с .agents/hooks.json.
	wtDir := initDoctorCLIRepo(t)
	if err := os.MkdirAll(filepath.Join(wtDir, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, ".agents", "hooks.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Unix-сокет в /tmp/sdd-* (учитывая ограничение sun_path на macOS).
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

	// AuditSpool с неразрешенным маркером -> ctx doctor возвращает ошибку и JSON с audit_spool=fail.
	stateDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := spool.WritePendingMarker(harness.PendingActionMarker{
		ActionID:  "act-cli-1",
		SessionID: "sess-cli-1",
		AgentKind: "agy",
		Phase:     contracts.PhaseImplement,
		ToolName:  "write_file",
		HookEvent: "pre_tool",
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	runErr := runCLI([]string{"doctor", "--dir", wtDir, "--state-dir", stateDir, "--sock", sockPath, "--json"}, nil, &stdout, &stderr)
	if runErr == nil {
		t.Fatalf("expected ctx doctor to return non-zero error when audit_spool has unresolved markers:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), secretTok) || strings.Contains(stderr.String(), secretTok) {
		t.Fatalf("ctx doctor leaked raw token")
	}

	var rep ctxclient.DoctorReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal doctor JSON: %v\nraw=%s", err, stdout.String())
	}
	if rep.OK || rep.TokenSource != "profile:ops" || rep.Actor == nil || rep.Actor.Role != contracts.RoleAdmin {
		t.Fatalf("unexpected doctor report header: %+v", rep)
	}
	byName := map[string]ctxclient.DoctorCheck{}
	for _, ch := range rep.Checks {
		byName[ch.Name] = ch
	}
	if byName["control_plane"].Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected control_plane=ok, got %+v", byName["control_plane"])
	}
	if byName["auth"].Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected auth=ok, got %+v", byName["auth"])
	}
	if byName["harnessd"].Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected harnessd=ok, got %+v", byName["harnessd"])
	}
	if byName["hooks"].Status != ctxclient.DoctorStatusOK {
		t.Fatalf("expected hooks=ok, got %+v", byName["hooks"])
	}
	if byName["audit_spool"].Status != ctxclient.DoctorStatusFail || !strings.Contains(byName["audit_spool"].Hint, "ctx unlock") {
		t.Fatalf("expected audit_spool=fail with ctx unlock hint, got %+v", byName["audit_spool"])
	}

	// Чистый stateDir + недоступный сокет (warn) -> exit 0 (err == nil) и ok=true.
	stdout.Reset()
	stderr.Reset()
	missingSock := filepath.Join(sockDir, "missing.sock")
	if err := runCLI([]string{"doctor", "--dir", wtDir, "--state-dir", t.TempDir(), "--sock", missingSock, "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("expected ctx doctor exit 0 when only warn checks present, got error: %v\nstdout=%s", err, stdout.String())
	}
	rep = ctxclient.DoctorReport{}
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.OK {
		t.Fatalf("expected rep.OK=true with only warnings, got %+v", rep)
	}
}

func TestCLIOpenAllowlistPrintOnlyAndBrowserHook(t *testing.T) {
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CONTROL_PLANE_URL", "http://127.0.0.1:8799")
	// Изолируем рабочий каталог от репозитория, чтобы проверить глобальный fallback allowlist без scope.
	t.Chdir(t.TempDir())

	cases := []struct {
		args []string
		want string
	}{
		{[]string{"open", "--print-only"}, "http://127.0.0.1:8799/inbox"},
		{[]string{"open", "inbox", "--print-only"}, "http://127.0.0.1:8799/inbox"},
		{[]string{"open", "tasks", "--print-only"}, "http://127.0.0.1:8799/tasks"},
		{[]string{"open", "specs", "--print-only"}, "http://127.0.0.1:8799/specs"},
		{[]string{"open", "proposals", "--print-only"}, "http://127.0.0.1:8799/proposals"},
		{[]string{"open", "events", "--print-only"}, "http://127.0.0.1:8799/events"},
		{[]string{"--url", "https://sdd.internal/portal/", "open", "specs", "--print-only"}, "https://sdd.internal/portal/specs"},
	}
	for _, tc := range cases {
		var stdout, stderr bytes.Buffer
		if err := runCLI(tc.args, nil, &stdout, &stderr); err != nil {
			t.Fatalf("ctx %v failed: %v\nstderr=%s", tc.args, err, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != tc.want {
			t.Fatalf("ctx %v = %q, want %q", tc.args, got, tc.want)
		}
	}

	// Неизвестный раздел отклоняется со списком допустимых разделов.
	var stdout, stderr bytes.Buffer
	err := runCLI([]string{"open", "unknown", "--print-only"}, nil, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected ctx open unknown to fail")
	}
	for _, allowed := range []string{"inbox", "tasks", "specs", "proposals", "events"} {
		if !strings.Contains(err.Error(), allowed) {
			t.Fatalf("expected error %q to list allowed section %q", err.Error(), allowed)
		}
	}

	// Без --print-only вызывает openBrowserURL с точным URL и печатает URL.
	origOpener := openBrowserURL
	t.Cleanup(func() { openBrowserURL = origOpener })
	var openedURL string
	openBrowserURL = func(targetURL string) error {
		openedURL = targetURL
		return nil
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"open", "proposals"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx open proposals failed: %v", err)
	}
	if openedURL != "http://127.0.0.1:8799/proposals" {
		t.Fatalf("expected openBrowserURL called with http://127.0.0.1:8799/proposals, got %q", openedURL)
	}
	if got := strings.TrimSpace(stdout.String()); got != "http://127.0.0.1:8799/proposals" {
		t.Fatalf("expected stdout URL http://127.0.0.1:8799/proposals, got %q", got)
	}
}

func initDoctorCLIRepo(t *testing.T) string {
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
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Doctor CLI Test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("-c", "commit.gpgsign=false", "commit", "-m", "initial")
	return dir
}

func TestCLIAuthLoginIsolationControlCharsStdinLimitAndEmptyActorID(t *testing.T) {
	credsPath := filepath.Join(t.TempDir(), "sdd-harness", "credentials.json")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("SDD_CREDENTIALS_PATH", credsPath)
	t.Setenv("SDD_CONFIG_PATH", cfgPath)
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("CONTROL_PLANE_TOKEN", "ambient-env-token-must-not-be-used-by-login")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	// 1. Ambient CONTROL_PLANE_TOKEN НЕ принимается ctx auth login без --token / --token-stdin.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"auth", "login", "--profile", "p1", "--no-verify"}, nil, &stdout, &stderr); err == nil {
		t.Fatal("expected auth login without --token/--token-stdin to fail even when CONTROL_PLANE_TOKEN is set")
	}

	// 2. Ambient CONTROL_PLANE_TOKEN НЕ конфликтует с --token-stdin.
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = wPipe.WriteString("stdin-tok-123\r\n")
	_ = wPipe.Close()
	defer rPipe.Close()
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "login", "--profile", "prod", "--url", "https://prod.example.com", "--token-stdin", "--no-verify"}, rPipe, &stdout, &stderr); err != nil {
		t.Fatalf("expected --token-stdin to succeed with ambient CONTROL_PLANE_TOKEN set, got: %v", err)
	}

	// 3. Cross-origin prevention: новый профиль --profile local без --url НЕ наследует активный prod URL!
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "login", "--profile", "local", "--token", "local-tok-456", "--no-verify", "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth login local failed: %v", err)
	}
	var loginOut map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &loginOut); err != nil {
		t.Fatal(err)
	}
	if loginOut["url"] != ctxclient.DefaultControlPlaneURL {
		t.Fatalf("expected new profile login to default to %q (not prod URL), got %v", ctxclient.DefaultControlPlaneURL, loginOut["url"])
	}

	// 4. Повторный login того же профиля --profile prod без --url сохраняет его собственный URL.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "login", "--profile", "prod", "--token", "prod-tok-rotated", "--no-verify", "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth login prod update failed: %v", err)
	}
	loginOut = map[string]any{}
	if err := json.Unmarshal(stdout.Bytes(), &loginOut); err != nil {
		t.Fatal(err)
	}
	if loginOut["url"] != "https://prod.example.com" {
		t.Fatalf("expected existing prod profile URL preserved, got %v", loginOut["url"])
	}

	// 5. UserConfig с "http://127.0.0.1:8799/" (нормализованно равен DefaultControlPlaneURL) уступает активному профилю в effectiveURL().
	if err := ctxclient.SaveUserConfig(ctxclient.UserConfig{
		DefaultAgent:    "agy",
		ControlPlaneURL: "HTTP://127.0.0.1:8799/",
	}); err != nil {
		t.Fatal(err)
	}
	var cli CLI
	if got := cli.effectiveURL(); got != "https://prod.example.com" {
		t.Fatalf("expected effectiveURL to compare normalized default and fall back to active profile, got %q", got)
	}

	// 6. --token-stdin > 64 KiB отклоняется вместо молчаливого обрезания.
	bigR, bigW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = bigW.WriteString(strings.Repeat("a", 64*1024+16))
		_ = bigW.Close()
	}()
	defer bigR.Close()
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "login", "--profile", "big", "--token-stdin", "--no-verify"}, bigR, &stdout, &stderr); err == nil {
		t.Fatal("expected oversized --token-stdin to fail")
	}

	// 7. Управляющие символы в --token отклоняются.
	if err := runCLI([]string{"auth", "login", "--profile", "ctl", "--token", "bad\ntok", "--no-verify"}, nil, &stdout, &stderr); err == nil {
		t.Fatal("expected control-char --token to fail")
	}

	// 8. /api/v1/me с пустым actor.id отклоняется в auth login и auth whoami.
	emptyActorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{ID: "", Name: "Empty", Role: contracts.RoleAdmin})
	}))
	defer emptyActorSrv.Close()

	if err := runCLI([]string{"auth", "login", "--profile", "emptyid", "--url", emptyActorSrv.URL, "--token", "tok-ok"}, nil, &stdout, &stderr); err == nil {
		t.Fatal("expected auth login to reject empty actor.id from /api/v1/me")
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", emptyActorSrv.URL, "--token", "tok-ok", "auth", "whoami", "--dir", t.TempDir(), "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth whoami failed: %v", err)
	}
	var who authWhoamiOutput
	if err := json.Unmarshal(stdout.Bytes(), &who); err != nil {
		t.Fatal(err)
	}
	if who.Authenticated || who.Error == "" {
		t.Fatalf("expected whoami unauthenticated with error on empty actor.id, got %+v", who)
	}
}

func TestCLIAuthLogoutAndWhoamiHardening(t *testing.T) {
	credsPath := filepath.Join(t.TempDir(), "sdd-harness", "credentials.json")
	t.Setenv("SDD_CREDENTIALS_PATH", credsPath)
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	// 1. Комбинация --all и --profile отклоняется.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"auth", "logout", "--all", "--profile", "dev"}, nil, &stdout, &stderr); err == nil {
		t.Fatal("expected auth logout --all --profile to fail")
	}

	// 2. Поврежденный credentials.json: whoami показывает ошибку (не замалчивает), а logout --all сбрасывает файл.
	if err := os.MkdirAll(filepath.Dir(credsPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credsPath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "whoami", "--dir", t.TempDir(), "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth whoami on corrupt credentials failed: %v", err)
	}
	var who authWhoamiOutput
	if err := json.Unmarshal(stdout.Bytes(), &who); err != nil {
		t.Fatal(err)
	}
	if who.CredentialsError == "" {
		t.Fatalf("expected whoami to surface credentials_error, got %+v", who)
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "logout", "--all", "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth logout --all should reset corrupt credentials.json, got: %v", err)
	}
	loaded, err := ctxclient.LoadCredentials()
	if err != nil || len(loaded.Profiles) != 0 || loaded.ActiveProfile != "" {
		t.Fatalf("expected clean store after logout --all reset, got store=%+v err=%v", loaded, err)
	}

	// 3. Висячий active_profile очищается, сохраняется на диск и выводит JSON при --json.
	if err := os.WriteFile(credsPath, []byte(`{"active_profile":"ghost","profiles":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"auth", "logout", "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth logout dangling active_profile failed: %v", err)
	}
	var logoutOut map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &logoutOut); err != nil {
		t.Fatalf("expected valid JSON output on dangling logout, got: %s", stdout.String())
	}
	if logoutOut["cleared_active"] != true {
		t.Fatalf("expected cleared_active=true, got %+v", logoutOut)
	}
	reloaded, err := ctxclient.LoadCredentials()
	if err != nil || reloaded.ActiveProfile != "" {
		t.Fatalf("expected dangling active_profile persisted as cleared, got %+v err=%v", reloaded, err)
	}

	// 4. auth whoami маскирует пароль userinfo в URL.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", "http://alice:very-secret-pass@127.0.0.1:8799", "auth", "whoami", "--dir", t.TempDir(), "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("auth whoami redacted url failed: %v", err)
	}
	if strings.Contains(stdout.String(), "very-secret-pass") {
		t.Fatalf("auth whoami leaked URL userinfo password: %s", stdout.String())
	}
}

func TestCLIOpenAndDoctorHardening(t *testing.T) {
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	// 1. ctx open отклоняет userinfo и пустой hostname.
	for _, badURL := range []string{"http://user:pass@127.0.0.1:8799", "http://:8799", "javascript:alert(1)"} {
		var stdout, stderr bytes.Buffer
		if err := runCLI([]string{"--url", badURL, "open", "inbox", "--print-only"}, nil, &stdout, &stderr); err == nil {
			t.Fatalf("expected ctx open to reject %q", badURL)
		}
		if err := defaultOpenBrowserURL(badURL); err == nil {
			t.Fatalf("expected defaultOpenBrowserURL to reject %q", badURL)
		} else if strings.Contains(err.Error(), "pass") {
			t.Fatalf("defaultOpenBrowserURL error leaked password: %v", err)
		}
	}

	// 2. ctx doctor пробрасывает executor_kind из SDD_AGENT_KIND.
	t.Setenv("SDD_AGENT_KIND", "codex")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "postgres_ok": true, "openviking_ok": true})
		case "/api/v1/me":
			_ = json.NewEncoder(w).Encode(ctxclient.ActorInfo{ID: "u-codex", Name: "Codex", Role: contracts.RoleMember})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"--url", srv.URL, "--token", "agent-tok", "doctor", "--dir", t.TempDir(), "--state-dir", t.TempDir(), "--sock", filepath.Join(t.TempDir(), "no.sock"), "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx doctor with agent executor failed: %v\nstdout=%s", err, stdout.String())
	}
	var rep ctxclient.DoctorReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.ExecutorKind != contracts.ExecutorAgent {
		t.Fatalf("expected doctor report executor_kind=agent, got %q", rep.ExecutorKind)
	}
}

func TestCLIDoctorBrownfieldOfflineJSONAndNoSecretLeak(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))
	t.Setenv("CONTROL_PLANE_URL", "http://127.0.0.1:1")
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.name", "Test")
	runGit("config", "user.email", "test@example.com")

	writeFile := func(rel, body string) {
		t.Helper()
		p := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("openspec/config.yaml", "schema: spec-driven\n")
	writeFile(".gitignore", ".env\n.worktrees/\n")
	writeFile("Makefile", "test:\n\t@true\n")
	runGit("add", "-A")
	runGit("commit", "-m", "init")

	const fakeSecret = "SUPER_SECRET_ENV_VALUE_987654"
	writeFile(".env", "API_KEY="+fakeSecret+"\n")

	// 1. --brownfield --fix must fail
	var fixOut, fixErr bytes.Buffer
	if err := runCLI([]string{"doctor", "--brownfield", "--fix", "--dir", repo}, nil, &fixOut, &fixErr); err == nil {
		t.Fatalf("expected error for --brownfield --fix")
	}

	// 2. --brownfield --json works offline and never leaks .env
	var jsonOut, jsonErr bytes.Buffer
	if err := runCLI([]string{"doctor", "--brownfield", "--json", "--dir", repo}, nil, &jsonOut, &jsonErr); err != nil {
		t.Fatalf("doctor --brownfield --json failed: %v\nstdout=%s\nstderr=%s", err, jsonOut.String(), jsonErr.String())
	}
	if strings.Contains(jsonOut.String(), fakeSecret) || strings.Contains(jsonErr.String(), fakeSecret) {
		t.Fatalf("brownfield doctor leaked .env secret")
	}
	var rep ctxclient.BrownfieldReport
	if err := json.Unmarshal(jsonOut.Bytes(), &rep); err != nil {
		t.Fatalf("invalid json output: %v\n%s", err, jsonOut.String())
	}
	if !rep.OK {
		t.Fatalf("expected OK=true, got false: %+v", rep)
	}
	if len(rep.Checks) != 7 {
		t.Fatalf("expected 7 checks, got %d", len(rep.Checks))
	}

	// 3. Human-readable output
	var txtOut, txtErr bytes.Buffer
	if err := runCLI([]string{"doctor", "--brownfield", "--dir", repo}, nil, &txtOut, &txtErr); err != nil {
		t.Fatalf("doctor --brownfield failed: %v\nstdout=%s", err, txtOut.String())
	}
	if !strings.Contains(txtOut.String(), "Brownfield pre-flight:") || !strings.Contains(txtOut.String(), "Итого:") {
		t.Fatalf("unexpected human output:\n%s", txtOut.String())
	}
}
