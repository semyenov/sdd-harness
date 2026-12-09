package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

type AgentDiscoverCmd struct {
	Dir  string `default:"." help:"Каталог репозитория для read-only brownfield-сканирования"`
	JSON bool   `name:"json" help:"Вывести структурированный отчет в формате JSON"`
}

func (c *AgentDiscoverCmd) Run(cli *CLI) error {
	rep, err := openspec.DiscoverRepository(context.Background(), c.Dir)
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
	fmt.Fprint(cli.stdout(), openspec.FormatDiscoverMarkdown(rep))
	return nil
}
