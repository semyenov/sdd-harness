package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

type AgentArchCmd struct {
	Init  AgentArchInitCmd  `cmd:"" help:"Сгенерировать стартовый манифест openspec/architecture.yaml"`
	Check AgentArchCheckCmd `cmd:"" help:"Проверить openspec/architecture.yaml и C3-границы компонентов"`
}

type AgentArchInitCmd struct {
	Dir   string `default:"." help:"Каталог репозитория или worktree"`
	Force bool   `name:"force" help:"Перезаписать существующий openspec/architecture.yaml"`
	JSON  bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *AgentArchInitCmd) Run(cli *CLI) error {
	target := filepath.Join(c.Dir, openspec.ArchitectureManifestRelPath)
	if !c.Force {
		if _, err := os.Stat(target); err == nil {
			return fmt.Errorf("файл %s уже существует (используйте --force для перезаписи)", target)
		}
	}
	m, err := openspec.GenerateArchitectureManifest(context.Background(), c.Dir)
	if err != nil {
		return err
	}
	raw, err := openspec.MarshalArchitectureYAML(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("создание каталога для %s: %w", target, err)
	}
	if err := os.WriteFile(target, raw, 0o644); err != nil {
		return fmt.Errorf("запись %s: %w", target, err)
	}
	sha, err := openspec.CanonicalArchitectureSHA256(m)
	if err != nil {
		return err
	}
	if c.JSON {
		out, err := json.MarshalIndent(map[string]any{
			"path":                openspec.ArchitectureManifestRelPath,
			"repo_id":             m.RepoID,
			"kind":                m.Kind,
			"stack":               m.Stack,
			"default_branch":      m.DefaultBranch,
			"components":          len(m.Components),
			"architecture_sha256": sha,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(out))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Создан %s (repo_id=%s, kind=%s, stack=%s, branch=%s, components=%d, sha=%s)\n",
		openspec.ArchitectureManifestRelPath, m.RepoID, m.Kind, m.Stack, m.DefaultBranch, len(m.Components), shortHex(sha))
	return nil
}

type AgentArchCheckCmd struct {
	Dir  string `default:"." help:"Каталог репозитория или worktree"`
	JSON bool   `name:"json" help:"Вывести отчет проверки в формате JSON"`
}

func (c *AgentArchCheckCmd) Run(cli *CLI) error {
	rep, err := openspec.CheckArchitecture(context.Background(), c.Dir)
	if err != nil {
		return err
	}
	if c.JSON {
		out, mErr := json.MarshalIndent(rep, "", "  ")
		if mErr != nil {
			return mErr
		}
		fmt.Fprintln(cli.stdout(), string(out))
	} else {
		fmt.Fprintf(cli.stdout(), "Архитектура: %s (repo_id=%s, stack=%s)\n", rep.ManifestPath, rep.RepoID, rep.Stack)
		fmt.Fprintf(cli.stdout(), "Манифест:    valid=%v, sha=%s\n", rep.ManifestValid, shortHex(rep.ArchitectureSHA256))
		fmt.Fprintf(cli.stdout(), "C3-границы:  status=%s, checked_packages=%d, violations=%d\n", rep.C3Status, rep.CheckedPackages, len(rep.Violations))
		for _, v := range rep.Violations {
			fmt.Fprintf(cli.stderr(), "  - [%s] %s\n", v.Rule, v.Message)
		}
	}
	if rep.C3Status == openspec.C3StatusMissing {
		return errors.New("манифест openspec/architecture.yaml не найден (выполните ctx agent arch init)")
	}
	if !rep.ManifestValid || rep.C3Status == openspec.C3StatusFailed {
		return fmt.Errorf("проверка архитектуры не пройдена (нарушений: %d)", len(rep.Violations))
	}
	return nil
}
