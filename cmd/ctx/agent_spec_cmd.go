package main

import (
	"encoding/json"
	"fmt"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

type AgentSpecAuditCmd struct {
	Dir    string `default:"." help:"Корень репозитория с каталогом openspec/"`
	JSON   bool   `name:"json" help:"Вывести отчет аудита в формате JSON"`
	Strict bool   `name:"strict" help:"Завершиться с ошибкой (exit code 1), если найдены non_canonical каталоги"`
}

func (c *AgentSpecAuditCmd) Run(cli *CLI) error {
	report, err := openspec.AuditSpecs(c.Dir)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
	} else {
		fmt.Fprint(cli.stdout(), report.FormatMarkdown())
	}
	if c.Strict && report.Summary.NonCanonical > 0 {
		return fmt.Errorf("обнаружены non_canonical каталоги в openspec/specs/ (%d)", report.Summary.NonCanonical)
	}
	return nil
}
