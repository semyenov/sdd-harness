package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// AgentOpsCmd предоставляет неинтерактивное управление декларативной очередью
// операторских действий без права их выполнения (исполнение -- только через `ctx apply`).
type AgentOpsCmd struct {
	Add   AgentOpsAddCmd   `cmd:"" help:"Добавить типизированное операторское действие в очередь (без выполнения)"`
	List  AgentOpsListCmd  `cmd:"" default:"withargs" help:"Показать ожидающую очередь операторских действий"`
	Clear AgentOpsClearCmd `cmd:"" help:"Удалить конкретное действие (--id) или очистить всю очередь оператора"`
}

type AgentOpsAddCmd struct {
	Kind     string   `arg:"" help:"Тип действия: apply_bundle, prune_worktree, commit_paths, rebuild или git_push"`
	Dir      string   `default:"." help:"Каталог репозитория или worktree"`
	Reason   string   `required:"" help:"Краткое пояснение для человека, зачем нужно это действие"`
	Change   string   `name:"change" help:"Slug изменения OpenSpec (для apply_bundle)"`
	Worktree string   `name:"worktree" help:"Путь к связанному worktree (для prune_worktree)"`
	Force    bool     `help:"Пометить удаление worktree флагом --force (для prune_worktree)"`
	Paths    []string `name:"path" sep:"none" help:"Относительный путь файла для коммита (повторяемый флаг, для commit_paths)"`
	Message  string   `name:"message" short:"m" help:"Сообщение коммита (для commit_paths)"`
	Targets  []string `name:"target" sep:"none" help:"Цель пересборки: auto, install-local или reload-cp (повторяемый флаг, для rebuild)"`
	Remote   string   `help:"Имя Git remote (для git_push; по умолчанию origin)"`
	Branch   string   `help:"Имя ветки для отправки (для git_push)"`
	JSON     bool     `name:"json" help:"Вывести добавленное действие в формате JSON"`
}

func (c *AgentOpsAddCmd) Run(cli *CLI) error {
	ctx := context.Background()
	createdBy := strings.TrimSpace(cli.agentKind)
	if createdBy == "" {
		createdBy = "agent"
	}
	action := ctxclient.OperatorAction{
		Kind:          ctxclient.OperatorActionKind(strings.TrimSpace(c.Kind)),
		Reason:        c.Reason,
		CreatedBy:     createdBy,
		ChangeSlug:    c.Change,
		WorktreePath:  c.Worktree,
		Force:         c.Force,
		Paths:         c.Paths,
		CommitMessage: c.Message,
		Targets:       c.Targets,
		Remote:        c.Remote,
		Branch:        c.Branch,
	}
	saved, err := ctxclient.EnqueueOperatorAction(ctx, c.Dir, action)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(saved, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Добавлено действие оператора %s: %s\n", saved.ID, formatOperatorActionSummary(saved))
	fmt.Fprintln(cli.stdout(), "Далее: человек должен выполнить `ctx apply` (предпросмотр: `ctx apply --dry-run`).")
	return nil
}

type AgentOpsListCmd struct {
	Dir  string `default:"." help:"Каталог репозитория или worktree"`
	JSON bool   `name:"json" help:"Вывести очередь в формате JSON"`
}

func (c *AgentOpsListCmd) Run(cli *CLI) error {
	q, err := ctxclient.LoadOperatorQueue(context.Background(), c.Dir)
	if err != nil {
		return err
	}
	q.Actions = sortQueuedOperatorActions(q.Actions)
	if c.JSON {
		raw, err := json.MarshalIndent(q, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if len(q.Actions) == 0 {
		fmt.Fprintln(cli.stdout(), "Очередь операторских действий пуста.")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Ожидающие действия оператора (%d):\n", len(q.Actions))
	for i, a := range q.Actions {
		fmt.Fprintf(cli.stdout(), "  %d. [%s] %s -- %s\n", i+1, a.ID, formatOperatorActionSummary(a), a.Reason)
	}
	fmt.Fprintln(cli.stdout(), "Выполнить: ctx apply (предпросмотр: ctx apply --dry-run)")
	return nil
}

type AgentOpsClearCmd struct {
	Dir  string `default:"." help:"Каталог репозитория или worktree"`
	ID   string `name:"id" help:"Удалить только действие с указанным ID (без флага очищает всю очередь)"`
	JSON bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *AgentOpsClearCmd) Run(cli *CLI) error {
	ctx := context.Background()
	if id := strings.TrimSpace(c.ID); id != "" {
		removed, err := ctxclient.RemoveOperatorAction(ctx, c.Dir, id)
		if err != nil {
			return err
		}
		if c.JSON {
			raw, mErr := json.MarshalIndent(map[string]any{"removed": removed, "id": id}, "", "  ")
			if mErr != nil {
				return mErr
			}
			fmt.Fprintln(cli.stdout(), string(raw))
			return nil
		}
		if !removed {
			fmt.Fprintf(cli.stdout(), "Действие %s не найдено в очереди.\n", id)
			return nil
		}
		fmt.Fprintf(cli.stdout(), "Действие %s удалено из очереди.\n", id)
		return nil
	}
	count, err := ctxclient.ClearOperatorQueue(ctx, c.Dir)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, mErr := json.MarshalIndent(map[string]any{"cleared": count}, "", "  ")
		if mErr != nil {
			return mErr
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Очередь оператора очищена (удалено действий: %d).\n", count)
	return nil
}
