package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// AgentHandoffCmd управляет формальными передачами задач (handoff lifecycle).
type AgentHandoffCmd struct {
	Create   AgentHandoffCreateCmd   `cmd:"" help:"Создать передачу задачи другому участнику или мейнтейнеру"`
	List     AgentHandoffListCmd     `cmd:"" help:"Показать список передач задач"`
	Accept   AgentHandoffAcceptCmd   `cmd:"" help:"Принять передачу задачи (переводит assignee и опционально аренду)"`
	Complete AgentHandoffCompleteCmd `cmd:"" help:"Отметить принятую передачу задачи как завершенную"`
	Decline  AgentHandoffDeclineCmd  `cmd:"" help:"Отклонить открытую передачу задачи без смены владельца"`
}

type AgentHandoffCreateCmd struct {
	TaskID        string   `name:"task" aliases:"task-id" help:"UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Dir           string   `default:"." help:"Каталог worktree для авто-подхвата task_id"`
	To            string   `help:"ID целевого участника (если пусто и задан --capability, резолвится через MAINTAINERS)"`
	Capability    string   `help:"Имя capability OpenSpec для автоподбора получателя"`
	WorktreeKey   string   `name:"worktree" help:"Необязательный логический ключ worktree_key для переноса аренды"`
	TransferLease bool     `name:"transfer-lease" help:"Передать/освободить аренду worktree при принятии передачи"`
	Summary       string   `required:"" help:"Краткое описание контекста и цели передачи"`
	Refs          []string `name:"ref" help:"Относительный путь файла или ссылка viking:// (можно повторять)"`
	Key           string   `help:"Ключ идемпотентности"`
}

func (c *AgentHandoffCreateCmd) Run(cli *CLI) error {
	rawTaskID := resolveWorktreeTaskID(c.TaskID, c.Dir)
	if rawTaskID == "" {
		return errors.New("не указан --task и не найден task_id в .ctx/session.json")
	}
	taskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return fmt.Errorf("некорректный --task: %w", err)
	}
	if strings.TrimSpace(c.Summary) == "" {
		return errors.New("укажите непустой --summary")
	}
	if c.TransferLease && strings.TrimSpace(c.WorktreeKey) == "" {
		return errors.New("флаг --transfer-lease требует явного указания --worktree")
	}
	payload := map[string]any{
		"to_actor_id":     strings.TrimSpace(c.To),
		"capability":      strings.TrimSpace(c.Capability),
		"worktree_key":    strings.TrimSpace(c.WorktreeKey),
		"transfer_lease":  c.TransferLease,
		"summary":         strings.TrimSpace(c.Summary),
		"context_refs":    c.Refs,
		"idempotency_key": strings.TrimSpace(c.Key),
	}
	client := cli.clientForDir(c.Dir)
	raw, err := client.DoJSON(context.Background(), "POST", "/api/v1/tasks/"+url.PathEscape(taskID.String())+"/handoffs", payload)
	if err != nil {
		return err
	}
	var resp struct {
		Handoff    json.RawMessage `json:"handoff"`
		ThreadPath string          `json:"thread_path"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	threadURL, _ := buildPageURL(client.BaseURL, resp.ThreadPath)
	return json.NewEncoder(cli.stdout()).Encode(map[string]any{
		"handoff":     resp.Handoff,
		"thread_path": resp.ThreadPath,
		"thread_url":  threadURL,
	})
}

type AgentHandoffListCmd struct {
	TaskID string `name:"task" aliases:"task-id" help:"Фильтр по UUID задачи"`
	From   string `help:"Фильтр по отправителю (from_actor_id)"`
	To     string `help:"Фильтр по получателю (to_actor_id)"`
	Status string `help:"Фильтр по статусу: open, accepted, completed или declined"`
	Limit  int    `default:"50" help:"Максимальное число записей"`
}

func (c *AgentHandoffListCmd) Run(cli *CLI) error {
	q := url.Values{}
	if v := strings.TrimSpace(c.TaskID); v != "" {
		parsed, err := uuid.Parse(v)
		if err != nil {
			return fmt.Errorf("некорректный --task: %w", err)
		}
		q.Set("task_id", parsed.String())
	}
	if v := strings.TrimSpace(c.From); v != "" {
		q.Set("from_actor_id", v)
	}
	if v := strings.TrimSpace(c.To); v != "" {
		q.Set("to_actor_id", v)
	}
	if v := strings.TrimSpace(c.Status); v != "" {
		switch v {
		case "open", "accepted", "completed", "declined":
			q.Set("status", v)
		default:
			return fmt.Errorf("некорректный --status %q: допустимы open, accepted, completed, declined", v)
		}
	}
	if c.Limit > 0 {
		q.Set("limit", strconv.Itoa(c.Limit))
	}
	endpoint := "/api/v1/handoffs"
	if encoded := q.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, err := cli.client().DoJSON(context.Background(), "GET", endpoint, nil)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cli.stdout(), string(raw))
	return err
}

type AgentHandoffAcceptCmd struct {
	ID       string `required:"" help:"UUID передачи задачи (handoff)"`
	Note     string `help:"Необязательный комментарий к принятию"`
	LeaseTTL int    `name:"lease-ttl" help:"Необязательный TTL аренды в секундах при переносе"`
}

func (c *AgentHandoffAcceptCmd) Run(cli *CLI) error {
	id, err := uuid.Parse(strings.TrimSpace(c.ID))
	if err != nil {
		return fmt.Errorf("некорректный --id: %w", err)
	}
	payload := map[string]any{
		"note": strings.TrimSpace(c.Note),
	}
	if c.LeaseTTL > 0 {
		payload["lease_ttl_seconds"] = c.LeaseTTL
	}
	raw, err := cli.client().DoJSON(context.Background(), "POST", "/api/v1/handoffs/"+url.PathEscape(id.String())+"/accept", payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cli.stdout(), string(raw))
	return err
}

type AgentHandoffCompleteCmd struct {
	ID   string `required:"" help:"UUID передачи задачи (handoff)"`
	Note string `help:"Необязательный итог выполнения передачи"`
}

func (c *AgentHandoffCompleteCmd) Run(cli *CLI) error {
	id, err := uuid.Parse(strings.TrimSpace(c.ID))
	if err != nil {
		return fmt.Errorf("некорректный --id: %w", err)
	}
	raw, err := cli.client().DoJSON(context.Background(), "POST", "/api/v1/handoffs/"+url.PathEscape(id.String())+"/complete", map[string]any{
		"note": strings.TrimSpace(c.Note),
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cli.stdout(), string(raw))
	return err
}

type AgentHandoffDeclineCmd struct {
	ID   string `required:"" help:"UUID передачи задачи (handoff)"`
	Note string `help:"Причина отклонения передачи"`
}

func (c *AgentHandoffDeclineCmd) Run(cli *CLI) error {
	id, err := uuid.Parse(strings.TrimSpace(c.ID))
	if err != nil {
		return fmt.Errorf("некорректный --id: %w", err)
	}
	raw, err := cli.client().DoJSON(context.Background(), "POST", "/api/v1/handoffs/"+url.PathEscape(id.String())+"/decline", map[string]any{
		"note": strings.TrimSpace(c.Note),
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cli.stdout(), string(raw))
	return err
}
