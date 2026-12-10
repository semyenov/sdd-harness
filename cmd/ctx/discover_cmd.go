package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

type AgentDiscoverCmd struct {
	Dir            string `default:"." help:"Каталог репозитория для brownfield-сканирования"`
	JSON           bool   `name:"json" help:"Вывести структурированный отчет в формате JSON"`
	GenerateDrafts bool   `name:"generate-drafts" help:"Сгенерировать черновики openspec/architecture.yaml и AGENTS.md на основе отчета"`
	Force          bool   `name:"force" help:"Перезаписать существующие openspec/architecture.yaml и AGENTS.md при --generate-drafts"`
}

func (c *AgentDiscoverCmd) Run(cli *CLI) error {
	rep, err := openspec.DiscoverRepository(context.Background(), c.Dir)
	if err != nil {
		return err
	}
	var draftRes *openspec.DiscoverDraftResult
	if c.GenerateDrafts {
		draftRes, err = openspec.GenerateDiscoverDrafts(c.Dir, rep, openspec.DiscoverDraftOptions{
			Force: c.Force,
		})
		if err != nil {
			return err
		}
	}
	if c.JSON {
		var payload any = rep
		if draftRes != nil {
			payload = struct {
				*openspec.DiscoverReport
				Drafts *openspec.DiscoverDraftResult `json:"drafts,omitempty"`
			}{
				DiscoverReport: rep,
				Drafts:         draftRes,
			}
		}
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprint(cli.stdout(), openspec.FormatDiscoverMarkdown(rep))
	if draftRes != nil {
		if len(draftRes.Written) > 0 {
			fmt.Fprintf(cli.stdout(), "\nСгенерированы черновики: %s\n", strings.Join(draftRes.Written, ", "))
		}
		if len(draftRes.Skipped) > 0 {
			fmt.Fprintf(cli.stdout(), "Пропущены существующие файлы (используйте --force для перезаписи): %s\n", strings.Join(draftRes.Skipped, ", "))
		}
	}
	return nil
}
