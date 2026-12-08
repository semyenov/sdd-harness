package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

type UpgradeCmd struct {
	ReleaseURL string `name:"release-url" help:"Явный базовый URL каталога релизов (по умолчанию <CONTROL_PLANE_URL>/downloads)"`
	Force      bool   `help:"Установить обновление даже если версия совпадает"`
	JSON       bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *UpgradeCmd) Run(cli *CLI) error {
	cfg, _ := cli.resolvedConfig("", "")
	res, err := ctxclient.UpgradeBinary(context.Background(), ctxclient.UpgradeOptions{
		BaseURL:        cfg.ControlPlaneURL,
		ReleaseURL:     c.ReleaseURL,
		CurrentVersion: Version,
		Force:          c.Force,
	})
	if err != nil {
		return err
	}
	if res.Updated {
		_, _, _, _ = ctxclient.InstallEmbeddedSkills("", false)
	}
	if c.JSON {
		raw, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if !res.Updated {
		fmt.Fprintf(cli.stdout(), "Установлена актуальная версия ctx (%s).\n", res.TargetVersion)
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Бинарник %s обновлен (%s, sha=%s).\n", res.TargetPath, res.AssetName, shortHex(res.SHA256))
	return nil
}
