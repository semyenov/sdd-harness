// Команда control-plane запускает REST API Huma v2 OpenAPI 3.1, постоянный SSE-поток,
// Streamable HTTP MCP-сервер (/mcp) и воркеры синхронизации River для Git и Confluence DC.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/jobs"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type config struct {
	WorkflowReviewerKeys    map[string]string `env:"WORKFLOW_REVIEWER_KEYS"`
	ListenAddr              string            `env:"CONTROL_PLANE_ADDR" envDefault:":8080"`
	DatabaseURL             string            `env:"DATABASE_URL,required"`
	OpenVikingURL           string            `env:"OPENVIKING_URL"`
	OpenVikingAPIKey        string            `env:"OPENVIKING_API_KEY"`
	SyncInterval            time.Duration     `env:"SYNC_INTERVAL" envDefault:"2m"`
	WebDistDir              string            `env:"CONTROL_PLANE_WEB_DIST_DIR"`
	WebSessionTTL           time.Duration     `env:"WEB_SESSION_TTL" envDefault:"12h"`
	SecureCookies           bool              `env:"WEB_SECURE_COOKIES" envDefault:"false"`
	BootstrapActors         string            `env:"BOOTSTRAP_ACTORS"`          // JSON-массив: [{"id","name","role","token"}]
	BootstrapSources        string            `env:"BOOTSTRAP_SOURCES"`         // JSON-массив: [{"name","kind","config"}]
	BootstrapAuditProducers string            `env:"BOOTSTRAP_AUDIT_PRODUCERS"` // JSON-массив: [{"producer_id","actor_id","active"}]
}

type bootstrapAuditProducer struct {
	ProducerID string `json:"producer_id"`
	ActorID    string `json:"actor_id"`
	Active     *bool  `json:"active,omitempty"`
}

type bootstrapActor struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Role  contracts.Role `json:"role"`
	Token string         `json:"token"`
}

type bootstrapSource struct {
	Name   string         `json:"name"`
	Kind   string         `json:"kind"`
	Config map[string]any `json:"config"`
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	var cfg config
	if err := env.Parse(&cfg); err != nil {
		logger.Error("invalid configuration", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("connect postgres", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := store.RunMigrations(ctx, pool); err != nil {
		logger.Error("run migrations", "err", err)
		os.Exit(1)
	}

	pgStore := store.NewPGStore(pool)
	seedBootstrap(ctx, logger, pgStore, cfg)

	scanner, err := harness.NewScanner()
	if err != nil {
		logger.Error("init secret scanner", "err", err)
		os.Exit(1)
	}

	ovClient := openviking.NewClient(cfg.OpenVikingURL, cfg.OpenVikingAPIKey)
	if cfg.OpenVikingURL != "" {
		go func() {
			skillCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			if err := openviking.PublishBuiltinSkills(skillCtx, ovClient); err != nil {
				logger.Warn("publish builtin openviking skills failed", "err", err)
			}
		}()
	}
	riverClient, err := jobs.NewRiverClient(pool, pgStore, ovClient, scanner, cfg.SyncInterval)
	if err != nil {
		logger.Error("init river client", "err", err)
		os.Exit(1)
	}
	if err := riverClient.Start(ctx); err != nil {
		logger.Error("start river workers", "err", err)
		os.Exit(1)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = riverClient.Stop(shutCtx)
	}()

	var webFS fs.FS
	if dir := strings.TrimSpace(cfg.WebDistDir); dir != "" {
		if info, statErr := os.Stat(filepath.Join(dir, "index.html")); statErr == nil && !info.IsDir() {
			webFS = os.DirFS(dir)
			logger.Info("serving web ui static bundle", "dir", dir)
		} else {
			logger.Warn("CONTROL_PLANE_WEB_DIST_DIR does not contain index.html", "dir", dir, "err", statErr)
		}
	}

	router, _ := api.NewRouter(api.Dependencies{
		WorkflowReviewerKeys: cfg.WorkflowReviewerKeys,
		Repo:                 pgStore,
		OV:                   ovClient,
		Scanner:              scanner,
		Enqueue: func(c context.Context, sourceName string) error {
			_, err := riverClient.Insert(c, jobs.SyncSourceArgs{SourceName: sourceName}, nil)
			return err
		},
		Version:       "0.1.0",
		WebUI:         webFS,
		WebSessionTTL: cfg.WebSessionTTL,
		SecureCookies: cfg.SecureCookies,
	})

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	logger.Info("control-plane listening", "addr", cfg.ListenAddr, "openviking", cfg.OpenVikingURL)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("http server error", "err", err)
		os.Exit(1)
	}
}

func seedBootstrap(ctx context.Context, logger *slog.Logger, repo store.Repository, cfg config) {
	if cfg.BootstrapActors != "" {
		var actors []bootstrapActor
		if err := json.Unmarshal([]byte(cfg.BootstrapActors), &actors); err != nil {
			logger.Warn("parse BOOTSTRAP_ACTORS failed", "err", err)
		} else {
			for _, a := range actors {
				if a.ID == "" || a.Token == "" {
					continue
				}
				if err := repo.UpsertActor(ctx, store.Actor{
					ID:        a.ID,
					Name:      a.Name,
					Role:      a.Role,
					TokenHash: store.HashToken(a.Token),
					Active:    true,
				}); err != nil {
					logger.Warn("seed actor failed", "id", a.ID, "err", err)
				}
			}
		}
	}

	if cfg.BootstrapSources != "" {
		var sources []bootstrapSource
		if err := json.Unmarshal([]byte(cfg.BootstrapSources), &sources); err != nil {
			logger.Warn("parse BOOTSTRAP_SOURCES failed", "err", err)
		} else {
			for _, s := range sources {
				if s.Name == "" || s.Kind == "" {
					continue
				}
				if err := repo.UpsertSource(ctx, store.Source{
					Name:    s.Name,
					Kind:    s.Kind,
					Config:  s.Config,
					Enabled: true,
				}); err != nil {
					logger.Warn("seed source failed", "name", s.Name, "err", err)
				}
			}
		}
	}

	if cfg.BootstrapAuditProducers != "" {
		if rel, ok := repo.(store.ReliabilityRepository); ok {
			var producers []bootstrapAuditProducer
			if err := json.Unmarshal([]byte(cfg.BootstrapAuditProducers), &producers); err != nil {
				logger.Warn("parse BOOTSTRAP_AUDIT_PRODUCERS failed", "err", err)
			} else {
				for _, p := range producers {
					if p.ProducerID == "" || p.ActorID == "" {
						continue
					}
					active := true
					if p.Active != nil {
						active = *p.Active
					}
					if err := rel.ProvisionAuditProducer(ctx, p.ProducerID, p.ActorID, active); err != nil {
						logger.Warn("seed audit producer failed", "producer_id", p.ProducerID, "actor_id", p.ActorID, "err", err)
					}
				}
			}
		}
	}
}
