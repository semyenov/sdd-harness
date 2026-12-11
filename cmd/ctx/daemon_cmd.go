package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"gopkg.in/natefinch/lumberjack.v2"
)

type DaemonCmd struct {
	Run    DaemonRunCmd    `cmd:"" default:"withargs" help:"Запустить локальный демон политик SDD (foreground, для LaunchAgent/systemd/Docker)"`
	Status DaemonStatusCmd `cmd:"" help:"Проверить доступность сокета локального демона"`
}

type DaemonRunCmd struct {
	Sock     string `env:"SDD_HARNESS_SOCK" help:"Путь к Unix-сокету демона (по умолчанию ~/.ctx/daemon.sock)"`
	StateDir string `env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния audit_spool (по умолчанию ~/.ctx/state)"`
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
	JSON bool   `name:"json" help:"Вывести состояние демона в формате JSON"`
}

func (c *DaemonStatusCmd) Run(cli *CLI) error {
	sock := defaultHookSock(c.Sock)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	health, err := ctxclient.QueryDaemonHealth(ctx, sock)
	if err != nil {
		return fmt.Errorf("ctx daemon недоступен по сокету %s: %w", sock, err)
	}
	if c.JSON {
		raw, err := json.MarshalIndent(health, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "ctx daemon активен (%s)\n", sock)
	fmt.Fprintf(cli.stdout(), "Версия:      %s (PID %d, аптайм %s)\n", health.Version, health.PID, ctxclient.FormatDurationCompact(health.UptimeSeconds))
	fmt.Fprintf(cli.stdout(), "SSE:         %s (connected=%v, last_seq=%d)\n", health.SSE.State, health.SSE.Connected, health.SSE.LastEventSeq)
	if health.SSE.LastError != "" {
		fmt.Fprintf(cli.stdout(), "SSE ошибка:  %s\n", health.SSE.LastError)
	}
	fmt.Fprintf(cli.stdout(), "Audit spool: активных маркеров=%d, в очереди=%d, blocked=%v\n", health.AuditSpool.ActiveMarkers, health.AuditSpool.PendingEvents, health.AuditSpool.Blocked)
	fmt.Fprintf(cli.stdout(), "Wake:        attempted=%d, succeeded=%d, failed=%d, skipped=%d\n", health.Wake.Attempted, health.Wake.Succeeded, health.Wake.Failed, health.Wake.Skipped)
	return nil
}

type daemonEnvConfig struct {
	SocketPath      string `env:"SDD_HARNESS_SOCK"`
	ControlPlaneURL string `env:"CONTROL_PLANE_URL"`
	Token           string `env:"CONTROL_PLANE_TOKEN"`
	ActorID         string `env:"SDD_ACTOR_ID"`
	ProducerID      string `env:"SDD_AUDIT_PRODUCER_ID"`
	StateDir        string `env:"SDD_HARNESS_STATE_DIR"`
	WakeAgyURL      string `env:"SDD_WAKE_AGY_URL"`
	WakeAgyToken    string `env:"SDD_WAKE_AGY_TOKEN"`
	WakeCodexResume bool   `env:"SDD_WAKE_CODEX_RESUME"`
	WakeCodexBin    string `env:"SDD_WAKE_CODEX_BIN"`
	WakeCmd         string `env:"SDD_WAKE_CMD"`
}

func newDaemonLogger() (*slog.Logger, func()) {
	return newDaemonLoggerFor(os.Stdout, ctxpaths.DaemonLogPath())
}

func newDaemonLoggerFor(stdout *os.File, logPath string) (*slog.Logger, func()) {
	logPath = strings.TrimSpace(logPath)
	var out io.Writer = stdout
	if stdout == nil {
		out = io.Discard
	}
	var closer func()
	if logPath != "" {
		if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err == nil {
			rotator := &lumberjack.Logger{
				Filename:   logPath,
				MaxSize:    20,
				MaxBackups: 3,
				MaxAge:     14,
				Compress:   true,
			}
			if stdout == nil || stdoutTargetsFile(stdout, logPath) {
				out = rotator
			} else {
				out = io.MultiWriter(stdout, rotator)
			}
			closer = func() { _ = rotator.Close() }
		}
	}
	return slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: slog.LevelInfo})), closer
}

func stdoutTargetsFile(stdout *os.File, logPath string) bool {
	if stdout == nil || strings.TrimSpace(logPath) == "" {
		return false
	}
	stdoutInfo, err := stdout.Stat()
	if err != nil {
		return false
	}
	logInfo, err := os.Stat(logPath)
	if err != nil {
		return false
	}
	return os.SameFile(stdoutInfo, logInfo)
}

func runDaemonForeground() error {
	logger, closeLog := newDaemonLogger()
	if closeLog != nil {
		defer closeLog()
	}

	var cfg daemonEnvConfig
	if err := env.Parse(&cfg); err != nil {
		return fmt.Errorf("invalid daemon config: %w", err)
	}
	// Подхватываем единый ~/.ctx/config.yaml (с приоритетом env поверх config.yaml).
	userCfg, _ := ctxclient.ResolveUserConfig(ctxclient.UserConfig{})
	if strings.TrimSpace(cfg.SocketPath) == "" {
		cfg.SocketPath = ctxpaths.DaemonSocketPath()
	}
	if strings.TrimSpace(cfg.StateDir) == "" {
		cfg.StateDir = ctxpaths.StateDir()
	}
	if strings.TrimSpace(cfg.ControlPlaneURL) == "" {
		if strings.TrimSpace(userCfg.ControlPlaneURL) != "" {
			cfg.ControlPlaneURL = userCfg.ControlPlaneURL
		} else {
			cfg.ControlPlaneURL = ctxclient.DefaultControlPlaneURL
		}
	}
	if strings.TrimSpace(cfg.ActorID) == "" {
		if strings.TrimSpace(userCfg.ActorID) != "" {
			cfg.ActorID = userCfg.ActorID
		} else {
			cfg.ActorID = "agent-host"
		}
	}
	if strings.TrimSpace(os.Getenv("SDD_WAKE_CODEX_RESUME")) == "" && userCfg.Daemon.Wake.CodexResume {
		cfg.WakeCodexResume = true
	}
	if strings.TrimSpace(cfg.WakeCodexBin) == "" && strings.TrimSpace(userCfg.Daemon.Wake.CodexBin) != "" {
		cfg.WakeCodexBin = userCfg.Daemon.Wake.CodexBin
	}
	if strings.TrimSpace(cfg.WakeAgyURL) == "" && strings.TrimSpace(userCfg.Daemon.Wake.AgyURL) != "" {
		cfg.WakeAgyURL = userCfg.Daemon.Wake.AgyURL
	}
	if strings.TrimSpace(cfg.WakeCmd) == "" && strings.TrimSpace(userCfg.Daemon.Wake.Command) != "" {
		cfg.WakeCmd = userCfg.Daemon.Wake.Command
	}
	if strings.TrimSpace(os.Getenv("SDD_DESKTOP_NOTIFY")) == "" && userCfg.Daemon.DesktopNotify != nil {
		if *userCfg.Daemon.DesktopNotify {
			_ = os.Setenv("SDD_DESKTOP_NOTIFY", "1")
		} else {
			_ = os.Setenv("SDD_DESKTOP_NOTIFY", "0")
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
		Version:         Version,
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
