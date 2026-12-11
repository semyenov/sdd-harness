package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type AgentPageCmd struct {
	Create AgentPageCreateCmd `cmd:"" help:"Опубликовать одноразовую страницу действия и получить прямую ссылку"`
	Get    AgentPageGetCmd    `cmd:"" help:"Прочитать страницу действия и записанный выбор человека"`
	List   AgentPageListCmd   `cmd:"" help:"Показать список опубликованных страниц действий"`
	Wait   AgentPageWaitCmd   `cmd:"" help:"Дождаться ответа человека по странице через SSE и вывести JSON результата"`
	Close  AgentPageCloseCmd  `cmd:"" help:"Закрыть неактуальную открытую страницу действия без подделки ответа человека"`
}

type AgentPageCreateCmd struct {
	Input      string   `help:"JSON-описание страницы одной строкой"`
	InputFile  string   `name:"input-file" help:"Путь к JSON-файлу с описанием страницы (удобно для многострочного Markdown)"`
	Title      string   `help:"Заголовок страницы"`
	Subtitle   string   `help:"Подзаголовок страницы"`
	Body       string   `help:"Markdown-содержимое страницы"`
	Mode       string   `help:"Режим выбора: single, multi или confirm"`
	Option     []string `help:"Вариант выбора в формате id:label[:description[:style]] (можно повторять)"`
	TaskID     string   `name:"task-id" aliases:"task" help:"Необязательный UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Dir        string   `default:"." help:"Каталог worktree для авто-подхвата task_id из .ctx/session.json"`
	Repo       string   `name:"repo" help:"Явный идентификатор репозитория (по умолчанию определяется автоматически)"`
	AllRepos   bool     `name:"all-repos" help:"Не привязывать запрос к текущему репозиторию"`
	To         string   `help:"Необязательный ID адресата"`
	Ref        string   `help:"Необязательный идентификатор требования (например R3)"`
	Version    string   `help:"Необязательная версия спецификации/задачи (например v1)"`
	Capability string   `help:"Необязательное имя capability для автоподбора адресата (MAINTAINERS)"`
	Audience   string   `help:"Аудитория: team или restricted"`
	Gate       string   `help:"Уровень гейта: L1 (уточнение), L2 (чекпоинт, по умолчанию) или L3 (эскалация)"`
	Parent     string   `help:"Необязательный UUID родительского сообщения треда"`
	Key        string   `help:"Ключ идемпотентности (idempotency_key)"`
	NoComment  bool     `name:"no-comment" help:"Отключить поле комментария на странице"`
}

type actionPageCreatePayload struct {
	IdempotencyKey   string                   `json:"idempotency_key,omitempty"`
	TaskID           string                   `json:"task_id,omitempty"`
	RecipientActorID string                   `json:"recipient_actor_id,omitempty"`
	Audience         string                   `json:"audience,omitempty"`
	GateLevel        string                   `json:"gate_level,omitempty"`
	RequirementRef   string                   `json:"requirement_ref,omitempty"`
	VersionRef       string                   `json:"version_ref,omitempty"`
	Capability       string                   `json:"capability,omitempty"`
	ParentMessageID  string                   `json:"parent_message_id,omitempty"`
	Title            string                   `json:"title"`
	Subtitle         string                   `json:"subtitle,omitempty"`
	BodyMarkdown     string                   `json:"body_markdown"`
	Mode             string                   `json:"mode"`
	Options          []store.ActionPageOption `json:"options"`
	Sources          []store.SourceReference  `json:"sources,omitempty"`
	AllowComment     *bool                    `json:"allow_comment,omitempty"`
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func (c *AgentPageCreateCmd) Run(cli *CLI) error {
	hasFile := strings.TrimSpace(c.InputFile) != ""
	hasJSON := strings.TrimSpace(c.Input) != ""
	if hasFile && hasJSON {
		return errors.New("нельзя одновременно задавать --input и --input-file")
	}

	var payload actionPageCreatePayload
	switch {
	case hasFile:
		raw, err := os.ReadFile(c.InputFile)
		if err != nil {
			return fmt.Errorf("прочитать --input-file: %w", err)
		}
		if err := decodeStrictJSON(raw, &payload); err != nil {
			return fmt.Errorf("разобрать JSON из --input-file: %w", err)
		}
	case hasJSON:
		if err := decodeStrictJSON([]byte(c.Input), &payload); err != nil {
			return fmt.Errorf("разобрать JSON из --input: %w", err)
		}
	default:
		opts, err := parseOptionFlags(c.Option)
		if err != nil {
			return err
		}
		allow := !c.NoComment
		payload = actionPageCreatePayload{
			IdempotencyKey: strings.TrimSpace(c.Key),
			TaskID:         strings.TrimSpace(c.TaskID),
			Title:          strings.TrimSpace(c.Title),
			Subtitle:       strings.TrimSpace(c.Subtitle),
			BodyMarkdown:   c.Body,
			Mode:           strings.TrimSpace(c.Mode),
			Options:        opts,
			AllowComment:   &allow,
		}
	}

	if strings.TrimSpace(c.Key) != "" {
		payload.IdempotencyKey = strings.TrimSpace(c.Key)
	}
	if strings.TrimSpace(c.TaskID) != "" {
		payload.TaskID = strings.TrimSpace(c.TaskID)
	}
	if strings.TrimSpace(payload.TaskID) == "" {
		if autoID := resolveWorktreeTaskID("", c.Dir); autoID != "" {
			payload.TaskID = autoID
		}
	}
	if strings.TrimSpace(c.To) != "" {
		payload.RecipientActorID = strings.TrimSpace(c.To)
	}
	if strings.TrimSpace(c.Ref) != "" {
		payload.RequirementRef = strings.TrimSpace(c.Ref)
	}
	if strings.TrimSpace(c.Version) != "" {
		payload.VersionRef = strings.TrimSpace(c.Version)
	}
	if strings.TrimSpace(c.Capability) != "" {
		payload.Capability = strings.TrimSpace(c.Capability)
	}
	if strings.TrimSpace(c.Audience) != "" {
		payload.Audience = strings.TrimSpace(c.Audience)
	}
	if strings.TrimSpace(c.Gate) != "" {
		payload.GateLevel = c.Gate
	}
	if strings.TrimSpace(payload.GateLevel) == "" {
		payload.GateLevel = store.GateLevelL2
	} else {
		g := strings.ToUpper(strings.TrimSpace(payload.GateLevel))
		if g != store.GateLevelL1 && g != store.GateLevelL2 && g != store.GateLevelL3 {
			return fmt.Errorf("некорректный gate_level %q: допустимы L1, L2 или L3", payload.GateLevel)
		}
		payload.GateLevel = g
	}
	if strings.TrimSpace(c.Parent) != "" {
		payload.ParentMessageID = strings.TrimSpace(c.Parent)
	}
	if strings.TrimSpace(c.Mode) != "" {
		payload.Mode = strings.TrimSpace(c.Mode)
	}
	if c.NoComment {
		allow := false
		payload.AllowComment = &allow
	}
	if payload.Mode == "" {
		payload.Mode = store.ActionPageModeSingle
	}

	client := cli.clientForDirWithRepo(c.Dir, c.Repo, c.AllRepos)
	raw, err := client.DoJSON(context.Background(), "POST", "/api/v1/pages", payload)
	if err != nil {
		return err
	}
	var resp struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
		PageURL  string           `json:"page_url"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	effPath := effectiveActionPagePath(resp.PagePath, resp.Page.WebURL, resp.PageURL, resp.Page.ID)
	pageURL, err := buildPageURL(client.BaseURL, effPath)
	if err != nil {
		return err
	}
	out := struct {
		ID            string `json:"id"`
		GateLevel     string `json:"gate_level"`
		ContentSHA256 string `json:"content_sha256"`
		Status        string `json:"status"`
		PagePath      string `json:"page_path"`
		PageURL       string `json:"page_url"`
	}{
		ID:            resp.Page.ID,
		GateLevel:     resp.Page.GateLevel,
		ContentSHA256: resp.Page.ContentSHA256,
		Status:        resp.Page.Status,
		PagePath:      effPath,
		PageURL:       pageURL,
	}
	if err := json.NewEncoder(cli.stdout()).Encode(out); err != nil {
		return err
	}
	if strings.TrimSpace(resp.Page.ID) != "" {
		fmt.Fprintf(cli.stderr(), "Next: ctx agent page wait --id %s --timeout 2h\n", resp.Page.ID)
	}
	return nil
}

type AgentPageGetCmd struct {
	ID string `required:"" help:"UUID страницы действия"`
}

type actionPageEnvelope struct {
	Page     store.ActionPage `json:"page"`
	PagePath string           `json:"page_path"`
	PageURL  string           `json:"page_url"`
}

func fetchActionPageEnvelope(ctx context.Context, client *ctxclient.Client, id string) (actionPageEnvelope, error) {
	raw, err := client.DoJSON(ctx, "GET", "/api/v1/pages/"+url.PathEscape(id), nil)
	if err != nil {
		return actionPageEnvelope{}, err
	}
	var resp struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
		PageURL  string           `json:"page_url"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return actionPageEnvelope{}, err
	}
	effPath := effectiveActionPagePath(resp.PagePath, resp.Page.WebURL, resp.PageURL, resp.Page.ID)
	pageURL, err := buildPageURL(client.BaseURL, effPath)
	if err != nil {
		return actionPageEnvelope{}, err
	}
	return actionPageEnvelope{
		Page:     resp.Page,
		PagePath: effPath,
		PageURL:  pageURL,
	}, nil
}

func (c *AgentPageGetCmd) Run(cli *CLI) error {
	id, err := uuid.Parse(strings.TrimSpace(c.ID))
	if err != nil {
		return fmt.Errorf("некорректный UUID страницы: %w", err)
	}
	out, err := fetchActionPageEnvelope(context.Background(), cli.client(), id.String())
	if err != nil {
		return err
	}
	return json.NewEncoder(cli.stdout()).Encode(out)
}

type AgentPageWaitCmd struct {
	ID      string        `required:"" help:"UUID страницы действия"`
	Timeout time.Duration `default:"2h" help:"Максимальное время ожидания ответа (0 -- ждать без ограничения до ответа/закрытия)"`
	Full    bool          `name:"full" help:"Включить полный body_markdown страницы в JSON-ответ (по умолчанию опускается для экономии контекста)"`
}

func formatPageWaitEnvelope(env actionPageEnvelope, full bool) actionPageEnvelope {
	if !full {
		env.Page.BodyMarkdown = ""
	}
	return env
}

func isActionPageTerminalStatus(status string) bool {
	return status == store.ActionPageStatusAnswered || status == store.ActionPageStatusClosed
}

// resolveWorktreeTaskID возвращает явный task_id либо авто-подхватывает валидный UUID задачи
// из .ctx/session.json (с fallback на openspec/changes/<slug>/.task-id), поднимаясь от целевого
// каталога к корню worktree/репозитория.
func resolveWorktreeTaskID(explicit, dir string) string {
	if id := strings.TrimSpace(explicit); id != "" {
		return id
	}
	target := strings.TrimSpace(dir)
	if target == "" {
		target = "."
	}
	absDir, err := filepath.Abs(target)
	if err != nil {
		absDir = target
	}
	parseValidUUID := func(raw string) string {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return ""
		}
		if parsed, pErr := uuid.Parse(trimmed); pErr == nil {
			return parsed.String()
		}
		return ""
	}

	cur := absDir
	for {
		if b, loadErr := ctxclient.LoadSessionBinding(cur); loadErr == nil && b != nil {
			if valid := parseValidUUID(b.TaskID); valid != "" {
				return valid
			}
			root := strings.TrimSpace(b.WorktreeRoot)
			if root == "" {
				root = cur
			}
			if slug := strings.TrimSpace(b.SpecSlug); slug != "" {
				if raw, rErr := os.ReadFile(filepath.Join(root, "openspec", "changes", slug, ".task-id")); rErr == nil {
					if valid := parseValidUUID(string(raw)); valid != "" {
						return valid
					}
				}
			}
		}
		// Fallback: если есть единственное активное изменение OpenSpec с валидным .task-id.
		if entries, rErr := os.ReadDir(filepath.Join(cur, "openspec", "changes")); rErr == nil {
			var found string
			multiple := false
			for _, e := range entries {
				if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				if raw, fErr := os.ReadFile(filepath.Join(cur, "openspec", "changes", e.Name(), ".task-id")); fErr == nil {
					if valid := parseValidUUID(string(raw)); valid != "" {
						if found != "" && found != valid {
							multiple = true
							break
						}
						found = valid
					}
				}
			}
			if found != "" && !multiple {
				return found
			}
		}
		// Не выходим за пределы git-корня worktree/репозитория.
		if _, gErr := os.Stat(filepath.Join(cur, ".git")); gErr == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func (c *AgentPageWaitCmd) Run(cli *CLI) error {
	id, err := uuid.Parse(strings.TrimSpace(c.ID))
	if err != nil {
		return fmt.Errorf("некорректный UUID страницы: %w", err)
	}
	if c.Timeout < 0 {
		return errors.New("флаг --timeout не может быть отрицательным")
	}

	client := cli.client()
	sigCtx, stopSig := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSig()
	var waitCtx context.Context
	var cancel context.CancelFunc
	if c.Timeout == 0 {
		waitCtx, cancel = context.WithCancel(sigCtx)
	} else {
		waitCtx, cancel = context.WithTimeout(sigCtx, c.Timeout)
	}
	defer cancel()

	// 1. Быстрая проверка: страница могла быть уже отвечена или закрыта до старта ожидания.
	env, err := fetchActionPageEnvelope(waitCtx, client, id.String())
	if err != nil {
		return err
	}
	if isActionPageTerminalStatus(env.Page.Status) {
		return json.NewEncoder(cli.stdout()).Encode(formatPageWaitEnvelope(env, c.Full))
	}

	var (
		mu          sync.Mutex
		answered    *actionPageEnvelope
		terminalErr error
	)
	checkAnswered := func() {
		for range 3 {
			if waitCtx.Err() != nil {
				return
			}
			checkCtx, checkCancel := context.WithTimeout(waitCtx, 5*time.Second)
			curr, err := fetchActionPageEnvelope(checkCtx, client, id.String())
			checkCancel()
			if err == nil {
				if isActionPageTerminalStatus(curr.Page.Status) {
					mu.Lock()
					if answered == nil {
						cp := curr
						answered = &cp
					}
					mu.Unlock()
					cancel()
				}
				return
			}
			if ctxclient.IsStatus(err, 401) || ctxclient.IsStatus(err, 403) || ctxclient.IsStatus(err, 404) {
				mu.Lock()
				if terminalErr == nil {
					terminalErr = err
				}
				mu.Unlock()
				cancel()
				return
			}
			timer := time.NewTimer(200 * time.Millisecond)
			select {
			case <-waitCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}

	// Периодически перепроверяем статус (на случай закрытия страницы без SSE-пробуждения).
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-waitCtx.Done():
				return
			case <-ticker.C:
				checkAnswered()
			}
		}
	}()

	// 2. Слушаем SSE recovery.v1 и перепроверяем статус на каждом подключении/переподключении.
	client.StreamEvents(waitCtx, ctxclient.SSEOptions{
		InitialBackoff: 150 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		OnState: func(st ctxclient.SSEState, stErr error) {
			if st == ctxclient.SSEConnected {
				checkAnswered()
			} else if st == ctxclient.SSEDisconnected && stErr != nil {
				mu.Lock()
				if terminalErr == nil {
					terminalErr = stErr
				}
				mu.Unlock()
				cancel()
			}
		},
		OnEvent: func(ev contracts.Event) {
			if ev.Kind == contracts.EventActionPageResponded && strings.EqualFold(strings.TrimSpace(ev.EntityID), id.String()) {
				checkAnswered()
			}
		},
	})
	<-pollDone

	mu.Lock()
	res := answered
	tErr := terminalErr
	mu.Unlock()
	if res != nil {
		return json.NewEncoder(cli.stdout()).Encode(formatPageWaitEnvelope(*res, c.Full))
	}
	if tErr != nil {
		return tErr
	}

	// Финальная проверка на границе таймаута.
	finalCtx, finalCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer finalCancel()
	if curr, err := fetchActionPageEnvelope(finalCtx, client, id.String()); err == nil && isActionPageTerminalStatus(curr.Page.Status) {
		return json.NewEncoder(cli.stdout()).Encode(curr)
	}
	if c.Timeout == 0 {
		return fmt.Errorf("ожидание ответа по странице %s прервано", id.String())
	}
	return fmt.Errorf("таймаут ожидания ответа по странице %s (%s)", id.String(), c.Timeout)
}

type AgentPageCloseCmd struct {
	ID     string `required:"" help:"UUID открытой страницы действия"`
	Reason string `help:"Краткая причина закрытия (например Подтверждено в чате)"`
}

func (c *AgentPageCloseCmd) Run(cli *CLI) error {
	id, err := uuid.Parse(strings.TrimSpace(c.ID))
	if err != nil {
		return fmt.Errorf("некорректный UUID страницы: %w", err)
	}
	client := cli.client()
	raw, err := client.DoJSON(context.Background(), "POST", "/api/v1/pages/"+url.PathEscape(id.String())+"/close", map[string]any{
		"reason": strings.TrimSpace(c.Reason),
	})
	if err != nil {
		return err
	}
	var resp struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
		PageURL  string           `json:"page_url"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	effPath := effectiveActionPagePath(resp.PagePath, resp.Page.WebURL, resp.PageURL, resp.Page.ID)
	pageURL, err := buildPageURL(client.BaseURL, effPath)
	if err != nil {
		return err
	}
	return json.NewEncoder(cli.stdout()).Encode(map[string]any{
		"id":           resp.Page.ID,
		"status":       resp.Page.Status,
		"closed_by":    resp.Page.ClosedBy,
		"close_reason": resp.Page.CloseReason,
		"page_path":    effPath,
		"page_url":     pageURL,
	})
}

type AgentPageListCmd struct {
	TaskID string `name:"task-id" help:"Фильтр по UUID командной задачи"`
	Status string `help:"Фильтр по статусу: open, answered или closed"`
	Gate   string `help:"Фильтр по уровню гейта: L1, L2 или L3"`
	Limit  int    `default:"20" help:"Максимальное число записей"`
}

func (c *AgentPageListCmd) Run(cli *CLI) error {
	if c.Limit < 0 {
		return errors.New("флаг --limit не может быть отрицательным")
	}
	q := url.Values{}
	if taskID := strings.TrimSpace(c.TaskID); taskID != "" {
		parsed, err := uuid.Parse(taskID)
		if err != nil {
			return fmt.Errorf("некорректный UUID задачи в --task-id: %w", err)
		}
		q.Set("task_id", parsed.String())
	}
	if status := strings.TrimSpace(c.Status); status != "" {
		q.Set("status", status)
	}
	if gate := strings.ToUpper(strings.TrimSpace(c.Gate)); gate != "" {
		if gate != store.GateLevelL1 && gate != store.GateLevelL2 && gate != store.GateLevelL3 {
			return fmt.Errorf("некорректный --gate %q: допустимы L1, L2 или L3", c.Gate)
		}
		q.Set("gate_level", gate)
	}
	if c.Limit > 0 {
		q.Set("limit", strconv.Itoa(c.Limit))
	}
	path := "/api/v1/pages"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	client := cli.client()
	raw, err := client.DoJSON(context.Background(), "GET", path, nil)
	if err != nil {
		return err
	}
	var resp struct {
		Pages []store.ActionPage `json:"pages"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	type listedPage struct {
		store.ActionPage
		PageURL string `json:"page_url"`
	}
	items := make([]listedPage, 0, len(resp.Pages))
	for _, p := range resp.Pages {
		pagePath := strings.TrimSpace(p.WebURL)
		if pagePath == "" {
			pagePath = "/pages/" + p.ID
		}
		u, err := buildPageURL(client.BaseURL, pagePath)
		if err != nil {
			return err
		}
		items = append(items, listedPage{ActionPage: p, PageURL: u})
	}
	return json.NewEncoder(cli.stdout()).Encode(map[string]any{"pages": items})
}

func parseOptionFlags(rawOpts []string) ([]store.ActionPageOption, error) {
	if len(rawOpts) == 0 {
		return nil, errors.New("укажите хотя бы один вариант --option id:label[:description[:style]] или используйте --input/--input-file")
	}
	out := make([]store.ActionPageOption, 0, len(rawOpts))
	for _, item := range rawOpts {
		parts := strings.SplitN(item, ":", 3)
		if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return nil, fmt.Errorf("некорректный формат --option %q: ожидается id:label[:description[:style]]", item)
		}
		opt := store.ActionPageOption{
			ID:    strings.TrimSpace(parts[0]),
			Label: strings.TrimSpace(parts[1]),
		}
		if len(parts) == 3 {
			rest := parts[2]
			// Выделяем стиль только если последний сегмент после ':' является известным стилем.
			if idx := strings.LastIndex(rest, ":"); idx >= 0 {
				candidate := strings.TrimSpace(rest[idx+1:])
				switch candidate {
				case "primary", "secondary", "danger":
					opt.Style = candidate
					rest = rest[:idx]
				}
			}
			opt.Description = strings.TrimSpace(rest)
		}
		out = append(out, opt)
	}
	return out, nil
}

func effectiveActionPagePath(pagePath, pageWebURL, legacyPageURL, pageID string) string {
	for _, candidate := range []string{pagePath, pageWebURL, legacyPageURL} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	if id := strings.TrimSpace(pageID); id != "" {
		return "/pages/" + url.PathEscape(id)
	}
	return ""
}

func buildPageURL(baseURL, pagePath string) (string, error) {
	if strings.TrimSpace(baseURL) == "" {
		return "", fmt.Errorf("некорректный базовый URL CTX Hub: %q", baseURL)
	}
	rawPath := strings.TrimSpace(pagePath)
	if rawPath != "" && !strings.HasPrefix(rawPath, "/") && !strings.Contains(rawPath, "://") && !strings.Contains(rawPath, ":") {
		rawPath = "/" + rawPath
	}
	u, err := contracts.JoinBaseURL(baseURL, rawPath)
	if err != nil {
		return "", fmt.Errorf("некорректный URL CTX Hub (%q, %q): %w", baseURL, pagePath, err)
	}
	return u, nil
}
