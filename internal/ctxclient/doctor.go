package ctxclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

const (
	DoctorStatusOK   = "ok"
	DoctorStatusWarn = "warn"
	DoctorStatusFail = "fail"

	ctxSourceModulePath = "github.com/sdd-harness/sdd-harness"
)

// DoctorOptions задает параметры read-only диагностики рабочей среды.
type DoctorOptions struct {
	Dir            string
	BaseURL        string
	ExplicitToken  string
	ExecutorKind   string
	SockPath       string
	StateDir       string
	ExecutablePath string
	CLIVersion     string
	HooksDryRunFn  func(ctx context.Context, sockPath, dir string) []HookDryRunResult
}

// DoctorCheck описывает результат одной независимой проверки среды.
type DoctorCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
	Hint    string `json:"hint,omitempty"`
}

// DoctorReport содержит итоговый структурированный отчет диагностики ctx doctor.
// Сырые Bearer-токены никогда не включаются ни в одно поле отчета.
type DoctorReport struct {
	OK           bool          `json:"ok"`
	BaseURL      string        `json:"base_url"`
	TokenSource  string        `json:"token_source"`
	ExecutorKind string        `json:"executor_kind"`
	Actor        *ActorInfo    `json:"actor,omitempty"`
	Checks       []DoctorCheck `json:"checks"`
}

// RunDoctor выполняет независимые read-only проверки среды разработчика параллельно
// и собирает отчет в строго детерминированном каноническом порядке.
func RunDoctor(ctx context.Context, opts DoctorOptions) *DoctorReport {
	if ctx == nil {
		ctx = context.Background()
	}
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		dir = "."
	}
	baseURL := strings.TrimSpace(opts.BaseURL)
	if baseURL == "" {
		if profURL := ActiveProfileURL(); profURL != "" {
			baseURL = profURL
		} else {
			baseURL = DefaultControlPlaneURL
		}
	}
	sockPath := strings.TrimSpace(opts.SockPath)
	if sockPath == "" {
		sockPath = ctxpaths.DialSocketPath()
	}
	stateDir := strings.TrimSpace(opts.StateDir)
	if stateDir == "" {
		stateDir = ctxpaths.StateDir()
	}
	exePath := strings.TrimSpace(opts.ExecutablePath)
	if exePath == "" {
		if self, err := os.Executable(); err == nil {
			exePath = self
		}
	}

	execKind := strings.TrimSpace(opts.ExecutorKind)
	if execKind == "" {
		execKind = contracts.ExecutorHuman
	}

	var (
		cpCheck       DoctorCheck
		backupCheck   DoctorCheck
		hasBackup     bool
		authCheck     DoctorCheck
		tokSource     string
		actor         *ActorInfo
		obsCheck      DoctorCheck
		hasObserver   bool
		daemonCheck   DoctorCheck
		binariesCheck DoctorCheck
		hooksCheck    DoctorCheck
		hooksIPCCheck DoctorCheck
		spoolCheck    DoctorCheck
		mcpCheck      DoctorCheck
		hasMCP        bool
	)

	var outerWG sync.WaitGroup

	// Ветка CTX Hub: параллельные control_plane (+ in-memory postgres_backup) и auth,
	// затем сразу зависимый openviking_observer (не дожидаясь локальных/сокетных/git проверок).
	outerWG.Go(func() {
		var (
			health        *HealthStatus
			resolvedToken string
		)
		var hubWG sync.WaitGroup
		hubWG.Go(func() {
			cpCheck, health = checkControlPlaneHealthWithStatus(ctx, baseURL)
			backupCheck, hasBackup = checkPostgresBackup(health)
		})
		hubWG.Go(func() {
			authCheck, resolvedToken, tokSource, actor = checkControlPlaneAuth(ctx, baseURL, opts.ExplicitToken, dir, execKind)
		})
		hubWG.Wait()

		// 2b. openviking_observer: опциональная read-only проверка наблюдателя OpenViking
		// (запускается и при cpCheck=WARN, когда /health вернул openviking_ok=false, чтобы показать причину деградации).
		if cpCheck.Status != DoctorStatusFail && authCheck.Status != DoctorStatusFail && actor != nil && resolvedToken != "" {
			obsCheck, hasObserver = checkOpenVikingObserver(ctx, baseURL, resolvedToken, execKind)
		}
	})

	// 3. harnessd: доступность локального Unix-сокета и health RPC.
	outerWG.Go(func() {
		daemonCheck = checkHarnessDaemon(ctx, sockPath, opts.CLIVersion)
	})

	// 4 & 5. binaries и hooks: однократное определение корня git-репозитория.
	outerWG.Go(func() {
		gitRoot, isGitRepo := resolveGitToplevel(ctx, dir)
		binariesCheck = checkBinaryFreshnessWithRoot(ctx, gitRoot, isGitRepo, exePath)
		hooksCheck = checkWorktreeHooksWithRoot(dir, gitRoot, isGitRepo)
	})

	// 5b. hooks_ipc: dry-run проверка хуков agy, codex и pigo через Unix-сокет с замером латентности (<25ms).
	outerWG.Go(func() {
		hooksIPCCheck = checkHooksDryRun(ctx, sockPath, dir, opts.HooksDryRunFn)
	})

	// 6. audit_spool: незакрытые маркеры блокировки и очередь событий (строго read-only).
	outerWG.Go(func() {
		spoolCheck = checkAuditSpool(stateDir)
	})

	// 7. mcp_config: опциональная проверка на устаревшие MCP-алиасы sdd-control-plane.
	outerWG.Go(func() {
		mcpCheck, hasMCP = checkLegacyMCPAliases()
	})

	outerWG.Wait()

	report := &DoctorReport{
		OK:           true,
		BaseURL:      RedactURL(baseURL),
		TokenSource:  tokSource,
		ExecutorKind: execKind,
		Actor:        actor,
		Checks:       make([]DoctorCheck, 0, 10),
	}
	report.Checks = append(report.Checks, cpCheck)
	if hasBackup {
		report.Checks = append(report.Checks, backupCheck)
	}
	report.Checks = append(report.Checks, authCheck)
	if hasObserver {
		report.Checks = append(report.Checks, obsCheck)
	}
	report.Checks = append(report.Checks, daemonCheck, binariesCheck, hooksCheck, hooksIPCCheck, spoolCheck)
	if hasMCP {
		report.Checks = append(report.Checks, mcpCheck)
	}

	for _, ch := range report.Checks {
		if ch.Status == DoctorStatusFail {
			report.OK = false
			break
		}
	}
	return report
}

func checkControlPlaneHealthWithStatus(ctx context.Context, baseURL string) (DoctorCheck, *HealthStatus) {
	hCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	safeURL := RedactURL(baseURL)
	cl := New(baseURL, "")
	cl.HTTP = &http.Client{Timeout: 3 * time.Second}
	health, err := cl.Health(hCtx)
	if err != nil {
		errText := SanitizeNetworkError(err)
		if apiErr, ok := errors.AsType[*APIError](err); ok {
			errText = fmt.Sprintf("HTTP %d", apiErr.StatusCode)
		}
		return DoctorCheck{
			Name:    "control_plane",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("CTX Hub недоступен (%s): %s", safeURL, errText),
			Hint:    "проверьте CONTROL_PLANE_URL или запустите локальный стек (make up-cp)",
		}, nil
	}
	if !health.PostgresOK {
		return DoctorCheck{
			Name:    "control_plane",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("%s отвечает, но postgres=false (openviking=%v)", safeURL, health.OpenVikingOK),
			Hint:    "проверьте состояние PostgreSQL в docker compose (make up-cp)",
		}, health
	}
	if !health.OpenVikingOK {
		return DoctorCheck{
			Name:    "control_plane",
			Status:  DoctorStatusWarn,
			Summary: safeURL + " доступен (postgres=true, openviking=false)",
			Hint:    "проверьте сервис OpenViking; семантический поиск временно недоступен",
		}, health
	}
	return DoctorCheck{
		Name:    "control_plane",
		Status:  DoctorStatusOK,
		Summary: safeURL + " доступен (postgres=true, openviking=true)",
	}, health
}

func checkPostgresBackup(health *HealthStatus) (DoctorCheck, bool) {
	if health == nil || !health.BackupEnabled {
		return DoctorCheck{}, false
	}
	switch health.BackupStatus {
	case "ok":
		summary := "резервные копии PostgreSQL актуальны"
		if health.LastBackupAt != nil {
			summary = "последний бэкап PostgreSQL: " + health.LastBackupAt.UTC().Format(time.RFC3339)
		}
		return DoctorCheck{
			Name:    "postgres_backup",
			Status:  DoctorStatusOK,
			Summary: summary,
		}, true
	case "stale":
		summary := "последний бэкап PostgreSQL устарел"
		if health.LastBackupAt != nil {
			summary = fmt.Sprintf("бэкап PostgreSQL устарел (последний: %s)", health.LastBackupAt.UTC().Format(time.RFC3339))
		}
		return DoctorCheck{
			Name:    "postgres_backup",
			Status:  DoctorStatusWarn,
			Summary: summary,
			Hint:    "проверьте логи ctx-serve и выполните `ctx backup create`",
		}, true
	default:
		return DoctorCheck{
			Name:    "postgres_backup",
			Status:  DoctorStatusWarn,
			Summary: "статус бэкапа PostgreSQL: " + health.BackupStatus,
			Hint:    "проверьте BACKUP_DIR в ctx-serve и выполните `ctx backup create`",
		}, true
	}
}

func checkOpenVikingObserver(ctx context.Context, baseURL, token, execKind string) (DoctorCheck, bool) {
	if strings.TrimSpace(token) == "" {
		return DoctorCheck{}, false
	}
	oCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	cl := New(baseURL, token)
	cl.ExecutorKind = execKind
	cl.HTTP = &http.Client{Timeout: 3 * time.Second}
	st, err := cl.OpenVikingStatus(oCtx, false, 0)
	if err != nil {
		if apiErr, ok := errors.AsType[*APIError](err); ok {
			if apiErr.StatusCode == http.StatusNotFound {
				// Обратная совместимость со старыми серверами control-plane без /api/v1/openviking/status.
				return DoctorCheck{}, false
			}
			return DoctorCheck{
				Name:    "openviking_observer",
				Status:  DoctorStatusWarn,
				Summary: fmt.Sprintf("не удалось получить статус наблюдателя OpenViking: HTTP %d", apiErr.StatusCode),
				Hint:    "проверьте доступность OpenViking и выполните `ctx ov status`",
			}, true
		}
		return DoctorCheck{
			Name:    "openviking_observer",
			Status:  DoctorStatusWarn,
			Summary: "не удалось получить статус наблюдателя OpenViking: " + SanitizeNetworkError(err),
			Hint:    "проверьте доступность OpenViking и выполните `ctx ov status`",
		}, true
	}
	if !st.Configured || !st.ObserverSupported {
		return DoctorCheck{}, false
	}
	modelsBad := st.ModelsOK != nil && !*st.ModelsOK
	dbBad := st.VikingDBOK != nil && !*st.VikingDBOK
	if !st.Healthy || modelsBad || dbBad || st.QueueErrors > 0 {
		reason := st.DegradedReason
		if reason == "" {
			reason = fmt.Sprintf("healthy=%v queue_errors=%d", st.Healthy, st.QueueErrors)
		}
		return DoctorCheck{
			Name:    "openviking_observer",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("деградация OpenViking (%s, queue_pending=%d, queue_errors=%d)", reason, st.QueuePending, st.QueueErrors),
			Hint:    "проверьте локальную Ollama/модели, очередь индексации (`ctx ov status --tasks`) или запустите `ctx ov consistency`",
		}, true
	}
	return DoctorCheck{
		Name:    "openviking_observer",
		Status:  DoctorStatusOK,
		Summary: fmt.Sprintf("наблюдатель OpenViking в норме (queue_pending=%d, queue_errors=0)", st.QueuePending),
	}, true
}

func checkControlPlaneAuth(ctx context.Context, baseURL, explicitToken, dir, execKind string) (DoctorCheck, string, string, *ActorInfo) {
	_, credsErr := LoadCredentials()
	tok, source := ResolveTokenWithSource(baseURL, explicitToken, dir)
	if tok == "" {
		if credsErr != nil {
			return DoctorCheck{
				Name:    "auth",
				Status:  DoctorStatusFail,
				Summary: fmt.Sprintf("токен авторизации не найден; ошибка чтения credentials.json: %v (source=none, executor_kind=%s)", credsErr, execKind),
				Hint:    "исправьте или сбросьте credentials.json (ctx auth logout --all) и выполните ctx auth login",
			}, "", source, nil
		}
		return DoctorCheck{
			Name:    "auth",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("токен авторизации не найден (source=none, executor_kind=%s)", execKind),
			Hint:    "выполните ctx auth login или задайте CONTROL_PLANE_TOKEN",
		}, "", source, nil
	}

	meCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	cl := New(baseURL, tok)
	cl.ExecutorKind = execKind
	cl.HTTP = &http.Client{Timeout: 3 * time.Second}
	actor, err := cl.Me(meCtx)
	if err != nil {
		credsSuffix := ""
		if credsErr != nil {
			credsSuffix = fmt.Sprintf("; ошибка credentials.json: %v", credsErr)
		}
		if apiErr, ok := errors.AsType[*APIError](err); ok {
			if apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden {
				return DoctorCheck{
					Name:    "auth",
					Status:  DoctorStatusFail,
					Summary: fmt.Sprintf("токен отклонен (HTTP %d, source=%s, executor_kind=%s)%s", apiErr.StatusCode, source, execKind, credsSuffix),
					Hint:    fmt.Sprintf("проверьте источник %s (например CONTROL_PLANE_TOKEN) или выполните ctx auth login", source),
				}, "", source, nil
			}
			return DoctorCheck{
				Name:    "auth",
				Status:  DoctorStatusFail,
				Summary: fmt.Sprintf("не удалось проверить токен через /api/v1/me (HTTP %d, source=%s, executor_kind=%s)%s", apiErr.StatusCode, source, execKind, credsSuffix),
				Hint:    "убедитесь, что CTX Hub запущен, и выполните ctx auth whoami",
			}, "", source, nil
		}
		return DoctorCheck{
			Name:    "auth",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("не удалось проверить токен через /api/v1/me (source=%s, executor_kind=%s): %s%s", source, execKind, SanitizeNetworkError(err), credsSuffix),
			Hint:    "убедитесь, что CTX Hub запущен, и выполните ctx auth whoami",
		}, "", source, nil
	}
	if actor == nil || strings.TrimSpace(actor.ID) == "" {
		return DoctorCheck{
			Name:    "auth",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("некорректный ответ /api/v1/me: пустой actor.id (source=%s, executor_kind=%s)", source, execKind),
			Hint:    "убедитесь, что URL указывает на CTX Hub, и выполните ctx auth whoami",
		}, "", source, nil
	}
	if credsErr != nil {
		return DoctorCheck{
			Name:    "auth",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("actor=%s (%s), role=%s, executor_kind=%s, source=%s; предупреждение credentials.json: %v", actor.ID, actor.Name, actor.Role, execKind, source, credsErr),
			Hint:    "исправьте или сбросьте поврежденный credentials.json (ctx auth logout --all)",
		}, tok, source, actor
	}

	return DoctorCheck{
		Name:    "auth",
		Status:  DoctorStatusOK,
		Summary: fmt.Sprintf("actor=%s (%s), role=%s, executor_kind=%s, source=%s", actor.ID, actor.Name, actor.Role, execKind, source),
	}, tok, source, actor
}

func checkHarnessDaemon(ctx context.Context, sockPath, cliVersion string) DoctorCheck {
	h, err := QueryDaemonHealth(ctx, sockPath)
	if err != nil {
		if IsHarnessDaemonReachable(sockPath) {
			return DoctorCheck{
				Name:    "harnessd",
				Status:  DoctorStatusWarn,
				Summary: fmt.Sprintf("сокет %s доступен, но health RPC не отвечает (%v)", sockPath, err),
				Hint:    "выполните ctx doctor --fix для перезапуска ctx daemon",
			}
		}
		return DoctorCheck{
			Name:    "harnessd",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("сокет %s недоступен", sockPath),
			Hint:    "выполните ctx doctor --fix (или ctx go) для запуска ctx daemon",
		}
	}

	summary := fmt.Sprintf(
		"v=%s pid=%d uptime=%s sse=%s(seq=%d) spool_markers=%d wake=%d/%d (%s)",
		h.Version,
		h.PID,
		FormatDurationCompact(h.UptimeSeconds),
		h.SSE.State,
		h.SSE.LastEventSeq,
		h.AuditSpool.ActiveMarkers,
		h.Wake.Succeeded,
		h.Wake.Attempted,
		sockPath,
	)

	if DaemonVersionsMismatch(h.Version, cliVersion) {
		return DoctorCheck{
			Name:    "harnessd",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("расхождение версий (daemon=%s, cli=%s); %s", h.Version, strings.TrimSpace(cliVersion), summary),
			Hint:    "выполните ctx doctor --fix для перезапуска ctx daemon с новой версией",
		}
	}

	return DoctorCheck{
		Name:    "harnessd",
		Status:  DoctorStatusOK,
		Summary: summary,
	}
}

func checkHooksDryRun(ctx context.Context, sockPath, dir string, probeFn func(context.Context, string, string) []HookDryRunResult) DoctorCheck {
	if !IsHarnessDaemonReachable(sockPath) {
		return DoctorCheck{
			Name:    "hooks_ipc",
			Status:  DoctorStatusWarn,
			Summary: "пропущено (ctx daemon недоступен)",
			Hint:    "выполните ctx doctor --fix для запуска ctx daemon и повторной проверки хуков",
		}
	}
	if probeFn == nil {
		probeFn = RunHooksDryRun
	}
	results := probeFn(ctx, sockPath, dir)
	parts := make([]string, 0, len(results))
	var failed []string
	var slow []string
	for _, r := range results {
		parts = append(parts, fmt.Sprintf("%s=%.1fms", r.Agent, r.LatencyMs))
		if !r.OK {
			failed = append(failed, fmt.Sprintf("%s (%s)", r.Agent, r.Error))
		} else if r.OverBudget {
			slow = append(slow, fmt.Sprintf("%s=%.1fms", r.Agent, r.LatencyMs))
		}
	}
	if len(failed) > 0 {
		return DoctorCheck{
			Name:    "hooks_ipc",
			Status:  DoctorStatusFail,
			Summary: "ошибка dry-run хуков: " + strings.Join(failed, "; "),
			Hint:    "проверьте совместимость адаптеров и выполните ctx doctor --fix",
		}
	}
	if len(slow) > 0 {
		return DoctorCheck{
			Name:    "hooks_ipc",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("превышен бюджет <25ms (%s); все: %s", strings.Join(slow, ", "), strings.Join(parts, ", ")),
			Hint:    "проверьте нагрузку хоста или перезапустите ctx daemon через ctx doctor --fix",
		}
	}
	return DoctorCheck{
		Name:    "hooks_ipc",
		Status:  DoctorStatusOK,
		Summary: "dry-run OK (<25ms): " + strings.Join(parts, ", "),
	}
}

func resolveGitToplevel(ctx context.Context, dir string) (string, bool) {
	gitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	cmd := exec.CommandContext(gitCtx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	top := strings.TrimSpace(string(out))
	if top == "" {
		return "", false
	}
	return top, true
}

func isCTXSourceRepo(repoRoot string) bool {
	if strings.TrimSpace(repoRoot) == "" {
		return false
	}
	mainInfo, err := os.Stat(filepath.Join(repoRoot, "cmd", "ctx", "main.go"))
	if err != nil || mainInfo.IsDir() {
		return false
	}
	goModPath := filepath.Join(repoRoot, "go.mod")
	modInfo, err := os.Stat(goModPath)
	if err != nil || modInfo.IsDir() {
		return false
	}
	f, err := os.Open(goModPath)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	const maxGoModBytes = 64 * 1024
	sc := bufio.NewScanner(io.LimitReader(f, maxGoModBytes))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			modPath := strings.Trim(fields[1], "\"`")
			return modPath == ctxSourceModulePath
		}
	}
	return false
}

func checkBinaryFreshnessWithRoot(ctx context.Context, gitRoot string, isGitRepo bool, exePath string) DoctorCheck {
	if !isGitRepo {
		return DoctorCheck{
			Name:    "binaries",
			Status:  DoctorStatusOK,
			Summary: "пропущено (каталог не является git-репозиторием или не содержит коммитов)",
		}
	}
	if !isCTXSourceRepo(gitRoot) {
		return DoctorCheck{
			Name:    "binaries",
			Status:  DoctorStatusOK,
			Summary: "пропущено (consumer-репозиторий; проверка свежести mtime применяется только к репозиторию исходников ctx)",
		}
	}

	gitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	cmd := exec.CommandContext(gitCtx, "git", "-C", gitRoot, "log", "-1", "--format=%ct")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return DoctorCheck{
			Name:    "binaries",
			Status:  DoctorStatusOK,
			Summary: "пропущено (каталог не является git-репозиторием или не содержит коммитов)",
		}
	}
	tsStr := strings.TrimSpace(stdout.String())
	commitUnix, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return DoctorCheck{
			Name:    "binaries",
			Status:  DoctorStatusOK,
			Summary: "пропущено (не удалось разобрать время последнего коммита git)",
		}
	}
	commitTime := time.Unix(commitUnix, 0).UTC()

	resolvedExe := exePath
	if realExe, err := filepath.EvalSymlinks(exePath); err == nil && realExe != "" {
		resolvedExe = realExe
	}
	exeInfo, err := os.Stat(resolvedExe)
	if err != nil {
		return DoctorCheck{
			Name:    "binaries",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("не удалось проверить бинарник %q: %v", exePath, err),
			Hint:    "выполните make reload-cp && make install-local",
		}
	}
	var stale []string
	if exeInfo.ModTime().UTC().Unix() < commitUnix {
		stale = append(stale, fmt.Sprintf("%s (%s < HEAD %s)", filepath.Base(resolvedExe), exeInfo.ModTime().UTC().Format(time.RFC3339), commitTime.Format(time.RFC3339)))
	}
	if daemonPath := resolveHarnessdBinary(exePath, resolvedExe); daemonPath != "" {
		if dInfo, err := os.Stat(daemonPath); err == nil && !dInfo.IsDir() {
			if dInfo.ModTime().UTC().Unix() < commitUnix {
				stale = append(stale, fmt.Sprintf("harnessd (%s < HEAD %s)", dInfo.ModTime().UTC().Format(time.RFC3339), commitTime.Format(time.RFC3339)))
			}
		}
	}
	if len(stale) > 0 {
		return DoctorCheck{
			Name:    "binaries",
			Status:  DoctorStatusWarn,
			Summary: "бинарники старше последнего коммита: " + strings.Join(stale, ", "),
			Hint:    "выполните make reload-cp && make install-local",
		}
	}
	return DoctorCheck{
		Name:    "binaries",
		Status:  DoctorStatusOK,
		Summary: fmt.Sprintf("бинарник %s актуален относительно HEAD (%s)", filepath.Base(resolvedExe), commitTime.Format(time.RFC3339)),
	}
}

func resolveHarnessdBinary(exePath, resolvedExe string) string {
	var candidates []string
	resolvedDir := filepath.Dir(resolvedExe)
	candidates = append(candidates, filepath.Join(resolvedDir, "harnessd"))
	origDir := filepath.Dir(exePath)
	if origDir != "" && origDir != resolvedDir {
		candidates = append(candidates, filepath.Join(origDir, "harnessd"))
	}
	if lp, err := exec.LookPath("harnessd"); err == nil && strings.TrimSpace(lp) != "" {
		candidates = append(candidates, lp)
	}
	for _, cand := range candidates {
		target := cand
		if realTarget, err := filepath.EvalSymlinks(cand); err == nil && realTarget != "" {
			target = realTarget
		}
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			return target
		}
	}
	return ""
}

func checkWorktreeHooksWithRoot(dir, gitRoot string, isGitRepo bool) DoctorCheck {
	root := dir
	if isGitRepo && gitRoot != "" {
		root = gitRoot
	}

	type hookTarget struct {
		label string
		rel   string
	}
	targets := []hookTarget{
		{label: "agy (.agents/hooks.json)", rel: filepath.Join(".agents", "hooks.json")},
		{label: "codex (.codex/hooks.json)", rel: filepath.Join(".codex", "hooks.json")},
		{label: "pigo (.pi-go/config.json)", rel: filepath.Join(".pi-go", "config.json")},
	}
	var found []string
	for _, t := range targets {
		p := filepath.Join(root, t.rel)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			found = append(found, t.label)
		}
	}
	if len(found) == 0 {
		return DoctorCheck{
			Name:    "hooks",
			Status:  DoctorStatusWarn,
			Summary: "конфигурации хуков (agy/codex/pigo) не найдены в " + root,
			Hint:    "выполните ctx go, чтобы настроить локальные хуки агента",
		}
	}
	return DoctorCheck{
		Name:    "hooks",
		Status:  DoctorStatusOK,
		Summary: "найдены конфигурации хуков: " + strings.Join(found, ", "),
	}
}

func checkAuditSpool(stateDir string) DoctorCheck {
	spoolRoot := filepath.Join(stateDir, "audit_spool")
	info, err := os.Stat(spoolRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return DoctorCheck{
				Name:    "audit_spool",
				Status:  DoctorStatusOK,
				Summary: "буфер аудита не инициализирован (неразрешенных маркеров: 0)",
			}
		}
		return DoctorCheck{
			Name:    "audit_spool",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("ошибка доступа к audit_spool в %s: %v", stateDir, err),
			Hint:    "проверьте права доступа к каталогу audit_spool или выполните ctx unlock",
		}
	}
	if !info.IsDir() {
		return DoctorCheck{
			Name:    "audit_spool",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("путь audit_spool в %s не является каталогом", stateDir),
			Hint:    "проверьте каталог audit_spool или выполните ctx unlock",
		}
	}

	unresolved := 0
	markersDir := filepath.Join(spoolRoot, "markers")
	if markerEntries, err := os.ReadDir(markersDir); err != nil {
		if !os.IsNotExist(err) {
			return DoctorCheck{
				Name:    "audit_spool",
				Status:  DoctorStatusFail,
				Summary: fmt.Sprintf("не удалось прочитать каталог маркеров audit_spool: %v", err),
				Hint:    "выполните ctx unlock",
			}
		}
	} else {
		for _, ent := range markerEntries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(markersDir, ent.Name()))
			if err != nil {
				return DoctorCheck{
					Name:    "audit_spool",
					Status:  DoctorStatusFail,
					Summary: fmt.Sprintf("не удалось прочитать маркер audit_spool %s: %v", ent.Name(), err),
					Hint:    "выполните ctx unlock",
				}
			}
			var m harness.PendingActionMarker
			if err := json.Unmarshal(raw, &m); err != nil || strings.TrimSpace(m.SessionID) == "" {
				return DoctorCheck{
					Name:    "audit_spool",
					Status:  DoctorStatusFail,
					Summary: "поврежденный маркер audit_spool " + ent.Name(),
					Hint:    "выполните ctx unlock",
				}
			}
			unresolved++
		}
	}

	pending := 0
	eventsDir := filepath.Join(spoolRoot, "events")
	if eventEntries, err := os.ReadDir(eventsDir); err != nil {
		if !os.IsNotExist(err) {
			return DoctorCheck{
				Name:    "audit_spool",
				Status:  DoctorStatusFail,
				Summary: fmt.Sprintf("не удалось прочитать каталог событий audit_spool: %v", err),
				Hint:    "проверьте каталог audit_spool или выполните ctx unlock",
			}
		}
	} else {
		for _, ent := range eventEntries {
			if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".json") {
				pending++
			}
		}
	}

	if unresolved > 0 {
		return DoctorCheck{
			Name:    "audit_spool",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("обнаружены неразрешенные маркеры блокировки: %d (ожидающих событий: %d)", unresolved, pending),
			Hint:    "выполните ctx unlock",
		}
	}
	if pending > 0 {
		return DoctorCheck{
			Name:    "audit_spool",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("неразрешенных маркеров: 0, ожидающих событий в буфере: %d", pending),
			Hint:    "убедитесь, что CTX Hub доступен для выгрузки буфера аудита",
		}
	}
	return DoctorCheck{
		Name:    "audit_spool",
		Status:  DoctorStatusOK,
		Summary: "неразрешенных маркеров: 0, ожидающих событий: 0",
	}
}

func checkLegacyMCPAliases() (DoctorCheck, bool) {
	homeDir, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(homeDir) == "" {
		return DoctorCheck{}, false
	}
	var legacyFiles []string

	agyPath := filepath.Join(homeDir, ".gemini", "config", "mcp_config.json")
	if raw, err := os.ReadFile(agyPath); err == nil {
		var doc struct {
			MCPServers map[string]any `json:"mcpServers"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			if _, ok := doc.MCPServers["sdd-control-plane"]; ok {
				legacyFiles = append(legacyFiles, agyPath)
			}
		}
	}

	codexPath := filepath.Join(homeDir, ".codex", "config.toml")
	if raw, err := os.ReadFile(codexPath); err == nil {
		content := string(raw)
		if strings.Contains(content, "[mcp_servers.sdd-control-plane]") ||
			strings.Contains(content, `[mcp_servers."sdd-control-plane"]`) ||
			strings.Contains(content, "[mcp_servers.sdd_control_plane]") {
			legacyFiles = append(legacyFiles, codexPath)
		}
	}

	if len(legacyFiles) == 0 {
		return DoctorCheck{}, false
	}
	return DoctorCheck{
		Name:    "mcp_config",
		Status:  DoctorStatusWarn,
		Summary: fmt.Sprintf("обнаружен устаревший MCP-алиас sdd-control-plane (%s)", strings.Join(legacyFiles, ", ")),
		Hint:    "выполните ctx setup для миграции на единый алиас ctx",
	}, true
}
