package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// MaintainersCmd предоставляет человеческие команды управления MAINTAINERS (list, set, remove, resolve).
type MaintainersCmd struct {
	List    MaintainersListCmd    `cmd:"" default:"withargs" help:"Показать всех назначенных мейнтейнеров возможностей"`
	Set     MaintainersSetCmd     `cmd:"" help:"Назначить мейнтейнера для capability (только администратор-человек)"`
	Remove  MaintainersRemoveCmd  `cmd:"" aliases:"delete,rm" help:"Удалить назначение мейнтейнера для capability (только администратор-человек)"`
	Resolve MaintainersResolveCmd `cmd:"" help:"Определить мейнтейнера для capability и/или задачи"`
}

// AgentMaintainersCmd предоставляет только read-only команды просмотра MAINTAINERS для ИИ-агентов.
type AgentMaintainersCmd struct {
	List    MaintainersListCmd    `cmd:"" default:"withargs" help:"Показать всех назначенных мейнтейнеров возможностей"`
	Resolve MaintainersResolveCmd `cmd:"" help:"Определить мейнтейнера для capability и/или задачи"`
}

type MaintainersListCmd struct {
	JSON bool `name:"json" help:"Вывести результат в формате JSON"`
}

func stripJSONSchema(raw []byte) []byte {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return raw
	}
	if _, ok := obj["$schema"]; !ok {
		return raw
	}
	delete(obj, "$schema")
	cleaned, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return cleaned
}

func (c *MaintainersListCmd) Run(cli *CLI) error {
	raw, err := cli.client().DoJSON(context.Background(), "GET", "/api/v1/maintainers", nil)
	if err != nil {
		return err
	}
	if c.JSON {
		_, err = fmt.Fprintln(cli.stdout(), string(stripJSONSchema(raw)))
		return err
	}
	var resp struct {
		Maintainers []struct {
			Capability      string `json:"capability"`
			ReviewerActorID string `json:"reviewer_actor_id"`
			ReviewerName    string `json:"reviewer_name"`
			ReviewerRole    string `json:"reviewer_role"`
			UpdatedAt       string `json:"updated_at"`
		} `json:"maintainers"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	if len(resp.Maintainers) == 0 {
		fmt.Fprintln(cli.stdout(), "Мейнтейнеры возможностей еще не назначены.")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Мейнтейнеры возможностей (%d):\n", len(resp.Maintainers))
	for _, m := range resp.Maintainers {
		name := strings.TrimSpace(m.ReviewerName)
		if name == "" || name == m.ReviewerActorID {
			fmt.Fprintf(cli.stdout(), "  - %s -> %s (%s)\n", m.Capability, m.ReviewerActorID, m.UpdatedAt)
		} else {
			fmt.Fprintf(cli.stdout(), "  - %s -> %s (%s, %s)\n", m.Capability, name, m.ReviewerActorID, m.UpdatedAt)
		}
	}
	return nil
}

type MaintainersSetCmd struct {
	Capability string `arg:"" help:"Имя capability OpenSpec (например action-pages)"`
	Reviewer   string `required:"" help:"ID участника-мейнтейнера"`
	JSON       bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *MaintainersSetCmd) Run(cli *CLI) error {
	capName := strings.TrimSpace(c.Capability)
	reviewer := strings.TrimSpace(c.Reviewer)
	if capName == "" || reviewer == "" {
		return errors.New("укажите capability и --reviewer")
	}
	raw, err := cli.client().DoJSON(context.Background(), "PUT", "/api/v1/maintainers/"+url.PathEscape(capName), map[string]any{
		"reviewer_actor_id": reviewer,
	})
	if err != nil {
		return err
	}
	if c.JSON {
		_, err = fmt.Fprintln(cli.stdout(), string(raw))
		return err
	}
	fmt.Fprintf(cli.stdout(), "Мейнтейнер для %s назначен: %s\n", capName, reviewer)
	return nil
}

type MaintainersRemoveCmd struct {
	Capability string `arg:"" help:"Имя capability OpenSpec для удаления мейнтейнера"`
	JSON       bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *MaintainersRemoveCmd) Run(cli *CLI) error {
	capName := strings.TrimSpace(c.Capability)
	if capName == "" {
		return errors.New("укажите capability")
	}
	raw, err := cli.client().DoJSON(context.Background(), "DELETE", "/api/v1/maintainers/"+url.PathEscape(capName), nil)
	if err != nil {
		return err
	}
	if c.JSON {
		_, err = fmt.Fprintln(cli.stdout(), string(raw))
		return err
	}
	fmt.Fprintf(cli.stdout(), "Мейнтейнер для %s удален.\n", capName)
	return nil
}

type MaintainersResolveCmd struct {
	Capability string `help:"Имя capability OpenSpec"`
	TaskID     string `name:"task" aliases:"task-id" help:"Необязательный UUID задачи для fallback на исполнителя"`
	JSON       bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *MaintainersResolveCmd) Run(cli *CLI) error {
	q := url.Values{}
	if v := strings.TrimSpace(c.Capability); v != "" {
		q.Set("capability", v)
	}
	if v := strings.TrimSpace(c.TaskID); v != "" {
		q.Set("task_id", v)
	}
	endpoint := "/api/v1/maintainers/resolve"
	if encoded := q.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, err := cli.client().DoJSON(context.Background(), "GET", endpoint, nil)
	if err != nil {
		return err
	}
	if c.JSON || cli.executorKind == "agent" {
		_, err = fmt.Fprintln(cli.stdout(), string(stripJSONSchema(raw)))
		return err
	}
	var resp struct {
		Capability      string `json:"capability"`
		ReviewerActorID string `json:"reviewer_actor_id"`
		Source          string `json:"source"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	if resp.ReviewerActorID == "" {
		fmt.Fprintf(cli.stdout(), "Мейнтейнер не найден (source=%s)\n", resp.Source)
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Мейнтейнер: %s (source=%s)\n", resp.ReviewerActorID, resp.Source)
	return nil
}
