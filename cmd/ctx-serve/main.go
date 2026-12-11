// Команда ctx-serve (CTX Hub) запускает REST API Huma v2 OpenAPI 3.1, постоянный SSE-поток,
// Streamable HTTP MCP-сервер (/mcp) и воркеры синхронизации River для Git и Confluence DC.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/cenkalti/backoff/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/backup"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/jobs"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	defaultDBMaxConns int32 = 32
	defaultDBMinConns int32 = 4
)

type config struct {
	WorkflowReviewerKeys       map[string]string `env:"WORKFLOW_REVIEWER_KEYS"`
	ListenAddr                 string            `env:"CONTROL_PLANE_ADDR" envDefault:":8080"`
	PublicURL                  string            `env:"CTX_PUBLIC_URL"`
	DatabaseURL                string            `env:"DATABASE_URL,required"`
	DBMaxConns                 int32             `env:"DB_MAX_CONNS" envDefault:"32"`
	DBMinConns                 int32             `env:"DB_MIN_CONNS" envDefault:"4"`
	OpenVikingURL              string            `env:"OPENVIKING_URL"`
	OpenVikingAPIKey           string            `env:"OPENVIKING_API_KEY"`
	OpenVikingAccount          string            `env:"OPENVIKING_ACCOUNT" envDefault:"default"`
	OpenVikingUser             string            `env:"OPENVIKING_USER" envDefault:"control-plane"`
	OpenVikingActorPeerID      string            `env:"OPENVIKING_ACTOR_PEER_ID"`
	SyncInterval               time.Duration     `env:"SYNC_INTERVAL" envDefault:"2m"`
	WebSessionTTL              time.Duration     `env:"WEB_SESSION_TTL" envDefault:"12h"`
	SecureCookies              bool              `env:"WEB_SECURE_COOKIES" envDefault:"false"`
	BootstrapActors            string            `env:"BOOTSTRAP_ACTORS"`                 // JSON-массив: [{"id","name","role","token"}]
	BootstrapSources           string            `env:"BOOTSTRAP_SOURCES"`                // JSON-массив: [{"name","kind","config"}]
	BootstrapAuditProducers    string            `env:"BOOTSTRAP_AUDIT_PRODUCERS"`        // JSON-массив: [{"producer_id","actor_id","active"}]
	DownloadsDir               string            `env:"CTX_DOWNLOADS_DIR"`                // Каталог релизных бинарников для /downloads и /install.sh
	BackupDir                  string            `env:"BACKUP_DIR"`                       // Каталог автоматических бэкапов PostgreSQL (пусто = отключено)
	BackupInterval             time.Duration     `env:"BACKUP_INTERVAL" envDefault:"24h"` // Интервал автоматических бэкапов
	BackupKeepLast             int               `env:"BACKUP_KEEP_LAST" envDefault:"7"`  // Минимум последних бэкапов для хранения
	BackupRetentionDays        int               `env:"BACKUP_RETENTION_DAYS" envDefault:"30"`
	OpenVikingWatchdogInterval time.Duration     `env:"OPENVIKING_WATCHDOG_INTERVAL" envDefault:"5m"`
	OpenVikingWatchdogCooldown time.Duration     `env:"OPENVIKING_WATCHDOG_COOLDOWN" envDefault:"2m"`
	OpenVikingWatchdogBatch    int               `env:"OPENVIKING_WATCHDOG_BATCH_SIZE" envDefault:"50"`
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
	if slices.Contains(os.Args[1:], "--dump-openapi") {
		raw, err := api.ExportOpenAPI30("0.1.0")
		if err != nil {
			_, _ = os.Stderr.WriteString("export openapi: " + err.Error() + "\n")
			os.Exit(1)
		}
		if _, err := os.Stdout.Write(raw); err != nil {
			_, _ = os.Stderr.WriteString("write openapi: " + err.Error() + "\n")
			os.Exit(1)
		}
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	var cfg config
	if err := env.Parse(&cfg); err != nil {
		logger.Error("invalid configuration", "err", err)
		os.Exit(1)
	}
	publicBaseURL, err := contracts.ValidatePublicBaseURL(cfg.PublicURL)
	if err != nil {
		logger.Error("invalid CTX_PUBLIC_URL", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	poolCfg, err := buildPoolConfig(cfg.DatabaseURL, cfg.DBMaxConns, cfg.DBMinConns)
	if err != nil {
		logger.Error("parse postgres config", "err", err)
		os.Exit(1)
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		logger.Error("connect postgres", "err", err)
		os.Exit(1)
	}
	defer pool.Close()
	logger.Info("postgres pool configured", "max_conns", poolCfg.MaxConns, "min_conns", poolCfg.MinConns)

	if err := store.RunMigrations(ctx, pool); err != nil {
		logger.Error("run migrations", "err", err)
		os.Exit(1)
	}

	pgStore := store.NewPGStore(pool)
	defer pgStore.Close()
	seedBootstrap(ctx, logger, pgStore, cfg)

	scanner, err := security.NewScanner()
	if err != nil {
		logger.Error("init secret scanner", "err", err)
		os.Exit(1)
	}

	ovClient := openviking.NewClientWithConfig(openviking.ClientConfig{
		BaseURL:     cfg.OpenVikingURL,
		APIKey:      cfg.OpenVikingAPIKey,
		Account:     cfg.OpenVikingAccount,
		User:        cfg.OpenVikingUser,
		ActorPeerID: cfg.OpenVikingActorPeerID,
	})
	defer ovClient.CloseIdleConnections()
	if cfg.OpenVikingURL != "" {
		go func() {
			if err := publishBuiltinSkillsWithHealthGate(ctx, logger, ovClient.Health, func(attemptCtx context.Context) error {
				return openviking.PublishBuiltinSkills(attemptCtx, ovClient)
			}, 2*time.Second, 8); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("publish builtin openviking skills failed after retries", "err", err)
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

	var backupMgr *backup.Manager
	if strings.TrimSpace(cfg.BackupDir) != "" {
		backupMgr = backup.NewManager(backup.ManagerConfig{
			DSN:           cfg.DatabaseURL,
			Dir:           strings.TrimSpace(cfg.BackupDir),
			Interval:      cfg.BackupInterval,
			KeepLast:      cfg.BackupKeepLast,
			RetentionDays: cfg.BackupRetentionDays,
			SchemaVersionFn: func(c context.Context) (int64, error) {
				return store.CurrentSchemaVersion(c, pool)
			},
			Logger: logger,
		})
		go backupMgr.Start(ctx)
		logger.Info("postgres backup scheduler started", "dir", strings.TrimSpace(cfg.BackupDir), "interval", cfg.BackupInterval.String())
	}

	var ovWatchdog *openviking.Watchdog
	if strings.TrimSpace(cfg.OpenVikingURL) != "" && cfg.OpenVikingWatchdogInterval > 0 {
		ovWatchdog = openviking.NewWatchdog(
			openviking.WatchdogConfig{
				Interval:     cfg.OpenVikingWatchdogInterval,
				HealCooldown: cfg.OpenVikingWatchdogCooldown,
				BatchSize:    cfg.OpenVikingWatchdogBatch,
				Logger:       logger,
			},
			storeWatchdogLister{repo: pgStore},
			ovClient,
			func(raw string) (string, bool, string) {
				sanitized, findings := scanner.SanitizeForIngestion(raw)
				if len(findings) > 0 {
					return "", true, findings[0].RuleID
				}
				return sanitized, false, ""
			},
		)
		go ovWatchdog.Start(ctx)
		logger.Info("openviking auto-heal watchdog started",
			"interval", cfg.OpenVikingWatchdogInterval.String(),
			"cooldown", cfg.OpenVikingWatchdogCooldown.String(),
			"batch_size", cfg.OpenVikingWatchdogBatch,
		)
	}

	router, _ := api.NewRouter(api.Dependencies{
		WorkflowReviewerKeys: cfg.WorkflowReviewerKeys,
		Repo:                 pgStore,
		OV:                   ovClient,
		OVWatchdog:           ovWatchdog,
		Backups:              backupMgr,
		Scanner:              scanner,
		Enqueue: func(c context.Context, sourceName string) error {
			_, err := riverClient.Insert(c, jobs.SyncSourceArgs{SourceName: sourceName}, nil)
			return err
		},
		WavePlanProvider: api.AnalyzeLocalWavePlan,
		Version:          Version,
		PublicBaseURL:    publicBaseURL,
		WebSessionTTL:    cfg.WebSessionTTL,
		SecureCookies:    cfg.SecureCookies,
	})
	registerDistributionRoutes(router, cfg.DownloadsDir)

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

	logger.Info("ctx-hub listening", "addr", cfg.ListenAddr, "openviking", cfg.OpenVikingURL)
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
				if err := repo.ProvisionAuditProducer(ctx, p.ProducerID, p.ActorID, active); err != nil {
					logger.Warn("seed audit producer failed", "producer_id", p.ProducerID, "actor_id", p.ActorID, "err", err)
				}
			}
		}
	}
}

func buildPoolConfig(databaseURL string, maxConns, minConns int32) (*pgxpool.Config, error) {
	poolCfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	if maxConns <= 0 {
		maxConns = defaultDBMaxConns
	}
	if minConns < 0 {
		minConns = 0
	}
	if minConns > maxConns {
		minConns = maxConns
	}
	poolCfg.MaxConns = maxConns
	poolCfg.MinConns = minConns
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.MaxConnLifetimeJitter = 5 * time.Minute
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.HealthCheckPeriod = 30 * time.Second
	return poolCfg, nil
}

func publishBuiltinSkillsWithRetry(
	ctx context.Context,
	logger *slog.Logger,
	publishFn func(context.Context) error,
	initialInterval time.Duration,
	maxTries uint,
) error {
	return publishBuiltinSkillsWithHealthGate(ctx, logger, nil, publishFn, initialInterval, maxTries)
}

func publishBuiltinSkillsWithHealthGate(
	ctx context.Context,
	logger *slog.Logger,
	healthFn func(context.Context) error,
	publishFn func(context.Context) error,
	initialInterval time.Duration,
	maxTries uint,
) error {
	if initialInterval <= 0 {
		initialInterval = 2 * time.Second
	}
	if maxTries == 0 {
		maxTries = 5
	}
	eb := backoff.NewExponentialBackOff()
	eb.InitialInterval = initialInterval
	eb.MaxInterval = 15 * time.Second
	eb.Multiplier = 2
	eb.Reset()

	attempt := 0
	_, err := backoff.Retry(ctx, func() (struct{}, error) {
		attempt++
		if healthFn != nil {
			healthCtx, cancelHealth := context.WithTimeout(ctx, 5*time.Second)
			healthErr := healthFn(healthCtx)
			cancelHealth()
			if healthErr != nil {
				if ctx.Err() != nil {
					return struct{}{}, backoff.Permanent(ctx.Err())
				}
				if logger != nil {
					logger.Warn("waiting for openviking health before publishing builtin skills", "attempt", attempt, "err", healthErr)
				}
				return struct{}{}, healthErr
			}
		}
		attemptCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if callErr := publishFn(attemptCtx); callErr != nil {
			if ctx.Err() != nil {
				return struct{}{}, backoff.Permanent(ctx.Err())
			}
			if logger != nil {
				logger.Warn("publish builtin openviking skills attempt failed", "attempt", attempt, "err", callErr)
			}
			return struct{}{}, callErr
		}
		if logger != nil {
			logger.Info("builtin openviking skills published", "attempt", attempt)
		}
		return struct{}{}, nil
	}, backoff.WithBackOff(eb), backoff.WithMaxTries(maxTries))
	return err
}

type storeWatchdogLister struct {
	repo store.SourceMaterialStore
}

func (l storeWatchdogLister) ListActiveMaterialsForWatchdog(ctx context.Context) ([]openviking.WatchdogMaterial, error) {
	recs, err := l.repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
	if err != nil {
		return nil, err
	}
	out := make([]openviking.WatchdogMaterial, 0, len(recs))
	for _, r := range recs {
		out = append(out, openviking.WatchdogMaterial{
			ID:            r.ID,
			VikingURI:     r.VikingURI,
			Title:         r.Title,
			BodyText:      r.BodyText,
			Zone:          string(r.Zone),
			SourceVersion: r.SourceVersion,
			Provenance:    r.Provenance,
		})
	}
	return out, nil
}
