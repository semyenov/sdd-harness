package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type TeamWorkflowReadCmd struct {
	ID string `required:"" help:"UUID общей задачи"`
}

func (c TeamWorkflowReadCmd) path() (string, error) {
	id, err := uuid.Parse(c.ID)
	if err != nil {
		return "", err
	}
	return "/api/v1/tasks/" + url.PathEscape(id.String()) + "/workflow", nil
}
func (c *TeamWorkflowReadCmd) Run(cli *CLI) error {
	path, err := c.path()
	if err != nil {
		return err
	}
	raw, err := cli.client().DoJSON(context.Background(), "GET", path, nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(raw))
	return nil
}

type TeamWorkflowWriteCmd struct {
	TeamWorkflowReadCmd
	Input string `required:"" help:"Структурированная операция JSON: key, expected, action и поля действия"`
}

func (c *TeamWorkflowWriteCmd) Run(cli *CLI) error {
	path, err := c.path()
	if err != nil {
		return err
	}
	var command store.WorkflowCommand
	if err = json.Unmarshal([]byte(c.Input), &command); err != nil {
		return err
	}
	if command.Action == "request" && command.Decision != nil && command.Decision.Key == "" {
		command.Decision.Key = command.Key
	}
	switch command.Action {
	case "draft", "assign", "submit", "request", "cancel":
	default:
		return errors.New("это действие недоступно агенту")
	}
	raw, err := cli.client().DoJSON(context.Background(), "POST", path, command)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(raw))
	return nil
}
