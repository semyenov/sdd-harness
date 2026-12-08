package main

import (
	"context"
	"encoding/json"
	"fmt"
)

// OVAdminCmd предоставляет оператору управление ACL OpenViking и бэкапами .ovpack (строго вне AgentCmd).
type OVAdminCmd struct {
	ACLSync   OVACLSyncCmd   `cmd:"" name:"acl-sync" help:"Синхронизировать участников /team с OpenViking (только admin)"`
	ACLGet    OVACLGetCmd    `cmd:"" name:"acl-get" help:"Показать ACL для URI под viking://resources"`
	ACLGrant  OVACLGrantCmd  `cmd:"" name:"acl-grant" help:"Выдать права ACL (read|write|manage) (только admin)"`
	ACLRevoke OVACLRevokeCmd `cmd:"" name:"acl-revoke" help:"Отозвать права ACL (только admin)"`
	Backup    OVBackupCmd    `cmd:"" help:"Создать снапшот .ovpack в безопасном каталоге (только admin)"`
	Restore   OVRestoreCmd   `cmd:"" help:"Восстановить снапшот .ovpack из безопасного каталога (только admin)"`
}

type OVACLSyncCmd struct{}

func (c *OVACLSyncCmd) Run(cli *CLI) error {
	synced, deact, err := cli.client().OpenVikingSyncActors(context.Background())
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "OpenViking ACL sync: synced=%d deactivated=%d\n", synced, deact)
	return nil
}

type OVACLGetCmd struct {
	URI string `default:"viking://resources" help:"Целевой URI под viking://resources"`
}

func (c *OVACLGetCmd) Run(cli *CLI) error {
	res, err := cli.client().OpenVikingGetACL(context.Background(), c.URI)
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

type OVACLGrantCmd struct {
	URI       string `required:"" help:"Целевой URI под viking://resources"`
	Principal string `required:"" help:"Идентификатор пользователя или группы"`
	Level     string `required:"" enum:"read,write,manage" help:"Уровень доступа"`
}

func (c *OVACLGrantCmd) Run(cli *CLI) error {
	if err := cli.client().OpenVikingGrantACL(context.Background(), c.URI, c.Principal, c.Level); err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "ACL выдан: %s -> %s (%s)\n", c.Principal, c.URI, c.Level)
	return nil
}

type OVACLRevokeCmd struct {
	URI       string `required:"" help:"Целевой URI под viking://resources"`
	Principal string `required:"" help:"Идентификатор пользователя или группы"`
}

func (c *OVACLRevokeCmd) Run(cli *CLI) error {
	if err := cli.client().OpenVikingRevokeACL(context.Background(), c.URI, c.Principal); err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "ACL отозван: %s -x-> %s\n", c.Principal, c.URI)
	return nil
}

type OVBackupCmd struct {
	Filename       string `required:"" help:"Безопасное имя файла *.ovpack (без путей)"`
	IncludeVectors bool   `default:"true" help:"Включить векторные эмбеддинги в снапшот"`
}

func (c *OVBackupCmd) Run(cli *CLI) error {
	if err := cli.client().OpenVikingBackup(context.Background(), c.Filename, c.IncludeVectors); err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Бэкап OpenViking создан: %s\n", c.Filename)
	return nil
}

type OVRestoreCmd struct {
	Filename   string `required:"" help:"Безопасное имя файла *.ovpack (без путей)"`
	OnConflict string `help:"Политика конфликтов (например overwrite/skip)"`
	VectorMode string `help:"Режим восстановления векторов"`
}

func (c *OVRestoreCmd) Run(cli *CLI) error {
	if err := cli.client().OpenVikingRestore(context.Background(), c.Filename, c.OnConflict, c.VectorMode); err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Бэкап OpenViking восстановлен: %s\n", c.Filename)
	return nil
}
