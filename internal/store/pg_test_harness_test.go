package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

var (
	nonSchemaIdentRe = regexp.MustCompile(`[^a-z0-9_]+`)
	pgExtInitMu      sync.Mutex
)

func makeIsolatedSchemaName(testName string) string {
	clean := strings.ToLower(testName)
	clean = nonSchemaIdentRe.ReplaceAllString(clean, "_")
	clean = strings.Trim(clean, "_")
	if len(clean) > 32 {
		clean = clean[:32]
	}
	if clean == "" {
		clean = "pg"
	}
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("test_%s_%d", clean, time.Now().UnixNano()%1_000_000)
	}
	return fmt.Sprintf("test_%s_%s", clean, hex.EncodeToString(b[:]))
}

func openIsolatedPostgresStoreFromDSN(ctx context.Context, dsn, testName string) (*PGStore, *pgxpool.Pool, func(), error) {
	adminCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parse SDD_TEST_POSTGRES_DSN: %w", err)
	}
	adminPool, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("open admin pgxpool: %w", err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		return nil, nil, nil, fmt.Errorf("ping postgres: %w", err)
	}

	// Ensure shared extensions exist once under a mutex so parallel tests do not race
	// on pg_extension_name_index during 00001_initial.sql.
	pgExtInitMu.Lock()
	_, extErr := adminPool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_trgm")
	pgExtInitMu.Unlock()
	if extErr != nil {
		adminPool.Close()
		return nil, nil, nil, fmt.Errorf("ensure pg_trgm extension: %w", extErr)
	}

	schemaName := makeIsolatedSchemaName(testName)
	ident := pgx.Identifier{schemaName}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		adminPool.Close()
		return nil, nil, nil, fmt.Errorf("create schema %s: %w", schemaName, err)
	}

	scopedCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA IF EXISTS "+ident+" CASCADE")
		adminPool.Close()
		return nil, nil, nil, fmt.Errorf("parse scoped pgxpool config: %w", err)
	}
	if scopedCfg.ConnConfig.RuntimeParams == nil {
		scopedCfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	scopedCfg.ConnConfig.RuntimeParams["search_path"] = schemaName + ",public"

	scopedPool, err := pgxpool.NewWithConfig(ctx, scopedCfg)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA IF EXISTS "+ident+" CASCADE")
		adminPool.Close()
		return nil, nil, nil, fmt.Errorf("open scoped pgxpool: %w", err)
	}

	if err := RunMigrations(ctx, scopedPool); err != nil {
		scopedPool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA IF EXISTS "+ident+" CASCADE")
		adminPool.Close()
		return nil, nil, nil, fmt.Errorf("run migrations in schema %s: %w", schemaName, err)
	}

	cleanup := func() {
		scopedPool.Close()
		dropCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = adminPool.Exec(dropCtx, "DROP SCHEMA IF EXISTS "+ident+" CASCADE")
		adminPool.Close()
	}

	return NewPGStore(scopedPool), scopedPool, cleanup, nil
}

// openIsolatedPostgresStore opens a PGStore backed by a dedicated per-test PostgreSQL 17 schema.
// If SDD_TEST_POSTGRES_DSN is empty, the test is skipped. If it is set but unreachable or invalid,
// the test fails closed without falling back to MemoryStore.
func openIsolatedPostgresStore(t *testing.T) *PGStore {
	t.Helper()
	pg, _ := openIsolatedPostgresStoreWithPool(t)
	return pg
}

func openIsolatedPostgresStoreWithPool(t *testing.T) (*PGStore, *pgxpool.Pool) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("SDD_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pg, pool, cleanup, err := openIsolatedPostgresStoreFromDSN(ctx, dsn, t.Name())
	if err != nil {
		t.Fatalf("openIsolatedPostgresStore failed (fail-closed, no MemoryStore fallback): %v", err)
	}
	t.Cleanup(cleanup)
	return pg, pool
}

func TestOpenIsolatedPostgresStoreSkipsWithoutDSN(t *testing.T) {
	t.Setenv("SDD_TEST_POSTGRES_DSN", "")
	skipped := false
	t.Run("sub", func(st *testing.T) {
		defer func() {
			if st.Skipped() {
				skipped = true
			}
		}()
		_ = openIsolatedPostgresStore(st)
	})
	if !skipped {
		t.Fatalf("expected openIsolatedPostgresStore to skip when SDD_TEST_POSTGRES_DSN is empty")
	}
}

func TestOpenIsolatedPostgresStoreFailsOnInvalidDSN(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _, _, err := openIsolatedPostgresStoreFromDSN(ctx, "postgres://invalid:invalid@127.0.0.1:1/nonexistent?connect_timeout=1", t.Name())
	if err == nil {
		t.Fatalf("expected error for unreachable/invalid DSN, got nil")
	}
}

func TestOpenIsolatedPostgresStoreIsolation(t *testing.T) {
	if strings.TrimSpace(os.Getenv("SDD_TEST_POSTGRES_DSN")) == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}

	t.Run("schema_a", func(t *testing.T) {
		t.Parallel()
		pg := openIsolatedPostgresStore(t)
		ctx := context.Background()
		_, inserted, err := pg.UpsertADR(ctx, contracts.ADRUpsertInput{
			ProjectID:     "iso-proj",
			Scope:         contracts.ADRScopePlatform,
			RepoName:      "iso-repo",
			SourcePath:    "docs/adr/0001.md",
			Title:         "Schema A ADR",
			Status:        contracts.ADRStatusAccepted,
			BodyMD:        "# A",
			CurrentSHA256: "sha-a",
		})
		if err != nil || !inserted {
			t.Fatalf("schema_a UpsertADR: err=%v inserted=%v", err, inserted)
		}
		list, err := pg.ListADRs(ctx, contracts.ADRFilter{ProjectID: "iso-proj", Scope: contracts.ADRScopePlatform})
		if err != nil || len(list) != 1 || list[0].Title != "Schema A ADR" {
			t.Fatalf("schema_a ListADRs: err=%v list=%+v", err, list)
		}
	})

	t.Run("schema_b", func(t *testing.T) {
		t.Parallel()
		pg := openIsolatedPostgresStore(t)
		ctx := context.Background()
		_, inserted, err := pg.UpsertADR(ctx, contracts.ADRUpsertInput{
			ProjectID:     "iso-proj",
			Scope:         contracts.ADRScopePlatform,
			RepoName:      "iso-repo",
			SourcePath:    "docs/adr/0001.md",
			Title:         "Schema B ADR",
			Status:        contracts.ADRStatusAccepted,
			BodyMD:        "# B",
			CurrentSHA256: "sha-b",
		})
		if err != nil || !inserted {
			t.Fatalf("schema_b UpsertADR: err=%v inserted=%v", err, inserted)
		}
		list, err := pg.ListADRs(ctx, contracts.ADRFilter{ProjectID: "iso-proj", Scope: contracts.ADRScopePlatform})
		if err != nil || len(list) != 1 || list[0].Title != "Schema B ADR" {
			t.Fatalf("schema_b ListADRs: err=%v list=%+v", err, list)
		}
	})
}
