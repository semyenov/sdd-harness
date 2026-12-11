package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type SpecCmd struct {
	List     SpecListCmd     `cmd:"" help:"Показать список спецификаций из CTX Hub"`
	Get      SpecGetCmd      `cmd:"" help:"Прочитать одну спецификацию из CTX Hub по slug"`
	Approve  SpecApproveCmd  `cmd:"" help:"Подтвердить спецификацию по точному SHA-256 и ревизии"`
	Validate SpecValidateCmd `cmd:"" help:"Строго проверить локальные файлы openspec/ (чистый Go)"`
	Lang     SpecLangCmd     `cmd:"" help:"Показать или переключить язык спецификаций в openspec/config.yaml (ru|en)"`
	Repin    SpecRepinCmd    `cmd:"" help:"Перепроверить измененную локальную спецификацию и обновить закрепленный SHA-256"`
	Archive  SpecArchiveCmd  `cmd:"" help:"Проверить и архивировать завершенное изменение OpenSpec в openspec/specs/"`
}

type SpecLangCmd struct {
	Language string `arg:"" optional:"" help:"Новый язык спецификаций (ru или en). Если не указан, выводится текущий."`
	Dir      string `default:"." help:"Корень репозитория с каталогом openspec/"`
	JSON     bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *SpecLangCmd) Run(cli *CLI) error {
	target := strings.TrimSpace(c.Language)
	if target != "" {
		if err := openspec.SetConfigLanguage(c.Dir, target); err != nil {
			return err
		}
	}
	cfg, err := openspec.LoadConfig(c.Dir)
	if err != nil {
		return err
	}
	if _, normErr := openspec.NormalizeLanguage(cfg.Language); normErr != nil {
		return normErr
	}
	effective := cfg.EffectiveLanguage()
	if c.JSON {
		raw, err := json.MarshalIndent(map[string]any{
			"language":           cfg.Language,
			"effective_language": effective,
			"updated":            target != "",
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if target != "" {
		fmt.Fprintf(cli.stdout(), "Язык спецификаций OpenSpec установлен: %s (openspec/config.yaml)\n", effective)
		return nil
	}
	if cfg.Language == "" {
		fmt.Fprintf(cli.stdout(), "Язык спецификаций OpenSpec: не задан (по умолчанию: %s)\n", effective)
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Язык спецификаций OpenSpec: %s\n", cfg.Language)
	return nil
}

type SpecValidateCmd struct {
	Dir    string `default:"." help:"Корень репозитория с каталогом openspec/"`
	Change string `help:"Необязательное имя одного изменения в openspec/changes/"`
}

func (c *SpecValidateCmd) Run(cli *CLI) error {
	var issues []openspec.Issue
	if c.Change != "" {
		issues = openspec.ValidateChange(c.Dir, c.Change)
	} else {
		issues = openspec.ValidateAllActive(c.Dir)
	}
	if len(issues) > 0 {
		for _, is := range issues {
			fmt.Fprintln(cli.stderr(), "ОШИБКА:", is.String())
		}
		return fmt.Errorf("проверка OpenSpec завершилась с ошибками (%d)", len(issues))
	}
	fmt.Fprintln(cli.stdout(), "openspec validation OK")
	return nil
}

type SpecRepinCmd struct {
	Change string `arg:"" optional:"" help:"Имя активного изменения в openspec/changes/ (по умолчанию текущее закрепленное)"`
	Dir    string `default:"." help:"Каталог worktree с .context/ и openspec/"`
}

func (c *SpecRepinCmd) Run(cli *CLI) error {
	b, prevSHA, err := ctxclient.RepinLocalSpec(c.Dir, c.Change)
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Спецификация %s переприкреплена в %s (phase=%s, sha256: %s -> %s, approved=%v)\n",
		b.SpecSlug, b.WorktreeRoot, b.Phase, shortHex(prevSHA), shortHex(b.SpecSHA256), b.SpecApproved)
	return nil
}

type SpecArchiveCmd struct {
	Change string `arg:"" help:"Имя изменения в openspec/changes/"`
	Dir    string `default:"." help:"Корень репозитория с каталогом openspec/"`
	NoSync bool   `name:"no-sync" help:"Не запускать синхронизацию источников CTX Hub после архивации"`
}

func (c *SpecArchiveCmd) Run(cli *CLI) error {
	res, err := ctxclient.ArchiveChange(context.Background(), cli.client(), ctxclient.ArchiveChangeOptions{
		WorktreeDir: c.Dir,
		ChangeName:  c.Change,
		NoSync:      c.NoSync,
	})
	if err != nil {
		return err
	}
	printArchiveResult(cli, c.Change, res)
	return nil
}

func printArchiveResult(cli *CLI, change string, res *ctxclient.ArchiveChangeResult) {
	fmt.Fprintln(cli.stdout(), "Изменение архивировано в:", res.ArchiveDir)
	if res.BindingCleared {
		fmt.Fprintf(cli.stdout(), "Очищена архивная привязка спецификации %q в .ctx/session.json (phase=spec)\n", change)
	}
	if res.SyncTriggered {
		fmt.Fprintln(cli.stdout(), "Запущена синхронизация источников CTX Hub (POST /api/v1/sources/sync)")
	} else if res.SyncError != "" {
		fmt.Fprintf(cli.stderr(), "ПРЕДУПРЕЖДЕНИЕ: архивация выполнена локально, но синхронизация CTX Hub не удалась: %s\n", res.SyncError)
	}
}

func shortHex(s string) string {
	if len(s) <= 12 {
		if s == "" {
			return "none"
		}
		return s
	}
	return s[:12]
}

type SpecListCmd struct{}

func (c *SpecListCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodGet, "/api/v1/specs", nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type SpecGetCmd struct {
	Slug string `arg:"" help:"Slug спецификации в CTX Hub"`
	JSON bool   `name:"json" help:"Вывести ответ в формате JSON"`
}

type specGetCLIOutput struct {
	*store.SpecRecord
	SpecURL string `json:"spec_url,omitempty"`
}

func canonicalSpecPath(sp *store.SpecRecord) string {
	if sp == nil {
		return "/specs"
	}
	if u := strings.TrimSpace(sp.WebURL); u != "" {
		if clean, err := contracts.ValidateCanonicalRelativePath(u); err == nil {
			return clean
		}
	}
	repoRef := strings.TrimSpace(sp.RepoName)
	if repoRef == "" {
		repoRef = strings.TrimSpace(sp.RepoID)
	}
	if repoRef != "" {
		proj := strings.ToLower(strings.TrimSpace(sp.ProjectID))
		if proj == "" {
			if idx := strings.Index(repoRef, "/"); idx > 0 {
				proj = strings.ToLower(strings.TrimSpace(repoRef[:idx]))
			}
		}
		repoSlug := contracts.DeriveRepoSlug(repoRef)
		if canon, err := contracts.URLSpec(proj, repoSlug, sp.Slug); err == nil {
			return canon
		}
	}
	if canon, err := contracts.URLGlobalSpec(sp.Slug); err == nil {
		return canon
	}
	return "/specs/" + url.PathEscape(sp.Slug)
}

func canonicalProposalPath(rec *store.ProposalRecord) string {
	if rec == nil {
		return "/proposals"
	}
	if u := strings.TrimSpace(rec.WebURL); u != "" {
		if clean, err := contracts.ValidateCanonicalRelativePath(u); err == nil {
			return clean
		}
	}
	proj := strings.ToLower(strings.TrimSpace(rec.ProjectID))
	if proj == "" && strings.Contains(rec.RepoName, "/") {
		proj = strings.ToLower(strings.TrimSpace(strings.SplitN(rec.RepoName, "/", 2)[0]))
	}
	if canon, err := contracts.URLProjectProposal(proj, rec.ID); err == nil {
		return canon
	}
	return "/proposals/" + url.PathEscape(rec.ID)
}

func (c *SpecGetCmd) Run(cli *CLI) error {
	client := cli.client()
	sp, err := client.GetSpec(context.Background(), c.Slug)
	if err != nil {
		return err
	}
	specURL, _ := buildPageURL(client.BaseURL, canonicalSpecPath(sp))
	if c.JSON {
		raw, err := json.MarshalIndent(specGetCLIOutput{
			SpecRecord: sp,
			SpecURL:    specURL,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "# %s (%s)\nСтатус: %s | Ревизия: %d | SHA-256: %s\n",
		sp.Title, sp.Slug, sp.Status, sp.Revision, shortHex(sp.CurrentSHA256))
	if specURL != "" {
		fmt.Fprintf(cli.stdout(), "Ссылка: %s\n", specURL)
	}
	fmt.Fprintf(cli.stdout(), "\n%s\n", strings.TrimSpace(sp.BodyText))
	return nil
}

type SpecApproveCmd struct {
	Slug string `arg:"" help:"Slug спецификации"`
	SHA  string `required:"" help:"Ожидаемый current_sha256"`
	Rev  int64  `required:"" help:"Ожидаемая ревизия"`
}

func (c *SpecApproveCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/specs/"+url.PathEscape(c.Slug)+"/approve", map[string]any{
		"expected_sha256":   c.SHA,
		"expected_revision": c.Rev,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type ProposalCmd struct {
	List    ProposalListCmd    `cmd:"" help:"Показать список предложений"`
	Create  ProposalCreateCmd  `cmd:"" help:"Создать командное предложение (note, decision или spec_delta) на ревью"`
	Approve ProposalApproveCmd `cmd:"" help:"Подтвердить ожидающее предложение по точному SHA-256"`
	Reject  ProposalRejectCmd  `cmd:"" help:"Отклонить ожидающее предложение по точному SHA-256"`
}

type ProposalListCmd struct {
	Status string `default:"pending" help:"Фильтр по статусу: pending, approved, rejected"`
}

func (c *ProposalListCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodGet, "/api/v1/proposals?status="+url.QueryEscape(c.Status), nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type ProposalCreateCmd struct {
	Dir      string `default:"." help:"Каталог worktree для автоподхвата task_id и SessionID"`
	Repo     string `name:"repo" help:"Явный идентификатор репозитория (по умолчанию определяется автоматически)"`
	AllRepos bool   `name:"all-repos" help:"Не привязывать запрос к текущему репозиторию"`
	TaskUUID string `name:"task-uuid" help:"UUID связанной командной задачи (если пусто, берется из .ctx/session.json)"`
	Kind     string `default:"note" enum:"note,decision,spec_delta" help:"Тип предложения: note, decision или spec_delta"`
	Title    string `required:"" help:"Краткий заголовок предложения"`
	Body     string `help:"Содержимое предложения (Markdown)"`
	BodyFile string `name:"body-file" help:"Путь к файлу с Markdown-содержимым предложения"`
	SpecID   string `name:"spec-id" help:"Опциональный идентификатор связанной спецификации"`
	JSON     bool   `name:"json" help:"Вывести созданное предложение в формате JSON"`
}

func (c *ProposalCreateCmd) Run(cli *CLI) error {
	title := strings.TrimSpace(c.Title)
	if title == "" {
		return errors.New("заголовок предложения не должен быть пустым")
	}
	body, err := resolveProposalBody(c.Body, c.BodyFile)
	if err != nil {
		return err
	}
	taskUUID := ctxclient.ResolveWorktreeTaskID(c.Dir, c.TaskUUID)
	if strings.TrimSpace(c.TaskUUID) != "" {
		parsed, pErr := uuid.Parse(taskUUID)
		if pErr != nil {
			return fmt.Errorf("некорректный --task-uuid: %w", pErr)
		}
		taskUUID = parsed.String()
	}
	client := cli.clientForDirWithRepo(c.Dir, c.Repo, c.AllRepos)
	rec, err := client.CreateProposal(context.Background(), ctxclient.CreateProposalRequest{
		TaskUUID: taskUUID,
		SpecID:   strings.TrimSpace(c.SpecID),
		RepoID:   client.RepoID,
		Kind:     contracts.ProposalKind(c.Kind),
		Title:    title,
		Body:     body,
	})
	if err != nil {
		return err
	}
	propURL, _ := buildPageURL(client.BaseURL, canonicalProposalPath(rec))
	if c.JSON {
		raw, err := json.MarshalIndent(proposalCLIOutput{
			ProposalRecord: rec,
			URL:            propURL,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Создано предложение %s (kind=%s, status=%s, sha256=%s): %s\n",
		rec.ID, rec.Kind, rec.Status, shortHex(rec.BlobSHA256), rec.Title)
	if propURL != "" {
		fmt.Fprintf(cli.stdout(), "Ссылка: %s\n", propURL)
	}
	return nil
}

type ProposalApproveCmd struct {
	ID  string `arg:"" help:"Идентификатор предложения"`
	SHA string `required:"" help:"Ожидаемый blob_sha256"`
}

func (c *ProposalApproveCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/proposals/"+url.PathEscape(c.ID)+"/approve", map[string]any{
		"expected_sha256": c.SHA,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type ProposalRejectCmd struct {
	ID     string `arg:"" help:"Идентификатор предложения"`
	SHA    string `required:"" help:"Ожидаемый blob_sha256"`
	Reason string `help:"Необязательная причина отклонения"`
}

func (c *ProposalRejectCmd) Run(cli *CLI) error {
	payload := map[string]any{
		"expected_sha256": c.SHA,
	}
	if c.Reason != "" {
		payload["reason"] = c.Reason
	}
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/proposals/"+url.PathEscape(c.ID)+"/reject", payload)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}
