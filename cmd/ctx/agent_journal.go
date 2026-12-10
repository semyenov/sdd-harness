package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// AgentLogCmd публикует однострочную неблокирующую L0-заметку (status_note) в тред текущей задачи.
type AgentLogCmd struct {
	Message        string `arg:"" optional:"" help:"Текст L0-заметки (альтернатива --body или --body-file)"`
	Dir            string `default:"." help:"Каталог worktree для автоподхвата task_id и SessionID"`
	TaskID         string `name:"task-id" aliases:"task" help:"UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Body           string `help:"Markdown-текст заметки (альтернатива позиционному аргументу)"`
	BodyFile       string `name:"body-file" help:"Путь к файлу с Markdown-текстом заметки"`
	Ref            string `help:"Необязательный идентификатор требования (например R3)"`
	Version        string `help:"Необязательная версия спецификации/задачи (например v1)"`
	Audience       string `default:"team" help:"Аудитория: team (по умолчанию) или restricted"`
	IdempotencyKey string `name:"idempotency-key" aliases:"key" help:"Необязательный ключ идемпотентности"`
	JSON           bool   `name:"json" help:"Вывести полный JSON-ответ"`
}

func (c *AgentLogCmd) Run(cli *CLI) error {
	body, err := resolveJournalBody(c.Message, c.Body, c.BodyFile)
	if err != nil {
		return err
	}
	audience := strings.ToLower(strings.TrimSpace(c.Audience))
	if audience == "" {
		audience = store.AudienceTeam
	}
	if audience != store.AudienceTeam && audience != store.AudienceRestricted {
		return fmt.Errorf("некорректный --audience %q: допустимы team или restricted", c.Audience)
	}
	rawTaskID := ctxclient.ResolveWorktreeTaskID(c.Dir, c.TaskID)
	if rawTaskID == "" {
		return fmt.Errorf("не найден task_id в %s (.ctx/session.json); укажите --task-id <uuid> или создайте worktree через ctx agent start", c.Dir)
	}
	taskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return fmt.Errorf("некорректный --task-id: %w", err)
	}

	msg, err := ctxclient.PostLiveStatusNote(context.Background(), cli.clientForDir(c.Dir), ctxclient.LiveStatusNoteOptions{
		TaskID:         taskID.String(),
		Audience:       audience,
		Body:           body,
		RequirementRef: c.Ref,
		VersionRef:     c.Version,
		IdempotencyKey: c.IdempotencyKey,
	})
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(msg, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "L0-заметка записана в задачу %s (%s).\n", shortHex(taskID.String()), shortHex(msg.ID))
	return nil
}

// AgentProposeCmd публикует командное предложение (note, decision, spec_delta) в /proposals одной командой.
type AgentProposeCmd struct {
	Title    string `arg:"" help:"Краткий заголовок предложения"`
	Kind     string `default:"note" help:"Тип предложения: note (по умолчанию), decision или spec_delta"`
	Body     string `help:"Содержимое предложения (Markdown)"`
	BodyFile string `name:"body-file" help:"Путь к файлу с Markdown-содержимым предложения"`
	Dir      string `default:"." help:"Каталог worktree для автоподхвата task_id и SessionID"`
	Repo     string `name:"repo" help:"Явный идентификатор репозитория (по умолчанию определяется автоматически)"`
	AllRepos bool   `name:"all-repos" help:"Не привязывать запрос к текущему репозиторию"`
	TaskID   string `name:"task-id" aliases:"task" help:"UUID связанной командной задачи (если пусто, берется из .ctx/session.json)"`
	SpecID   string `name:"spec-id" help:"Опциональный идентификатор связанной спецификации"`
	JSON     bool   `name:"json" help:"Вывести созданное предложение в формате JSON"`
}

func (c *AgentProposeCmd) Run(cli *CLI) error {
	title := strings.TrimSpace(c.Title)
	if title == "" {
		return errors.New("заголовок предложения не должен быть пустым")
	}
	kind := strings.ToLower(strings.TrimSpace(c.Kind))
	if kind == "" {
		kind = string(contracts.ProposalNote)
	}
	switch contracts.ProposalKind(kind) {
	case contracts.ProposalNote, contracts.ProposalDecision, contracts.ProposalSpecDelta:
	default:
		return fmt.Errorf("некорректный --kind %q: допустимы note, decision или spec_delta", c.Kind)
	}
	body, err := resolveProposalBody(c.Body, c.BodyFile)
	if err != nil {
		return err
	}
	taskID := ctxclient.ResolveWorktreeTaskID(c.Dir, c.TaskID)
	if strings.TrimSpace(c.TaskID) != "" {
		parsed, pErr := uuid.Parse(taskID)
		if pErr != nil {
			return fmt.Errorf("некорректный --task-id: %w", pErr)
		}
		taskID = parsed.String()
	}

	client := cli.clientForDirWithRepo(c.Dir, c.Repo, c.AllRepos)
	rec, err := client.CreateProposal(context.Background(), ctxclient.CreateProposalRequest{
		TaskUUID: taskID,
		SpecID:   strings.TrimSpace(c.SpecID),
		RepoID:   client.RepoID,
		Kind:     contracts.ProposalKind(kind),
		Title:    title,
		Body:     body,
	})
	if err != nil {
		return err
	}
	propURL, _ := buildPageURL(client.BaseURL, "/proposals/"+url.PathEscape(rec.ID))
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

type proposalCLIOutput struct {
	*store.ProposalRecord
	URL string `json:"url,omitempty"`
}

const maxBodyFileBytes int64 = 512 << 10

func readBoundedBodyFile(rawPath string, maxBytes int64) (string, error) {
	path := strings.TrimSpace(rawPath)
	if path == "" {
		return "", errors.New("путь --body-file не должен быть пустым")
	}
	if path == "-" {
		return "", errors.New("--body-file \"-\" (чтение из stdin) не поддерживается; передайте путь к файлу или используйте --body")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("прочитать --body-file: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("прочитать --body-file: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("--body-file %q является каталогом, ожидался файл", path)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return "", fmt.Errorf("прочитать --body-file: %w", err)
	}
	if int64(len(raw)) > maxBytes {
		return "", fmt.Errorf("размер --body-file превышает лимит %d байт", maxBytes)
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", errors.New("файл --body-file пуст")
	}
	return text, nil
}

func resolveJournalBody(positional, bodyFlag, bodyFile string) (string, error) {
	hasPos := strings.TrimSpace(positional) != ""
	hasBody := strings.TrimSpace(bodyFlag) != ""
	hasFile := strings.TrimSpace(bodyFile) != ""
	count := 0
	if hasPos {
		count++
	}
	if hasBody {
		count++
	}
	if hasFile {
		count++
	}
	if count == 0 {
		return "", errors.New("текст заметки обязателен: передайте аргумент, --body или --body-file")
	}
	if count > 1 {
		return "", errors.New("укажите только один источник текста: позиционный аргумент, --body или --body-file")
	}
	if hasFile {
		return readBoundedBodyFile(bodyFile, maxBodyFileBytes)
	}
	if hasBody {
		return strings.TrimSpace(bodyFlag), nil
	}
	return strings.TrimSpace(positional), nil
}

func resolveProposalBody(bodyFlag, bodyFile string) (string, error) {
	hasBody := strings.TrimSpace(bodyFlag) != ""
	hasFile := strings.TrimSpace(bodyFile) != ""
	if hasBody && hasFile {
		return "", errors.New("нельзя одновременно задавать --body и --body-file")
	}
	if !hasBody && !hasFile {
		return "", errors.New("содержимое предложения обязательно: укажите --body или --body-file")
	}
	if hasFile {
		return readBoundedBodyFile(bodyFile, maxBodyFileBytes)
	}
	return strings.TrimSpace(bodyFlag), nil
}

func emitPhaseStatusNoteBestEffort(cli *CLI, dir string, b *harness.SessionBinding) {
	if b == nil {
		return
	}
	ctx := context.Background()
	branch, err := ctxclient.GitCurrentBranch(ctx, dir)
	if err != nil || strings.TrimSpace(branch) == "" || branch == "HEAD" || branch == "DETACHED" {
		branch = filepath.Base(b.WorktreeRoot)
	}
	body := fmt.Sprintf("Переход worktree %s в фазу %s.", branch, b.Phase)
	if slug := strings.TrimSpace(b.SpecSlug); slug != "" {
		body = fmt.Sprintf("Переход worktree %s в фазу %s (spec=%s).", branch, b.Phase, slug)
	}
	taskID := ctxclient.ResolveWorktreeTaskID(dir, b.TaskID)
	eventKey := ctxclient.NewLifecycleEventKey("phase", taskID)
	ctxclient.EmitLifecycleStatusNoteBestEffort(ctx, cli.clientForDir(dir), dir, taskID, eventKey, body)
}

func emitChecksStatusNoteBestEffort(cli *CLI, dir string, results []contracts.CheckResult, passed bool) {
	body := ctxclient.FormatChecksStatusNote(results, passed)
	taskID := ctxclient.ResolveWorktreeTaskID(dir, "")
	eventKey := ctxclient.NewLifecycleEventKey("check", taskID)
	ctxclient.EmitLifecycleStatusNoteBestEffort(context.Background(), cli.clientForDir(dir), dir, taskID, eventKey, body)
}
