package main

import (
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
