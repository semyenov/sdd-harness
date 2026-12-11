package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

type BriefCmd struct {
	Dir  string `default:"." help:"Каталог worktree или репозитория для брифинга"`
	Full bool   `name:"full" help:"Показать полный список worktree, волн и попарных конфликтов merge-tree"`
	JSON bool   `name:"json" help:"Вывести машиночитаемый брифинг в формате JSON"`
}

func formatBriefCLICommand(cmd string, isAgent bool) string {
	if !isAgent {
		return cmd
	}
	trimmed := strings.TrimSpace(cmd)
	switch {
	case trimmed == "ctx start <slug>":
		return `ctx agent start <slug> --why "..."`
	case strings.HasPrefix(trimmed, "ctx start "):
		return "ctx agent start " + strings.TrimPrefix(trimmed, "ctx start ")
	case strings.HasPrefix(trimmed, "ctx worktree sync"):
		return "ctx agent sync"
	case strings.HasPrefix(trimmed, "ctx spec "):
		return "ctx agent spec " + strings.TrimPrefix(trimmed, "ctx spec ")
	case strings.HasPrefix(trimmed, "ctx worktree phase "):
		return "ctx agent phase " + strings.TrimPrefix(trimmed, "ctx worktree phase ")
	case strings.HasPrefix(trimmed, "ctx check"):
		return "ctx agent check" + strings.TrimPrefix(trimmed, "ctx check")
	default:
		return cmd
	}
}

func prioritizeBriefWorktrees(wts []ctxclient.BriefWorktreeSummary) []ctxclient.BriefWorktreeSummary {
	ordered := make([]ctxclient.BriefWorktreeSummary, len(wts))
	copy(ordered, wts)
	score := func(wt ctxclient.BriefWorktreeSummary) int {
		s := 0
		if strings.HasPrefix(wt.Branch, "feat/") {
			s += 4
		}
		if wt.ChangeName != "" {
			s += 3
		}
		if wt.DirtyCount > 0 {
			s += 2
		}
		if len(wt.Conflicts) > 0 {
			s++
		}
		return s
	}
	for i := 1; i < len(ordered); i++ {
		cur := ordered[i]
		j := i - 1
		for j >= 0 && score(ordered[j]) < score(cur) {
			ordered[j+1] = ordered[j]
			j--
		}
		ordered[j+1] = cur
	}
	return ordered
}

func (c *BriefCmd) Run(cli *CLI) error {
	isAgent := cli.executorKind == "agent"
	summary, err := ctxclient.BuildBriefWithOptions(context.Background(), cli.clientForDir(c.Dir), c.Dir, ctxclient.BriefOptions{
		Full: c.Full || c.JSON,
	})
	if err != nil {
		return err
	}
	if isAgent {
		summary.NextStep.CLICommand = formatBriefCLICommand(summary.NextStep.CLICommand, true)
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
		if isAgent {
			fmt.Fprintln(cli.stdout(), "ВНИМАНИЕ:  SPEC DRIFT (спецификация обновлена в CTX Hub; выполните ctx agent sync)")
		} else {
			fmt.Fprintln(cli.stdout(), "ВНИМАНИЕ:  SPEC DRIFT (спецификация обновлена в CTX Hub; выполните ctx worktree sync)")
		}
	}
	if summary.LocalSpecDrifted {
		if isAgent {
			fmt.Fprintf(cli.stdout(), "ВНИМАНИЕ:  LOCAL SPEC CHANGED (выполните ctx agent spec validate и после подтверждения ctx agent spec repin %s)\n", summary.SpecSlug)
		} else {
			fmt.Fprintf(cli.stdout(), "ВНИМАНИЕ:  LOCAL SPEC CHANGED (выполните ctx spec validate и после подтверждения ctx spec repin %s)\n", summary.SpecSlug)
		}
	}
	if summary.UnresolvedAuditMarkers != nil && summary.UnresolvedAuditMarkers.Count > 0 {
		fmt.Fprintf(cli.stdout(), "ВНИМАНИЕ:  НЕРАЗРЕШЕННЫЕ МАРКЕРЫ АУДИТА CTX Daemon (%d): %s -> выполните `ctx unlock`\n",
			summary.UnresolvedAuditMarkers.Count, strings.Join(summary.UnresolvedAuditMarkers.Markers, ", "))
	}
	if summary.PendingOperatorActions > 0 {
		fmt.Fprintf(cli.stdout(), "Ожидающие действия оператора: %d -> выполните `ctx apply`\n", summary.PendingOperatorActions)
	}
	if summary.DiscoveryState != nil && (summary.DiscoveryState.Status == openspec.DiscoveryStatusNeedsDiscovery || summary.DiscoveryState.Status == openspec.DiscoveryStatusPartial) {
		fmt.Fprintf(cli.stdout(), "Discovery: %s (отсутствуют: %s)\n", summary.DiscoveryState.Status, strings.Join(summary.DiscoveryState.MissingArtifacts, ", "))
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
		displayWTs := summary.LinkedWorktrees
		hiddenWTs := 0
		if !c.Full && len(displayWTs) > 5 {
			displayWTs = prioritizeBriefWorktrees(displayWTs)
			hiddenWTs = len(displayWTs) - 5
			displayWTs = displayWTs[:5]
		}
		fmt.Fprintf(cli.stdout(), "Связанные worktree / задачи (%d):\n", len(summary.LinkedWorktrees))
		for _, wt := range displayWTs {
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
		if hiddenWTs > 0 {
			hint := "ctx brief --full"
			if isAgent {
				hint = "ctx agent brief --full"
			}
			fmt.Fprintf(cli.stdout(), "  ... и еще %d worktree (подробнее: %s)\n", hiddenWTs, hint)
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
				line += " -> /pages/" + l.WaitingPageID
			}
			if l.ConflictSummary != "" {
				line += " | КОНФЛИКТ: " + l.ConflictSummary
			}
			fmt.Fprintln(cli.stdout(), line)
		}
	}
	if summary.WavePlan != nil {
		if !c.Full && len(summary.WavePlan.Waves) > 5 {
			readyCount := 0
			for _, w := range summary.WavePlan.Waves {
				if w.ParseError == "" && len(w.BlockedBy) == 0 && len(w.MissingDependencies) == 0 {
					readyCount++
				}
			}
			waveHint := "ctx wave plan"
			if isAgent {
				waveHint = "ctx agent wave plan"
			}
			fmt.Fprintf(cli.stdout(), "План волн: %d изменений (ready=%d, пересечений=%d, циклов=%d) -> %s\n",
				len(summary.WavePlan.Waves), readyCount, len(summary.WavePlan.PathOverlaps), len(summary.WavePlan.Cycles), waveHint)
		} else {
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
	}
	if len(summary.Materials) > 0 {
		fmt.Fprintf(cli.stdout(), "Локальные материалы .ctx/materials/ (%d): %s\n", len(summary.Materials), strings.Join(summary.Materials, ", "))
	}
	if summary.ControlPlane.Reachable {
		fmt.Fprintf(cli.stdout(), "CTX Hub:   OK (%s, postgres=%v, openviking=%v)\n", summary.ControlPlane.URL, summary.ControlPlane.PostgresOK, summary.ControlPlane.OpenVikingOK)
		if summary.ControlPlane.PendingProposals > 0 {
			fmt.Fprintf(cli.stdout(), "На утверждении: %d предл. (выполните ctx approve)\n", summary.ControlPlane.PendingProposals)
		}
		if summary.ControlPlane.OpenInboxCount > 0 {
			fmt.Fprintf(cli.stdout(), "Входящие:       %d открытых (выполните ctx inbox или откройте %s/inbox)\n", summary.ControlPlane.OpenInboxCount, strings.TrimRight(summary.ControlPlane.URL, "/"))
		}
	} else {
		fmt.Fprintf(cli.stdout(), "CTX Hub:   недоступен (%s: %s)\n", summary.ControlPlane.URL, summary.ControlPlane.Error)
	}
	fmt.Fprintf(cli.stdout(), "Шаг навыка: %s\n", summary.SkillStep)
	fmt.Fprintf(cli.stdout(), "Следующий:  %s (%s) -> %s\n", summary.NextStep.Title, summary.NextStep.ID, summary.NextStep.CLICommand)
	return nil
}

type CheckCmd struct {
	Dir   string `default:"." help:"Каталог worktree для запуска проверок .ctx/checks.json"`
	NoLog bool   `name:"no-log" help:"Не публиковать автоматическую L0-заметку с итогами проверок"`
	JSON  bool   `name:"json" help:"Вывести результаты проверок в формате JSON"`
}

func (c *CheckCmd) Run(cli *CLI) error {
	plan, err := harness.LoadChecksPlan(c.Dir)
	if err != nil {
		return err
	}
	results, passed := harness.RunChecks(context.Background(), c.Dir, plan)
	if _, statErr := os.Stat(filepath.Join(c.Dir, openspec.ArchitectureManifestRelPath)); statErr == nil {
		archStart := time.Now()
		rep, archErr := openspec.CheckArchitecture(context.Background(), c.Dir)
		archRes := contracts.CheckResult{
			Name:       "arch-c3",
			DurationMS: time.Since(archStart).Milliseconds(),
		}
		if archErr != nil {
			archRes.Passed = false
			archRes.ExitCode = 1
			archRes.Output = archErr.Error()
			passed = false
		} else if !rep.ManifestValid || rep.C3Status == openspec.C3StatusFailed {
			archRes.Passed = false
			archRes.ExitCode = 1
			var lines []string
			for _, v := range rep.Violations {
				lines = append(lines, fmt.Sprintf("[%s] %s", v.Rule, v.Message))
			}
			archRes.Output = strings.Join(lines, "\n")
			passed = false
		} else {
			archRes.Passed = true
			archRes.ExitCode = 0
			archRes.Output = fmt.Sprintf("status=%s checked_packages=%d sha=%s", rep.C3Status, rep.CheckedPackages, shortHex(rep.ArchitectureSHA256))
		}
		results = append(results, archRes)
	}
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
			fmt.Fprintln(cli.stdout(), "Файл .ctx/checks.json не задает шагов проверки (проверки пройдены).")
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
		return errors.New("проверки верификации не пройдены")
	}
	return nil
}

type StartCmd struct {
	Slug       string   `arg:"" help:"Название или slug фичи (например, simplify-ux)"`
	Why        string   `help:"Краткое описание проблемы или задачи"`
	Capability string   `name:"capability" aliases:"cap" help:"Каноническая capability OpenSpec для каркаса specs/<cap>/spec.md"`
	Ticket     string   `help:"Ключ командного тикета (например SDD-9) для привязки к существующей задаче"`
	Project    string   `help:"Имя проекта в CTX Hub (используется вместе с --ticket)"`
	Wave       int      `help:"Необязательный номер волны в YAML frontmatter proposal.md"`
	OwnedPaths []string `name:"owned-path" sep:"none" help:"Заявленный путь или каталог изменений (повторяемый флаг для обнаружения пересечений)"`
	DependsOn  []string `name:"depends-on" sep:"none" help:"Slug изменения, от которого зависит эта ветка (повторяемый флаг)"`
	BaseRef    string   `default:"HEAD" help:"Базовый коммит или ветка"`
	Dir        string   `help:"Родительский каталог для связанных worktree"`
	Repo       string   `default:"." help:"Путь к git-репозиторию"`
	Agent      string   `help:"Интерактивный агент CLI для запуска с --open (agy, codex, pigo)"`
	Open       bool     `short:"o" help:"Запустить агента по умолчанию внутри нового worktree"`
	Sock       string   `env:"SDD_HARNESS_SOCK" help:"Путь к Unix-сокету CTX Daemon (по умолчанию ~/.ctx/daemon.sock)"`
	HarnessD   string   `help:"Путь к бинарному файлу CTX Daemon"`
	HookBin    string   `help:"Путь к бинарному файлу CTX Hook"`
	NoAutoD    bool     `help:"Не запускать CTX Daemon автоматически"`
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
		Capability: c.Capability,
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
	if res.SyncError != "" {
		fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: синхронизация задачи в CTX Hub не выполнена: %s\n", res.SyncError)
	}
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
	Sock     string `env:"SDD_HARNESS_SOCK" help:"Путь к Unix-сокету CTX Daemon (по умолчанию ~/.ctx/daemon.sock)"`
	HarnessD string `help:"Путь к бинарному файлу CTX Daemon"`
	HookBin  string `help:"Путь к бинарному файлу CTX Hook"`
	NoAutoD  bool   `help:"Не запускать CTX Daemon автоматически"`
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
			return errors.New("проверки верификации не пройдены")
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
		fmt.Fprintf(cli.stdout(), "Этот шаг нужно выполнить вручную; запустите: %s\n", step.CLICommand)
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
	fmt.Fprintf(cli.stdout(), "Синхронизация CTX Hub поставлена в очередь (queued=%v).\n", res.Queued)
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
	Repo      string  `name:"repo" help:"Ограничить поиск указанным репозиторием (repo_id)"`
	AllRepos  bool    `name:"all-repos" help:"Отключить автоматическую фильтрацию по текущему репозиторию"`
	Zone      string  `help:"Фильтр по зоне: confirmed или team"`
	Mode      string  `default:"hybrid" help:"Режим поиска: hybrid, fts или semantic"`
	TargetURI string  `name:"target-uri" help:"Необязательный префикс поддерева viking://resources/"`
	MinScore  float64 `name:"min-score" help:"Минимальный порог релевантности семантики (по умолчанию 0.35)"`
	Limit     int     `default:"10" help:"Максимальное число результатов"`
	JSON      bool    `name:"json" help:"Вывести полный JSON"`
}

func (c *SearchCmd) Run(cli *CLI) error {
	cl := cli.clientForDirWithRepo(".", c.Repo, c.AllRepos)
	hits, err := cl.SearchWithOptions(context.Background(), ctxclient.SearchParams{
		Query:          c.Query,
		RepoName:       cl.RepoID,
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
	Repo        string   `name:"repo" help:"Ограничить сборку контекста указанным репозиторием (repo_name)"`
	AllRepos    bool     `name:"all-repos" help:"Отключить автоматическую фильтрацию по текущему репозиторию"`
	Spec        string   `help:"Необязательный slug спецификации для приоритетного включения"`
	Tier        string   `default:"auto" help:"Уровень детализации: auto, l0, l1 или l2"`
	TargetURI   []string `name:"target-uri" help:"Фильтр поддерева viking://resources/ (можно повторять)"`
	MinScore    float64  `name:"min-score" help:"Минимальный порог семантической релевантности"`
	NoRelations bool     `name:"no-relations" help:"Отключить 1-hop расширение связей Relations"`
	Limit       int      `default:"8" help:"Максимальное число материалов"`
	MaxBytes    int      `name:"max-bytes" default:"65536" help:"Ограничение суммарного размера материалов в байтах"`
	Full        bool     `help:"Выводить полный текст найденных материалов"`
	JSON        bool     `name:"json" help:"Вывести сырой JSON-ответ CTX Hub"`
}

func (c *PackCmd) Run(cli *CLI) error {
	incRel := !c.NoRelations
	cl := cli.clientForDirWithRepo(".", c.Repo, c.AllRepos)
	pack, err := cl.BuildContextPack(context.Background(), contextpack.Request{
		RepoName:         cl.RepoID,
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
