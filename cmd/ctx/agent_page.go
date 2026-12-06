package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type AgentPageCmd struct {
	Create AgentPageCreateCmd `cmd:"" help:"Опубликовать одноразовую страницу действия и получить прямую ссылку"`
	Get    AgentPageGetCmd    `cmd:"" help:"Прочитать страницу действия и записанный выбор человека"`
	List   AgentPageListCmd   `cmd:"" help:"Показать список опубликованных страниц действий"`
}

type AgentPageCreateCmd struct {
	Input     string   `help:"JSON-описание страницы одной строкой"`
	InputFile string   `name:"input-file" help:"Путь к JSON-файлу с описанием страницы (удобно для многострочного Markdown)"`
	Title     string   `help:"Заголовок страницы"`
	Subtitle  string   `help:"Подзаголовок страницы"`
	Body      string   `help:"Markdown-содержимое страницы"`
	Mode      string   `help:"Режим выбора: single, multi или confirm"`
	Option    []string `help:"Вариант выбора в формате id:label[:description[:style]] (можно повторять)"`
	TaskID    string   `name:"task-id" help:"Необязательный UUID командной задачи"`
	Key       string   `help:"Ключ идемпотентности (idempotency_key)"`
	NoComment bool     `name:"no-comment" help:"Отключить поле комментария на странице"`
}

type actionPageCreatePayload struct {
	IdempotencyKey string                   `json:"idempotency_key,omitempty"`
	TaskID         string                   `json:"task_id,omitempty"`
	Title          string                   `json:"title"`
	Subtitle       string                   `json:"subtitle,omitempty"`
	BodyMarkdown   string                   `json:"body_markdown"`
	Mode           string                   `json:"mode"`
	Options        []store.ActionPageOption `json:"options"`
	Sources        []store.SourceReference  `json:"sources,omitempty"`
	AllowComment   *bool                    `json:"allow_comment,omitempty"`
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
		return fmt.Errorf("нельзя одновременно задавать --input и --input-file")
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

	client := cli.client()
	raw, err := client.DoJSON(context.Background(), "POST", "/api/v1/pages", payload)
	if err != nil {
		return err
	}
	var resp struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	pageURL, err := buildPageURL(client.BaseURL, resp.PagePath)
	if err != nil {
		return err
	}
	out := struct {
		ID            string `json:"id"`
		ContentSHA256 string `json:"content_sha256"`
		Status        string `json:"status"`
		PagePath      string `json:"page_path"`
		PageURL       string `json:"page_url"`
	}{
		ID:            resp.Page.ID,
		ContentSHA256: resp.Page.ContentSHA256,
		Status:        resp.Page.Status,
		PagePath:      resp.PagePath,
		PageURL:       pageURL,
	}
	return json.NewEncoder(cli.stdout()).Encode(out)
}

type AgentPageGetCmd struct {
	ID string `required:"" help:"UUID страницы действия"`
}

func (c *AgentPageGetCmd) Run(cli *CLI) error {
	id, err := uuid.Parse(strings.TrimSpace(c.ID))
	if err != nil {
		return fmt.Errorf("некорректный UUID страницы: %w", err)
	}
	client := cli.client()
	raw, err := client.DoJSON(context.Background(), "GET", "/api/v1/pages/"+url.PathEscape(id.String()), nil)
	if err != nil {
		return err
	}
	var resp struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	pageURL, err := buildPageURL(client.BaseURL, resp.PagePath)
	if err != nil {
		return err
	}
	out := struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
		PageURL  string           `json:"page_url"`
	}{
		Page:     resp.Page,
		PagePath: resp.PagePath,
		PageURL:  pageURL,
	}
	return json.NewEncoder(cli.stdout()).Encode(out)
}

type AgentPageListCmd struct {
	TaskID string `name:"task-id" help:"Фильтр по UUID командной задачи"`
	Status string `help:"Фильтр по статусу: open или answered"`
	Limit  int    `default:"20" help:"Максимальное число записей"`
}

func (c *AgentPageListCmd) Run(cli *CLI) error {
	if c.Limit < 0 {
		return fmt.Errorf("флаг --limit не может быть отрицательным")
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
		u, err := buildPageURL(client.BaseURL, "/p/"+p.ID)
		if err != nil {
			return err
		}
		items = append(items, listedPage{ActionPage: p, PageURL: u})
	}
	return json.NewEncoder(cli.stdout()).Encode(map[string]any{"pages": items})
}

func parseOptionFlags(rawOpts []string) ([]store.ActionPageOption, error) {
	if len(rawOpts) == 0 {
		return nil, fmt.Errorf("укажите хотя бы один вариант --option id:label[:description[:style]] или используйте --input/--input-file")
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

func buildPageURL(baseURL, pagePath string) (string, error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return "", fmt.Errorf("некорректный базовый URL control-plane: %q", baseURL)
	}
	if !strings.HasPrefix(pagePath, "/") {
		pagePath = "/" + pagePath
	}
	prefix := strings.TrimRight(base.Path, "/")
	link := url.URL{
		Scheme: base.Scheme,
		Host:   base.Host,
		Path:   prefix + pagePath,
	}
	return link.String(), nil
}
