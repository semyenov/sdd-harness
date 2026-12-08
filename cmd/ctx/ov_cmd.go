package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// AgentOVCmd предоставляет агентам строго read-only диагностику OpenViking.
type AgentOVCmd struct {
	Status      OVStatusCmd      `cmd:"" default:"withargs" help:"Показать read-only статус наблюдателя OpenViking (модели, VikingDB, очередь, задачи)"`
	Consistency OVConsistencyCmd `cmd:"" help:"Проверить консистентность файловой системы и векторного индекса под viking://resources"`
	Skills      AgentOVSkillsCmd `cmd:"" help:"Read-only список и поиск скиллов OpenViking"`
}

// OVCmd предоставляет оператору диагностику и администрирование индекса OpenViking.
type OVCmd struct {
	Status      OVStatusCmd      `cmd:"" default:"withargs" help:"Показать статус наблюдателя OpenViking (модели, VikingDB, очередь, задачи)"`
	Consistency OVConsistencyCmd `cmd:"" help:"Проверить консистентность файловой системы и векторного индекса под viking://resources"`
	Reindex     OVReindexCmd     `cmd:"" help:"Запустить переиндексацию поддерева viking://resources (только admin)"`
	Skills      OVSkillsCmd      `cmd:"" help:"Управление скиллами OpenViking (list, get, update, delete)"`
}

type OVStatusCmd struct {
	Tasks bool `name:"tasks" help:"Включить список последних фоновых задач OpenViking"`
	Limit int  `default:"10" help:"Максимум отображаемых задач (1..20)"`
	JSON  bool `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *OVStatusCmd) Run(cli *CLI) error {
	st, err := cli.client().OpenVikingStatus(context.Background(), c.Tasks, c.Limit)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "OpenViking: configured=%v observer=%v healthy=%v queue_pending=%d queue_errors=%d\n",
		st.Configured, st.ObserverSupported, st.Healthy, st.QueuePending, st.QueueErrors)
	if st.ModelsOK != nil {
		fmt.Fprintf(cli.stdout(), "Models OK:  %v\n", *st.ModelsOK)
	}
	if st.VikingDBOK != nil {
		fmt.Fprintf(cli.stdout(), "VikingDB:   %v\n", *st.VikingDBOK)
	}
	if st.DegradedReason != "" {
		fmt.Fprintf(cli.stdout(), "Degraded:   %s\n", st.DegradedReason)
	}
	for _, t := range st.RecentTasks {
		line := fmt.Sprintf("  - [%s] %s (%s) %s", t.Status, t.TaskID, t.TaskType, t.ResourceID)
		if t.Error != "" {
			line += " error=" + t.Error
		}
		fmt.Fprintln(cli.stdout(), line)
	}
	return nil
}

type OVConsistencyCmd struct {
	URI  string `default:"viking://resources" help:"Целевой URI под viking://resources"`
	JSON bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *OVConsistencyCmd) Run(cli *CLI) error {
	rep, err := cli.client().OpenVikingConsistency(context.Background(), c.URI)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Consistency (%s): consistent=%v issues=%d", rep.URI, rep.Consistent, rep.IssueCount)
	if rep.Summary != "" {
		fmt.Fprintf(cli.stdout(), " summary=%s", rep.Summary)
	}
	fmt.Fprintln(cli.stdout())
	return nil
}

type OVReindexCmd struct {
	URI         string `default:"viking://resources" help:"Целевой URI под viking://resources"`
	Mode        string `help:"Режим переиндексации: full, incremental или vector"`
	Force       bool   `help:"Принудительная переиндексация"`
	NoRecursive bool   `name:"no-recursive" help:"Не обходить дочерние каталоги рекурсивно"`
	Wait        bool   `help:"Дождаться синхронного завершения"`
	JSON        bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *OVReindexCmd) Run(cli *CLI) error {
	recursive := !c.NoRecursive
	res, err := cli.client().OpenVikingReindex(context.Background(), ctxclient.OpenVikingReindexRequest{
		URI:       c.URI,
		Mode:      c.Mode,
		Force:     c.Force,
		Recursive: &recursive,
		Wait:      c.Wait,
	})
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
	fmt.Fprintf(cli.stdout(), "Reindex (%s): status=%s queued=%v", res.URI, res.Status, res.Queued)
	if res.TaskID != "" {
		fmt.Fprintf(cli.stdout(), " task_id=%s", res.TaskID)
	}
	fmt.Fprintln(cli.stdout())
	return nil
}
