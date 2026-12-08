package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
)

// AgentOVSkillsCmd предоставляет агентам read-only просмотр/поиск скиллов OpenViking.
type AgentOVSkillsCmd struct {
	Query string `short:"q" help:"Необязательный семантический запрос поиска скиллов"`
	Limit int    `default:"10" help:"Максимум результатов поиска (1..25)"`
	JSON  bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *AgentOVSkillsCmd) Run(cli *CLI) error {
	items, err := cli.client().OpenVikingListSkills(context.Background(), c.Query, c.Limit)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(items, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if len(items) == 0 {
		fmt.Fprintln(cli.stdout(), "Скиллы OpenViking не найдены.")
		return nil
	}
	for _, s := range items {
		fmt.Fprintf(cli.stdout(), "  - %s (%s) %s\n", s.Name, s.URI, s.Description)
	}
	return nil
}

// OVSkillsCmd предоставляет оператору полный CRUD скиллов OpenViking.
type OVSkillsCmd struct {
	List   AgentOVSkillsCmd  `cmd:"" default:"withargs" help:"Показать или найти скиллы OpenViking"`
	Get    OVSkillGetCmd     `cmd:"" help:"Показать содержимое скилла по имени"`
	Update OVSkillUpdateCmd  `cmd:"" help:"Обновить скилл из Markdown-файла (только admin)"`
	Delete OVSkillDeleteCmd  `cmd:"" help:"Удалить скилл по имени (только admin)"`
}

type OVSkillGetCmd struct {
	Name string `arg:"" help:"Имя скилла"`
}

func (c *OVSkillGetCmd) Run(cli *CLI) error {
	res, err := cli.client().OpenVikingGetSkill(context.Background(), c.Name)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(raw))
	return nil
}

type OVSkillUpdateCmd struct {
	Name string `arg:"" help:"Имя скилла"`
	File string `required:"" help:"Путь к Markdown-файлу скилла"`
}

func (c *OVSkillUpdateCmd) Run(cli *CLI) error {
	data, err := os.ReadFile(c.File)
	if err != nil {
		return err
	}
	if err := cli.client().OpenVikingUpdateSkill(context.Background(), c.Name, string(data)); err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Скилл %s обновлен в OpenViking.\n", c.Name)
	return nil
}

type OVSkillDeleteCmd struct {
	Name string `arg:"" help:"Имя скилла"`
}

func (c *OVSkillDeleteCmd) Run(cli *CLI) error {
	if err := cli.client().OpenVikingDeleteSkill(context.Background(), c.Name); err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Скилл %s удален из OpenViking.\n", c.Name)
	return nil
}
