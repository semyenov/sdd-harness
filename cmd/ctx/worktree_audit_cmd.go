package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

type WorktreeCmd struct {
	Prepare WorktreePrepareCmd `cmd:"" help:"Создать отдельный git worktree с привязкой к SDD-сессии"`
	Phase   WorktreePhaseCmd   `cmd:"" help:"Обновить SDD-фазу существующего worktree и пересобрать .context/brief.md"`
	Sync    WorktreeSyncCmd    `cmd:"" help:"Обновить .context/{brief.md,spec.md,materials/} worktree из CTX Hub"`
}

type WorktreePrepareCmd struct {
	Repo       string `required:"" help:"Путь к базовому git-репозиторию"`
	Branch     string `required:"" help:"Имя новой ветки для worktree задачи"`
	BaseRef    string `default:"HEAD" help:"Базовый коммит или ветка"`
	Dir        string `default:"/workspace/worktrees" help:"Родительский каталог для worktree"`
	Phase      string `default:"implement" enum:"spec,implement,review" help:"Фаза SDD"`
	Spec       string `help:"Slug спецификации для закрепления из CTX Hub"`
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
	prev, _ := ctxclient.LoadSessionBinding(c.Dir)
	b, err := ctxclient.UpdateWorktreePhaseWithOptions(c.Dir, contracts.SDDPhase(c.Phase), ctxclient.PhaseUpdateOptions{
		Spec:                c.Spec,
		RequireApprovedSpec: true,
	})
	if err != nil {
		return err
	}
	syncWorktreeTaskStageBestEffort(cli, c.Dir, b)
	_ = ctxclient.SyncWorktreeLeaseState(context.Background(), cli.clientForDir(c.Dir), c.Dir, ctxclient.LeaseSyncOptions{
		Change:          b.SpecSlug,
		TaskID:          b.TaskID,
		ActivitySummary: "ctx agent phase " + string(b.Phase),
	})
	phaseChanged := prev == nil || prev.Phase != b.Phase || strings.TrimSpace(prev.SpecSlug) != strings.TrimSpace(b.SpecSlug)
	if !c.NoLog && phaseChanged {
		emitPhaseStatusNoteBestEffort(cli, c.Dir, b)
	}
	fmt.Fprintf(cli.stdout(), "Обновлена фаза SDD worktree: %s (phase=%s, spec=%s, approved=%v)\n", b.WorktreeRoot, b.Phase, b.SpecSlug, b.SpecApproved)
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
		fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: не удалось синхронизировать этап задачи %s в CTX Hub: %v\n", tid, err)
	}
}

type WorktreeSyncCmd struct {
	Dir  string `default:"." help:"Каталог worktree для обновления контекста"`
	Spec string `help:"Опциональный slug спецификации в CTX Hub"`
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
	StateDir string `env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния CTX Daemon, содержащий audit_spool/ (по умолчанию ~/.ctx/state)"`
}

func (c *AuditStatusCmd) Run(cli *CLI) error {
	spool, err := harness.OpenAuditSpool(defaultStateDir(c.StateDir), "")
	if err != nil {
		return err
	}
	markers, err := spool.UnresolvedMarkers()
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Producer ID: %s\n", spool.ProducerID())
	fmt.Fprintf(cli.stdout(), "Ожидающих событий в буфере: %d\n", spool.PendingCount())
	if q := spool.QuarantinedCount(); q > 0 {
		fmt.Fprintf(cli.stdout(), "В карантине: %d (каталог audit_spool/quarantine/)\n", q)
	}
	fmt.Fprintf(cli.stdout(), "Неразрешенных маркеров: %d\n", len(markers))
	for _, m := range markers {
		fmt.Fprintf(cli.stdout(), "- action=%s session=%s agent=%s tool=%s phase=%s\n", m.ActionID, m.SessionID, m.AgentKind, m.ToolName, m.Phase)
	}
	return nil
}

type AuditReconcileCmd struct {
	Session  string `help:"Идентификатор сессии для сверки (пусто = все сессии)"`
	Reason   string `required:"" help:"Причина операторской сверки пробела аудита"`
	Operator string `env:"SDD_ACTOR_ID" help:"Идентификатор оператора (по умолчанию определяется через /api/v1/me)"`
	StateDir string `env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния CTX Daemon, содержащий audit_spool/ (по умолчанию ~/.ctx/state)"`
}

func (c *AuditReconcileCmd) Run(cli *CLI) error {
	spool, err := harness.OpenAuditSpool(defaultStateDir(c.StateDir), "")
	if err != nil {
		return err
	}
	operator := resolveAuditOperatorID(cli, c.Operator)
	if err := spool.ReconcileAuditGap(c.Session, operator, c.Reason); err != nil {
		return err
	}
	scope := c.Session
	if scope == "" {
		scope = "all"
	}
	fmt.Fprintf(cli.stdout(), "Операторская сверка аудита выполнена (session=%s, operator=%s)\n", scope, operator)
	return nil
}

func isPlaceholderOperatorID(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "unknown", "dev", "agent-host":
		return true
	default:
		return false
	}
}

func resolveAuditOperatorID(cli *CLI, explicit string) string {
	explicit = strings.TrimSpace(explicit)
	if !isPlaceholderOperatorID(explicit) {
		return explicit
	}
	if cli != nil {
		if cl := cli.client(); cl != nil && strings.TrimSpace(cl.BaseURL) != "" && strings.TrimSpace(cl.Token) != "" {
			meCtx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			me, err := cl.Me(meCtx)
			cancel()
			if err == nil && me != nil && !isPlaceholderOperatorID(me.ID) {
				return strings.TrimSpace(me.ID)
			}
		}
		if cfg, err := cli.resolvedConfig("", ""); err == nil && !isPlaceholderOperatorID(cfg.ActorID) {
			return strings.TrimSpace(cfg.ActorID)
		}
	}
	if explicit != "" {
		return explicit
	}
	return "dev"
}
