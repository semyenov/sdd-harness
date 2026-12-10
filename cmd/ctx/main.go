// Команда ctx -- CLI разработчика для управления синхронизацией CTX Hub,
// поиском, подтверждением спецификаций и предложений по SHA-256, подготовкой
// SDD-worktree, пошаговыми подсказками workflow и компактным inline-помощником.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/tui/inlinehelper"
)

// Version задается на этапе сборки через -ldflags "-X main.Version=...".
var Version = "dev"

type CLI struct {
	URL   string `env:"CONTROL_PLANE_URL" help:"Базовый URL CTX Hub (по умолчанию http://127.0.0.1:8799)"`
	Token string `help:"Bearer-токен аутентификации (по умолчанию CONTROL_PLANE_TOKEN, AGENT_CONTROL_PLANE_TOKEN, активный профиль или локальный .env)"`

	// Повседневные команды человека.
	Go     GoCmd     `cmd:"" group:"Повседневные команды:" help:"Запустить агента в текущем worktree (ctx go [agy|codex|pigo])"`
	Start  StartCmd  `cmd:"" group:"Повседневные команды:" help:"Начать фичу: создать worktree feat/<slug> и OpenSpec"`
	Status StatusCmd `cmd:"" group:"Повседневные команды:" help:"Показать сводку: задачи, worktree и следующий шаг"`
	Next   NextCmd   `cmd:"" group:"Повседневные команды:" help:"Показать или выполнить (-r) рекомендуемый следующий шаг"`
	Done   DoneCmd   `cmd:"" aliases:"finish" group:"Повседневные команды:" help:"Завершить фичу: архивация, валидация, при -m слияние в main и очистка"`
	Inbox  InboxCmd  `cmd:"" group:"Повседневные команды:" help:"Показать единый ящик входящих вопросов (/p), согласований (/r) и тредов (/t)"`
	Open   OpenCmd   `cmd:"" group:"Повседневные команды:" help:"Открыть раздел Go SSR Web UI в браузере (inbox, tasks, specs, proposals, events)"`
	Sync   SyncCmd   `cmd:"" group:"Повседневные команды:" help:"Синхронизировать общий контекст (CTX Hub + локальный .ctx/)"`
	Wave   WaveCmd   `cmd:"" group:"Повседневные команды:" help:"Планирование и оркестрация параллельных волн OpenSpec (plan, status, up, merge)"`

	// Утверждение и поиск (человек).
	Approve     ApproveCmd     `cmd:"" group:"Утверждение и поиск:" help:"Посмотреть и утвердить ожидающее предложение или спецификацию без копирования SHA"`
	Reject      RejectCmd      `cmd:"" group:"Утверждение и поиск:" help:"Отклонить ожидающее предложение без копирования SHA"`
	Unlock      UnlockCmd      `cmd:"" group:"Утверждение и поиск:" help:"Снять блокировку аудита CTX Daemon (если остались незавершенные маркеры)"`
	Apply       ApplyCmd       `cmd:"" group:"Утверждение и поиск:" help:"Безопасно пересобрать локальные бинарники (ctx/ctx daemon) и/или CTX Hub по измененным файлам"`
	Search      SearchCmd      `cmd:"" group:"Утверждение и поиск:" help:"Поиск по командным материалам и спецификациям"`
	Maintainers MaintainersCmd `cmd:"" group:"Утверждение и поиск:" help:"Управление мейнтейнерами возможностей OpenSpec (MAINTAINERS)"`
	Auth        AuthCmd        `cmd:"" group:"Утверждение и поиск:" help:"Управление профилями авторизации (login, whoami, switch, logout)"`
	Doctor      DoctorCmd      `cmd:"" group:"Утверждение и поиск:" help:"Диагностика среды: CTX Hub, токен, CTX Daemon, бинарники, хуки и audit_spool"`
	Notify      NotifyCmd      `cmd:"" group:"Утверждение и поиск:" help:"Проверка системных уведомлений ОС (test)"`
	Setup       SetupCmd       `cmd:"" group:"Утверждение и поиск:" help:"Настроить рабочую станцию: профиль, встроенные skills, правила Codex и сервис ctx daemon"`
	Init        InitCmd        `cmd:"" group:"Утверждение и поиск:" help:"Создать переносимые .agents/hooks.json и .codex/hooks.json в текущем репозитории"`
	Upgrade     UpgradeCmd     `cmd:"" group:"Утверждение и поиск:" help:"Обновить бинарник ctx с fail-closed проверкой SHA-256"`
	Repo        RepoCmd        `cmd:"" group:"Утверждение и поиск:" help:"Управление Git-источниками (add, list, sync) и C4-граф зависимостей (graph)"`
	Source      SourceCmd      `cmd:"" group:"Утверждение и поиск:" help:"Локальные личные источники данных: почта OWA и А-Чат (sync, search, show, attach)"`
	OV          OVCmd          `cmd:"" name:"ov" group:"Утверждение и поиск:" help:"Диагностика и переиндексация OpenViking (status, consistency, reindex)"`
	OVAdmin     OVAdminCmd     `cmd:"" name:"ov-admin" group:"Утверждение и поиск:" help:"Операторское управление ACL и бэкапами .ovpack OpenViking"`
	Backup      BackupCmd      `cmd:"" group:"Утверждение и поиск:" help:"Резервное копирование, верификация, ротация и восстановление PostgreSQL"`

	// Выделенный неинтерактивный интерфейс для ИИ-агентов.
	Agent AgentCmd `cmd:"" group:"Для ИИ-агентов:" help:"Единый неинтерактивный интерфейс команд для ИИ-агентов (ctx agent ...)"`

	// Служебные и legacy-команды (скрыты из ctx --help, полностью рабочие для скриптов и оператора).
	Brief    BriefCmd    `cmd:"" hidden:"" help:"Показать единый read-only брифинг: worktree, задачи, .context/ и состояние CTX Hub"`
	Pack     PackCmd     `cmd:"" hidden:"" help:"Собрать гибридный пакет контекста (PostgreSQL + решения + OpenViking) для задачи"`
	Check    CheckCmd    `cmd:"" hidden:"" help:"Выполнить детерминированные проверки верификации из .ctx/checks.json"`
	Spec     SpecCmd     `cmd:"" hidden:"" help:"Просмотр, валидация, переприкрепление, архивирование и подтверждение спецификаций OpenSpec"`
	Proposal ProposalCmd `cmd:"" hidden:"" help:"Просмотр, создание, подтверждение и отклонение командных предложений"`
	Worktree WorktreeCmd `cmd:"" hidden:"" help:"Управление git worktree с привязкой к SDD и каталогом .context/"`
	Audit    AuditCmd    `cmd:"" hidden:"" help:"Диагностика и операторская сверка буфера аудита CTX Daemon"`
	Chat     ChatCmd     `cmd:"" hidden:"" help:"Запустить интерактивного агента (agy, codex, pigo), подключенного к CTX Daemon, в worktree"`
	Helper   HelperCmd   `cmd:"" hidden:"" help:"Запустить компактный inline-помощник в терминале (действие по умолчанию для ctx в TTY)"`
	Daemon   DaemonCmd   `cmd:"" hidden:"" help:"Локальный демон политик SDD (run, status)"`
	Hook     HookCmd     `cmd:"" hidden:"" help:"Обработчик хуков жизненного цикла agy, codex и pi-go"`
	Version  VersionCmd  `cmd:"" hidden:"" help:"Показать версию бинарника ctx"`

	in           *os.File
	out          io.Writer
	errOut       io.Writer
	executorKind string
	agentKind    string
}

func (cli *CLI) stdout() io.Writer {
	if cli.out != nil {
		return cli.out
	}
	return os.Stdout
}

func (cli *CLI) stderr() io.Writer {
	if cli.errOut != nil {
		return cli.errOut
	}
	return os.Stderr
}

func (cli *CLI) resolvedConfig(agentOverride, worktreeDirOverride string) (ctxclient.UserConfig, error) {
	return ctxclient.ResolveUserConfig(ctxclient.UserConfig{
		ControlPlaneURL:   cli.URL,
		DefaultAgent:      agentOverride,
		WorktreeParentDir: worktreeDirOverride,
	})
}

func isCustomControlPlaneURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	normDefault, err := ctxclient.NormalizeControlPlaneURL(ctxclient.DefaultControlPlaneURL)
	if err != nil {
		return trimmed != ctxclient.DefaultControlPlaneURL
	}
	normVal, err := ctxclient.NormalizeControlPlaneURL(trimmed)
	if err != nil {
		return true
	}
	return normVal != normDefault
}

func (cli *CLI) effectiveURL() string {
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
	if u := ctxclient.ActiveProfileURL(); u != "" {
		return u
	}
	if u := strings.TrimSpace(cfg.ControlPlaneURL); u != "" {
		return u
	}
	return ctxclient.DefaultControlPlaneURL
}

func (cli *CLI) clientForDir(dir string) *ctxclient.Client {
	return cli.clientForDirWithRepo(dir, "", false)
}

func (cli *CLI) clientForDirWithRepo(dir, explicitRepo string, allRepos bool) *ctxclient.Client {
	u := cli.effectiveURL()
	tok := ctxclient.ResolveLocalToken(u, strings.TrimSpace(cli.Token), dir)
	c := ctxclient.New(u, tok)
	if !allRepos {
		c.RepoID = ctxclient.ResolveRepoID(dir, explicitRepo)
	}
	envAgent := strings.TrimSpace(os.Getenv("SDD_AGENT_KIND"))
	if cli.executorKind == contracts.ExecutorAgent || envAgent != "" {
		c.ExecutorKind = contracts.ExecutorAgent
		agent := contracts.SanitizeAgentKind(cli.agentKind)
		if agent == "" {
			agent = contracts.SanitizeAgentKind(envAgent)
		}
		if agent == "" {
			agent = "agent"
		}
		c.AgentKind = agent
		c.SessionID = contracts.SanitizeAgentSession(resolveAgentSessionID(dir))
	}
	return c
}

func resolveAgentSessionID(dir string) string {
	if s := contracts.SanitizeAgentSession(os.Getenv("SDD_SESSION_ID")); s != "" {
		return s
	}
	target := strings.TrimSpace(dir)
	if target == "" {
		target = "."
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		abs = target
	}
	cur := abs
	for {
		if raw, err := os.ReadFile(harness.SessionFilePath(cur)); err == nil {
			var sess harness.SessionBinding
			if err := json.Unmarshal(raw, &sess); err == nil {
				if id := contracts.SanitizeAgentSession(sess.AgentConversationID); id != "" {
					return id
				}
				if id := contracts.SanitizeAgentSession(sess.SessionID); id != "" {
					return id
				}
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func (cli *CLI) client() *ctxclient.Client {
	return cli.clientForDir(".")
}

type ChatCmd struct {
	Agent    string `help:"Интерактивный агент CLI для запуска: agy, codex или pigo (по умолчанию из настроек)"`
	Dir      string `default:"." help:"Каталог worktree для запуска агента"`
	Sock     string `env:"SDD_HARNESS_SOCK" help:"Путь к Unix-сокету CTX Daemon (по умолчанию ~/.ctx/daemon.sock)"`
	HarnessD string `help:"Путь к бинарному файлу CTX Daemon (определяется автоматически рядом с ctx)"`
	HookBin  string `help:"Путь к бинарному файлу CTX Hook (определяется автоматически рядом с ctx)"`
	NoAutoD  bool   `help:"Не запускать CTX Daemon автоматически, если сокет отсутствует"`
}

func (c *ChatCmd) Run(cli *CLI) error {
	cfg, err := cli.resolvedConfig(c.Agent, "")
	if err != nil && c.Agent != "" && !ctxclient.IsValidAgent(c.Agent) {
		return err
	}
	cpURL := cli.effectiveURL()
	tok := ctxclient.ResolveLocalToken(cpURL, strings.TrimSpace(cli.Token), c.Dir)
	sockPath := defaultHookSock(c.Sock)
	cmd, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
		Agent:           cfg.DefaultAgent,
		WorkDir:         c.Dir,
		SockPath:        sockPath,
		ControlPlaneURL: cpURL,
		Token:           tok,
		HarnessDBin:     c.HarnessD,
		HookBin:         c.HookBin,
		NoAutoStart:     c.NoAutoD,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Запуск %s в %s (ctx-daemon=%s, ctx-hub=%s)\n", cmd.Path, cmd.Dir, sockPath, ctxclient.RedactURL(cpURL))
	if cli.in != nil {
		cmd.Stdin = cli.in
	} else {
		cmd.Stdin = os.Stdin
	}
	cmd.Stdout = cli.stdout()
	cmd.Stderr = cli.stderr()
	return cmd.Run()
}

type HelperCmd struct {
	Dir      string `default:"." help:"Каталог репозитория или worktree"`
	Agent    string `help:"Агент по умолчанию (agy, codex, pigo)"`
	Sock     string `env:"SDD_HARNESS_SOCK" help:"Путь к Unix-сокету CTX Daemon (по умолчанию ~/.ctx/daemon.sock)"`
	StateDir string `name:"state-dir" env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния CTX Daemon, содержащий audit_spool/ (по умолчанию ~/.ctx/state)"`
	HarnessD string `help:"Путь к бинарному файлу CTX Daemon"`
	HookBin  string `help:"Путь к бинарному файлу CTX Hook"`
	NoAutoD  bool   `help:"Не запускать CTX Daemon автоматически"`
}

func (c *HelperCmd) Run(cli *CLI) error {
	cfg, err := cli.resolvedConfig(c.Agent, "")
	if err != nil && c.Agent != "" && !ctxclient.IsValidAgent(c.Agent) {
		return err
	}
	inFile := cli.in
	if inFile == nil {
		inFile = os.Stdin
	}
	outFile := os.Stdout
	if f, ok := cli.out.(*os.File); ok && f != nil {
		outFile = f
	}
	res, err := inlinehelper.Run(inlinehelper.Config{
		WorkDir:           c.Dir,
		DefaultAgent:      cfg.DefaultAgent,
		WorktreeParentDir: cfg.WorktreeParentDir,
		ControlPlaneURL:   cli.effectiveURL(),
		ExplicitToken:     strings.TrimSpace(cli.Token),
		SockPath:          c.Sock,
		StateDir:          c.StateDir,
		Client:            cli.clientForDir(c.Dir),
	}, inFile, outFile)
	if errors.Is(err, inlinehelper.ErrNoTTY) {
		_, _ = io.WriteString(cli.stderr(), conciseUsage)
		return err
	}
	if err != nil {
		return err
	}
	if res.LaunchAgent {
		chat := ChatCmd{
			Agent:    res.Agent,
			Dir:      res.WorkDir,
			Sock:     c.Sock,
			HarnessD: c.HarnessD,
			HookBin:  c.HookBin,
			NoAutoD:  c.NoAutoD,
		}
		return chat.Run(cli)
	}
	return nil
}

const conciseUsage = `ctx - CLI разработчика CTX

Быстрый старт:
  ctx                                  Открыть inline-помощник в терминале (без захвата экрана)
  ctx go [agy|codex|pigo]              Запустить агента в текущем worktree
  ctx start <slug> [-o]                Начать фичу: создать worktree и OpenSpec (-o сразу откроет агента)
  ctx status                           Показать сводку: задачи, worktree, волны и следующий шаг
  ctx next [-r]                        Показать или выполнить (-r) следующий шаг
  ctx done [-m]                        Завершить фичу (-m: слить в main, синхронизировать и удалить worktree)
  ctx inbox                            Показать единый ящик входящих (/p, /r, /t)
  ctx open [раздел]                    Открыть Web UI (inbox, tasks, specs, proposals, events)
  ctx approve [id/slug]                Посмотреть и утвердить предложения/спецификации без копирования SHA
  ctx apply [--dry-run]                Пересобрать локальные бинарники (ctx/ctx daemon) и/или CTX Hub
  ctx unlock [причина]                 Снять блокировку аудита CTX Daemon одной командой
  ctx sync                             Синхронизировать общий контекст и локальный .ctx/
  ctx search <запрос>                  Поиск по командным материалам

Среда, авторизация и волны:
  ctx doctor                           Проверить CTX Hub, токен/роль, CTX Daemon, хуки и audit_spool
  ctx auth login|whoami|switch|logout  Управление профилями авторизации (без утечки токенов)
  ctx wave plan|status|up|merge        Управление параллельными волнами OpenSpec

Для ИИ-агентов:
  ctx agent --help                     Неинтерактивный интерфейс (log/note, propose, checkpoint, checklist, diff, wave)

Выполните "ctx --help", чтобы увидеть описание команд и флагов.
`

func runCLI(args []string, in *os.File, out, errOut io.Writer) error {
	if len(args) == 0 {
		outFile, isOutFile := out.(*os.File)
		if inlinehelper.IsTerminal(in) && isOutFile && inlinehelper.IsTerminal(outFile) {
			args = []string{"helper"}
		} else {
			_, err := io.WriteString(out, conciseUsage)
			return err
		}
	}

	var cli CLI
	cli.in = in
	cli.out = out
	cli.errOut = errOut

	var exited bool
	var exitCode int
	parser, err := kong.New(&cli,
		kong.Name("ctx"),
		kong.Description("CLI разработчика CTX"),
		kong.ConfigureHelp(kong.HelpOptions{
			Compact:             true,
			NoExpandSubcommands: true,
		}),
		kong.Writers(out, errOut),
		kong.Exit(func(code int) {
			exited = true
			exitCode = code
		}),
	)
	if err != nil {
		return err
	}
	kctx, err := parser.Parse(args)
	if exited && exitCode == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	cmdName := strings.TrimSpace(kctx.Command())
	envAgent := strings.TrimSpace(os.Getenv("SDD_AGENT_KIND"))
	if cmdName == "agent" || strings.HasPrefix(cmdName, "agent ") || envAgent != "" {
		cli.executorKind = contracts.ExecutorAgent
		if clean := contracts.SanitizeAgentKind(envAgent); clean != "" {
			cli.agentKind = clean
		} else {
			cli.agentKind = "agent"
		}
	}
	return kctx.Run(&cli)
}

type VersionCmd struct{}

func (c *VersionCmd) Run(cli *CLI) error {
	fmt.Fprintln(cli.stdout(), Version)
	return nil
}

func main() {
	base := filepath.Base(os.Args[0])
	switch base {
	case "harness-hook":
		os.Exit(runHookArgs(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	case "harnessd":
		os.Exit(runDaemonDirect())
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "hook":
			os.Exit(runHookArgs(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
		case "--version", "-V":
			fmt.Println(Version)
			return
		}
	}
	if err := runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "ошибка: %v\n", err)
		os.Exit(1)
	}
}
