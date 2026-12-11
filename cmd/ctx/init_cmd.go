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
	Dir       string   `default:"." help:"Каталог git-репозитория для инициализации"`
	Base      string   `help:"Явно задать базовую ветку для openspec/config.yaml (по умолчанию автоопределение)"`
	Lang      string   `name:"lang" aliases:"language" help:"Язык спецификаций OpenSpec для openspec/config.yaml (ru или en)"`
	Arch      bool     `default:"true" negatable:"" help:"Сгенерировать стартовый openspec/architecture.yaml (отключить: --no-arch)"`
	Gitignore bool     `default:"true" negatable:"" help:"Добавить .env и .worktrees/ в .gitignore (отключить: --no-gitignore)"`
	Local     bool     `help:"Локальный режим: писать исключения в .git/info/exclude, не трогая .gitignore"`
	Force     bool     `help:"Перезаписать существующие openspec/config.yaml и openspec/architecture.yaml"`
	DryRun    bool     `name:"dry-run" help:"Read-only предпросмотр планируемых изменений, индексации и аудита без записи"`
	Register  bool     `help:"Зарегистрировать репозиторий как Git-источник в ctx-serve"`
	Name      string   `help:"Имя Git-источника при --register (по умолчанию имя каталога репозитория)"`
	Allowlist []string `help:"Allowlist путей для индексации при --register / --dry-run"`
	SyncNow   bool     `name:"sync-now" help:"Запустить синхронизацию источника сразу после --register"`
	JSON      bool     `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *InitCmd) Run(cli *CLI) error {
	var client *ctxclient.Client
	if c.Register && !c.DryRun {
		client = cli.client()
	}

	res, err := ctxclient.InitRepoHooks(context.Background(), ctxclient.InitRepoOptions{
		RepoDir:       c.Dir,
		BaseBranch:    c.Base,
		Language:      c.Lang,
		WithArch:      c.Arch,
		SkipArch:      !c.Arch,
		SkipGitignore: !c.Gitignore,
		LocalOnly:     c.Local,
		Force:         c.Force,
		DryRun:        c.DryRun,
		Register:      c.Register,
		SourceName:    c.Name,
		Allowlist:     c.Allowlist,
		SyncNow:       c.SyncNow,
		Client:        client,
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

	mode := "Инициализация"
	if res.DryRun {
		mode = "DRY-RUN инициализации"
	}
	langPart := ""
	if res.Language != "" {
		langPart = ", language=" + res.Language
	}
	fmt.Fprintf(cli.stdout(), "%s репозитория: %s (base_branch=%s%s)\n", mode, res.RepoRoot, res.BaseBranch, langPart)
	for _, st := range res.Steps {
		line := fmt.Sprintf("  [%s] %s", st.Status, st.Name)
		if st.Detail != "" {
			line += " -- " + st.Detail
		}
		fmt.Fprintln(cli.stdout(), line)
	}
	if res.Brownfield != nil {
		fmt.Fprintf(cli.stdout(), "\nPre-flight аудит (brownfield): OK=%d, WARN=%d, FAIL=%d\n",
			res.Brownfield.Counts.OK, res.Brownfield.Counts.Warn, res.Brownfield.Counts.Fail)
		for _, ch := range res.Brownfield.Checks {
			if ch.Status != ctxclient.DoctorStatusOK {
				fmt.Fprintf(cli.stdout(), "  [%s] %s: %s\n", strings.ToUpper(ch.Status), ch.Name, ch.Summary)
			}
		}
	}
	if res.DiscoveryState != nil && (res.DiscoveryState.Status == openspec.DiscoveryStatusNeedsDiscovery || res.DiscoveryState.Status == openspec.DiscoveryStatusPartial) {
		fmt.Fprintf(cli.stdout(), "\nBrownfield Context Discovery (%s):\n", res.DiscoveryState.Status)
		if len(res.DiscoveryState.MissingArtifacts) > 0 {
			fmt.Fprintf(cli.stdout(), "  Отсутствуют артефакты: %s\n", strings.Join(res.DiscoveryState.MissingArtifacts, ", "))
		}
		fmt.Fprintln(cli.stdout(), "  Дальше: выполните `ctx agent discover --dir .` и пройдите шаг `step-00-brownfield-discover.md`, чтобы собрать базовый контекст.")
	}
	return nil
}
