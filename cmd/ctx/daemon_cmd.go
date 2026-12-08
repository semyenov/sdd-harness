package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

type DaemonCmd struct {
	Run    DaemonRunCmd    `cmd:"" default:"withargs" help:"Запустить локальный демон политик SDD (foreground, для LaunchAgent/systemd/Docker)"`
	Status DaemonStatusCmd `cmd:"" help:"Проверить доступность сокета локального демона"`
}

type DaemonRunCmd struct {
	Sock     string `env:"SDD_HARNESS_SOCK" help:"Путь к Unix-сокету демона (по умолчанию /tmp/sdd-harnessd.sock)"`
	StateDir string `env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния audit_spool"`
}

func (c *DaemonRunCmd) Run(_ *CLI) error {
	if c.Sock != "" {
		_ = os.Setenv("SDD_HARNESS_SOCK", c.Sock)
	}
	if c.StateDir != "" {
		_ = os.Setenv("SDD_HARNESS_STATE_DIR", c.StateDir)
	}
	return runDaemonForeground()
}

type DaemonStatusCmd struct {
	Sock string `env:"SDD_HARNESS_SOCK" help:"Путь к Unix-сокету демона"`
}

func (c *DaemonStatusCmd) Run(cli *CLI) error {
	sock := defaultHookSock(c.Sock)
	conn, err := net.DialTimeout("unix", sock, 1*time.Second)
	if err != nil {
		return fmt.Errorf("ctx daemon недоступен по сокету %s: %w", sock, err)
	}
	_ = conn.Close()
	fmt.Fprintf(cli.stdout(), "ctx daemon активен (%s)\n", sock)
	return nil
}

type daemonEnvConfig struct {
	SocketPath      string `env:"SDD_HARNESS_SOCK"`
	ControlPlaneURL string `env:"CONTROL_PLANE_URL"`
	Token           string `env:"CONTROL_PLANE_TOKEN"`
	ActorID         string `env:"SDD_ACTOR_ID" envDefault:"agent-host"`
	ProducerID      string `env:"SDD_AUDIT_PRODUCER_ID"`
	StateDir        string `env:"SDD_HARNESS_STATE_DIR"`
	WakeAgyURL      string `env:"SDD_WAKE_AGY_URL"`
	WakeAgyToken    string `env:"SDD_WAKE_AGY_TOKEN"`
	WakeCodexResume bool   `env:"SDD_WAKE_CODEX_RESUME"`
	WakeCodexBin    string `env:"SDD_WAKE_CODEX_BIN"`
	WakeCmd         string `env:"SDD_WAKE_CMD"`
}

func runDaemonForeground() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	var cfg daemonEnvConfig
	if err := env.Parse(&cfg); err != nil {
		return fmt.Errorf("invalid daemon config: %w", err)
	}
	if strings.TrimSpace(cfg.SocketPath) == "" {
		cfg.SocketPath = defaultHookSock("")
	}
	if strings.TrimSpace(cfg.StateDir) == "" {
		cfg.StateDir = filepath.Dir(cfg.SocketPath)
	}
	// Если URL/токен не заданы через env, подхватываем активный профиль из ~/.config/sdd-harness/credentials.json.
	if strings.TrimSpace(cfg.ControlPlaneURL) == "" {
		if resolved, err := ctxclient.ResolveUserConfig(ctxclient.UserConfig{}); err == nil && resolved.ControlPlaneURL != "" {
			cfg.ControlPlaneURL = resolved.ControlPlaneURL
		} else {
			cfg.ControlPlaneURL = ctxclient.DefaultControlPlaneURL
		}
	}
	if strings.TrimSpace(cfg.Token) == "" {
		if tok := strings.TrimSpace(ctxclient.ResolveLocalToken(cfg.ControlPlaneURL, "", "")); tok != "" {
			cfg.Token = tok
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath:      cfg.SocketPath,
		ControlPlaneURL: cfg.ControlPlaneURL,
		Token:           cfg.Token,
		ActorID:         cfg.ActorID,
		ProducerID:      cfg.ProducerID,
		StateDir:        cfg.StateDir,
		Wake: harness.WakeConfig{
			AgyURL:             cfg.WakeAgyURL,
			AgyToken:           cfg.WakeAgyToken,
			CodexResumeEnabled: cfg.WakeCodexResume,
			CodexBin:           cfg.WakeCodexBin,
			CommandBin:         cfg.WakeCmd,
		},
	}, logger)
	if err != nil {
		return fmt.Errorf("init ctx daemon: %w", err)
	}
	return d.Start(ctx)
}

func runDaemonDirect() int {
	if err := runDaemonForeground(); err != nil {
		fmt.Fprintf(os.Stderr, "ctx daemon: %v\n", err)
		return 1
	}
	return 0
}
