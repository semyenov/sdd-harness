package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestBuildPoolConfig(t *testing.T) {
	const dsn = "postgres://user:pass@localhost:5432/context_hub?sslmode=disable"

	t.Run("defaults when non-positive", func(t *testing.T) {
		cfg, err := buildPoolConfig(dsn, 0, -1)
		if err != nil {
			t.Fatalf("buildPoolConfig: %v", err)
		}
		if cfg.MaxConns != defaultDBMaxConns {
			t.Fatalf("MaxConns = %d, want %d", cfg.MaxConns, defaultDBMaxConns)
		}
		if cfg.MinConns != 0 {
			t.Fatalf("MinConns = %d, want 0", cfg.MinConns)
		}
		if cfg.MaxConnIdleTime != 5*time.Minute {
			t.Fatalf("MaxConnIdleTime = %v, want 5m", cfg.MaxConnIdleTime)
		}
		if cfg.HealthCheckPeriod != 30*time.Second {
			t.Fatalf("HealthCheckPeriod = %v, want 30s", cfg.HealthCheckPeriod)
		}
	})

	t.Run("clamps minConns to maxConns", func(t *testing.T) {
		cfg, err := buildPoolConfig(dsn, 16, 40)
		if err != nil {
			t.Fatalf("buildPoolConfig: %v", err)
		}
		if cfg.MaxConns != 16 || cfg.MinConns != 16 {
			t.Fatalf("got max=%d min=%d, want 16/16", cfg.MaxConns, cfg.MinConns)
		}
	})

	t.Run("explicit values", func(t *testing.T) {
		cfg, err := buildPoolConfig(dsn, 48, 6)
		if err != nil {
			t.Fatalf("buildPoolConfig: %v", err)
		}
		if cfg.MaxConns != 48 || cfg.MinConns != 6 {
			t.Fatalf("got max=%d min=%d, want 48/6", cfg.MaxConns, cfg.MinConns)
		}
	})
}

func TestPublishBuiltinSkillsWithRetry(t *testing.T) {
	t.Run("succeeds after transient failures", func(t *testing.T) {
		calls := 0
		err := publishBuiltinSkillsWithRetry(context.Background(), nil, func(context.Context) error {
			calls++
			if calls < 3 {
				return errors.New("openviking warming up")
			}
			return nil
		}, time.Millisecond, 5)
		if err != nil {
			t.Fatalf("expected success, got %v", err)
		}
		if calls != 3 {
			t.Fatalf("expected 3 attempts, got %d", calls)
		}
	})

	t.Run("stops immediately on context cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		err := publishBuiltinSkillsWithRetry(ctx, nil, func(context.Context) error {
			calls++
			cancel()
			return errors.New("unavailable")
		}, 50*time.Millisecond, 5)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if calls != 1 {
			t.Fatalf("expected 1 attempt before cancel, got %d", calls)
		}
	})
}
