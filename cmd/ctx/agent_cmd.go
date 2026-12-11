package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

// AgentCmd объединяет все неинтерактивные команды для ИИ-агентов под единым префиксом `ctx agent`.
// Интерактивные TTY-команды (go, chat, --open) и операторские команды утверждения/сверки
// (spec approve, proposal approve/reject, audit reconcile) намеренно исключены из этого пространства.
type AgentCmd struct {
	TeamTask    TeamTaskCmd         `cmd:"" help:"Командная задача в проекте, общая для чатов участников"`
	Page        AgentPageCmd        `cmd:"" help:"Публикация и чтение одноразовых страниц действий в стиле telegra.ph"`
	Mail        AgentMailCmd        `cmd:"" help:"Асинхронная почта задач: отправка вопросов, ответы, чтение входящих и тредов"`
	Log         AgentLogCmd         `cmd:"" aliases:"note" help:"Записать неблокирующую L0-заметку (status_note) в тред текущей задачи"`
	Propose     AgentProposeCmd     `cmd:"" help:"Опубликовать командное предложение (note, decision, spec_delta) в /proposals"`
	Brief       BriefCmd            `cmd:"" help:"Единый read-only брифинг: worktree, задачи, .context/, CTX Hub и Skill step"`
	Start       AgentStartCmd       `cmd:"" help:"Создать связанный worktree feat/<slug> (phase=spec) и каркас OpenSpec (без --open)"`
	Phase       WorktreePhaseCmd    `cmd:"" help:"Переключить SDD-фазу worktree (spec, implement или review) с привязкой --spec"`
	Task        AgentTaskCmd        `cmd:"" aliases:"checklist" help:"Просмотр и отметка задач в openspec/changes/<slug>/tasks.md"`
	Spec        AgentSpecCmd        `cmd:"" help:"Чтение, валидация, переприкрепление и архивация спецификаций OpenSpec"`
	Pack        PackCmd             `cmd:"" help:"Собрать гибридный пакет контекста (PostgreSQL + решения + OpenViking)"`
	Search      SearchCmd           `cmd:"" help:"Компактный поиск по подтвержденным и командным материалам"`
	Proposal    AgentProposalCmd    `cmd:"" help:"Просмотр и создание командных предложений (note, decision, spec_delta)"`
	Check       CheckCmd            `cmd:"" help:"Выполнить детерминированные проверки верификации из .ctx/checks.json"`
	Diff        AgentDiffCmd        `cmd:"" help:"Показать чистый read-only diff для ревью (без служебных каталогов агента)"`
	Finish      AgentFinishCmd      `cmd:"" help:"Финализировать изменение: проверка drift, архивация, валидация, опционально merge/sync/cleanup"`
	Close       AgentCloseCmd       `cmd:"" help:"Закрыть задачу в CTX Hub (status=done) с механическим отчетом об исполнении по git-коммиту"`
	MergeSync   AgentMergeSyncCmd   `cmd:"" name:"merge-sync" help:"Безопасно слить main в feat/* worktree с автослиянием OpenSpec и режимами --continue/--abort"`
	Sync        AgentSyncCmd        `cmd:"" help:"Синхронизировать общий контекст (CTX Hub + OpenViking) и локальный .ctx/"`
	Lease       AgentLeaseCmd       `cmd:"" help:"Управление владениями worktree (list, register, takeover, release)"`
	Handoff     AgentHandoffCmd     `cmd:"" help:"Передача задач между участниками и агентами (create, list, accept, complete, decline)"`
	Maintainers AgentMaintainersCmd `cmd:"" help:"Read-only просмотр и маршрутизация мейнтейнеров возможностей (list, resolve)"`
	Audit       AgentAuditCmd       `cmd:"" help:"Статус маркеров аудита CTX Daemon и черновик пояснения (explain) для оператора"`
	Checkpoint  AgentCheckpointCmd  `cmd:"" help:"Автоматическая сборка полных документов OpenSpec и публикация чекпоинта (/pages/{id})"`
	Wave        AgentWaveCmd        `cmd:"" help:"Read-only план и статус параллельных волн OpenSpec (plan, status)"`
	OV          AgentOVCmd          `cmd:"" name:"ov" help:"Read-only диагностика OpenViking (status, consistency)"`
	Arch        AgentArchCmd        `cmd:"" help:"Манифест C4-архитектуры (openspec/architecture.yaml) и проверка C3-границ"`
	Discover    AgentDiscoverCmd    `cmd:"" help:"Детерминированное read-only сканирование brownfield-репозитория"`
	Ops         AgentOpsCmd         `cmd:"" help:"Декларативная очередь операторских действий для последующего выполнения человеком (add, list, clear)"`
}

type AgentAuditCmd struct {
	Status  AuditStatusCmd       `cmd:"" default:"withargs" help:"Показать read-only статус маркеров аудита CTX Daemon"`
	Explain AgentAuditExplainCmd `cmd:"" help:"Сохранить черновик пояснения для человека перед ctx unlock (не снимает блокировку)"`
}

type AgentAuditExplainCmd struct {
	Explanation string `arg:"" help:"Краткое понятное пояснение на русском: что произошло и безопасно ли разблокировать"`
	Author      string `default:"agent" help:"Идентификатор агента-автора пояснения"`
	StateDir    string `env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния CTX Daemon, содержащий audit_spool/ (по умолчанию ~/.ctx/state)"`
}

func (c *AgentAuditExplainCmd) Run(cli *CLI) error {
	spool, err := harness.OpenAuditSpool(defaultStateDir(c.StateDir), "")
	if err != nil {
		return err
	}
	note, err := spool.SaveUnlockNote(c.Explanation, c.Author)
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Пояснение для разблокировки сохранено (%d маркеров): %s\n", len(note.MarkerIDs), note.Explanation)
	fmt.Fprintln(cli.stdout(), "Для снятия блокировки человек должен выполнить `ctx unlock` (или открыть `ctx`).")
	return nil
}

type AgentStartCmd struct {
	Slug       string   `arg:"" help:"Название или slug фичи (например, team-web-ui)"`
	Why        string   `required:"" help:"Краткое описание проблемы или задачи"`
	Capability string   `name:"capability" aliases:"cap" help:"Каноническая capability OpenSpec для каркаса specs/<cap>/spec.md"`
	Lang       string   `name:"lang" aliases:"language" help:"Явно задать язык каркаса OpenSpec (ru или en; по умолчанию из openspec/config.yaml)"`
	Ticket     string   `help:"Необязательный ключ тикета (например SDD-9) для привязки задачи проекта"`
	Project    string   `help:"Необязательный ключ проекта (по умолчанию имя каталога репозитория)"`
	Wave       int      `help:"Необязательный номер волны в YAML frontmatter proposal.md"`
	OwnedPaths []string `name:"owned-path" sep:"none" help:"Заявленный путь или каталог изменений (повторяемый флаг для обнаружения пересечений)"`
	DependsOn  []string `name:"depends-on" sep:"none" help:"Slug изменения, от которого зависит эта ветка (повторяемый флаг)"`
	BaseRef    string   `default:"HEAD" help:"Базовый коммит или ветка"`
	Dir        string   `help:"Родительский каталог для связанных worktree"`
	Repo       string   `default:"." help:"Путь к git-репозиторию"`
	Actor      string   `env:"SDD_ACTOR_ID" default:"dev"`
	NoLog      bool     `name:"no-log" help:"Не публиковать автоматическую L0-заметку в тред задачи"`
}

func (c *AgentStartCmd) Run(cli *CLI) error {
	why := strings.TrimSpace(c.Why)
	if why == "" {
		return errors.New("флаг --why обязателен и не должен быть пустым")
	}
	cfg, _ := cli.resolvedConfig("", c.Dir)
	res, err := ctxclient.StartFeature(context.Background(), cli.clientForDir(c.Repo), ctxclient.StartFeatureOptions{
		Repo:       c.Repo,
		Name:       c.Slug,
		Why:        why,
		Capability: c.Capability,
		Language:   c.Lang,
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
	if res.TaskID != "" {
		fmt.Fprintf(cli.stdout(), "TaskID:   %s\n", res.TaskID)
	}
	if res.SyncError != "" {
		fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: синхронизация задачи в CTX Hub не выполнена: %s\n", res.SyncError)
	}
	for _, w := range res.OverlapWarnings {
		fmt.Fprintf(cli.stdout(), "ВНИМАНИЕ: %s\n", w)
	}
	fmt.Fprintf(cli.stdout(), "Далее:    заполните спецификацию и выполните `ctx agent spec validate --dir %s --change %s`\n", res.WorktreeDir, res.Slug)
	return nil
}

type AgentTaskCmd struct {
	List AgentTaskListCmd `cmd:"" help:"Показать список задач tasks.md активного изменения OpenSpec"`
	Done AgentTaskDoneCmd `cmd:"" help:"Отметить задачу с номером N (1-based) в tasks.md как выполненную"`
}

type AgentTaskListCmd struct {
	Dir    string `default:"." help:"Каталог worktree"`
	Change string `help:"Необязательное имя изменения OpenSpec"`
	JSON   bool   `name:"json" help:"Вывести задачи в формате JSON"`
}

func (c *AgentTaskListCmd) Run(cli *CLI) error {
	name, items, err := ctxclient.ListChangeTasks(c.Dir, c.Change)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{
			"change": name,
			"tasks":  items,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	done := 0
	for _, it := range items {
		if it.Checked {
			done++
		}
	}
	fmt.Fprintf(cli.stdout(), "Задачи %s (%d/%d):\n", name, done, len(items))
	for i, it := range items {
		mark := " "
		if it.Checked {
			mark = "x"
		}
		fmt.Fprintf(cli.stdout(), "  %d. [%s] %s\n", i+1, mark, it.Text)
	}
	return nil
}

type AgentTaskDoneCmd struct {
	Number int    `arg:"" help:"Номер задачи (начиная с 1) из вывода ctx agent task list"`
	Dir    string `default:"." help:"Каталог worktree"`
	Change string `help:"Необязательное имя изменения OpenSpec"`
}

func (c *AgentTaskDoneCmd) Run(cli *CLI) error {
	name, items, err := ctxclient.MarkTaskDone(c.Dir, c.Change, c.Number)
	if err != nil {
		return err
	}
	done := 0
	for _, it := range items {
		if it.Checked {
			done++
		}
	}
	_ = ctxclient.SyncWorktreeLeaseState(context.Background(), cli.clientForDir(c.Dir), c.Dir, ctxclient.LeaseSyncOptions{
		Change:          name,
		ActivitySummary: fmt.Sprintf("ctx agent task done (%d/%d)", done, len(items)),
	})
	fmt.Fprintf(cli.stdout(), "Задача #%d отмечена выполненной в %s (%d/%d)\n", c.Number, name, done, len(items))
	return nil
}

type AgentSpecCmd struct {
	List     AgentSpecListCmd  `cmd:"" help:"Компактный список спецификаций в CTX Hub"`
	Get      SpecGetCmd        `cmd:"" help:"Прочитать спецификацию из CTX Hub по slug"`
	Validate SpecValidateCmd   `cmd:"" help:"Строго проверить локальные файлы openspec/"`
	Lang     SpecLangCmd       `cmd:"" help:"Показать или переключить язык спецификаций в openspec/config.yaml (ru|en)"`
	Audit    AgentSpecAuditCmd `cmd:"" help:"Аудит каноничности каталогов в openspec/specs/"`
	Repin    SpecRepinCmd      `cmd:"" help:"Перепроверить измененную локальную спецификацию и обновить SHA-256"`
	Archive  SpecArchiveCmd    `cmd:"" help:"Проверить и архивировать изменение OpenSpec"`
}

type AgentSpecListCmd struct {
	JSON bool `name:"json" help:"Вывести полный JSON"`
}

func (c *AgentSpecListCmd) Run(cli *CLI) error {
	specs, err := cli.client().ListSpecs(context.Background())
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{"specs": specs}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if len(specs) == 0 {
		fmt.Fprintln(cli.stdout(), "Спецификаций в CTX Hub нет.")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Спецификации (%d):\n", len(specs))
	for _, sp := range specs {
		fmt.Fprintf(cli.stdout(), "  - %s [%s, rev=%d, sha=%s] %s\n", sp.Slug, sp.Status, sp.Revision, shortHex(sp.CurrentSHA256), sp.Title)
	}
	return nil
}

type AgentProposalCmd struct {
	List   AgentProposalListCmd `cmd:"" help:"Компактный список командных предложений и решений"`
	Create ProposalCreateCmd    `cmd:"" help:"Создать командное предложение (note, decision или spec_delta)"`
	Wait   AgentProposalWaitCmd `cmd:"" help:"Дождаться решения по предложению (approved или rejected) через SSE"`
}

type AgentProposalListCmd struct {
	Status string `default:"approved" help:"Фильтр по статусу: approved, pending, rejected, all"`
	JSON   bool   `name:"json" help:"Вывести полный JSON"`
}

func (c *AgentProposalListCmd) Run(cli *CLI) error {
	props, err := cli.client().ListProposals(context.Background(), contracts.ProposalStatus(c.Status))
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{"proposals": props}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if len(props) == 0 {
		fmt.Fprintf(cli.stdout(), "Предложений со статусом %q нет.\n", c.Status)
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Предложения [%s] (%d):\n", c.Status, len(props))
	for _, p := range props {
		fmt.Fprintf(cli.stdout(), "  - %s [%s/%s, sha=%s] %s\n", p.ID, p.Kind, p.Status, shortHex(p.BlobSHA256), p.Title)
	}
	return nil
}

type AgentDiffCmd struct {
	Dir     string `default:"." help:"Каталог worktree"`
	Base    string `help:"Базовый ref или коммит (по умолчанию merge-base с main/master или HEAD)"`
	Stat    bool   `help:"Показать только список измененных файлов и SHA снимка ревью без текста патча"`
	SHAOnly bool   `name:"sha-only" help:"Вывести только 64-символьный SHA-256 снимка ревью"`
	JSON    bool   `name:"json" help:"Вывести структурированный отчет diff в формате JSON"`
}

func (c *AgentDiffCmd) Run(cli *CLI) error {
	return runAgentDiff(cli, c)
}

type AgentFinishCmd struct {
	Change       string   `arg:"" help:"Имя изменения OpenSpec"`
	Dir          string   `default:"." help:"Каталог worktree"`
	Commit       string   `help:"Зафиксировать проверенные изменения в ветке фичи с указанным сообщением коммита"`
	Paths        []string `name:"path" sep:"none" help:"Точные относительные пути внутри worktree для коммита (повторяемый флаг; если не задан, берутся проверенные файлы снимка и архива)"`
	Snapshot     string   `help:"Ожидаемый SHA-256 (или префикс >= 8 hex) снимка ревью из ctx agent diff"`
	AutoSnapshot bool     `name:"auto-snapshot" help:"Автоматически снять снимок ревью (ctx agent diff) перед финализацией, если --snapshot не задан"`
	Merge        bool     `help:"Слить чистую ветку фичи в чистый основной worktree (main/master) и синхронизировать контекст"`
	Cleanup      bool     `help:"После --merge удалить чистый связанный worktree и слитую ветку"`
	NoSync       bool     `name:"no-sync" help:"Не запускать синхронизацию источников CTX Hub"`
	NoLog        bool     `name:"no-log" help:"Не публиковать автоматическую L0-заметку в тред задачи"`
	JSON         bool     `name:"json" help:"Вывести итог финализации в формате JSON"`
}

func (c *AgentFinishCmd) Run(cli *CLI) error {
	snapshotSHA := c.Snapshot
	if c.AutoSnapshot {
		if strings.TrimSpace(c.Snapshot) != "" {
			return errors.New("флаги --auto-snapshot и --snapshot взаимоисключающие; укажите не более одного")
		}
		report, snapErr := ctxclient.BuildReviewDiffReport(context.Background(), c.Dir, "")
		if snapErr != nil {
			err := fmt.Errorf("не удалось автоматически снять снимок ревью: %w", snapErr)
			if c.JSON {
				type partialFinishJSON struct {
					*ctxclient.FinishChangeResult
					Error string `json:"error"`
				}
				if raw, mErr := json.MarshalIndent(partialFinishJSON{
					FinishChangeResult: &ctxclient.FinishChangeResult{},
					Error:              err.Error(),
				}, "", "  "); mErr == nil {
					fmt.Fprintln(cli.stdout(), string(raw))
				}
			}
			return err
		}
		if report != nil && strings.TrimSpace(report.SnapshotSHA256) != "" {
			snapshotSHA = report.SnapshotSHA256
		}
	}

	res, err := ctxclient.FinishChange(context.Background(), cli.clientForDir(c.Dir), ctxclient.FinishChangeOptions{
		WorktreeDir:   c.Dir,
		ChangeName:    c.Change,
		CommitMessage: c.Commit,
		CommitPaths:   c.Paths,
		SnapshotSHA:   snapshotSHA,
		Merge:         c.Merge,
		Cleanup:       c.Cleanup,
		NoSync:        c.NoSync,
		NoLog:         c.NoLog,
	})
	if err != nil {
		if c.JSON {
			type partialFinishJSON struct {
				*ctxclient.FinishChangeResult
				Error string `json:"error"`
			}
			partial := res
			if partial == nil {
				partial = &ctxclient.FinishChangeResult{}
			}
			if raw, mErr := json.MarshalIndent(partialFinishJSON{
				FinishChangeResult: partial,
				Error:              err.Error(),
			}, "", "  "); mErr == nil {
				fmt.Fprintln(cli.stdout(), string(raw))
			}
		} else if res != nil {
			if res.ArchiveDir != "" {
				fmt.Fprintf(cli.stderr(), "Выполнено до ошибки: изменение архивировано в %s.\n", res.ArchiveDir)
			}
			if res.SnapshotSHA != "" && !res.Committed {
				fmt.Fprintf(cli.stderr(), "Актуальный снимок ревью: %s.\n", shortHex(res.SnapshotSHA))
			}
			if res.Committed {
				fmt.Fprintf(cli.stderr(), "Выполнено до ошибки: создан коммит %s (файлов: %d).\n", shortHex(res.CommitSHA), len(res.CommittedPaths))
			}
			if res.Merged {
				if res.AlreadyMerged {
					fmt.Fprintf(cli.stderr(), "Выполнено до ошибки: ветка %s уже была слита в %s.\n", res.Branch, res.MergedInto)
				} else {
					fmt.Fprintf(cli.stderr(), "Выполнено до ошибки: ветка %s слита в %s.\n", res.Branch, res.MergedInto)
				}
			}
			if res.SyncTriggered {
				fmt.Fprintln(cli.stderr(), "Выполнено до ошибки: запущена синхронизация CTX Hub.")
			} else if res.SyncError != "" {
				fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: синхронизация CTX Hub не удалась: %s\n", res.SyncError)
			}
			if res.LocalContextSynced {
				fmt.Fprintln(cli.stderr(), "Выполнено до ошибки: локальный .ctx/ обновлен.")
			} else if res.LocalSyncWarning != "" {
				fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: локальный .ctx/ не обновлен: %s\n", res.LocalSyncWarning)
			}
			if res.CleanedUp {
				fmt.Fprintf(cli.stderr(), "Выполнено до ошибки: связанный worktree удален (ветка удалена=%v).\n", res.BranchDeleted)
			}
			if res.CleanupWarning != "" {
				fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: %s\n", res.CleanupWarning)
			}
		}
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if res.ArchiveDir != "" {
		fmt.Fprintln(cli.stdout(), "Изменение архивировано в:", res.ArchiveDir)
	} else if res.AlreadyArchive {
		fmt.Fprintf(cli.stdout(), "Изменение %q уже архивировано ранее.\n", c.Change)
	}
	if res.BindingCleared {
		fmt.Fprintf(cli.stdout(), "Очищена архивная привязка спецификации %q в .ctx/session.json (phase=spec)\n", c.Change)
	}
	if res.Committed {
		fmt.Fprintf(cli.stdout(), "Создан коммит %s (файлов: %d).\n", shortHex(res.CommitSHA), len(res.CommittedPaths))
	}
	if res.Merged {
		if res.AlreadyMerged {
			fmt.Fprintf(cli.stdout(), "Ветка %s уже была слита в %s.\n", res.Branch, res.MergedInto)
		} else {
			fmt.Fprintf(cli.stdout(), "Ветка %s слита в %s.\n", res.Branch, res.MergedInto)
		}
	}
	if res.SyncTriggered {
		if res.LocalContextSynced {
			fmt.Fprintln(cli.stdout(), "Запущена синхронизация CTX Hub (POST /api/v1/sources/sync) и обновлен .ctx/.")
		} else {
			fmt.Fprintln(cli.stdout(), "Запущена синхронизация CTX Hub (POST /api/v1/sources/sync).")
			if res.LocalSyncWarning != "" {
				fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: локальный .ctx/ не обновлен: %s\n", res.LocalSyncWarning)
			}
		}
	} else if res.SyncError != "" {
		fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: синхронизация CTX Hub не удалась: %s\n", res.SyncError)
	}
	if res.CleanedUp {
		if res.BranchDeleted {
			fmt.Fprintf(cli.stdout(), "Связанный worktree и ветка %s удалены.\n", res.Branch)
		} else {
			fmt.Fprintln(cli.stdout(), "Связанный worktree удален.")
			if res.CleanupWarning != "" {
				fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: %s\n", res.CleanupWarning)
			}
		}
	} else if res.CleanupWarning != "" {
		fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: %s\n", res.CleanupWarning)
	}
	for _, line := range ctxclient.FormatTaskContinuityLines(res.Continuity) {
		fmt.Fprintln(cli.stdout(), line)
	}
	return nil
}

type AgentSyncCmd struct {
	Dir    string `default:"." help:"Каталог worktree для обновления локального .context/"`
	Source string `help:"Имя конкретного источника для синхронизации (пусто = все включенные)"`
}

func (c *AgentSyncCmd) Run(cli *CLI) error {
	cl := cli.clientForDir(c.Dir)
	ctx := context.Background()
	res, err := cl.SyncSources(ctx, ctxclient.SyncSourcesRequest{SourceName: c.Source})
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Синхронизация CTX Hub поставлена в очередь (queued=%v).\n", res.Queued)
	b, err := ctxclient.SyncWorktreeContext(ctx, cl, c.Dir, "")
	if err != nil {
		fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: локальный .context/ не обновлен: %s\n", err)
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Локальный .context/ обновлен: %s (phase=%s, spec=%s)\n", b.WorktreeRoot, b.Phase, b.SpecSlug)
	return nil
}

type AgentMergeSyncCmd struct {
	Dir      string `default:"." help:"Каталог связанного worktree ветки фичи (запрещено в main/master)"`
	Base     string `help:"Базовая ветка или коммит (по умолчанию автоопределение main/master)"`
	Continue bool   `help:"Проверить отсутствие маркеров конфликта, проиндексировать и завершить активный merge"`
	Abort    bool   `help:"Откатить активный merge (git merge --abort)"`
	JSON     bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *AgentMergeSyncCmd) Run(cli *CLI) error {
	res, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: c.Dir,
		BaseRef:     c.Base,
		Continue:    c.Continue,
		Abort:       c.Abort,
	})
	if err != nil {
		return err
	}
	if c.JSON {
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(cli.stdout(), string(out))
		return nil
	}
	switch res.Status {
	case "up_to_date":
		fmt.Fprintf(cli.stdout(), "Ветка %s уже актуальна относительно %s.\n", res.Branch, res.BaseRef)
	case "aborted":
		fmt.Fprintf(cli.stdout(), "Активное слияние в %s отменено (git merge --abort).\n", res.Branch)
	case "merged":
		if len(res.ResolvedSpecs) > 0 {
			fmt.Fprintf(cli.stdout(), "Семантически объединены спецификации OpenSpec: %s\n", strings.Join(res.ResolvedSpecs, ", "))
		}
		fmt.Fprintf(cli.stdout(), "Слияние в %s завершено (commit %s); снимок ревью сброшен.\n", res.Branch, shortHex(res.CommitSHA))
	case "conflicts":
		if len(res.ResolvedSpecs) > 0 {
			fmt.Fprintf(cli.stdout(), "Семантически объединены спецификации OpenSpec: %s\n", strings.Join(res.ResolvedSpecs, ", "))
		}
		fmt.Fprintf(cli.stdout(), "Обнаружены конфликты слияния в %s (%d):\n", res.Branch, len(res.ConflictFiles))
		for _, f := range res.ConflictFiles {
			fmt.Fprintf(cli.stdout(), "  - %s\n", f)
		}
		if res.SwitchedToImplement {
			fmt.Fprintln(cli.stdout(), "Фаза worktree переведена из review в implement для разрешения конфликтов.")
		}
		if res.NextStep != "" {
			fmt.Fprintln(cli.stdout(), res.NextStep)
		}
	}
	return nil
}
