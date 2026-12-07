// Команда harnessd запускает локальный демон политик и контекста SDD на Unix-сокете внутри agent-host.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/caarlos0/env/v11"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

type config struct {
	SocketPath         string `env:"SDD_HARNESS_SOCK" envDefault:"/run/harness/harnessd.sock"`
	ControlPlaneURL    string `env:"CONTROL_PLANE_URL" envDefault:"http://control-plane:8080"`
	Token              string `env:"CONTROL_PLANE_TOKEN"`
	ActorID            string `env:"SDD_ACTOR_ID" envDefault:"agent-host"`
	ProducerID         string `env:"SDD_AUDIT_PRODUCER_ID"`
	StateDir           string `env:"SDD_HARNESS_STATE_DIR" envDefault:"/run/harness"`
	WakeAgyURL         string `env:"SDD_WAKE_AGY_URL"`
	WakeAgyToken       string `env:"SDD_WAKE_AGY_TOKEN"`
	WakeCodexResume    bool   `env:"SDD_WAKE_CODEX_RESUME"`
	WakeCodexBin       string `env:"SDD_WAKE_CODEX_BIN"`
	WakeCmd            string `env:"SDD_WAKE_CMD"`
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	var cfg config
	if err := env.Parse(&cfg); err != nil {
		logger.Error("invalid harnessd config", "err", err)
		os.Exit(1)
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
		logger.Error("init harnessd", "err", err)
		os.Exit(1)
	}
	if err := d.Start(ctx); err != nil {
		logger.Error("harnessd stopped with error", "err", err)
		os.Exit(1)
	}
}
