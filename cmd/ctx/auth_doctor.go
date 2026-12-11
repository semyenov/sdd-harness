package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// openBrowserURL открывает URL в системном браузере без shell-интерполяции.
// Переопределяется в unit-тестах для детерминированной проверки без запуска браузера.
var openBrowserURL = defaultOpenBrowserURL

func defaultOpenBrowserURL(targetURL string) error {
	trimmed := strings.TrimSpace(targetURL)
	u, err := url.Parse(trimmed)
	if err != nil || strings.TrimSpace(u.Hostname()) == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("некорректный URL для открытия в браузере: %q", ctxclient.RedactURL(trimmed))
	}
	cleanURL := u.String()
	switch runtime.GOOS {
	case "darwin":
		return exec.CommandContext(context.Background(), "open", cleanURL).Run()
	case "linux":
		return exec.CommandContext(context.Background(), "xdg-open", cleanURL).Start()
	default:
		return fmt.Errorf("автоматическое открытие браузера не поддерживается на %s (используйте --print-only)", runtime.GOOS)
	}
}

type AuthCmd struct {
	Login  AuthLoginCmd  `cmd:"" help:"Сохранить профиль аутентификации в credentials.json (0600) с проверкой /api/v1/me"`
	Whoami AuthWhoamiCmd `cmd:"" help:"Показать эффективный URL, источник токена, профили (без токенов) и актора /api/v1/me"`
	Switch AuthSwitchCmd `cmd:"" help:"Переключить активный профиль аутентификации"`
	Logout AuthLogoutCmd `cmd:"" help:"Удалить профиль аутентификации из credentials.json"`
}

type AuthLoginCmd struct {
	Profile    string `default:"default" help:"Имя профиля (например, default, admin, dev)"`
	TokenStdin bool   `name:"token-stdin" help:"Прочитать Bearer-токен из stdin"`
	NoVerify   bool   `name:"no-verify" help:"Не проверять токен через GET /api/v1/me перед сохранением"`
	JSON       bool   `name:"json" help:"Вывести результат в формате JSON (без токена)"`
}

func resolveLoginTargetURL(cli *CLI, store *ctxclient.CredentialsStore, profileName string) string {
	if u := strings.TrimSpace(cli.URL); u != "" {
		return u
	}
	if u := strings.TrimSpace(os.Getenv("CONTROL_PLANE_URL")); u != "" {
		return u
	}
	cfg, _ := ctxclient.LoadUserConfig()
	if isCustomControlPlaneURL(cfg.ControlPlaneURL) {
		return cfg.ControlPlaneURL
	}
	if store != nil {
		if existing, ok := store.Profiles[profileName]; ok {
			if u := strings.TrimSpace(existing.URL); u != "" {
				return u
			}
		}
	}
	return ctxclient.DefaultControlPlaneURL
}

func (c *AuthLoginCmd) Run(cli *CLI) error {
	profileName := strings.TrimSpace(c.Profile)
	if err := ctxclient.ValidateProfileName(profileName); err != nil {
		return err
	}

	store, err := ctxclient.LoadCredentials()
	if err != nil {
		return err
	}

	targetURL := resolveLoginTargetURL(cli, store, profileName)
	normTargetURL, err := ctxclient.NormalizeControlPlaneURL(targetURL)
	if err != nil {
		return err
	}

	var tok string
	if c.TokenStdin {
		if cli.Token != "" {
			return errors.New("нельзя одновременно указывать --token и --token-stdin")
		}
		in := cli.in
		if in == nil {
			in = os.Stdin
		}
		const maxStdinTokenBytes = 64 * 1024
		raw, err := io.ReadAll(io.LimitReader(in, maxStdinTokenBytes+1))
		if err != nil {
			return fmt.Errorf("чтение токена из stdin: %w", err)
		}
		if len(raw) > maxStdinTokenBytes {
			return fmt.Errorf("токен из stdin превышает допустимый размер (%d байт)", maxStdinTokenBytes)
		}
		line := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		if strings.TrimSpace(line) == "" {
			return errors.New("токен из stdin пустой")
		}
		tok, err = ctxclient.ValidateToken(line)
		if err != nil {
			return fmt.Errorf("некорректный токен из stdin: %w", err)
		}
	} else {
		if cli.Token == "" {
			return errors.New("укажите Bearer-токен через --token или --token-stdin")
		}
		tok, err = ctxclient.ValidateToken(cli.Token)
		if err != nil {
			return fmt.Errorf("некорректный токен: %w", err)
		}
	}

	var actor *ctxclient.ActorInfo
	if !c.NoVerify {
		verifyCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cl := ctxclient.New(normTargetURL, tok)
		cl.HTTP = &http.Client{Timeout: 5 * time.Second}
		me, err := cl.Me(verifyCtx)
		if err != nil {
			if apiErr, ok := errors.AsType[*ctxclient.APIError](err); ok {
				return fmt.Errorf("проверка токена через GET /api/v1/me отклонена (HTTP %d)", apiErr.StatusCode)
			}
			return fmt.Errorf("не удалось проверить токен через GET /api/v1/me: %s", ctxclient.SanitizeNetworkError(err))
		}
		if me == nil || strings.TrimSpace(me.ID) == "" {
			return errors.New("некорректный ответ GET /api/v1/me: отсутствует идентификатор актора")
		}
		actor = me
	}

	prof := ctxclient.AuthProfile{
		Name:      profileName,
		URL:       normTargetURL,
		Token:     tok,
		UpdatedAt: time.Now().UTC(),
	}
	if actor != nil {
		prof.ActorID = actor.ID
		prof.DisplayName = actor.Name
		prof.Role = string(actor.Role)
	}
	if err := store.SetProfile(prof, true); err != nil {
		return err
	}
	if err := ctxclient.SaveCredentials(store); err != nil {
		return err
	}
	saved, _ := store.ActiveAuthProfile()
	credsPath, _ := ctxclient.CredentialsPath()

	if c.JSON {
		out := map[string]any{
			"profile":          saved.Name,
			"url":              saved.URL,
			"active":           true,
			"verified":         !c.NoVerify,
			"actor_id":         saved.ActorID,
			"display_name":     saved.DisplayName,
			"role":             saved.Role,
			"credentials_path": credsPath,
		}
		raw, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}

	if actor != nil {
		fmt.Fprintf(cli.stdout(), "Профиль %q сохранен и активирован (%s, actor=%s, role=%s)\n", saved.Name, saved.URL, saved.ActorID, saved.Role)
	} else {
		fmt.Fprintf(cli.stdout(), "Профиль %q сохранен и активирован без проверки (%s)\n", saved.Name, saved.URL)
	}
	fmt.Fprintf(cli.stdout(), "Хранилище: %s (права 0600)\n", credsPath)
	return nil
}

type authProfileSummary struct {
	Name        string    `json:"name"`
	URL         string    `json:"url"`
	ActorID     string    `json:"actor_id,omitempty"`
	DisplayName string    `json:"display_name,omitempty"`
	Role        string    `json:"role,omitempty"`
	Active      bool      `json:"active"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type authWhoamiOutput struct {
	URL              string               `json:"url"`
	TokenSource      string               `json:"token_source"`
	ExecutorKind     string               `json:"executor_kind"`
	Authenticated    bool                 `json:"authenticated"`
	Actor            *ctxclient.ActorInfo `json:"actor,omitempty"`
	Error            string               `json:"error,omitempty"`
	CredentialsError string               `json:"credentials_error,omitempty"`
	ActiveProfile    string               `json:"active_profile,omitempty"`
	Profiles         []authProfileSummary `json:"profiles"`
}

type AuthWhoamiCmd struct {
	Dir  string `default:"." help:"Каталог worktree или репозитория для поиска локального deploy/docker/.env"`
	JSON bool   `name:"json" help:"Вывести диагностику авторизации в формате JSON (без токенов)"`
}

func (c *AuthWhoamiCmd) Run(cli *CLI) error {
	baseURL := cli.effectiveURL()
	tok, source := ctxclient.ResolveTokenWithSource(baseURL, strings.TrimSpace(cli.Token), c.Dir)

	execKind := cli.executorKind
	if execKind == "" {
		execKind = contracts.ExecutorHuman
	}

	store, credsErr := ctxclient.LoadCredentials()
	summaries := make([]authProfileSummary, 0)
	activeName := ""
	if store != nil {
		activeName = store.ActiveProfile
		for _, p := range store.SortedProfiles() {
			summaries = append(summaries, authProfileSummary{
				Name:        p.Name,
				URL:         ctxclient.RedactURL(p.URL),
				ActorID:     p.ActorID,
				DisplayName: p.DisplayName,
				Role:        p.Role,
				Active:      p.Name == store.ActiveProfile,
				UpdatedAt:   p.UpdatedAt,
			})
		}
	}

	out := authWhoamiOutput{
		URL:           ctxclient.RedactURL(baseURL),
		TokenSource:   source,
		ExecutorKind:  execKind,
		ActiveProfile: activeName,
		Profiles:      summaries,
	}
	if credsErr != nil {
		out.CredentialsError = credsErr.Error()
	}

	if tok != "" {
		meCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cl := ctxclient.New(baseURL, tok)
		cl.ExecutorKind = execKind
		cl.HTTP = &http.Client{Timeout: 5 * time.Second}
		actor, err := cl.Me(meCtx)
		if err != nil {
			if apiErr, ok := errors.AsType[*ctxclient.APIError](err); ok {
				out.Error = fmt.Sprintf("HTTP %d", apiErr.StatusCode)
			} else {
				out.Error = ctxclient.SanitizeNetworkError(err)
			}
		} else if actor == nil || strings.TrimSpace(actor.ID) == "" {
			out.Error = "некорректный ответ /api/v1/me: отсутствует идентификатор актора"
		} else {
			out.Authenticated = true
			out.Actor = actor
		}
	} else if credsErr != nil {
		out.Error = credsErr.Error()
	}

	if c.JSON {
		raw, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}

	fmt.Fprintf(cli.stdout(), "URL:           %s\n", out.URL)
	fmt.Fprintf(cli.stdout(), "Источник:      %s\n", out.TokenSource)
	fmt.Fprintf(cli.stdout(), "Исполнитель:   %s\n", out.ExecutorKind)
	if out.CredentialsError != "" {
		fmt.Fprintf(cli.stdout(), "Хранилище:     ошибка чтения credentials.json (%s)\n", out.CredentialsError)
	}
	if out.Authenticated && out.Actor != nil {
		fmt.Fprintf(cli.stdout(), "Актор:         %s (%s)\n", out.Actor.ID, out.Actor.Name)
		fmt.Fprintf(cli.stdout(), "Роль:          %s\n", out.Actor.Role)
	} else if tok == "" {
		if out.Error != "" {
			fmt.Fprintf(cli.stdout(), "Статус:        токен не найден (%s)\n", out.Error)
		} else {
			fmt.Fprintln(cli.stdout(), "Статус:        токен не найден (выполните ctx auth login)")
		}
	} else {
		fmt.Fprintf(cli.stdout(), "Статус:        ошибка проверки /api/v1/me (%s)\n", out.Error)
	}
	if len(out.Profiles) > 0 {
		fmt.Fprintln(cli.stdout(), "Профили:")
		for _, p := range out.Profiles {
			mark := " "
			if p.Active {
				mark = "*"
			}
			rolePart := ""
			if p.Role != "" {
				rolePart = ", role=" + p.Role
			}
			fmt.Fprintf(cli.stdout(), "  %s %s (%s%s)\n", mark, p.Name, p.URL, rolePart)
		}
	}
	return nil
}

type AuthSwitchCmd struct {
	Profile string `arg:"" help:"Имя сохраненного профиля для активации"`
	JSON    bool   `name:"json" help:"Вывести результат в формате JSON (без токена)"`
}

func (c *AuthSwitchCmd) Run(cli *CLI) error {
	store, err := ctxclient.LoadCredentials()
	if err != nil {
		return err
	}
	prof, err := store.SwitchProfile(strings.TrimSpace(c.Profile))
	if err != nil {
		return err
	}
	if err := ctxclient.SaveCredentials(store); err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{
			"active_profile": prof.Name,
			"url":            prof.URL,
			"actor_id":       prof.ActorID,
			"display_name":   prof.DisplayName,
			"role":           prof.Role,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Активный профиль переключен на %q (%s)\n", prof.Name, prof.URL)
	return nil
}

type AuthLogoutCmd struct {
	Profile string `help:"Имя профиля для удаления (по умолчанию активный профиль)"`
	All     bool   `help:"Удалить все сохраненные профили"`
	JSON    bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *AuthLogoutCmd) Run(cli *CLI) error {
	if c.All && strings.TrimSpace(c.Profile) != "" {
		return errors.New("нельзя одновременно указывать --all и --profile")
	}
	store, err := ctxclient.LoadCredentials()
	if err != nil {
		if c.All && errors.Is(err, ctxclient.ErrCredentialsParse) {
			empty := &ctxclient.CredentialsStore{Profiles: map[string]ctxclient.AuthProfile{}}
			if saveErr := ctxclient.SaveCredentials(empty); saveErr != nil {
				return saveErr
			}
			if c.JSON {
				raw, err := json.MarshalIndent(map[string]any{
					"removed_all":   true,
					"removed_count": 0,
					"reset_corrupt": true,
				}, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(cli.stdout(), string(raw))
				return nil
			}
			fmt.Fprintln(cli.stdout(), "Поврежденный credentials.json сброшен; все профили удалены")
			return nil
		}
		return err
	}
	if c.All {
		count := len(store.Profiles)
		store.Profiles = map[string]ctxclient.AuthProfile{}
		store.ActiveProfile = ""
		if err := ctxclient.SaveCredentials(store); err != nil {
			return err
		}
		if c.JSON {
			raw, err := json.MarshalIndent(map[string]any{
				"removed_all":   true,
				"removed_count": count,
			}, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(cli.stdout(), string(raw))
			return nil
		}
		fmt.Fprintf(cli.stdout(), "Удалены все сохраненные профили (%d)\n", count)
		return nil
	}

	target := strings.TrimSpace(c.Profile)
	explicit := target != ""
	prevActive := store.ActiveProfile
	if target == "" {
		target = store.ActiveProfile
	}
	if target == "" {
		if c.JSON {
			raw, err := json.MarshalIndent(map[string]any{
				"removed": false,
			}, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(cli.stdout(), string(raw))
			return nil
		}
		fmt.Fprintln(cli.stdout(), "Активный профиль не задан; нечего удалять")
		return nil
	}
	deleteArg := target
	if !explicit {
		deleteArg = ""
	}
	removed, err := store.DeleteProfile(deleteArg)
	if err != nil {
		return err
	}
	if !removed {
		if explicit {
			return fmt.Errorf("профиль %q не найден", target)
		}
		clearedActive := prevActive != store.ActiveProfile
		if clearedActive {
			if err := ctxclient.SaveCredentials(store); err != nil {
				return err
			}
		}
		if c.JSON {
			raw, err := json.MarshalIndent(map[string]any{
				"removed":        false,
				"profile":        target,
				"active_profile": store.ActiveProfile,
				"cleared_active": clearedActive,
			}, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(cli.stdout(), string(raw))
			return nil
		}
		fmt.Fprintf(cli.stdout(), "Профиль %q уже отсутствует; активный профиль очищен\n", target)
		return nil
	}
	if err := ctxclient.SaveCredentials(store); err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{
			"removed":        true,
			"profile":        target,
			"active_profile": store.ActiveProfile,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Профиль %q удален из credentials.json\n", target)
	return nil
}

type DoctorCmd struct {
	Dir        string `default:"." help:"Каталог worktree или репозитория для диагностики"`
	StateDir   string `name:"state-dir" env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния CTX Daemon, содержащий audit_spool/ (по умолчанию ~/.ctx/state)"`
	Sock       string `env:"SDD_HARNESS_SOCK" help:"Путь к Unix-сокету CTX Daemon (по умолчанию ~/.ctx/daemon.sock)"`
	Brownfield bool   `name:"brownfield" help:"Выполнить автономный read-only pre-flight аудит готовности brownfield-репозитория к SDD"`
	Fix        bool   `help:"Автоматически исправить безопасные локальные проблемы (skills, старые 0-байтные index.lock, перезапуск ctx daemon)"`
	JSON       bool   `name:"json" help:"Вывести отчет диагностики в формате JSON"`
}

func (c *DoctorCmd) Run(cli *CLI) error {
	if c.Brownfield {
		if c.Fix {
			return errors.New("нельзя одновременно указывать --brownfield и --fix (pre-flight аудит строго read-only)")
		}
		report := ctxclient.RunBrownfieldDoctor(context.Background(), ctxclient.BrownfieldDoctorOptions{
			Dir: c.Dir,
		})
		if c.JSON {
			raw, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(cli.stdout(), string(raw))
		} else {
			fmt.Fprintf(cli.stdout(), "Brownfield pre-flight: %s\n", report.RepoRoot)
			for _, ch := range report.Checks {
				tag := strings.ToUpper(ch.Status)
				fmt.Fprintf(cli.stdout(), "[%-4s] %-18s %s\n", tag, ch.Name+":", ch.Summary)
				if ch.Hint != "" {
					fmt.Fprintf(cli.stdout(), "       подсказка: %s\n", ch.Hint)
				}
			}
			fmt.Fprintf(cli.stdout(), "Итого: ok=%d, warn=%d, fail=%d\n", report.Counts.OK, report.Counts.Warn, report.Counts.Fail)
		}
		if !report.OK {
			return fmt.Errorf("pre-flight аудит обнаружил критические проблемы (%d)", report.Counts.Fail)
		}
		return nil
	}
	sockPath := defaultHookSock(c.Sock)
	stateDir := defaultStateDir(c.StateDir)
	baseURL := cli.effectiveURL()
	if c.Fix {
		if _, _, _, err := ctxclient.InstallEmbeddedSkills("", false); err == nil && !c.JSON {
			fmt.Fprintln(cli.stdout(), "[FIX]  встроенный навык ctx и правила Codex обновлены")
		}
		if removed, err := ctxclient.CleanStaleGitLocks(c.Dir, 10*time.Minute); err == nil && len(removed) > 0 && !c.JSON {
			fmt.Fprintf(cli.stdout(), "[FIX]  удалены зависшие 0-байтные index.lock: %d\n", len(removed))
		}
		tok, _ := ctxclient.ResolveTokenWithSource(baseURL, strings.TrimSpace(cli.Token), c.Dir)
		restartRes, restartErr := ctxclient.RestartHarnessDaemon(context.Background(), ctxclient.DaemonRestartOptions{
			SockPath:        sockPath,
			StateDir:        stateDir,
			ControlPlaneURL: baseURL,
			Token:           tok,
			ExpectedVersion: Version,
			UseServiceMgr:   true,
		})
		if !c.JSON {
			if restartErr != nil {
				fmt.Fprintf(cli.stdout(), "[WARN] не удалось перезапустить ctx daemon: %v\n", restartErr)
			} else if restartRes != nil && restartRes.Restarted {
				ver := ""
				pid := 0
				if restartRes.Health != nil {
					ver = restartRes.Health.Version
					pid = restartRes.Health.PID
				}
				fmt.Fprintf(cli.stdout(), "[FIX]  ctx daemon перезапущен (%s, method=%s, v=%s, pid=%d)\n", restartRes.Reason, restartRes.Method, ver, pid)
			}
		}
	}
	execKind := cli.executorKind
	if execKind == "" {
		execKind = contracts.ExecutorHuman
	}
	report := ctxclient.RunDoctor(context.Background(), ctxclient.DoctorOptions{
		Dir:           c.Dir,
		BaseURL:       baseURL,
		ExplicitToken: strings.TrimSpace(cli.Token),
		ExecutorKind:  execKind,
		SockPath:      sockPath,
		StateDir:      stateDir,
		CLIVersion:    Version,
		HooksDryRunFn: runHooksDryRunWithAdapters,
	})
	if c.JSON {
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
	} else {
		fmt.Fprintf(cli.stdout(), "CTX Hub:       %s\n", report.BaseURL)
		fmt.Fprintf(cli.stdout(), "Токен:         %s\n", report.TokenSource)
		fmt.Fprintf(cli.stdout(), "Исполнитель:   %s\n", report.ExecutorKind)
		if report.Actor != nil {
			fmt.Fprintf(cli.stdout(), "Актор:         %s (%s), роль: %s\n", report.Actor.ID, report.Actor.Name, report.Actor.Role)
		}
		for _, ch := range report.Checks {
			tag := strings.ToUpper(ch.Status)
			fmt.Fprintf(cli.stdout(), "[%-4s] %-14s %s\n", tag, ch.Name+":", ch.Summary)
			if ch.Hint != "" {
				fmt.Fprintf(cli.stdout(), "       подсказка: %s\n", ch.Hint)
			}
		}
		if srvVer := ctxclient.CheckServerVersion(context.Background(), report.BaseURL); srvVer != "" && srvVer != "dev" && Version != "dev" && srvVer != Version {
			fmt.Fprintf(cli.stdout(), "Доступна новая версия ctx %s (установлена %s) -> выполните `ctx upgrade`\n", srvVer, Version)
		}
	}
	if !report.OK {
		failCount := 0
		for _, ch := range report.Checks {
			if ch.Status == ctxclient.DoctorStatusFail {
				failCount++
			}
		}
		return fmt.Errorf("диагностика обнаружила критические проблемы (%d)", failCount)
	}
	return nil
}

type OpenCmd struct {
	Section   string `arg:"" optional:"" help:"Раздел Web UI: inbox, projects, team, tasks, specs, proposals, adrs, architecture, agents, events или timeline (по умолчанию inbox)"`
	Dir       string `default:"." help:"Каталог репозитория для определения локального проекта/репозитория"`
	Project   string `name:"project" help:"Явный проект для канонического адреса /<project>/<section>"`
	Repo      string `name:"repo" help:"Явный репозиторий (project/repo) для канонического адреса"`
	AllRepos  bool   `name:"all-repos" help:"Открыть глобальный корневой раздел без проектного/репозиторного префикса"`
	PrintOnly bool   `name:"print-only" help:"Только вывести URL без открытия системного браузера"`
}

var allowedWebSections = map[string]string{
	"":             "/inbox",
	"inbox":        "/inbox",
	"projects":     "/projects",
	"team":         "/team",
	"tasks":        "/tasks",
	"specs":        "/specs",
	"proposals":    "/proposals",
	"adrs":         "/adrs",
	"architecture": "/architecture",
	"agents":       "/agents",
	"events":       "/events",
	"timeline":     "/timeline",
}

func isValidProjectSegment(proj string) bool {
	return proj != "" && contracts.ValidateProjectSegment(proj) == nil
}

func isValidRepoSlug(slug string) bool {
	return slug != "" && contracts.ValidateRepoSlug(slug) == nil
}

func resolveOpenSectionPath(section, dir, explicitProject, explicitRepo string, allRepos bool) (string, error) {
	sec := strings.ToLower(strings.TrimSpace(section))
	basePath, ok := allowedWebSections[sec]
	if !ok {
		return "", fmt.Errorf("неизвестный раздел %q (допустимые: inbox, projects, team, tasks, specs, proposals, adrs, architecture, agents, events, timeline)", section)
	}
	if sec == "" || sec == "inbox" || sec == "projects" || sec == "team" || allRepos {
		return basePath, nil
	}
	proj := strings.ToLower(strings.TrimSpace(explicitProject))
	repoSlug := ""
	if proj != "" {
		if err := contracts.ValidateProjectSegment(proj); err != nil {
			return "", fmt.Errorf("некорректный --project %q: %w", explicitProject, err)
		}
	}
	repoRef := strings.TrimSpace(explicitRepo)
	if repoRef == "" && proj == "" {
		repoRef = strings.TrimSpace(ctxclient.ResolveRepoID(dir, ""))
	}
	if repoRef != "" {
		if org, slug, hasSlash := strings.Cut(strings.ToLower(repoRef), "/"); hasSlash {
			if proj == "" {
				proj = strings.TrimSpace(org)
			}
			repoSlug = contracts.DeriveRepoSlug(slug)
		} else if proj != "" {
			repoSlug = contracts.DeriveRepoSlug(repoRef)
		}
		if explicitRepo != "" {
			if proj == "" || contracts.ValidateProjectSegment(proj) != nil || contracts.ValidateRepoSlug(repoSlug) != nil {
				return "", fmt.Errorf("некорректный --repo %q: ожидается <project>/<repo>", explicitRepo)
			}
		}
	}
	if !isValidProjectSegment(proj) {
		return basePath, nil
	}
	if sec == "timeline" {
		if p, err := contracts.URLProjectTimeline(proj); err == nil {
			return p, nil
		}
		return basePath, nil
	}
	if isValidRepoSlug(repoSlug) {
		switch sec {
		case "tasks":
			if p, err := contracts.URLRepoTasks(proj, repoSlug); err == nil {
				return p, nil
			}
		case "specs":
			if p, err := contracts.URLRepoSpecs(proj, repoSlug); err == nil {
				return p, nil
			}
		case "proposals":
			if p, err := contracts.URLRepoProposals(proj, repoSlug); err == nil {
				return p, nil
			}
		case "adrs":
			if p, err := contracts.URLRepoADRs(proj, repoSlug); err == nil {
				return p, nil
			}
		case "architecture":
			if p, err := contracts.URLRepoArchitecture(proj, repoSlug); err == nil {
				return p, nil
			}
		case "agents":
			if p, err := contracts.URLRepoAgents(proj, repoSlug); err == nil {
				return p, nil
			}
		case "events":
			if p, err := contracts.URLRepoEvents(proj, repoSlug); err == nil {
				return p, nil
			}
		}
	}
	switch sec {
	case "tasks":
		if p, err := contracts.URLProjectTasks(proj); err == nil {
			return p, nil
		}
	case "specs":
		if p, err := contracts.URLProjectSpecs(proj); err == nil {
			return p, nil
		}
	case "proposals":
		if p, err := contracts.URLProjectProposals(proj); err == nil {
			return p, nil
		}
	case "adrs":
		if p, err := contracts.URLProjectADRs(proj); err == nil {
			return p, nil
		}
	case "architecture":
		if p, err := contracts.URLProjectArchitecture(proj); err == nil {
			return p, nil
		}
	case "agents":
		if p, err := contracts.URLProjectAgents(proj); err == nil {
			return p, nil
		}
	case "events":
		if p, err := contracts.URLProjectEvents(proj); err == nil {
			return p, nil
		}
	}
	return basePath, nil
}

func (c *OpenCmd) Run(cli *CLI) error {
	sectionPath, err := resolveOpenSectionPath(c.Section, c.Dir, c.Project, c.Repo, c.AllRepos)
	if err != nil {
		return err
	}
	baseURL := cli.effectiveURL()
	if _, err := ctxclient.NormalizeOriginURL(baseURL); err != nil {
		return err
	}
	targetURL, err := buildPageURL(baseURL, sectionPath)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), targetURL)
	if c.PrintOnly {
		return nil
	}
	if err := openBrowserURL(targetURL); err != nil {
		return fmt.Errorf("не удалось открыть браузер для %s: %w", targetURL, err)
	}
	return nil
}
