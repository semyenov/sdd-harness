package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

type SetupCmd struct {
	Profile       string `default:"default" help:"Имя профиля авторизации"`
	TokenStdin    bool   `name:"token-stdin" help:"Прочитать bearer-токен из stdin (не попадает в историю шелла)"`
	CtxBin        string `name:"ctx-bin" help:"Явный путь к бинарнику ctx для автозапуска демона"`
	SkipDaemonSvc bool   `name:"skip-daemon" help:"Не создавать и не запускать сервис автозапуска ctx daemon"`
	Force         bool   `help:"Перезаписать существующие симлинки skills встроенными файлами"`
	JSON          bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *SetupCmd) Run(cli *CLI) error {
	token := strings.TrimSpace(cli.Token)
	if c.TokenStdin {
		raw, err := io.ReadAll(io.LimitReader(cli.in, 4096))
		if err != nil {
			return fmt.Errorf("чтение токена из stdin: %w", err)
		}
		token = strings.TrimSpace(string(raw))
	}
	res, err := ctxclient.SetupWorkstation(context.Background(), ctxclient.SetupOptions{
		CtxBin:        c.CtxBin,
		URL:           cli.URL,
		Token:         token,
		ProfileName:   c.Profile,
		SkipDaemonSvc: c.SkipDaemonSvc,
		Force:         c.Force,
	})
	if err != nil {
		return err
	}
	// Best-effort перезапуск LaunchAgent / systemd user service.
	if res.ServicePath != "" && !c.SkipDaemonSvc {
		reloadDaemonServiceBestEffort(res.ServicePath)
	}
	if c.JSON {
		raw, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Навык CTX установлен (sha=%s) в %d каталогов.\n", shortHex(res.SkillSHA256), len(res.SkillDirs))
	fmt.Fprintf(cli.stdout(), "Правила Codex: %s\n", res.CodexRulesPath)
	if res.AgyMCPPath != "" {
		fmt.Fprintf(cli.stdout(), "MCP (agy):     %s\n", res.AgyMCPPath)
	}
	if res.CodexMCPPath != "" {
		fmt.Fprintf(cli.stdout(), "MCP (codex):   %s\n", res.CodexMCPPath)
	}
	if res.ProfileSaved {
		fmt.Fprintf(cli.stdout(), "Профиль %q сохранен в credentials.json (0600).\n", c.Profile)
	}
	if res.ServicePath != "" {
		fmt.Fprintf(cli.stdout(), "Сервис демона: %s\n", res.ServicePath)
	}
	fmt.Fprintln(cli.stdout(), "Далее: в любом рабочем репозитории выполните `ctx init` и проверьте среду через `ctx doctor`.")
	return nil
}

func reloadDaemonServiceBestEffort(servicePath string) {
	switch runtime.GOOS {
	case "darwin":
		uid := fmt.Sprintf("gui/%d", os.Getuid())
		_ = exec.CommandContext(context.Background(), "launchctl", "bootout", uid+"/io.sdd-harness.harnessd").Run()
		_ = exec.CommandContext(context.Background(), "launchctl", "bootout", uid+"/io.sdd-harness.ctx-daemon").Run()
		_ = exec.CommandContext(context.Background(), "launchctl", "bootout", uid+"/io.ctx.daemon").Run()
		_ = exec.CommandContext(context.Background(), "launchctl", "bootstrap", uid, servicePath).Run()
	case "linux":
		_ = exec.CommandContext(context.Background(), "systemctl", "--user", "daemon-reload").Run()
		_ = exec.CommandContext(context.Background(), "systemctl", "--user", "enable", "--now", "ctx-daemon.service").Run()
	}
}
