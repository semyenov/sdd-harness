// Команда ctx -- CLI разработчика для управления синхронизацией control-plane,
// поиском, подтверждением спецификаций и предложений по SHA-256, подготовкой
// SDD-worktree, пошаговыми подсказками workflow и компактным inline-помощником.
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
	"path/filepath"
	"strings"
	"time"

	"github.com/alecthomas/kong"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/tui/inlinehelper"
)

type CLI struct {
	URL   string `env:"CONTROL_PLANE_URL" help:"Базовый URL control-plane (по умолчанию http://127.0.0.1:8799)"`
	Token string `help:"Bearer-токен аутентификации (по умолчанию CONTROL_PLANE_TOKEN, AGENT_CONTROL_PLANE_TOKEN, активный профиль или локальный .env)"`

	// Повседневные команды человека.
	Go     GoCmd     `cmd:"" group:"Повседневные команды:" help:"Запустить агента в текущем worktree (ctx go [agy|codex|pigo])"`
	Start  StartCmd  `cmd:"" group:"Повседневные команды:" help:"Начать фичу: создать worktree feat/<slug> и OpenSpec"`
	Status StatusCmd `cmd:"" group:"Повседневные команды:" help:"Показать сводку: задачи, worktree и следующий шаг"`
	Next   NextCmd   `cmd:"" group:"Повседневные команды:" help:"Показать или выполнить (-r) рекомендуемый следующий шаг"`
	Done   DoneCmd   `cmd:"" aliases:"finish" group:"Повседневные команды:" help:"Завершить фичу: архивация, валидация, при -m слияние в main и очистка"`
	Inbox  InboxCmd  `cmd:"" group:"Повседневные команды:" help:"Показать единый ящик входящих вопросов (/p), согласований (/r) и тредов (/t)"`
	Open   OpenCmd   `cmd:"" group:"Повседневные команды:" help:"Открыть раздел Go SSR Web UI в браузере (inbox, tasks, specs, proposals, events)"`
	Sync   SyncCmd   `cmd:"" group:"Повседневные команды:" help:"Синхронизировать общий контекст (control-plane + локальный .context/)"`
	Wave   WaveCmd   `cmd:"" group:"Повседневные команды:" help:"Планирование и оркестрация параллельных волн OpenSpec (plan, status, up, merge)"`

	// Утверждение и поиск (человек).
	Approve     ApproveCmd     `cmd:"" group:"Утверждение и поиск:" help:"Посмотреть и утвердить ожидающее предложение или спецификацию без копирования SHA"`
	Reject      RejectCmd      `cmd:"" group:"Утверждение и поиск:" help:"Отклонить ожидающее предложение без копирования SHA"`
	Unlock      UnlockCmd      `cmd:"" group:"Утверждение и поиск:" help:"Снять блокировку аудита harnessd (если остались незавершенные маркеры)"`
	Apply       ApplyCmd       `cmd:"" group:"Утверждение и поиск:" help:"Безопасно пересобрать локальные бинарники (ctx/harnessd) и/или control-plane по измененным файлам"`
	Search      SearchCmd      `cmd:"" group:"Утверждение и поиск:" help:"Поиск по командным материалам и спецификациям"`
	Maintainers MaintainersCmd `cmd:"" group:"Утверждение и поиск:" help:"Управление мейнтейнерами возможностей OpenSpec (MAINTAINERS)"`
	Auth        AuthCmd        `cmd:"" group:"Утверждение и поиск:" help:"Управление профилями авторизации (login, whoami, switch, logout)"`
	Doctor      DoctorCmd      `cmd:"" group:"Утверждение и поиск:" help:"Диагностика среды: control-plane, токен, harnessd, бинарники, хуки и audit_spool"`
	OV          OVCmd          `cmd:"" name:"ov" group:"Утверждение и поиск:" help:"Диагностика и переиндексация OpenViking (status, consistency, reindex)"`
	OVAdmin     OVAdminCmd     `cmd:"" name:"ov-admin" group:"Утверждение и поиск:" help:"Операторское управление ACL и бэкапами .ovpack OpenViking"`

	// Выделенный неинтерактивный интерфейс для ИИ-агентов.
	Agent AgentCmd `cmd:"" group:"Для ИИ-агентов:" help:"Единый неинтерактивный интерфейс команд для ИИ-агентов (ctx agent ...)"`

	// Служебные и legacy-команды (скрыты из ctx --help, полностью рабочие для скриптов и оператора).
	Brief    BriefCmd    `cmd:"" hidden:"" help:"Показать единый read-only брифинг: worktree, задачи, .context/ и состояние control-plane"`
	Pack     PackCmd     `cmd:"" hidden:"" help:"Собрать гибридный пакет контекста (PostgreSQL + решения + OpenViking) для задачи"`
	Check    CheckCmd    `cmd:"" hidden:"" help:"Выполнить детерминированные проверки верификации из .harness/checks.json"`
	Spec     SpecCmd     `cmd:"" hidden:"" help:"Просмотр, валидация, переприкрепление, архивирование и подтверждение спецификаций OpenSpec"`
	Proposal ProposalCmd `cmd:"" hidden:"" help:"Просмотр, создание, подтверждение и отклонение командных предложений"`
	Worktree WorktreeCmd `cmd:"" hidden:"" help:"Управление git worktree с привязкой к SDD и каталогом .context/"`
	Audit    AuditCmd    `cmd:"" hidden:"" help:"Диагностика и операторская сверка буфера аудита harnessd"`
	Chat     ChatCmd     `cmd:"" hidden:"" help:"Запустить интерактивного агента (agy, codex, pigo), подключенного к harnessd, в worktree"`
	Helper   HelperCmd   `cmd:"" hidden:"" help:"Запустить компактный inline-помощник в терминале (действие по умолчанию для ctx в TTY)"`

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
	u := cli.effectiveURL()
	tok := ctxclient.ResolveLocalToken(u, strings.TrimSpace(cli.Token), dir)
	c := ctxclient.New(u, tok)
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

type BriefCmd struct {
	Dir  string `default:"." help:"Каталог worktree или репозитория для брифинга"`
	JSON bool   `name:"json" help:"Вывести машиночитаемый брифинг в формате JSON"`
}

func (c *BriefCmd) Run(cli *CLI) error {
	summary, err := ctxclient.BuildBrief(context.Background(), cli.clientForDir(c.Dir), c.Dir)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(summary, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	gitState := "чисто"
	if summary.DirtyCount > 0 {
		gitState = fmt.Sprintf("изменений: %d", summary.DirtyCount)
	}
	fmt.Fprintf(cli.stdout(), "Worktree:  %s (%s, %s)\n", summary.WorktreeRoot, summary.Branch, gitState)
	specLabel := "нет"
	if summary.SpecSlug != "" {
		specLabel = fmt.Sprintf("%s (approved=%v, sha256=%s)", summary.SpecSlug, summary.SpecApproved, summary.SpecSHA256Short)
	}
	fmt.Fprintf(cli.stdout(), "Фаза SDD:  %s | Спецификация: %s\n", summary.Phase, specLabel)
	if summary.SpecDrifted {
		fmt.Fprintln(cli.stdout(), "ВНИМАНИЕ:  SPEC DRIFT (спецификация обновлена в control-plane; выполните ctx worktree sync)")
	}
	if summary.LocalSpecDrifted {
		fmt.Fprintf(cli.stdout(), "ВНИМАНИЕ:  LOCAL SPEC CHANGED (выполните ctx spec validate и после подтверждения ctx spec repin %s)\n", summary.SpecSlug)
	}
	if summary.UnresolvedAuditMarkers != nil && summary.UnresolvedAuditMarkers.Count > 0 {
		fmt.Fprintf(cli.stdout(), "ВНИМАНИЕ:  НЕРАЗРЕШЕННЫЕ МАРКЕРЫ АУДИТА harnessd (%d): %s -> выполните `ctx unlock`\n",
			summary.UnresolvedAuditMarkers.Count, strings.Join(summary.UnresolvedAuditMarkers.Markers, ", "))
	}
	if len(summary.ActiveChanges) > 0 {
		fmt.Fprintln(cli.stdout(), "Активные изменения OpenSpec:")
		for _, ch := range summary.ActiveChanges {
			fmt.Fprintf(cli.stdout(), "  - %s (задачи: %d/%d, ошибок валидации: %d)\n", ch.Name, ch.DoneTasks, ch.TotalTasks, ch.Issues)
		}
	}
	if len(summary.Conflicts) > 0 {
		fmt.Fprintln(cli.stdout(), "ВНИМАНИЕ:  КОНФЛИКТЫ MERGE-TREE:")
		for _, cf := range summary.Conflicts {
			files := strings.Join(cf.Files, ", ")
			if files == "" {
				files = "(детали в git merge-tree)"
			}
			fmt.Fprintf(cli.stdout(), "  - конфликт с %s: %s\n", cf.TargetBranch, files)
		}
	}
	if len(summary.LinkedWorktrees) > 0 {
		fmt.Fprintln(cli.stdout(), "Связанные worktree / задачи:")
		for _, wt := range summary.LinkedWorktrees {
			line := fmt.Sprintf("  - %s [phase=%s", wt.Branch, wt.Phase)
			if wt.ChangeName != "" {
				line += ", change=" + wt.ChangeName
				if wt.TotalTasks > 0 {
					line += fmt.Sprintf(", tasks=%d/%d", wt.DoneTasks, wt.TotalTasks)
				}
			}
			if wt.TaskID != "" {
				line += ", task=" + wt.TaskID
			}
			if wt.DirtyCount > 0 {
				line += fmt.Sprintf(", dirty=%d", wt.DirtyCount)
			}
			if wt.BehindMain > 0 {
				line += fmt.Sprintf(", behind_main=%d", wt.BehindMain)
			}
			if len(wt.TouchedFiles) > 0 {
				line += ", files=" + strings.Join(wt.TouchedFiles, ", ")
			}
			if len(wt.Conflicts) > 0 {
				var targets []string
				for _, cf := range wt.Conflicts {
					if len(cf.Files) > 0 {
						targets = append(targets, cf.TargetBranch+": "+strings.Join(cf.Files, ", "))
					} else {
						targets = append(targets, cf.TargetBranch)
					}
				}
				line += ", КОНФЛИКТ(" + strings.Join(targets, "; ") + ")"
			}
			line += "] " + wt.Path
			fmt.Fprintln(cli.stdout(), line)
		}
	}
	if len(summary.ActiveLeases) > 0 {
		fmt.Fprintf(cli.stdout(), "Активные агенты (%d):\n", len(summary.ActiveLeases))
		for _, l := range summary.ActiveLeases {
			agent := l.AgentKind
			if agent == "" {
				agent = "agent"
			}
			line := fmt.Sprintf("  - %s [%s/%s, phase=%s, state=%s]", l.WorktreeKey, l.ActorID, agent, l.Phase, l.State)
			if l.WaitingPageID != "" {
				line += " -> /p/" + l.WaitingPageID
			}
			if l.ConflictSummary != "" {
				line += " | КОНФЛИКТ: " + l.ConflictSummary
			}
			fmt.Fprintln(cli.stdout(), line)
		}
	}
	if summary.WavePlan != nil {
		if len(summary.WavePlan.Waves) > 0 {
			fmt.Fprintf(cli.stdout(), "План волн (%d):\n", len(summary.WavePlan.Waves))
			for _, w := range summary.WavePlan.Waves {
				state := "ready"
				if w.ParseError != "" {
					state = "frontmatter_error=" + w.ParseError
				} else if len(w.BlockedBy) > 0 {
					state = "blocked_by=" + strings.Join(w.BlockedBy, ",")
				} else if len(w.MissingDependencies) > 0 {
					state = "missing_deps=" + strings.Join(w.MissingDependencies, ",")
				}
				waveTag := ""
				if w.Wave > 0 {
					waveTag = fmt.Sprintf("wave=%d, ", w.Wave)
				}
				fmt.Fprintf(cli.stdout(), "  - %s [%s%s]\n", w.Change, waveTag, state)
			}
		}
		for _, ov := range summary.WavePlan.PathOverlaps {
			fmt.Fprintf(cli.stdout(), "  ! ПЕРЕСЕЧЕНИЕ owned_paths: %s (%s) <-> %s (%s)\n", ov.ChangeA, ov.PathA, ov.ChangeB, ov.PathB)
		}
		for _, cyc := range summary.WavePlan.Cycles {
			fmt.Fprintf(cli.stdout(), "  ! ЦИКЛ depends_on: %s\n", strings.Join(cyc, " -> "))
		}
	}
	if len(summary.Materials) > 0 {
		fmt.Fprintf(cli.stdout(), "Локальные материалы .ctx/materials/ (%d): %s\n", len(summary.Materials), strings.Join(summary.Materials, ", "))
	}
	if summary.ControlPlane.Reachable {
		fmt.Fprintf(cli.stdout(), "Control Plane: OK (%s, postgres=%v, openviking=%v)\n", summary.ControlPlane.URL, summary.ControlPlane.PostgresOK, summary.ControlPlane.OpenVikingOK)
		if summary.ControlPlane.PendingProposals > 0 {
			fmt.Fprintf(cli.stdout(), "На утверждении: %d предл. (выполните ctx approve)\n", summary.ControlPlane.PendingProposals)
		}
		if summary.ControlPlane.OpenInboxCount > 0 {
			fmt.Fprintf(cli.stdout(), "Входящие:       %d открытых (выполните ctx inbox или откройте %s/inbox)\n", summary.ControlPlane.OpenInboxCount, strings.TrimRight(summary.ControlPlane.URL, "/"))
		}
	} else {
		fmt.Fprintf(cli.stdout(), "Control Plane: недоступен (%s: %s)\n", summary.ControlPlane.URL, summary.ControlPlane.Error)
	}
	fmt.Fprintf(cli.stdout(), "Шаг навыка: %s\n", summary.SkillStep)
	fmt.Fprintf(cli.stdout(), "Следующий:  %s (%s) -> %s\n", summary.NextStep.Title, summary.NextStep.ID, summary.NextStep.CLICommand)
	return nil
}

type CheckCmd struct {
	Dir   string `default:"." help:"Каталог worktree для запуска проверок .harness/checks.json"`
	NoLog bool   `name:"no-log" help:"Не публиковать автоматическую L0-заметку с итогами проверок"`
	JSON  bool   `name:"json" help:"Вывести результаты проверок в формате JSON"`
}

func (c *CheckCmd) Run(cli *CLI) error {
	plan, err := harness.LoadChecksPlan(c.Dir)
	if err != nil {
		return err
	}
	results, passed := harness.RunChecks(context.Background(), c.Dir, plan)
	if !c.NoLog {
		emitChecksStatusNoteBestEffort(cli, c.Dir, results, passed)
	}
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{
			"passed":  passed,
			"results": results,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
	} else {
		if len(results) == 0 {
			fmt.Fprintln(cli.stdout(), "Файл .harness/checks.json не задает шагов проверки (проверки пройдены).")
		}
		for _, r := range results {
			status := "PASS"
			if !r.Passed {
				status = "FAIL"
			}
			fmt.Fprintf(cli.stdout(), "[%s] %s (%d мс, exit=%d)\n", status, r.Name, r.DurationMS, r.ExitCode)
			if !r.Passed && strings.TrimSpace(r.Output) != "" {
				fmt.Fprintln(cli.stderr(), r.Output)
			}
		}
	}
	if !passed {
		return fmt.Errorf("проверки верификации не пройдены")
	}
	return nil
}

type StartCmd struct {
	Slug       string   `arg:"" help:"Название или slug фичи (например, simplify-ux)"`
	Why        string   `help:"Краткое описание проблемы или задачи"`
	Ticket     string   `help:"Ключ командного тикета (например SDD-9) для привязки к существующей задаче"`
	Project    string   `help:"Имя проекта в control-plane (используется вместе с --ticket)"`
	Wave       int      `help:"Необязательный номер волны в YAML frontmatter proposal.md"`
	OwnedPaths []string `name:"owned-path" sep:"none" help:"Заявленный путь или каталог изменений (повторяемый флаг для обнаружения пересечений)"`
	DependsOn  []string `name:"depends-on" sep:"none" help:"Slug изменения, от которого зависит эта ветка (повторяемый флаг)"`
	BaseRef    string   `default:"HEAD" help:"Базовый коммит или ветка"`
	Dir        string   `help:"Родительский каталог для связанных worktree"`
	Repo       string   `default:"." help:"Путь к git-репозиторию"`
	Agent      string   `help:"Интерактивный агент CLI для запуска с --open (agy, codex, pigo)"`
	Open       bool     `short:"o" help:"Запустить агента по умолчанию внутри нового worktree"`
	Sock       string   `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"Путь к Unix-сокету harnessd"`
	HarnessD   string   `help:"Путь к бинарному файлу harnessd"`
	HookBin    string   `help:"Путь к бинарному файлу harness-hook"`
	NoAutoD    bool     `help:"Не запускать harnessd автоматически"`
	Actor      string   `env:"SDD_ACTOR_ID" default:"dev"`
	NoLog      bool     `name:"no-log" help:"Не публиковать автоматическую L0-заметку в тред задачи"`
}

func (c *StartCmd) Run(cli *CLI) error {
	cfg, err := cli.resolvedConfig(c.Agent, c.Dir)
	if err != nil && c.Agent != "" && !ctxclient.IsValidAgent(c.Agent) {
		return err
	}
	res, err := ctxclient.StartFeature(context.Background(), cli.clientForDir(c.Repo), ctxclient.StartFeatureOptions{
		Repo:       c.Repo,
		Name:       c.Slug,
		Why:        c.Why,
		Ticket:     c.Ticket,
		Project:    c.Project,
		Wave:       c.Wave,
		OwnedPaths: c.OwnedPaths,
		DependsOn:  c.DependsOn,
		BaseRef:    c.BaseRef,
		ParentDir:  cfg.WorktreeParentDir,
		Actor:      c.Actor,
		NoLog:      c.NoLog,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Worktree: %s (%s, phase=spec)\n", res.WorktreeDir, res.Branch)
	fmt.Fprintf(cli.stdout(), "OpenSpec: %s\n", res.ChangeDir)
	for _, w := range res.OverlapWarnings {
		fmt.Fprintf(cli.stdout(), "ВНИМАНИЕ: %s\n", w)
	}
	fmt.Fprintf(cli.stdout(), "Далее:    cd %s && ctx go\n", res.WorktreeDir)

	if c.Open {
		chat := ChatCmd{
			Agent:    cfg.DefaultAgent,
			Dir:      res.WorktreeDir,
			Sock:     c.Sock,
			HarnessD: c.HarnessD,
			HookBin:  c.HookBin,
			NoAutoD:  c.NoAutoD,
		}
		return chat.Run(cli)
	}
	return nil
}

type NextCmd struct {
	Dir      string `default:"." help:"Каталог worktree для проверки"`
	RunStep  bool   `name:"run" short:"r" help:"Выполнить рекомендуемый следующий шаг, если он автоматизируется"`
	JSON     bool   `name:"json" help:"Вывести машиночитаемый NextStep в формате JSON"`
	Agent    string `help:"Переопределение интерактивного агента CLI при запуске агента через --run"`
	Sock     string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"Путь к Unix-сокету harnessd"`
	HarnessD string `help:"Путь к бинарному файлу harnessd"`
	HookBin  string `help:"Путь к бинарному файлу harness-hook"`
	NoAutoD  bool   `help:"Не запускать harnessd автоматически"`
}

func (c *NextCmd) Run(cli *CLI) error {
	ctx := context.Background()
	step, _, err := ctxclient.InspectNextStep(ctx, c.Dir, false)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(step, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}

	changeLabel := step.ChangeName
	if changeLabel == "" {
		changeLabel = "(нет)"
	}
	fmt.Fprintf(cli.stdout(), "Фаза:      %s | Изменение: %s\n", step.Phase, changeLabel)
	fmt.Fprintf(cli.stdout(), "Следующий: %s (%s)\n", step.Title, step.ID)
	fmt.Fprintf(cli.stdout(), "Причина:   %s\n", step.Reason)
	fmt.Fprintf(cli.stdout(), "Команда:   %s\n", step.CLICommand)

	if !c.RunStep {
		return nil
	}

	switch step.ID {
	case ctxclient.NextStepSyncDrift:
		b, err := ctxclient.SyncWorktreeContext(ctx, cli.client(), c.Dir, "")
		if err != nil {
			return err
		}
		fmt.Fprintf(cli.stdout(), "Каталог .context/ синхронизирован (spec=%s, рассинхронизация устранена)\n", b.SpecSlug)
		return nil

	case ctxclient.NextStepRepinSpec:
		b, prevSHA, err := ctxclient.RepinLocalSpec(c.Dir, step.ChangeName)
		if err != nil {
			return err
		}
		fmt.Fprintf(cli.stdout(), "Спецификация %s переприкреплена (sha256: %s -> %s)\n", b.SpecSlug, shortHex(prevSHA), shortHex(b.SpecSHA256))
		return nil

	case ctxclient.NextStepAdvanceImpl:
		if step.ChangeName != "" {
			if issues := openspec.ValidateChange(c.Dir, step.ChangeName); len(issues) > 0 {
				for _, is := range issues {
					fmt.Fprintln(cli.stderr(), "ОШИБКА:", is.String())
				}
				return fmt.Errorf("проверка OpenSpec завершилась с ошибками (%d)", len(issues))
			}
		}
		b, err := ctxclient.UpdateWorktreePhase(c.Dir, contracts.PhaseImplement)
		if err != nil {
			return err
		}
		syncWorktreeTaskStageBestEffort(cli, c.Dir, b)
		fmt.Fprintf(cli.stdout(), "Рабочее дерево %s переведено в phase=%s\n", b.WorktreeRoot, b.Phase)
		return nil

	case ctxclient.NextStepFixSpec:
		issues := openspec.ValidateChange(c.Dir, step.ChangeName)
		for _, is := range issues {
			fmt.Fprintln(cli.stderr(), "ОШИБКА:", is.String())
		}
		if len(issues) > 0 {
			return fmt.Errorf("проверка OpenSpec завершилась с ошибками (%d)", len(issues))
		}
		fmt.Fprintln(cli.stdout(), "openspec validation OK")
		return nil

	case ctxclient.NextStepWriteSpec, ctxclient.NextStepLaunchAgent:
		chat := ChatCmd{
			Agent:    c.Agent,
			Dir:      c.Dir,
			Sock:     c.Sock,
			HarnessD: c.HarnessD,
			HookBin:  c.HookBin,
			NoAutoD:  c.NoAutoD,
		}
		return chat.Run(cli)

	case ctxclient.NextStepRunChecks:
		plan, err := harness.LoadChecksPlan(c.Dir)
		if err != nil {
			return err
		}
		results, passed := harness.RunChecks(ctx, c.Dir, plan)
		for _, r := range results {
			status := "PASS"
			if !r.Passed {
				status = "FAIL"
			}
			fmt.Fprintf(cli.stdout(), "[%s] %s (%d мс, exit=%d)\n", status, r.Name, r.DurationMS, r.ExitCode)
		}
		if !passed {
			return fmt.Errorf("проверки верификации не пройдены")
		}
		return nil

	case ctxclient.NextStepArchiveChange:
		res, err := ctxclient.ArchiveChange(ctx, cli.client(), ctxclient.ArchiveChangeOptions{
			WorktreeDir: c.Dir,
			ChangeName:  step.ChangeName,
		})
		if err != nil {
			return err
		}
		printArchiveResult(cli, step.ChangeName, res)
		return nil

	default:
		fmt.Fprintf(cli.stdout(), "Действие требует ручного выполнения; запустите: %s\n", step.CLICommand)
		return nil
	}
}

type StatusCmd struct {
	Dir  string `default:"." help:"Каталог worktree или репозитория"`
	JSON bool   `name:"json" help:"Вывести сводку в формате JSON"`
}

func (c *StatusCmd) Run(cli *CLI) error {
	brief := BriefCmd{Dir: c.Dir, JSON: c.JSON}
	return brief.Run(cli)
}

type SyncCmd struct {
	Dir                 string `default:"." help:"Каталог worktree для обновления локального .context/"`
	Source              string `help:"Имя конкретного источника для синхронизации (пусто = все включенные)"`
	RepublishOpenViking bool   `help:"Пересобрать OpenViking viking://resources/ из PostgreSQL"`
	NoLocal             bool   `name:"no-local" help:"Не обновлять локальный каталог .context/"`
}

func (c *SyncCmd) Run(cli *CLI) error {
	cl := cli.clientForDir(c.Dir)
	ctx := context.Background()
	res, err := cl.SyncSources(ctx, ctxclient.SyncSourcesRequest{
		SourceName:          c.Source,
		RepublishOpenViking: c.RepublishOpenViking,
	})
	if err != nil {
		return err
	}
	if c.RepublishOpenViking {
		fmt.Fprintf(cli.stdout(), "Пересборка OpenViking запущена (republished=%v).\n", res.Republished)
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Синхронизация control-plane поставлена в очередь (queued=%v).\n", res.Queued)
	if !c.NoLocal {
		b, err := ctxclient.SyncWorktreeContext(ctx, cl, c.Dir, "")
		if err != nil {
			fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: локальный .ctx/ не обновлен: %v\n", err)
			return nil
		}
		fmt.Fprintf(cli.stdout(), "Локальный .ctx/ обновлен: %s (phase=%s)\n", b.WorktreeRoot, b.Phase)
	}
	return nil
}

type SearchCmd struct {
	Query     string  `arg:"" help:"Поисковый запрос (точный ID или термины на русском/английском)"`
	Zone      string  `help:"Фильтр по зоне: confirmed или team"`
	Mode      string  `default:"hybrid" help:"Режим поиска: hybrid, fts или semantic"`
	TargetURI string  `name:"target-uri" help:"Необязательный префикс поддерева viking://resources/"`
	MinScore  float64 `name:"min-score" help:"Минимальный порог релевантности семантики (по умолчанию 0.35)"`
	Limit     int     `default:"10" help:"Максимальное число результатов"`
	JSON      bool    `name:"json" help:"Вывести полный JSON"`
}

func (c *SearchCmd) Run(cli *CLI) error {
	hits, err := cli.client().SearchWithOptions(context.Background(), ctxclient.SearchParams{
		Query:          c.Query,
		Zone:           c.Zone,
		Mode:           c.Mode,
		TargetURI:      c.TargetURI,
		ScoreThreshold: c.MinScore,
		Limit:          c.Limit,
	})
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{"hits": hits}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	printCompactSearchHits(cli.stdout(), hits)
	return nil
}

type PackCmd struct {
	Query       string   `arg:"" help:"Поисковый запрос задачи для сборки гибридного пакета контекста"`
	Spec        string   `help:"Необязательный slug спецификации для приоритетного включения"`
	Tier        string   `default:"auto" help:"Уровень детализации: auto, l0, l1 или l2"`
	TargetURI   []string `name:"target-uri" help:"Фильтр поддерева viking://resources/ (можно повторять)"`
	MinScore    float64  `name:"min-score" help:"Минимальный порог семантической релевантности"`
	NoRelations bool     `name:"no-relations" help:"Отключить 1-hop расширение связей Relations"`
	Limit       int      `default:"8" help:"Максимальное число материалов"`
	MaxBytes    int      `name:"max-bytes" default:"65536" help:"Ограничение суммарного размера материалов в байтах"`
	Full        bool     `help:"Выводить полный текст найденных материалов"`
	JSON        bool     `name:"json" help:"Вывести сырой JSON-ответ control-plane"`
}

func (c *PackCmd) Run(cli *CLI) error {
	incRel := !c.NoRelations
	pack, err := cli.client().BuildContextPack(context.Background(), contextpack.Request{
		Query:            c.Query,
		SpecSlug:         c.Spec,
		Tier:             c.Tier,
		TargetURIs:       c.TargetURI,
		ScoreThreshold:   c.MinScore,
		IncludeRelations: &incRel,
		Limit:            c.Limit,
		MaxBytes:         c.MaxBytes,
	})
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(pack, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Контекстный пакет: %d материалов (%d байт, openviking_semantic=%v, relations=%v)\n",
		len(pack.Materials), pack.TotalBytes, pack.SemanticUsed, pack.RelationsUsed)
	for i, m := range pack.Materials {
		tierTag := m.Tier
		if tierTag == "" {
			tierTag = "l2"
		}
		fmt.Fprintf(cli.stdout(), "%d. [%s/%s/%s] %s (%s)\n", i+1, m.Zone, m.Reason, tierTag, m.Title, m.VikingURI)
		if !c.Full && strings.TrimSpace(m.Abstract) != "" {
			fmt.Fprintf(cli.stdout(), "   L0: %s\n", truncateRunes(strings.TrimSpace(m.Abstract), 140))
		}
		if c.Full && strings.TrimSpace(m.BodyText) != "" {
			fmt.Fprintln(cli.stdout(), "---")
			fmt.Fprintln(cli.stdout(), strings.TrimSpace(m.BodyText))
			fmt.Fprintln(cli.stdout(), "---")
		}
	}
	return nil
}

type SpecCmd struct {
	List     SpecListCmd     `cmd:"" help:"Показать список спецификаций из control-plane"`
	Get      SpecGetCmd      `cmd:"" help:"Прочитать одну спецификацию из control-plane по slug"`
	Approve  SpecApproveCmd  `cmd:"" help:"Подтвердить спецификацию по точному SHA-256 и ревизии"`
	Validate SpecValidateCmd `cmd:"" help:"Строго проверить локальные файлы openspec/ (чистый Go)"`
	Repin    SpecRepinCmd    `cmd:"" help:"Перепроверить измененную локальную спецификацию и обновить закрепленный SHA-256"`
	Archive  SpecArchiveCmd  `cmd:"" help:"Проверить и архивировать завершенное изменение OpenSpec в openspec/specs/"`
}

type SpecValidateCmd struct {
	Dir    string `default:"." help:"Корень репозитория с каталогом openspec/"`
	Change string `help:"Необязательное имя одного изменения в openspec/changes/"`
}

func (c *SpecValidateCmd) Run(cli *CLI) error {
	var issues []openspec.Issue
	if c.Change != "" {
		issues = openspec.ValidateChange(c.Dir, c.Change)
	} else {
		issues = openspec.ValidateAllActive(c.Dir)
	}
	if len(issues) > 0 {
		for _, is := range issues {
			fmt.Fprintln(cli.stderr(), "ОШИБКА:", is.String())
		}
		return fmt.Errorf("проверка OpenSpec завершилась с ошибками (%d)", len(issues))
	}
	fmt.Fprintln(cli.stdout(), "openspec validation OK")
	return nil
}

type SpecRepinCmd struct {
	Change string `arg:"" optional:"" help:"Имя активного изменения в openspec/changes/ (по умолчанию текущее закрепленное)"`
	Dir    string `default:"." help:"Каталог worktree с .context/ и openspec/"`
}

func (c *SpecRepinCmd) Run(cli *CLI) error {
	b, prevSHA, err := ctxclient.RepinLocalSpec(c.Dir, c.Change)
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Спецификация %s переприкреплена в %s (phase=%s, sha256: %s -> %s, approved=%v)\n",
		b.SpecSlug, b.WorktreeRoot, b.Phase, shortHex(prevSHA), shortHex(b.SpecSHA256), b.SpecApproved)
	return nil
}

type SpecArchiveCmd struct {
	Change string `arg:"" help:"Имя изменения в openspec/changes/"`
	Dir    string `default:"." help:"Корень репозитория с каталогом openspec/"`
	NoSync bool   `name:"no-sync" help:"Не запускать синхронизацию источников control-plane после архивации"`
}

func (c *SpecArchiveCmd) Run(cli *CLI) error {
	res, err := ctxclient.ArchiveChange(context.Background(), cli.client(), ctxclient.ArchiveChangeOptions{
		WorktreeDir: c.Dir,
		ChangeName:  c.Change,
		NoSync:      c.NoSync,
	})
	if err != nil {
		return err
	}
	printArchiveResult(cli, c.Change, res)
	return nil
}

func printArchiveResult(cli *CLI, change string, res *ctxclient.ArchiveChangeResult) {
	fmt.Fprintln(cli.stdout(), "Изменение архивировано в:", res.ArchiveDir)
	if res.BindingCleared {
		fmt.Fprintf(cli.stdout(), "Очищена архивная привязка спецификации %q в .ctx/session.json (phase=spec)\n", change)
	}
	if res.SyncTriggered {
		fmt.Fprintln(cli.stdout(), "Запущена синхронизация источников control-plane (POST /api/v1/sources/sync)")
	} else if res.SyncError != "" {
		fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: архивация выполнена локально, но синхронизация control-plane не удалась: %s\n", res.SyncError)
	}
}

func shortHex(s string) string {
	if len(s) <= 12 {
		if s == "" {
			return "none"
		}
		return s
	}
	return s[:12]
}

type SpecListCmd struct{}

func (c *SpecListCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodGet, "/api/v1/specs", nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type SpecGetCmd struct {
	Slug string `arg:"" help:"Slug спецификации в control-plane"`
	JSON bool   `name:"json" help:"Вывести ответ в формате JSON"`
}

func (c *SpecGetCmd) Run(cli *CLI) error {
	sp, err := cli.client().GetSpec(context.Background(), c.Slug)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(sp, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "# %s (%s)\nСтатус: %s | Ревизия: %d | SHA-256: %s\n\n%s\n",
		sp.Title, sp.Slug, sp.Status, sp.Revision, shortHex(sp.CurrentSHA256), strings.TrimSpace(sp.BodyText))
	return nil
}

type SpecApproveCmd struct {
	Slug string `arg:"" help:"Slug спецификации"`
	SHA  string `required:"" help:"Ожидаемый current_sha256"`
	Rev  int64  `required:"" help:"Ожидаемая ревизия"`
}

func (c *SpecApproveCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/specs/"+url.PathEscape(c.Slug)+"/approve", map[string]any{
		"expected_sha256":   c.SHA,
		"expected_revision": c.Rev,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type ProposalCmd struct {
	List    ProposalListCmd    `cmd:"" help:"Показать список предложений"`
	Create  ProposalCreateCmd  `cmd:"" help:"Создать командное предложение (note, decision или spec_delta) на ревью"`
	Approve ProposalApproveCmd `cmd:"" help:"Подтвердить ожидающее предложение по точному SHA-256"`
	Reject  ProposalRejectCmd  `cmd:"" help:"Отклонить ожидающее предложение по точному SHA-256"`
}

type ProposalListCmd struct {
	Status string `default:"pending" help:"Фильтр по статусу: pending, approved, rejected"`
}

func (c *ProposalListCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodGet, "/api/v1/proposals?status="+url.QueryEscape(c.Status), nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type ProposalCreateCmd struct {
	Dir      string `default:"." help:"Каталог worktree для автоподхвата task_id и SessionID"`
	TaskUUID string `name:"task-uuid" help:"UUID связанной командной задачи (если пусто, берется из .ctx/session.json)"`
	Kind     string `default:"note" enum:"note,decision,spec_delta" help:"Тип предложения: note, decision или spec_delta"`
	Title    string `required:"" help:"Краткий заголовок предложения"`
	Body     string `help:"Содержимое предложения (Markdown)"`
	BodyFile string `name:"body-file" help:"Путь к файлу с Markdown-содержимым предложения"`
	SpecID   string `name:"spec-id" help:"Опциональный идентификатор связанной спецификации"`
	JSON     bool   `name:"json" help:"Вывести созданное предложение в формате JSON"`
}

func (c *ProposalCreateCmd) Run(cli *CLI) error {
	title := strings.TrimSpace(c.Title)
	if title == "" {
		return fmt.Errorf("заголовок предложения не должен быть пустым")
	}
	body, err := resolveProposalBody(c.Body, c.BodyFile)
	if err != nil {
		return err
	}
	taskUUID := ctxclient.ResolveWorktreeTaskID(c.Dir, c.TaskUUID)
	if strings.TrimSpace(c.TaskUUID) != "" {
		parsed, pErr := uuid.Parse(taskUUID)
		if pErr != nil {
			return fmt.Errorf("некорректный --task-uuid: %w", pErr)
		}
		taskUUID = parsed.String()
	}
	rec, err := cli.clientForDir(c.Dir).CreateProposal(context.Background(), ctxclient.CreateProposalRequest{
		TaskUUID: taskUUID,
		SpecID:   strings.TrimSpace(c.SpecID),
		Kind:     contracts.ProposalKind(c.Kind),
		Title:    title,
		Body:     body,
	})
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Создано предложение %s (kind=%s, status=%s, sha256=%s): %s\n",
		rec.ID, rec.Kind, rec.Status, shortHex(rec.BlobSHA256), rec.Title)
	return nil
}

type ProposalApproveCmd struct {
	ID  string `arg:"" help:"Идентификатор предложения"`
	SHA string `required:"" help:"Ожидаемый blob_sha256"`
}

func (c *ProposalApproveCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/proposals/"+url.PathEscape(c.ID)+"/approve", map[string]any{
		"expected_sha256": c.SHA,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type ProposalRejectCmd struct {
	ID     string `arg:"" help:"Идентификатор предложения"`
	SHA    string `required:"" help:"Ожидаемый blob_sha256"`
	Reason string `help:"Необязательная причина отклонения"`
}

func (c *ProposalRejectCmd) Run(cli *CLI) error {
	payload := map[string]any{
		"expected_sha256": c.SHA,
	}
	if c.Reason != "" {
		payload["reason"] = c.Reason
	}
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/proposals/"+url.PathEscape(c.ID)+"/reject", payload)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type WorktreeCmd struct {
	Prepare WorktreePrepareCmd `cmd:"" help:"Создать отдельный git worktree с привязкой к SDD-сессии"`
	Phase   WorktreePhaseCmd   `cmd:"" help:"Обновить SDD-фазу существующего worktree и пересобрать .context/brief.md"`
	Sync    WorktreeSyncCmd    `cmd:"" help:"Обновить .context/{brief.md,spec.md,materials/} worktree из control-plane"`
}

type WorktreePrepareCmd struct {
	Repo       string `required:"" help:"Путь к базовому git-репозиторию"`
	Branch     string `required:"" help:"Имя новой ветки для worktree задачи"`
	BaseRef    string `default:"HEAD" help:"Базовый коммит или ветка"`
	Dir        string `default:"/workspace/worktrees" help:"Родительский каталог для worktree"`
	Phase      string `default:"implement" enum:"spec,implement,review" help:"Фаза SDD"`
	Spec       string `help:"Slug спецификации для закрепления из control-plane"`
	PinnedPath string `help:"Относительный путь к замороженному файлу спецификации в репозитории"`
	Actor      string `env:"SDD_ACTOR_ID" default:"dev"`
}

func (c *WorktreePrepareCmd) Run(cli *CLI) error {
	res, err := ctxclient.PrepareWorktree(context.Background(), cli.client(), ctxclient.PrepareWorktreeOptions{
		Repo:       c.Repo,
		Branch:     c.Branch,
		BaseRef:    c.BaseRef,
		Dir:        c.Dir,
		Phase:      contracts.SDDPhase(c.Phase),
		SpecSlug:   c.Spec,
		PinnedPath: c.PinnedPath,
		Actor:      c.Actor,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Подготовлен SDD worktree: %s (phase=%s, spec=%s, approved=%v)\n", res.TargetDir, res.Binding.Phase, res.Binding.SpecSlug, res.Binding.SpecApproved)
	return nil
}

type WorktreePhaseCmd struct {
	Dir   string `default:"." help:"Каталог worktree для обновления"`
	Spec  string `help:"Опциональное имя активного изменения OpenSpec для закрепления в фазе implement"`
	NoLog bool   `name:"no-log" help:"Не публиковать автоматическую L0-заметку в тред задачи"`
	Phase string `arg:"" enum:"spec,implement,review" help:"Целевая фаза SDD: spec, implement или review"`
}

func (c *WorktreePhaseCmd) Run(cli *CLI) error {
	b, err := ctxclient.UpdateWorktreePhaseWithSpec(c.Dir, contracts.SDDPhase(c.Phase), c.Spec)
	if err != nil {
		return err
	}
	syncWorktreeTaskStageBestEffort(cli, c.Dir, b)
	if !c.NoLog {
		emitPhaseStatusNoteBestEffort(cli, c.Dir, b)
	}
	fmt.Fprintf(cli.stdout(), "Обновлена фаза SDD worktree: %s (phase=%s, spec=%s, approved=%v)\n", b.WorktreeRoot, b.Phase, b.SpecSlug, b.SpecApproved)
	if b.Phase == contracts.PhaseImplement && (!b.SpecApproved || b.SpecSlug == "" || b.SpecSHA256 == "") {
		fmt.Fprintln(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: фаза implement не имеет утвержденной привязки спецификации; harnessd отклонит ходы модели до закрепления спецификации (используйте --spec <change> или ctx worktree prepare).")
	}
	return nil
}

func syncWorktreeTaskStageBestEffort(cli *CLI, dir string, b *harness.SessionBinding) {
	if b == nil {
		return
	}
	tid := resolveWorktreeTaskID(b.TaskID, dir)
	if tid == "" {
		return
	}
	cl := cli.clientForDir(dir)
	if cl == nil || strings.TrimSpace(cl.BaseURL) == "" {
		return
	}
	syncCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st := contracts.TaskStatusInProgress
	if b.Phase == contracts.PhaseReview {
		st = contracts.TaskStatusInReview
	} else if b.Phase == contracts.PhaseSpec {
		if cur, err := cl.GetTask(syncCtx, tid); err == nil && cur != nil {
			if cur.Status == contracts.TaskStatusDone || cur.Status == contracts.TaskStatusArchived {
				st = ""
			}
		}
	}
	if err := cl.SyncTaskStage(syncCtx, tid, b.Phase, st, b.SpecID, b.SpecSlug); err != nil {
		fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: не удалось синхронизировать этап задачи %s в control-plane: %v\n", tid, err)
	}
}

type WorktreeSyncCmd struct {
	Dir  string `default:"." help:"Каталог worktree для обновления контекста"`
	Spec string `help:"Опциональный slug спецификации в control-plane"`
}

func (c *WorktreeSyncCmd) Run(cli *CLI) error {
	b, err := ctxclient.SyncWorktreeContext(context.Background(), cli.client(), c.Dir, c.Spec)
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Контекст worktree синхронизирован: %s (phase=%s, spec=%s)\n", b.WorktreeRoot, b.Phase, b.SpecSlug)
	return nil
}

type AuditCmd struct {
	Status    AuditStatusCmd    `cmd:"" help:"Показать состояние буфера аудита и неразрешенные маркеры"`
	Reconcile AuditReconcileCmd `cmd:"" help:"Зафиксировать операторскую сверку пробела аудита и снять fail-closed блокировку"`
}

type AuditStatusCmd struct {
	StateDir string `default:"/tmp" env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния harnessd, содержащий audit_spool/"`
}

func (c *AuditStatusCmd) Run(cli *CLI) error {
	spool, err := harness.OpenAuditSpool(c.StateDir, "")
	if err != nil {
		return err
	}
	markers, err := spool.UnresolvedMarkers()
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Producer ID: %s\n", spool.ProducerID())
	fmt.Fprintf(cli.stdout(), "Ожидающих событий в буфере: %d\n", spool.PendingCount())
	fmt.Fprintf(cli.stdout(), "Неразрешенных маркеров: %d\n", len(markers))
	for _, m := range markers {
		fmt.Fprintf(cli.stdout(), "- action=%s session=%s agent=%s tool=%s phase=%s\n", m.ActionID, m.SessionID, m.AgentKind, m.ToolName, m.Phase)
	}
	return nil
}

type AuditReconcileCmd struct {
	Session  string `help:"Идентификатор сессии для сверки (пусто = все сессии)"`
	Reason   string `required:"" help:"Причина операторской сверки пробела аудита"`
	Operator string `default:"dev" env:"SDD_ACTOR_ID" help:"Идентификатор оператора"`
	StateDir string `default:"/tmp" env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния harnessd, содержащий audit_spool/"`
}

func (c *AuditReconcileCmd) Run(cli *CLI) error {
	spool, err := harness.OpenAuditSpool(c.StateDir, "")
	if err != nil {
		return err
	}
	if err := spool.ReconcileAuditGap(c.Session, c.Operator, c.Reason); err != nil {
		return err
	}
	scope := c.Session
	if scope == "" {
		scope = "all"
	}
	fmt.Fprintf(cli.stdout(), "Операторская сверка аудита выполнена (session=%s, operator=%s)\n", scope, c.Operator)
	return nil
}

type ChatCmd struct {
	Agent    string `help:"Интерактивный агент CLI для запуска: agy, codex или pigo (по умолчанию из настроек)"`
	Dir      string `default:"." help:"Каталог worktree для запуска агента"`
	Sock     string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"Путь к Unix-сокету harnessd"`
	HarnessD string `help:"Путь к бинарному файлу harnessd (определяется автоматически рядом с ctx)"`
	HookBin  string `help:"Путь к бинарному файлу harness-hook (определяется автоматически рядом с ctx)"`
	NoAutoD  bool   `help:"Не запускать harnessd автоматически, если сокет отсутствует"`
}

func (c *ChatCmd) Run(cli *CLI) error {
	cfg, err := cli.resolvedConfig(c.Agent, "")
	if err != nil && c.Agent != "" && !ctxclient.IsValidAgent(c.Agent) {
		return err
	}
	cpURL := cli.effectiveURL()
	tok := ctxclient.ResolveLocalToken(cpURL, strings.TrimSpace(cli.Token), c.Dir)
	cmd, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
		Agent:           cfg.DefaultAgent,
		WorkDir:         c.Dir,
		SockPath:        c.Sock,
		ControlPlaneURL: cpURL,
		Token:           tok,
		HarnessDBin:     c.HarnessD,
		HookBin:         c.HookBin,
		NoAutoStart:     c.NoAutoD,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Запуск %s в %s (harnessd=%s, control-plane=%s)\n", cmd.Path, cmd.Dir, c.Sock, ctxclient.RedactURL(cpURL))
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
	Sock     string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"Путь к Unix-сокету harnessd"`
	StateDir string `name:"state-dir" env:"SDD_HARNESS_STATE_DIR" default:"/tmp" help:"Каталог состояния harnessd, содержащий audit_spool/"`
	HarnessD string `help:"Путь к бинарному файлу harnessd"`
	HookBin  string `help:"Путь к бинарному файлу harness-hook"`
	NoAutoD  bool   `help:"Не запускать harnessd автоматически"`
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

const conciseUsage = `ctx - CLI разработчика sdd-harness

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
  ctx apply [--dry-run]                Пересобрать локальные бинарники (ctx/harnessd) и/или control-plane
  ctx unlock [причина]                 Снять блокировку аудита harnessd одной командой
  ctx sync                             Синхронизировать общий контекст и локальный .ctx/
  ctx search <запрос>                  Поиск по командным материалам

Среда, авторизация и волны:
  ctx doctor                           Проверить control-plane, токен/роль, harnessd, хуки и audit_spool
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
		kong.Description("CLI разработчика sdd-harness"),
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

func main() {
	if err := runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "ошибка: %v\n", err)
		os.Exit(1)
	}
}
