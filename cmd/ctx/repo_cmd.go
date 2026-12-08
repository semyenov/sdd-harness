package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

type AgentRepoCmd struct {
	Sync  AgentRepoSyncCmd  `cmd:"" help:"Зарегистрировать openspec/architecture.yaml текущего репозитория в ctx-serve"`
	List  AgentRepoListCmd  `cmd:"" help:"Показать список зарегистрированных репозиториев и статус дрифта контрактов"`
	Graph AgentRepoGraphCmd `cmd:"" help:"Показать C1/C2 граф зависимостей репозиториев (Mermaid или JSON)"`
}

type AgentRepoSyncCmd struct {
	Dir  string `default:"." help:"Каталог репозитория с openspec/architecture.yaml"`
	JSON bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *AgentRepoSyncCmd) Run(cli *CLI) error {
	res, err := ctxclient.SyncRepoManifest(context.Background(), cli.clientForDir(c.Dir), c.Dir)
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
	fmt.Fprintf(cli.stdout(), "Репозиторий синхронизирован: %s (kind=%s, stack=%s, branch=%s, sha=%s, deps=%d, drifted=%d)\n",
		res.Repository.RepoID, res.Repository.Kind, res.Repository.Stack, res.Repository.DefaultBranch,
		shortHex(res.Repository.ArchitectureSHA256), len(res.Dependencies), res.DriftedCount)
	for _, d := range res.Dependencies {
		if d.Drifted {
			fmt.Fprintf(cli.stderr(), "ВНИМАНИЕ: CONTRACT DRIFT -> %s (%s, pinned=%s)\n", d.ProviderRepoID, d.ContractSlug, shortHex(d.PinnedSHA256))
		}
	}
	return nil
}

type AgentRepoListCmd struct {
	JSON bool `name:"json" help:"Вывести список в формате JSON"`
}

func (c *AgentRepoListCmd) Run(cli *CLI) error {
	repos, err := cli.client().ListRepositories(context.Background())
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{"repositories": repos}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if len(repos) == 0 {
		fmt.Fprintln(cli.stdout(), "Зарегистрированных репозиториев нет (выполните `ctx agent repo sync`).")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Репозитории (%d):\n", len(repos))
	for _, r := range repos {
		drift := ""
		if r.DriftedCount > 0 {
			drift = fmt.Sprintf(", DRIFT=%d", r.DriftedCount)
		}
		fmt.Fprintf(cli.stdout(), "  - %s [%s/%s, branch=%s, deps=%d%s]\n",
			r.Repository.RepoID, r.Repository.Kind, r.Repository.Stack, r.Repository.DefaultBranch, r.DependencyCount, drift)
	}
	return nil
}

type AgentRepoGraphCmd struct {
	Mermaid bool `help:"Вывести только Mermaid-диаграмму flowchart LR"`
	JSON    bool `name:"json" help:"Вывести полный JSON графа"`
}

func (c *AgentRepoGraphCmd) Run(cli *CLI) error {
	graph, err := cli.client().GetArchitectureGraph(context.Background())
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(graph, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if c.Mermaid {
		fmt.Fprint(cli.stdout(), graph.Mermaid)
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Граф C4: узлов=%d, связей=%d, дрифт=%d\n\n%s", len(graph.Nodes), len(graph.Edges), graph.DriftedCount, graph.Mermaid)
	return nil
}
