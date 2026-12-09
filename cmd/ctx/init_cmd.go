package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

type InitCmd struct {
	Dir   string `default:"." help:"Каталог git-репозитория для инициализации переносимых хуков"`
	Arch  bool   `help:"Также сгенерировать стартовый openspec/architecture.yaml"`
	Local bool   `help:"Добавить хуки в .git/info/exclude, не засоряя git status"`
	Force bool   `help:"Перезаписать существующий openspec/architecture.yaml"`
	JSON  bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *InitCmd) Run(cli *CLI) error {
	res, err := ctxclient.InitRepoHooks(context.Background(), ctxclient.InitRepoOptions{
		RepoDir:   c.Dir,
		WithArch:  c.Arch,
		LocalOnly: c.Local,
		Force:     c.Force,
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
	fmt.Fprintf(cli.stdout(), "Созданы переносимые хуки:\n  - %s\n  - %s\n", res.AgyHooksPath, res.CodexHooksPath)
	if res.ExcludePath != "" {
		fmt.Fprintf(cli.stdout(), "Добавлены в локальный exclude: %s\n", res.ExcludePath)
	}
	if res.ArchPath != "" {
		fmt.Fprintf(cli.stdout(), "Создан манифест архитектуры: %s\n", res.ArchPath)
	}
	if res.DiscoveryState != nil && (res.DiscoveryState.Status == openspec.DiscoveryStatusNeedsDiscovery || res.DiscoveryState.Status == openspec.DiscoveryStatusPartial) {
		fmt.Fprintf(cli.stdout(), "\nBrownfield Context Discovery (%s):\n", res.DiscoveryState.Status)
		if len(res.DiscoveryState.MissingArtifacts) > 0 {
			fmt.Fprintf(cli.stdout(), "  Отсутствуют артефакты: %s\n", strings.Join(res.DiscoveryState.MissingArtifacts, ", "))
		}
		fmt.Fprintln(cli.stdout(), "  Рекомендуется выполнить `ctx agent discover --dir .` и пройти шаг `step-00-brownfield-discover.md` для подготовки базового контекста.")
	}
	return nil
}
