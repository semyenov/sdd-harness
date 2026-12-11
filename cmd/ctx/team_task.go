package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

type TeamTaskCmd struct {
	Mine       TeamMineCmd          `cmd:"" help:"Мои поручения в проекте"`
	Decision   TeamDecisionCmd      `cmd:"" help:"Показать ожидающее подтверждение или сверить принятое решение"`
	Workflow   TeamWorkflowReadCmd  `cmd:"" help:"Прочитать версии, поручения и факты приемки"`
	Update     TeamWorkflowWriteCmd `cmd:"" help:"Сохранить версию, поручение или результат из JSON"`
	Open       TeamOpenCmd          `cmd:"" help:"Прочитать командную задачу по проекту и тикету"`
	Ensure     TeamEnsureCmd        `cmd:"" help:"Создать или повторно открыть задачу с устойчивым UUID"`
	Continuity TeamContinuityCmd    `cmd:"" help:"Показать сводку продолжения (adea3ba4) и 3 факта завершения (0e838558)"`
	SyncIndex  TeamSyncIndexCmd     `cmd:"" name:"sync-index" help:"Идемпотентно повторить синхронизацию/индексацию спецификации задачи"`
}
type TeamMineCmd struct {
	Project  string `required:"" help:"Устойчивый ключ проекта"`
	Repo     string `name:"repo" help:"Явный идентификатор репозитория (по умолчанию определяется автоматически)"`
	AllRepos bool   `name:"all-repos" help:"Отключить автоматическую фильтрацию по текущему репозиторию"`
}

func (c *TeamMineCmd) Run(cli *CLI) error {
	raw, err := cli.clientForDirWithRepo(".", c.Repo, c.AllRepos).DoJSON(context.Background(), "GET", "/api/v1/projects/"+url.PathEscape(c.Project)+"/assignments/mine", nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(raw))
	return nil
}

type TeamOpenCmd struct {
	Project  string `required:"" help:"Устойчивый ключ проекта"`
	Ticket   string `required:"" help:"Ключ задачи в проекте"`
	Repo     string `name:"repo" help:"Явный идентификатор репозитория (по умолчанию определяется автоматически)"`
	AllRepos bool   `name:"all-repos" help:"Отключить автоматическую фильтрацию по текущему репозиторию"`
}

func (c TeamOpenCmd) path() string {
	return "/api/v1/projects/" + url.PathEscape(c.Project) + "/tickets/" + url.PathEscape(c.Ticket)
}
func (c *TeamOpenCmd) Run(cli *CLI) error {
	ctx := context.Background()
	client := cli.clientForDirWithRepo(".", c.Repo, c.AllRepos)
	data, err := client.DoJSON(ctx, "GET", c.path(), nil)
	if err != nil {
		return err
	}
	var identity struct {
		ID string `json:"id"`
	}
	if err = json.Unmarshal(data, &identity); err != nil {
		return err
	}
	data, err = client.DoJSON(ctx, "GET", "/api/v1/tasks/"+url.PathEscape(identity.ID), nil)
	if err != nil {
		return err
	}
	if cont, cErr := client.GetTaskContinuity(ctx, identity.ID); cErr == nil && cont != nil {
		var obj map[string]any
		if uErr := json.Unmarshal(data, &obj); uErr == nil && obj != nil {
			obj["continuity"] = cont
			if enriched, mErr := json.Marshal(obj); mErr == nil {
				fmt.Fprintln(cli.stdout(), string(enriched))
				return nil
			}
		}
	}
	fmt.Fprintln(cli.stdout(), string(data))
	return nil
}

type TeamContinuityCmd struct {
	ID       string `help:"UUID, ключ тикета или slug задачи"`
	Project  string `help:"Устойчивый ключ проекта (используется вместе с --ticket)"`
	Ticket   string `help:"Ключ задачи в проекте (используется вместе с --project)"`
	Repo     string `name:"repo" help:"Явный идентификатор репозитория"`
	AllRepos bool   `name:"all-repos" help:"Отключить автоматическую фильтрацию по текущему репозиторию"`
	JSON     bool   `name:"json" help:"Вывести сводку в формате JSON"`
}

func (c *TeamContinuityCmd) Run(cli *CLI) error {
	ctx := context.Background()
	client := cli.clientForDirWithRepo(".", c.Repo, c.AllRepos)
	taskID, err := resolveTeamTaskID(ctx, client, c.ID, c.Project, c.Ticket)
	if err != nil {
		return err
	}
	cont, err := client.GetTaskContinuity(ctx, taskID)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(cont, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	for _, line := range ctxclient.FormatTaskContinuityLines(cont) {
		fmt.Fprintln(cli.stdout(), line)
	}
	return nil
}

type TeamSyncIndexCmd struct {
	ID       string `help:"UUID, ключ тикета или slug задачи"`
	Project  string `help:"Устойчивый ключ проекта (используется вместе с --ticket)"`
	Ticket   string `help:"Ключ задачи в проекте (используется вместе с --project)"`
	Repo     string `name:"repo" help:"Явный идентификатор репозитория"`
	AllRepos bool   `name:"all-repos" help:"Отключить автоматическую фильтрацию по текущему репозиторию"`
	JSON     bool   `name:"json" help:"Вывести ответ в формате JSON"`
}

func (c *TeamSyncIndexCmd) Run(cli *CLI) error {
	ctx := context.Background()
	client := cli.clientForDirWithRepo(".", c.Repo, c.AllRepos)
	taskID, err := resolveTeamTaskID(ctx, client, c.ID, c.Project, c.Ticket)
	if err != nil {
		return err
	}
	res, err := client.SyncTaskIndex(ctx, taskID)
	if err != nil {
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
	fmt.Fprintf(cli.stdout(), "Sync index: queued=%v retry_triggered=%v already_indexed=%v\n", res.Queued, res.RetryTriggered, res.AlreadyIndexed)
	if res.RetryError != "" {
		fmt.Fprintf(cli.stdout(), "Retry error: %s\n", res.RetryError)
	}
	for _, line := range ctxclient.FormatTaskContinuityLines(&res.Continuity) {
		fmt.Fprintln(cli.stdout(), line)
	}
	return nil
}

func resolveTeamTaskID(ctx context.Context, client *ctxclient.Client, id, project, ticket string) (string, error) {
	if strings.TrimSpace(id) != "" {
		return strings.TrimSpace(id), nil
	}
	if strings.TrimSpace(project) == "" || strings.TrimSpace(ticket) == "" {
		return "", errors.New("укажите --id либо пару --project и --ticket")
	}
	data, err := client.DoJSON(ctx, "GET", "/api/v1/projects/"+url.PathEscape(strings.TrimSpace(project))+"/tickets/"+url.PathEscape(strings.TrimSpace(ticket)), nil)
	if err != nil {
		return "", err
	}
	var identity struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &identity); err != nil {
		return "", err
	}
	if strings.TrimSpace(identity.ID) == "" {
		return "", errors.New("задача не найдена")
	}
	return identity.ID, nil
}

type TeamEnsureCmd struct {
	TeamOpenCmd
	Title      string `required:"" help:"Название для новой задачи"`
	ChangeDir  string `help:"Каталог локального изменения OpenSpec для привязки UUID"`
	ExistingID string `help:"UUID существующей задачи, выбранной участником"`
}

func (c *TeamEnsureCmd) Run(cli *CLI) error {
	localID := c.ExistingID
	if localID != "" {
		id, err := uuid.Parse(localID)
		if err != nil || id.String() != localID {
			return errors.New("некорректный UUID существующей задачи")
		}
		raw, err := cli.client().DoJSON(context.Background(), "GET", "/api/v1/tasks/"+localID, nil)
		if err != nil {
			return err
		}
		var task struct {
			Task struct {
				Ticket string `json:"ticket_key"`
			} `json:"task"`
		}
		if err := json.Unmarshal(raw, &task); err != nil {
			return err
		}
		if !strings.EqualFold(task.Task.Ticket, c.Ticket) {
			return errors.New("UUID относится к другому тикету")
		}
	}
	if c.ChangeDir != "" {
		dir, err := filepath.EvalSymlinks(c.ChangeDir)
		if err != nil {
			return err
		}
		parent := filepath.Dir(dir)
		if filepath.Base(parent) != "changes" || filepath.Base(filepath.Dir(parent)) != "openspec" {
			return errors.New("ожидается каталог openspec/changes/<изменение>")
		}
		info, err := os.Stat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("путь изменения должен быть каталогом")
		}
		id, err := ctxclient.SharedTaskID(c.ChangeDir, false)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if id != "" {
			if localID != "" && localID != id {
				return errors.New("выбранный UUID расходится с локальной привязкой")
			}
			localID = id
		}
	}
	targetDir := "."
	if strings.TrimSpace(c.ChangeDir) != "" {
		targetDir = c.ChangeDir
	}
	client := cli.clientForDirWithRepo(targetDir, c.Repo, c.AllRepos)
	payload := map[string]string{"title": c.Title}
	if localID != "" {
		payload["local_id"] = localID
	}
	if client.RepoID != "" {
		payload["repo_id"] = client.RepoID
	}
	raw, err := client.DoJSON(context.Background(), "PUT", c.path(), payload)
	if ctxclient.IsStatus(err, 409) {
		list, lookupErr := client.DoJSON(context.Background(), "GET", "/api/v1/tasks?q="+url.QueryEscape(c.Ticket), nil)
		var matches struct {
			Tasks []contracts.Task `json:"tasks"`
		}
		if lookupErr == nil && json.Unmarshal(list, &matches) == nil {
			var choices []string
			for _, task := range matches.Tasks {
				if strings.EqualFold(task.TicketKey, c.Ticket) {
					choices = append(choices, task.Title+" ("+task.ID+")")
				}
			}
			if len(choices) > 0 {
				return fmt.Errorf("%w; задачи с этим тикетом: %s", err, strings.Join(choices, ", "))
			}
		}
	}
	if err != nil {
		return err
	}
	var result struct {
		ID string `json:"id"`
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if c.ChangeDir != "" {
		if err = ctxclient.BindSharedTaskID(c.ChangeDir, result.ID); err != nil {
			return err
		}
	}
	fmt.Fprintln(cli.stdout(), string(raw))
	return nil
}
