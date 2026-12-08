package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

type InitCmd struct {
	Dir   string `default:"." help:"Каталог git-репозитория для инициализации переносимых хуков"`
	Arch  bool   `help:"Также сгенерировать стартовый openspec/architecture.yaml"`
	Force bool   `help:"Перезаписать существующий openspec/architecture.yaml"`
	JSON  bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *InitCmd) Run(cli *CLI) error {
	res, err := ctxclient.InitRepoHooks(context.Background(), ctxclient.InitRepoOptions{
		RepoDir:  c.Dir,
		WithArch: c.Arch,
		Force:    c.Force,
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
	if res.ArchPath != "" {
		fmt.Fprintf(cli.stdout(), "Создан манифест архитектуры: %s\n", res.ArchPath)
	}
	return nil
}
