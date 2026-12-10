package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/security"
	gitsource "github.com/sdd-harness/sdd-harness/internal/sources/git"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type RepoCmd struct {
	Add   RepoAddCmd        `cmd:"" help:"Зарегистрировать или обновить локальный Git-репозиторий как источник в ctx-serve"`
	List  RepoListCmd       `cmd:"" help:"Показать список зарегистрированных Git-источников"`
	Sync  RepoSyncCmd       `cmd:"" help:"Запустить синхронизацию Git-источников или --dry-run предпросмотр индексации и PII"`
	Graph AgentRepoGraphCmd `cmd:"" help:"Показать C1/C2 граф зависимостей репозиториев (Mermaid или JSON)"`
}

type RepoAddCmd struct {
	Path      string   `arg:"" optional:"" default:"." help:"Путь к локальному Git-репозиторию"`
	Name      string   `help:"Имя источника (по умолчанию базовое имя каталога)"`
	Branch    string   `default:"HEAD" help:"Ветка или git ref для индексации"`
	Allowlist []string `help:"Разрешенные пути для индексации (можно указывать несколько раз)"`
	Disabled  bool     `help:"Зарегистрировать источник в выключенном состоянии"`
	SyncNow   bool     `name:"sync-now" help:"Запустить синхронизацию сразу после регистрации"`
	DryRun    bool     `name:"dry-run" help:"Локальный read-only предпросмотр индексации, секретов и PII без записи"`
	JSON      bool     `name:"json" help:"Вывести результат в формате JSON"`
}

type RepoListCmd struct {
	Kind string `default:"git" enum:"git,all" help:"Фильтр по типу источника: git или all"`
	JSON bool   `name:"json" help:"Вывести список в формате JSON"`
}

type RepoSyncCmd struct {
	Name                string   `arg:"" optional:"" help:"Имя источника для синхронизации (по умолчанию все активные)"`
	Path                string   `help:"Локальный путь репозитория для --dry-run"`
	Branch              string   `help:"Переопределить ветку/ref для --dry-run"`
	Allowlist           []string `help:"Переопределить allowlist для --dry-run"`
	RepublishOpenViking bool     `name:"republish-openviking" help:"Пересобрать проекцию OpenViking из Postgres"`
	DryRun              bool     `name:"dry-run" help:"Локальный read-only предпросмотр индексации, секретов и PII без записи"`
	JSON                bool     `name:"json" help:"Вывести результат в формате JSON"`
}

func validateGitRepoPath(ctx context.Context, rawPath string) (string, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		p = "."
	}
	absPath, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("не удалось разрешить путь %q: %w", p, err)
	}
	cmd := exec.CommandContext(ctx, "git", "-C", absPath, "rev-parse", "--git-dir")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("путь %q не является валидным Git-репозиторием: %s", absPath, strings.TrimSpace(string(out)))
	}
	return absPath, nil
}

func runRepoDryRun(ctx context.Context, cli *CLI, cfg gitsource.Config, asJSON bool) error {
	sc, err := security.NewScanner()
	if err != nil {
		return fmt.Errorf("инициализация сканера безопасности: %w", err)
	}
	report, err := gitsource.DryRun(ctx, sc, cfg)
	if err != nil {
		return err
	}
	if asJSON {
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "DRY-RUN: %s (%s @ %s, commit %s)\n", report.RepoName, report.LocalPath, report.Branch, shortHex(report.CommitSHA))
	fmt.Fprintf(cli.stdout(), "  allowlist: %s | .ctxignore: %v\n", strings.Join(report.Allowlist, ", "), report.CtxIgnoreActive)
	fmt.Fprintf(cli.stdout(), "  итого .md: %d | к индексации: %d | исключено allowlist: %d | исключено .ctxignore: %d | заблокировано секретами: %d | файлов с PII: %d (замен: %d)\n",
		report.Summary.TotalMarkdown,
		report.Summary.IncludedCount,
		report.Summary.ExcludedAllowlistCount,
		report.Summary.ExcludedCtxIgnoreCount,
		report.Summary.BlockedSecretCount,
		report.Summary.PIIRedactedFilesCount,
		report.Summary.PIIRedactionsTotal,
	)
	if len(report.Included) > 0 {
		fmt.Fprintln(cli.stdout(), "\nК индексации:")
		for _, f := range report.Included {
			piiNote := ""
			if len(f.PIIRedactions) > 0 {
				cats := make([]string, 0, len(f.PIIRedactions))
				for k := range f.PIIRedactions {
					cats = append(cats, k)
				}
				sort.Strings(cats)
				parts := make([]string, 0, len(cats))
				for _, k := range cats {
					parts = append(parts, fmt.Sprintf("%s=%d", k, f.PIIRedactions[k]))
				}
				piiNote = fmt.Sprintf(" [PII: %s]", strings.Join(parts, ", "))
			}
			fmt.Fprintf(cli.stdout(), "  + %s -> %s%s\n", f.Path, f.VikingURI, piiNote)
		}
	}
	if len(report.ExcludedByCtxIgnore) > 0 {
		fmt.Fprintln(cli.stdout(), "\nИсключено .ctxignore:")
		for _, p := range report.ExcludedByCtxIgnore {
			fmt.Fprintf(cli.stdout(), "  - %s\n", p)
		}
	}
	if len(report.ExcludedByAllowlist) > 0 {
		fmt.Fprintln(cli.stdout(), "\nИсключено allowlist:")
		for _, p := range report.ExcludedByAllowlist {
			fmt.Fprintf(cli.stdout(), "  - %s\n", p)
		}
	}
	if len(report.BlockedSecrets) > 0 {
		fmt.Fprintln(cli.stdout(), "\nЗаблокировано секретами (fail-closed):")
		for _, b := range report.BlockedSecrets {
			rules := make([]string, 0, len(b.Findings))
			for _, f := range b.Findings {
				if f.Line > 0 {
					rules = append(rules, fmt.Sprintf("%s:L%d", f.RuleID, f.Line))
				} else {
					rules = append(rules, f.RuleID)
				}
			}
			fmt.Fprintf(cli.stdout(), "  ! %s (%s)\n", b.Path, strings.Join(rules, ", "))
		}
	}
	return nil
}

func (c *RepoAddCmd) Run(cli *CLI) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	absPath, err := validateGitRepoPath(ctx, c.Path)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = filepath.Base(absPath)
	}
	branch := strings.TrimSpace(c.Branch)
	if branch == "" {
		branch = "HEAD"
	}
	allowlist := c.Allowlist
	if len(allowlist) == 0 {
		allowlist = append([]string(nil), gitsource.DefaultAllowlist...)
	}

	if c.DryRun {
		return runRepoDryRun(ctx, cli, gitsource.Config{
			RepoName:  name,
			LocalPath: absPath,
			Branch:    branch,
			Allowlist: allowlist,
		}, c.JSON)
	}

	enabled := !c.Disabled
	req := ctxclient.UpsertSourceRequest{
		Name: name,
		Kind: "git",
		Config: map[string]any{
			"repo_name":  name,
			"local_path": absPath,
			"branch":     branch,
			"allowlist":  allowlist,
		},
		Enabled: &enabled,
		SyncNow: c.SyncNow,
	}
	saved, err := cli.client().UpsertSource(ctx, req)
	if err != nil {
		if strings.Contains(err.Error(), "403") {
			return fmt.Errorf("отказано в доступе: для регистрации Git-источника требуются права администратора (%w)", err)
		}
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(saved, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Git-источник зарегистрирован: %s (path=%s, branch=%s, enabled=%v, sync_now=%v)\n",
		saved.Name, absPath, branch, saved.Enabled, c.SyncNow)
	return nil
}

func (c *RepoListCmd) Run(cli *CLI) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	allSources, err := cli.client().ListSources(ctx)
	if err != nil {
		return err
	}
	filtered := make([]store.Source, 0, len(allSources))
	for _, s := range allSources {
		if c.Kind == "git" && s.Kind != "git" {
			continue
		}
		filtered = append(filtered, s)
	}
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{"sources": filtered}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if len(filtered) == 0 {
		fmt.Fprintln(cli.stdout(), "Зарегистрированных источников нет (выполните `ctx repo add <path>`).")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Источники (%d):\n", len(filtered))
	for _, s := range filtered {
		status := "enabled"
		if !s.Enabled {
			status = "disabled"
		}
		localPath, _ := s.Config["local_path"].(string)
		branch, _ := s.Config["branch"].(string)
		if branch == "" {
			branch = "HEAD"
		}
		synced := "never"
		if s.LastSyncedAt != nil {
			synced = s.LastSyncedAt.Format(time.RFC3339)
		}
		errNote := ""
		if strings.TrimSpace(s.LastError) != "" {
			errNote = fmt.Sprintf(", error=%q", s.LastError)
		}
		fmt.Fprintf(cli.stdout(), "  - %s [%s, %s, path=%s, branch=%s, synced=%s%s]\n",
			s.Name, s.Kind, status, localPath, branch, synced, errNote)
	}
	return nil
}

func (c *RepoSyncCmd) Run(cli *CLI) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if c.DryRun {
		cfg := gitsource.Config{
			RepoName:  strings.TrimSpace(c.Name),
			LocalPath: strings.TrimSpace(c.Path),
			Branch:    strings.TrimSpace(c.Branch),
			Allowlist: c.Allowlist,
		}
		if cfg.LocalPath == "" && cfg.RepoName != "" {
			srcs, err := cli.client().ListSources(ctx)
			if err != nil {
				return err
			}
			found := false
			for _, s := range srcs {
				if s.Name == cfg.RepoName {
					if lp, ok := s.Config["local_path"].(string); ok {
						cfg.LocalPath = lp
					}
					if cfg.Branch == "" {
						if br, ok := s.Config["branch"].(string); ok {
							cfg.Branch = br
						}
					}
					if len(cfg.Allowlist) == 0 {
						if rawAL, ok := s.Config["allowlist"].([]any); ok {
							for _, item := range rawAL {
								if str, ok := item.(string); ok {
									cfg.Allowlist = append(cfg.Allowlist, str)
								}
							}
						}
					}
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("источник %q не найден в ctx-serve", cfg.RepoName)
			}
		}
		absPath, err := validateGitRepoPath(ctx, cfg.LocalPath)
		if err != nil {
			return err
		}
		cfg.LocalPath = absPath
		return runRepoDryRun(ctx, cli, cfg, c.JSON)
	}

	res, err := cli.client().SyncSources(ctx, ctxclient.SyncSourcesRequest{
		SourceName:          strings.TrimSpace(c.Name),
		RepublishOpenViking: c.RepublishOpenViking,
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
	target := strings.TrimSpace(c.Name)
	if target == "" {
		target = "все активные источники"
	}
	fmt.Fprintf(cli.stdout(), "Синхронизация запущена: %s (queued=%v, republished=%d)\n", target, res.Queued, res.Republished)
	return nil
}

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
